import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from "react";
import type { Anchor, VisualOp } from "../../api";
import { SANDBOX } from "../../lib/viewTokens";
import type { PageRequest, Reply } from "./pageBridge";

export type StageHandle = {
  post: (type: string, payload?: Record<string, unknown>) => void;
  // Edit messages reach the edit URL's frame only, once it is the one on screen.
  postEdit: (type: string, payload?: Record<string, unknown>) => void;
  element: () => HTMLDivElement | null;
  // Asks the page on screen to print itself or download itself as a PNG (the runtime does it inside the sandbox).
  exportPage: (format: "pdf" | "png", opts: { title: string; name: string }) => Promise<{ clipped: boolean }>;
};

type Frame = { url: string; loaded: boolean };
// Visual edit mode: the page on screen runs the editor and reports its changes.
export type StageEdit = { accent: string; onReady: () => void; onOps: (ops: VisualOp[]) => void; onError: () => void };
type ExportJob = { url: string; done: (clipped: boolean) => void; fail: (e: Error) => void };

type Props = {
  url: string | null;
  theme: "light" | "dark";
  onReady?: (title: string) => void;
  onPick?: (a: Anchor) => void;
  onPickCancel?: () => void;
  // What the viewer offers the page (comments, ui), and how it answers the page's requests.
  host?: Record<string, unknown>;
  onRequest?: (d: PageRequest, reply: Reply) => void;
  edit?: StageEdit | null;
  children?: React.ReactNode;
};

// Hosts the sandboxed artifact iframe and crossfades between URLs (versions).
export const Stage = forwardRef<StageHandle, Props>(function Stage({ url, theme, onReady, onPick, onPickCancel, host, onRequest, edit, children }, ref) {
  const [frames, setFrames] = useState<Frame[]>([]);
  const refs = useRef(new Map<string, HTMLIFrameElement>());
  const box = useRef<HTMLDivElement>(null);
  const ready = useRef(new WeakSet<MessageEventSource>());
  const exports = useRef(new Map<string, ExportJob>());
  const cb = useRef({ onReady, onPick, onPickCancel, theme, host, onRequest, edit, url, shown: null as string | null });
  const [readyTick, setReadyTick] = useState(0);
  const editStarted = useRef<string | null>(null);
  // Full screen the page asked for (to show one of its embeds), so that only it is undone by the page.
  const pageFullscreen = useRef<Promise<void> | null>(null);

  // The frame on screen: the current URL's once loaded, else the previous one meanwhile.
  const [shown, setShown] = useState<string | null>(null);
  cb.current = { onReady, onPick, onPickCancel, theme, host, onRequest, edit, url, shown };

  useEffect(() => {
    if (!url) return;
    setFrames((fs) => (fs.some((f) => f.url === url) ? fs : [...fs, { url, loaded: false }]));
  }, [url]);

  useEffect(() => {
    if (url && frames.some((f) => f.url === url && f.loaded)) setShown(url);
  }, [url, frames]);

  // Drop frames that are neither shown nor pending once the fade is over (e.g. a version switched away from mid-load).
  useEffect(() => {
    const t = setTimeout(() => setFrames((fs) => (fs.every((f) => f.url === shown || f.url === url) ? fs : fs.filter((f) => f.url === shown || f.url === url))), 320);
    return () => clearTimeout(t);
  }, [shown, url]);

  const active = useCallback(() => (shown ? refs.current.get(shown) : undefined), [shown]);

  useEffect(() => {
    for (const [id, job] of exports.current) {
      if (frames.some((f) => f.url === job.url)) continue;
      exports.current.delete(id);
      job.fail(new Error("the page changed meanwhile"));
    }
  }, [frames]);

  const postTo = (el: HTMLIFrameElement | undefined, type: string, payload: Record<string, unknown> = {}) => {
    // Sandboxed frames have an opaque origin, so "*" is the only valid target.
    el?.contentWindow?.postMessage({ vitrine: 1, type, ...payload }, "*");
  };

  const exportPage = useCallback<StageHandle["exportPage"]>(
    (format, opts) =>
      new Promise((resolve, reject) => {
        const el = shown ? refs.current.get(shown) : undefined;
        const win = el?.contentWindow;
        if (!shown || !win || !ready.current.has(win)) return reject(new Error("the page is still loading"));
        const id = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
        // Printing waits for the dialog to close.
        const timer = setTimeout(() => {
          if (exports.current.delete(id)) reject(new Error("the page did not answer"));
        }, format === "png" ? 120_000 : 600_000);
        exports.current.set(id, {
          url: shown,
          done: (clipped) => {
            clearTimeout(timer);
            resolve({ clipped });
          },
          fail: (e) => {
            clearTimeout(timer);
            reject(e);
          },
        });
        postTo(el, "export", { id, format, title: opts.title, name: opts.name });
      }),
    [shown],
  );

  useImperativeHandle(
    ref,
    () => ({
      post: (type, payload) => postTo(active(), type, payload),
      postEdit: (type, payload) => {
        const u = cb.current.url;
        if (cb.current.edit && u && u === shown) postTo(refs.current.get(u), type, payload);
      },
      element: () => box.current,
      exportPage,
    }),
    [active, exportPage, shown],
  );

  useEffect(() => {
    postTo(active(), "theme", { theme });
  }, [theme, active]);

  useEffect(() => {
    if (host) postTo(active(), "host", { host });
  }, [host, active]);

  // The page hears when the stage leaves full screen (Esc), to put its embed back.
  useEffect(() => {
    const onChange = () => {
      const on = document.fullscreenElement === box.current;
      if (!on && document.fullscreenElement === null) pageFullscreen.current = null;
      postTo(active(), "fullscreen", { on });
    };
    document.addEventListener("fullscreenchange", onChange);
    return () => document.removeEventListener("fullscreenchange", onChange);
  }, [active]);

  // The editor starts in the edit URL's frame once it is on screen and ready.
  const editing = !!edit;
  useEffect(() => {
    if (!editing) {
      editStarted.current = null;
      return;
    }
    const el = shown && shown === url ? refs.current.get(shown) : undefined;
    const win = el?.contentWindow;
    if (!win || !ready.current.has(win) || editStarted.current === shown) return;
    editStarted.current = shown;
    postTo(el, "edit:start", { accent: cb.current.edit?.accent });
  }, [editing, shown, url, readyTick]);

  useEffect(() => {
    const onMsg = (e: MessageEvent) => {
      const d = e.data;
      if (!d || d.vitrine !== 1) return;
      const mine = Array.from(refs.current.values()).some((f) => f.contentWindow === e.source);
      if (!mine) return;
      const src = Array.from(refs.current.values()).find((f) => f.contentWindow === e.source);
      switch (d.type) {
        case "ready":
          if (e.source) ready.current.add(e.source);
          postTo(src, "theme", { theme: cb.current.theme });
          if (cb.current.host) postTo(src, "host", { host: cb.current.host });
          cb.current.onReady?.(String(d.title ?? ""));
          setReadyTick((t) => t + 1);
          break;
        case "edit:ready":
        case "edit:ops":
        case "edit:error": {
          // Only the edit URL's frame speaks for the editor, and only while edit mode is on.
          const ed = cb.current.edit;
          if (!ed || !cb.current.url || refs.current.get(cb.current.url) !== src) break;
          if (d.type === "edit:ready") ed.onReady();
          else if (d.type === "edit:error") ed.onError();
          else {
            const ops = visualOps(d.ops);
            if (ops) ed.onOps(ops);
          }
          break;
        }
        case "fullscreen": {
          // A page shows one of its embeds full screen: it can't take the screen itself from the sandbox.
          const el = box.current;
          if (!el || !cb.current.shown || refs.current.get(cb.current.shown) !== src) break;
          if (d.on === true && !document.fullscreenElement && !pageFullscreen.current) {
            pageFullscreen.current = el.requestFullscreen?.().catch(() => {}) ?? null;
          } else if (d.on === false && pageFullscreen.current) {
            // It may still be on its way in.
            pageFullscreen.current.then(() => {
              if (document.fullscreenElement === el) document.exitFullscreen().catch(() => {});
            });
            pageFullscreen.current = null;
          }
          break;
        }
        case "pick:result":
          if (d.anchor) cb.current.onPick?.(d.anchor as Anchor);
          break;
        case "pick:cancel":
          cb.current.onPickCancel?.();
          break;
        case "export:done":
        case "export:error": {
          const job = typeof d.id === "string" ? exports.current.get(d.id) : undefined;
          if (!job || refs.current.get(job.url) !== src) break;
          exports.current.delete(d.id);
          if (d.type === "export:done") job.done(d.clipped === true);
          else {
            // The page's own words never reach the shell's UI.
            console.warn("[vitrine] export failed in the page:", d.message);
            job.fail(new Error("the page could not export itself"));
          }
          break;
        }
        default:
          if (typeof d.type === "string" && /^(comments|ui|dictation|tts):/.test(d.type)) {
            const rid = d.rid;
            cb.current.onRequest?.(d as PageRequest, (value, error) => postTo(src, "reply", error ? { rid, error } : { rid, value }));
          }
      }
    };
    window.addEventListener("message", onMsg);
    return () => window.removeEventListener("message", onMsg);
  }, []);

  const onLoad = (u: string) => {
    postTo(refs.current.get(u), "theme", { theme: cb.current.theme });
    setFrames((fs) => fs.map((f) => (f.url === u && !f.loaded ? { ...f, loaded: true } : f)));
  };

  return (
    <div className="stage" ref={box}>
      {!shown && (
        <div className="stage-loading">
          <span className="spinner" />
        </div>
      )}
      {frames.map((f, i) => (
        <iframe
          key={f.url}
          ref={(el) => {
            if (el) refs.current.set(f.url, el);
            else refs.current.delete(f.url);
          }}
          src={f.url}
          title="Artifact"
          sandbox={SANDBOX}
          allow="clipboard-write; fullscreen"
          className={`stage-frame ${f.loaded ? "loaded" : ""}`}
          style={{ zIndex: f.url === shown ? frames.length + 1 : i + 1 }}
          onLoad={() => onLoad(f.url)}
        />
      ))}
      {children}
    </div>
  );
});

const OPS = new Set(["text", "move", "delete", "duplicate"]);
const isOffset = (n: unknown): n is number => Number.isSafeInteger(n) && (n as number) >= 0;

// The frame is untrusted: keep well-formed ops only, field by field.
function visualOps(raw: unknown): VisualOp[] | null {
  if (!Array.isArray(raw) || raw.length > 500) return null;
  const out: VisualOp[] = [];
  for (const o of raw) {
    if (!o || typeof o !== "object") return null;
    const { op, file, start, end, text, markdown, ref, place } = o as Record<string, unknown>;
    if (typeof op !== "string" || !OPS.has(op) || typeof file !== "string" || !file || file.length > 1024) return null;
    if (!isOffset(start) || !isOffset(end) || end <= start) return null;
    const v: VisualOp = { op: op as VisualOp["op"], file, start, end };
    if (op === "text") {
      if (Array.isArray(text) && text.length <= 10_000 && text.every((t) => typeof t === "string")) v.text = text as string[];
      else if (typeof markdown === "string") v.markdown = markdown;
      else return null;
    }
    if (op === "move") {
      const r = ref as Record<string, unknown> | null;
      if (!r || typeof r !== "object" || !isOffset(r.start) || !isOffset(r.end) || (place !== "before" && place !== "after")) return null;
      v.ref = { start: r.start, end: r.end };
      v.place = place;
    }
    out.push(v);
  }
  return out;
}
