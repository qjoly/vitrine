import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from "react";
import type { Anchor } from "../../api";
import { SANDBOX } from "../../lib/viewTokens";
import type { PageRequest, Reply } from "./pageBridge";

export type StageHandle = {
  post: (type: string, payload?: Record<string, unknown>) => void;
  element: () => HTMLDivElement | null;
  // Asks the page on screen to print itself or download itself as a PNG (the runtime does it inside the sandbox).
  exportPage: (format: "pdf" | "png", opts: { title: string; name: string }) => Promise<{ clipped: boolean }>;
};

type Frame = { url: string; loaded: boolean };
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
  children?: React.ReactNode;
};

// Hosts the sandboxed artifact iframe and crossfades between URLs (versions).
export const Stage = forwardRef<StageHandle, Props>(function Stage({ url, theme, onReady, onPick, onPickCancel, host, onRequest, children }, ref) {
  const [frames, setFrames] = useState<Frame[]>([]);
  const refs = useRef(new Map<string, HTMLIFrameElement>());
  const box = useRef<HTMLDivElement>(null);
  const ready = useRef(new WeakSet<MessageEventSource>());
  const exports = useRef(new Map<string, ExportJob>());
  const cb = useRef({ onReady, onPick, onPickCancel, theme, host, onRequest });
  cb.current = { onReady, onPick, onPickCancel, theme, host, onRequest };

  // The frame on screen: the current URL's once loaded, else the previous one meanwhile.
  const [shown, setShown] = useState<string | null>(null);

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

  useImperativeHandle(ref, () => ({ post: (type, payload) => postTo(active(), type, payload), element: () => box.current, exportPage }), [active, exportPage]);

  useEffect(() => {
    postTo(active(), "theme", { theme });
  }, [theme, active]);

  useEffect(() => {
    if (host) postTo(active(), "host", { host });
  }, [host, active]);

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
          break;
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
