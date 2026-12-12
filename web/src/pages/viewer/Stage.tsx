import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from "react";
import type { Anchor } from "../../api";
import { SANDBOX } from "../../lib/viewTokens";
import type { PageRequest, Reply } from "./pageBridge";

export type StageHandle = {
  post: (type: string, payload?: Record<string, unknown>) => void;
  element: () => HTMLDivElement | null;
};

type Frame = { url: string; loaded: boolean };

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
  const cb = useRef({ onReady, onPick, onPickCancel, theme, host, onRequest });
  cb.current = { onReady, onPick, onPickCancel, theme, host, onRequest };

  useEffect(() => {
    if (!url) return;
    setFrames((fs) => (fs.some((f) => f.url === url) ? fs : [...fs, { url, loaded: false }]));
  }, [url]);

  const active = useCallback(() => {
    const loaded = frames.filter((f) => f.loaded);
    const f = loaded[loaded.length - 1];
    return f ? refs.current.get(f.url) : undefined;
  }, [frames]);

  const postTo = (el: HTMLIFrameElement | undefined, type: string, payload: Record<string, unknown> = {}) => {
    // Sandboxed frames have an opaque origin, so "*" is the only valid target.
    el?.contentWindow?.postMessage({ vitrine: 1, type, ...payload }, "*");
  };

  useImperativeHandle(ref, () => ({ post: (type, payload) => postTo(active(), type, payload), element: () => box.current }), [active]);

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
    setFrames((fs) => fs.map((f) => (f.url === u ? { ...f, loaded: true } : f)));
    // Drop older frames once the new one has faded in.
    setTimeout(() => {
      setFrames((fs) => {
        const i = fs.findIndex((f) => f.url === u);
        return i > 0 ? fs.slice(i) : fs;
      });
    }, 320);
  };

  const anyLoaded = frames.some((f) => f.loaded);

  return (
    <div className="stage" ref={box}>
      {!anyLoaded && (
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
          style={{ zIndex: i + 1 }}
          onLoad={() => onLoad(f.url)}
        />
      ))}
      {children}
    </div>
  );
});
