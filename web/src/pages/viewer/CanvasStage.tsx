import { forwardRef, useCallback, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { FileText, Maximize2, Minus, Plus, Scan } from "lucide-react";
import { api, errorMessage, type Anchor } from "../../api";
import { SANDBOX } from "../../lib/viewTokens";
import type { PageRequest, Reply } from "./pageBridge";
import type { StageHandle } from "./Stage";

// A JSON Canvas (https://jsoncanvas.org/spec/1.0/) drawn by the viewer: every page on it is its own
// sandboxed frame, created here like the stage's, so comments, theme and the page's requests reach
// each one directly.

type NodeType = "text" | "file" | "link" | "group";
type Side = "top" | "right" | "bottom" | "left";
type CNode = { id: string; type: NodeType; x: number; y: number; w: number; h: number; color?: string; text?: string; file?: string; url?: string; label?: string; background?: string; backgroundStyle?: string };
type CEdge = { id: string; from: string; to: string; fromSide?: Side; toSide?: Side; fromEnd: boolean; toEnd: boolean; color?: string; label?: string };
type Doc = { nodes: CNode[]; edges: CEdge[] };

const PRESETS: Record<string, string> = { "1": "#e5484d", "2": "#f76b15", "3": "#f5b82e", "4": "#30a46c", "5": "#00a2c7", "6": "#8e4ec6" };
const SIDES = new Set(["top", "right", "bottom", "left"]);

function color(v: unknown) {
  if (typeof v !== "string") return undefined;
  if (PRESETS[v]) return PRESETS[v];
  return /^#[0-9a-f]{3,8}$/i.test(v) ? v : undefined;
}

// The file is untrusted: keep well-formed nodes and edges only.
function parseCanvas(raw: unknown): Doc {
  if (!raw || typeof raw !== "object") throw new Error("this is not a JSON Canvas document");
  const o = raw as Record<string, unknown>;
  const num = (v: unknown) => (typeof v === "number" && Number.isFinite(v) ? Math.max(-1e7, Math.min(1e7, v)) : 0);
  const str = (v: unknown, n: number) => (typeof v === "string" ? v.slice(0, n) : undefined);
  const path = (v: unknown) => {
    const p = str(v, 1024)?.replace(/^(\.?\/)+/, "");
    return p && !p.split("/").includes("..") ? p : undefined;
  };
  const nodes: CNode[] = [];
  const ids = new Set<string>();
  for (const r of Array.isArray(o.nodes) ? o.nodes.slice(0, 5000) : []) {
    if (!r || typeof r !== "object") continue;
    const x = r as Record<string, unknown>;
    const id = str(x.id, 200);
    const type = x.type as NodeType;
    if (!id || ids.has(id) || !["text", "file", "link", "group"].includes(type)) continue;
    if (type === "file" && !path(x.file)) continue;
    ids.add(id);
    nodes.push({
      id,
      type,
      x: num(x.x),
      y: num(x.y),
      w: Math.max(1, num(x.width)),
      h: Math.max(1, num(x.height)),
      color: color(x.color),
      text: str(x.text, 100_000),
      file: path(x.file),
      url: str(x.url, 2048),
      label: str(x.label, 500),
      background: path(x.background),
      backgroundStyle: str(x.backgroundStyle, 10),
    });
  }
  const edges: CEdge[] = [];
  for (const r of Array.isArray(o.edges) ? o.edges.slice(0, 5000) : []) {
    if (!r || typeof r !== "object") continue;
    const x = r as Record<string, unknown>;
    const from = str(x.fromNode, 200);
    const to = str(x.toNode, 200);
    if (!from || !to || !ids.has(from) || !ids.has(to)) continue;
    edges.push({
      id: str(x.id, 200) || `${from}-${to}`,
      from,
      to,
      fromSide: SIDES.has(x.fromSide as string) ? (x.fromSide as Side) : undefined,
      toSide: SIDES.has(x.toSide as string) ? (x.toSide as Side) : undefined,
      fromEnd: x.fromEnd === "arrow",
      toEnd: x.toEnd !== "none",
      color: color(x.color),
      label: str(x.label, 500),
    });
  }
  return { nodes, edges };
}

// What a file node shows: pages are live frames, pictures and videos are shown as they are.
function fileKind(f: string) {
  const ext = f.slice(f.lastIndexOf(".") + 1).toLowerCase();
  if (["html", "htm", "md"].includes(ext)) return "page";
  if (["png", "jpg", "jpeg", "gif", "webp", "avif", "svg"].includes(ext)) return "image";
  if (["mp4", "webm"].includes(ext)) return "video";
  return "other";
}

const baseName = (f: string) => f.slice(f.lastIndexOf("/") + 1).replace(/\.[^.]+$/, "");
const contains = (g: CNode, n: CNode) => g !== n && n.x >= g.x && n.y >= g.y && n.x + n.w <= g.x + g.w && n.y + n.h <= g.y + g.h;

type Props = {
  url: string | null;
  theme: "light" | "dark";
  artifactId: string;
  version: number;
  // The canvas file; looked up from the version when not given.
  entry?: string;
  onPick?: (a: Anchor) => void;
  onPickCancel?: () => void;
  host?: Record<string, unknown>;
  onRequest?: (d: PageRequest, reply: Reply) => void;
  children?: ReactNode;
};

export const CanvasStage = forwardRef<StageHandle, Props>(function CanvasStage(p, ref) {
  const [doc, setDoc] = useState<Doc | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [loaded, setLoaded] = useState<Set<string>>(() => new Set());
  const [titles, setTitles] = useState<Record<string, string>>({});
  const [active, setActive] = useState<string | null>(null);
  const [picking, setPicking] = useState(false);
  const [full, setFull] = useState<{ id: string; W: number; H: number } | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const vp = useRef<HTMLDivElement>(null);
  const world = useRef<HTMLDivElement>(null);
  const zoomLabel = useRef<HTMLSpanElement>(null);
  const view = useRef({ z: 1, tx: 0, ty: 0 });
  const frames = useRef(new Map<string, HTMLIFrameElement>());
  const wraps = useRef(new Map<string, HTMLDivElement>());
  const ready = useRef(new WeakSet<MessageEventSource>());
  // Messages for a board that is not ready yet (a comment highlighted before it loaded).
  const queued = useRef(new Map<string, { type: string; payload: Record<string, unknown> }[]>());
  const placed = useRef<string | null>(null);
  const cb = useRef(p);
  cb.current = p;
  const docRef = useRef(doc);
  docRef.current = doc;
  const loadedRef = useRef(loaded);
  loadedRef.current = loaded;
  const pickingRef = useRef(picking);
  pickingRef.current = picking;
  const viewKey = `vitrine:canvas-view:${p.artifactId}`;

  useEffect(() => {
    let gone = false;
    setErr(null);
    (async () => {
      const entry = p.entry || (await api.version(p.artifactId, p.version)).entry;
      if (!entry) throw new Error("this version has no canvas file");
      const raw = new TextDecoder().decode(await api.fileBytes(p.artifactId, p.version, entry));
      return parseCanvas(JSON.parse(raw));
    })()
      .then((d) => !gone && setDoc(d))
      .catch((e) => !gone && setErr(errorMessage(e)));
    return () => {
      gone = true;
    };
  }, [p.artifactId, p.version, p.entry]);

  const src = useCallback(
    (file: string) => {
      if (!p.url) return undefined;
      const [base, q] = p.url.split("?");
      return base + file.split("/").map(encodeURIComponent).join("/") + (q ? `?${q}` : "");
    },
    [p.url],
  );

  // Pages load once on screen and big enough to see, then stay. A timer, not a frame callback:
  // loading must not wait for the window to paint.
  const timer = useRef(0);
  const scheduleLoad = useCallback(() => {
    if (timer.current) return;
    timer.current = window.setTimeout(() => {
      timer.current = 0;
      const el = vp.current;
      const d = docRef.current;
      if (!el || !d) return;
      const { z, tx, ty } = view.current;
      const W = el.clientWidth;
      const H = el.clientHeight;
      const m = 200;
      const add: string[] = [];
      for (const n of d.nodes) {
        if (n.type !== "file" || fileKind(n.file!) !== "page" || loadedRef.current.has(n.id) || n.w * z < 24) continue;
        const x0 = tx + n.x * z;
        const y0 = ty + n.y * z;
        if (x0 + n.w * z > -m && x0 < W + m && y0 + n.h * z > -m && y0 < H + m) add.push(n.id);
      }
      if (add.length) setLoaded((s) => new Set([...s, ...add]));
    }, 50);
  }, []);

  const apply = useCallback(() => {
    const { z, tx, ty } = view.current;
    const w = world.current;
    if (!w) return;
    w.style.transform = `translate(${tx}px, ${ty}px) scale(${z})`;
    // Labels keep a readable size, until far out where they shrink with the canvas.
    w.style.setProperty("--inv", String(Math.min(1 / z, 8)));
    if (zoomLabel.current) zoomLabel.current.textContent = `${Math.round(z * 100)}%`;
    scheduleLoad();
    try {
      localStorage.setItem(viewKey, JSON.stringify(view.current));
    } catch {
      /* full or unavailable */
    }
  }, [scheduleLoad, viewKey]);

  const zoomAt = useCallback(
    (nz: number, mx: number, my: number) => {
      const v = view.current;
      nz = Math.max(0.02, Math.min(4, nz));
      v.tx = mx - ((mx - v.tx) * nz) / v.z;
      v.ty = my - ((my - v.ty) * nz) / v.z;
      v.z = nz;
      apply();
    },
    [apply],
  );

  const fit = useCallback(
    (nodes: CNode[]) => {
      const el = vp.current;
      if (!el || !nodes.length) return;
      let x0 = Infinity;
      let y0 = Infinity;
      let x1 = -Infinity;
      let y1 = -Infinity;
      for (const n of nodes) {
        x0 = Math.min(x0, n.x);
        y0 = Math.min(y0, n.y - (n.type === "text" ? 0 : 40));
        x1 = Math.max(x1, n.x + n.w);
        y1 = Math.max(y1, n.y + n.h);
      }
      const W = el.clientWidth - 64;
      const H = el.clientHeight - 64 - 44;
      const z = Math.max(0.02, Math.min(1, W / (x1 - x0), H / (y1 - y0)));
      view.current = { z, tx: 32 + (W - (x1 - x0) * z) / 2 - x0 * z, ty: 32 + (H - (y1 - y0) * z) / 2 - y0 * z };
      apply();
    },
    [apply],
  );

  // Sections: the groups no other group holds, in the file's order.
  const sections = useMemo(() => {
    const gs = doc?.nodes.filter((n) => n.type === "group") ?? [];
    return gs.filter((g) => !gs.some((o) => contains(o, g)));
  }, [doc]);
  const inSection = useCallback((g: CNode) => doc?.nodes.filter((n) => n === g || contains(g, n)) ?? [], [doc]);

  // First look: where the viewer left it, else the first section, else everything.
  useLayoutEffect(() => {
    if (!doc || placed.current === p.artifactId) return;
    placed.current = p.artifactId;
    let saved: { z: number; tx: number; ty: number } | null = null;
    try {
      saved = JSON.parse(localStorage.getItem(viewKey) || "null");
    } catch {
      /* ignore */
    }
    if (saved && [saved.z, saved.tx, saved.ty].every(Number.isFinite) && saved.z > 0) {
      view.current = saved;
      apply();
    } else fit(sections.length ? inSection(sections[0]) : doc.nodes);
  }, [doc, p.artifactId, viewKey, apply, fit, sections, inSection]);

  useEffect(() => {
    scheduleLoad();
  }, [doc, scheduleLoad]);

  useEffect(() => {
    const el = vp.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const k = e.deltaMode === 1 ? 16 : 1;
      if (e.ctrlKey || e.metaKey) {
        const r = el.getBoundingClientRect();
        zoomAt(view.current.z * Math.exp(-e.deltaY * k * 0.0025), e.clientX - r.left, e.clientY - r.top);
      } else {
        view.current.tx -= e.deltaX * k;
        view.current.ty -= e.deltaY * k;
        apply();
      }
    };
    const ro = new ResizeObserver(scheduleLoad);
    ro.observe(el);
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => {
      el.removeEventListener("wheel", onWheel);
      ro.disconnect();
    };
  }, [zoomAt, apply, scheduleLoad]);

  // Drag pans; a click without a drag uses a page (or, off any page, gives the canvas back).
  const drag = useRef<{ x: number; y: number; tx: number; ty: number; moved: boolean; board: string | null } | null>(null);
  const onPointerDown = (e: React.PointerEvent) => {
    if (e.button !== 0 || (e.target as Element).closest(".cv-ui, button, a, video")) return;
    const board = (e.target as Element).closest<HTMLElement>(".cv-shield")?.dataset.board ?? null;
    drag.current = { x: e.clientX, y: e.clientY, tx: view.current.tx, ty: view.current.ty, moved: false, board };
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
  };
  const onPointerMove = (e: React.PointerEvent) => {
    const d = drag.current;
    if (!d) return;
    const dx = e.clientX - d.x;
    const dy = e.clientY - d.y;
    if (!d.moved && Math.abs(dx) + Math.abs(dy) < 4) return;
    d.moved = true;
    view.current.tx = d.tx + dx;
    view.current.ty = d.ty + dy;
    apply();
  };
  const onPointerUp = () => {
    const d = drag.current;
    drag.current = null;
    if (!d || d.moved) return;
    setActive(d.board);
    if (d.board) {
      setLoaded((s) => (s.has(d.board!) ? s : new Set([...s, d.board!])));
      setTimeout(() => frames.current.get(d.board!)?.focus(), 0);
    }
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setActive(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const postTo = (f: HTMLIFrameElement | undefined, type: string, payload: Record<string, unknown> = {}) => {
    // Sandboxed frames have an opaque origin, so "*" is the only valid target.
    f?.contentWindow?.postMessage({ vitrine: 1, type, ...payload }, "*");
  };
  const broadcast = (type: string, payload: Record<string, unknown> = {}) => {
    for (const f of frames.current.values()) if (f.contentWindow && ready.current.has(f.contentWindow)) postTo(f, type, payload);
  };
  const sendTo = (id: string, type: string, payload: Record<string, unknown>) => {
    const f = frames.current.get(id);
    if (f?.contentWindow && ready.current.has(f.contentWindow)) return postTo(f, type, payload);
    queued.current.set(id, [...(queued.current.get(id) ?? []), { type, payload }]);
    setLoaded((s) => (s.has(id) ? s : new Set([...s, id])));
  };

  // Brings a page into view, wide enough to read.
  const reveal = (n: CNode) => {
    const el = vp.current;
    if (!el) return;
    const W = el.clientWidth;
    const H = el.clientHeight - 44;
    const z = Math.max(view.current.z, Math.min(1, (0.8 * W) / n.w));
    const tx = W / 2 - (n.x + n.w / 2) * z;
    const ty = n.h * z < H - 80 ? H / 2 - (n.y + n.h / 2) * z : 48 - n.y * z;
    view.current = { z, tx, ty };
    apply();
  };

  useEffect(() => {
    broadcast("theme", { theme: p.theme });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.theme]);
  useEffect(() => {
    if (p.host) broadcast("host", { host: p.host });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.host]);

  useEffect(() => {
    const onMsg = (e: MessageEvent) => {
      const d = e.data;
      if (!d || d.vitrine !== 1 || !e.source) return;
      let id: string | undefined;
      for (const [k, f] of frames.current) if (f.contentWindow === e.source) id = k;
      if (!id) return;
      const f = frames.current.get(id);
      const file = docRef.current?.nodes.find((n) => n.id === id)?.file ?? "";
      switch (d.type) {
        case "ready": {
          ready.current.add(e.source);
          postTo(f, "theme", { theme: cb.current.theme });
          if (cb.current.host) postTo(f, "host", { host: cb.current.host });
          if (pickingRef.current) postTo(f, "pick:start");
          const title = typeof d.title === "string" ? d.title.trim().slice(0, 200) : "";
          if (title) setTitles((t) => (t[id!] === title ? t : { ...t, [id!]: title }));
          for (const m of queued.current.get(id) ?? []) postTo(f, m.type, m.payload);
          queued.current.delete(id);
          break;
        }
        case "pick:result":
          if (!d.anchor || typeof d.anchor !== "object") break;
          broadcast("pick:stop");
          setPicking(false);
          cb.current.onPick?.({ ...(d.anchor as Anchor), file });
          break;
        case "pick:cancel":
          broadcast("pick:stop");
          setPicking(false);
          cb.current.onPickCancel?.();
          break;
        default:
          if (typeof d.type === "string" && /^(comments|ui|dictation|tts):/.test(d.type)) {
            const rid = d.rid;
            // Anchors a page sends are on that page: it can't name another.
            const req = d.anchor && typeof d.anchor === "object" ? { ...d, anchor: { ...d.anchor, file } } : d;
            cb.current.onRequest?.(req as PageRequest, (value, error) => postTo(f, "reply", error ? { rid, error } : { rid, value }));
          }
      }
    };
    window.addEventListener("message", onMsg);
    return () => window.removeEventListener("message", onMsg);
  }, []);

  useEffect(() => {
    const onChange = () => {
      const el = document.fullscreenElement;
      const id = [...wraps.current].find(([, w]) => w === el)?.[0];
      setFull(id ? { id, W: window.innerWidth, H: window.innerHeight } : null);
    };
    document.addEventListener("fullscreenchange", onChange);
    window.addEventListener("resize", onChange);
    return () => {
      document.removeEventListener("fullscreenchange", onChange);
      window.removeEventListener("resize", onChange);
    };
  }, []);

  const goFull = (id: string) => {
    setLoaded((s) => (s.has(id) ? s : new Set([...s, id])));
    wraps.current
      .get(id)
      ?.requestFullscreen?.()
      .catch(() => {});
  };

  useImperativeHandle(
    ref,
    () => ({
      post: (type, payload = {}) => {
        if (type === "pick:start") {
          setPicking(true);
          setActive(null);
        }
        if (type === "pick:stop") setPicking(false);
        if (type === "highlight") {
          const a = payload.anchor as Anchor | undefined;
          const n = a?.file ? docRef.current?.nodes.find((x) => x.type === "file" && x.file === a.file) : undefined;
          if (n) {
            reveal(n);
            return sendTo(n.id, type, payload);
          }
        }
        broadcast(type, payload);
      },
      postEdit: () => {},
      element: () => box.current,
      exportPage: () => Promise.reject(new Error("canvases can't be exported yet")),
    }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [apply],
  );

  // A frame full screen keeps the page's own size, scaled to the screen. Pages much taller than the
  // screen fit its width (at most 1.5×) and scroll inside.
  const fullStyle = (n: CNode): React.CSSProperties | undefined => {
    if (full?.id !== n.id) return undefined;
    let s = Math.min(full.W / n.w, full.H / n.h);
    let h = n.h;
    if (s < 1 && s * n.w < full.W / 2) {
      s = Math.min(full.W / n.w, 1.5);
      h = full.H / s;
    }
    return { width: n.w, height: h, transform: `scale(${s})`, transformOrigin: "0 0", left: (full.W - n.w * s) / 2, top: Math.max(0, (full.H - h * s) / 2), inset: "auto" };
  };

  const byId = useMemo(() => new Map(doc?.nodes.map((n) => [n.id, n])), [doc]);

  return (
    <div className={`stage cv ${picking ? "cv-picking" : ""}`} ref={box}>
      <div className="cv-vp" ref={vp} onPointerDown={onPointerDown} onPointerMove={onPointerMove} onPointerUp={onPointerUp} onPointerCancel={() => (drag.current = null)}>
        <div className="cv-world" ref={world}>
          {doc && <Edges doc={doc} byId={byId} />}
          {doc?.nodes.map((n) => {
            const style = { left: n.x, top: n.y, width: n.w, height: n.h, ...(n.color ? { "--c": n.color } : {}) } as React.CSSProperties;
            if (n.type === "group")
              return (
                <div
                  key={n.id}
                  className={`cv-node cv-group ${n.color ? "cv-colored" : ""}`}
                  style={{ ...style, ...(n.background && p.url ? { backgroundImage: `url("${src(n.background)}")`, backgroundSize: n.backgroundStyle === "repeat" ? "auto" : n.backgroundStyle === "ratio" ? "contain" : "cover", backgroundRepeat: n.backgroundStyle === "repeat" ? "repeat" : "no-repeat", backgroundPosition: "center" } : {}) }}
                >
                  {n.label && <div className="cv-label">{n.label}</div>}
                </div>
              );
            if (n.type === "text")
              return (
                <div key={n.id} className={`cv-node cv-text ${n.color ? "cv-colored" : ""}`} style={style}>
                  <Markdown src={n.text ?? ""} />
                </div>
              );
            if (n.type === "link")
              return (
                <div key={n.id} className="cv-node cv-card" style={style}>
                  {/^https?:\/\//i.test(n.url ?? "") ? (
                    <a href={n.url} target="_blank" rel="noopener noreferrer">
                      {n.url}
                    </a>
                  ) : (
                    n.url
                  )}
                </div>
              );
            const kind = fileKind(n.file!);
            const title = titles[n.id] || baseName(n.file!);
            if (kind === "image") return <img key={n.id} className="cv-node cv-img" style={style} src={src(n.file!)} alt={baseName(n.file!)} draggable={false} />;
            if (kind === "video") return <video key={n.id} className="cv-node cv-img" style={style} src={src(n.file!)} controls />;
            if (kind === "other")
              return (
                <div key={n.id} className="cv-node cv-card" style={style}>
                  <FileText />
                  <a href={src(n.file!)} target="_blank" rel="noopener noreferrer">
                    {n.file}
                  </a>
                </div>
              );
            return (
              <div key={n.id} className={`cv-node cv-board ${active === n.id ? "cv-active" : ""}`} style={style}>
                <div className="cv-strip">
                  <span className="truncate" title={n.file}>
                    {title}
                  </span>
                  <button type="button" className="cv-full" onClick={() => goFull(n.id)} aria-label={`Show ${title} full screen`} title="Full screen">
                    <Maximize2 />
                  </button>
                </div>
                <div
                  className="cv-frame"
                  ref={(el) => {
                    if (el) wraps.current.set(n.id, el);
                    else wraps.current.delete(n.id);
                  }}
                >
                  {loaded.has(n.id) && p.url ? (
                    <iframe
                      ref={(el) => {
                        if (el) frames.current.set(n.id, el);
                        else frames.current.delete(n.id);
                      }}
                      src={src(n.file!)}
                      title={title}
                      sandbox={SANDBOX}
                      allow="clipboard-write; fullscreen"
                      style={fullStyle(n)}
                    />
                  ) : (
                    <div className="cv-ph">{title}</div>
                  )}
                  <div className="cv-shield" data-board={n.id} title="Click to use this page" />
                </div>
              </div>
            );
          })}
        </div>
      </div>
      {!doc && (
        <div className="stage-loading">{err ? <p className="faint">Couldn’t open this canvas: {err}</p> : <span className="spinner" />}</div>
      )}
      {doc && (
        <div className="cv-ui">
          <nav className="cv-sections" aria-label="Sections">
            {sections.map((g) => (
              <button key={g.id} type="button" className="btn btn-ghost btn-sm" onClick={() => fit(inSection(g))}>
                {g.label || "Section"}
              </button>
            ))}
          </nav>
          <div className="cv-zoom">
            <button type="button" className="btn btn-ghost btn-icon btn-sm" aria-label="Zoom out" onClick={() => zoomAt(view.current.z / 1.25, vp.current!.clientWidth / 2, vp.current!.clientHeight / 2)}>
              <Minus />
            </button>
            <span ref={zoomLabel} className="cv-pct">
              100%
            </span>
            <button type="button" className="btn btn-ghost btn-icon btn-sm" aria-label="Zoom in" onClick={() => zoomAt(view.current.z * 1.25, vp.current!.clientWidth / 2, vp.current!.clientHeight / 2)}>
              <Plus />
            </button>
            <button type="button" className="btn btn-ghost btn-icon btn-sm" aria-label="Fit everything" title="Fit everything" onClick={() => fit(doc.nodes)}>
              <Scan />
            </button>
          </div>
        </div>
      )}
      {p.children}
    </div>
  );
});

function Edges({ doc, byId }: { doc: Doc; byId: Map<string, CNode> }) {
  const point = (n: CNode, side: Side) =>
    ({ top: [n.x + n.w / 2, n.y], bottom: [n.x + n.w / 2, n.y + n.h], left: [n.x, n.y + n.h / 2], right: [n.x + n.w, n.y + n.h / 2] })[side] as [number, number];
  const normal = { top: [0, -1], bottom: [0, 1], left: [-1, 0], right: [1, 0] } as const;
  // Without sides, the facing sides of the two nodes.
  const facing = (a: CNode, b: CNode): Side => {
    const dx = b.x + b.w / 2 - (a.x + a.w / 2);
    const dy = b.y + b.h / 2 - (a.y + a.h / 2);
    return Math.abs(dx) * (a.h + b.h) > Math.abs(dy) * (a.w + b.w) ? (dx > 0 ? "right" : "left") : dy > 0 ? "bottom" : "top";
  };
  return (
    <svg className="cv-edges" aria-hidden="true">
      <defs>
        <marker id="cv-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
          <path d="M0 0L10 5L0 10z" fill="context-stroke" />
        </marker>
      </defs>
      {doc.edges.map((e) => {
        const a = byId.get(e.from)!;
        const b = byId.get(e.to)!;
        const sa = e.fromSide ?? facing(a, b);
        const sb = e.toSide ?? facing(b, a);
        const [x1, y1] = point(a, sa);
        const [x2, y2] = point(b, sb);
        const k = Math.max(40, Math.hypot(x2 - x1, y2 - y1) * 0.4);
        const d = `M${x1} ${y1}C${x1 + normal[sa][0] * k} ${y1 + normal[sa][1] * k} ${x2 + normal[sb][0] * k} ${y2 + normal[sb][1] * k} ${x2} ${y2}`;
        return (
          <g key={e.id} style={e.color ? { color: e.color } : undefined}>
            <path d={d} markerStart={e.fromEnd ? "url(#cv-arrow)" : undefined} markerEnd={e.toEnd ? "url(#cv-arrow)" : undefined} />
            {e.label && (
              <text x={(x1 + x2) / 2} y={(y1 + y2) / 2}>
                {e.label}
              </text>
            )}
          </g>
        );
      })}
    </svg>
  );
}

// Markdown for text nodes: headings, paragraphs, lists, quotes, code, emphasis and http(s) links.
function Markdown({ src }: { src: string }) {
  const out: ReactNode[] = [];
  const lines = src.replace(/\r\n?/g, "\n").split("\n");
  const list = /^\s*([-*+]|\d+[.)])\s+/;
  let i = 0;
  while (i < lines.length) {
    const l = lines[i];
    if (!l.trim()) {
      i++;
      continue;
    }
    if (l.startsWith("```")) {
      const buf: string[] = [];
      for (i++; i < lines.length && !lines[i].startsWith("```"); i++) buf.push(lines[i]);
      i++;
      out.push(
        <pre key={out.length}>
          <code>{buf.join("\n")}</code>
        </pre>,
      );
      continue;
    }
    const h = /^(#{1,6})\s+(.*)$/.exec(l);
    if (h) {
      const H = `h${h[1].length}` as "h1";
      out.push(<H key={out.length}>{inline(h[2])}</H>);
      i++;
      continue;
    }
    if (list.test(l)) {
      const ordered = /^\s*\d/.test(l);
      const items: string[] = [];
      while (i < lines.length && list.test(lines[i])) items.push(lines[i++].replace(list, ""));
      const L = ordered ? "ol" : "ul";
      out.push(
        <L key={out.length}>
          {items.map((t, j) => (
            <li key={j}>{inline(t)}</li>
          ))}
        </L>,
      );
      continue;
    }
    if (l.startsWith(">")) {
      const buf: string[] = [];
      while (i < lines.length && lines[i].startsWith(">")) buf.push(lines[i++].replace(/^>\s?/, ""));
      out.push(<blockquote key={out.length}>{inline(buf.join(" "))}</blockquote>);
      continue;
    }
    const buf: string[] = [];
    while (i < lines.length && lines[i].trim() && !/^(#{1,6}\s|```|>)/.test(lines[i]) && !list.test(lines[i])) buf.push(lines[i++]);
    out.push(<p key={out.length}>{buf.flatMap((t, j) => (j ? [<br key={`b${j}`} />, ...inline(t)] : inline(t)))}</p>);
  }
  return <>{out}</>;
}

function inline(s: string): ReactNode[] {
  const out: ReactNode[] = [];
  const re = /\*\*(.+?)\*\*|__(.+?)__|\*(.+?)\*|(?<![\w])_(.+?)_(?![\w])|`([^`]+)`|\[([^\]]+)\]\(([^)\s]+)\)/g;
  let last = 0;
  let m: RegExpExecArray | null;
  while ((m = re.exec(s))) {
    if (m.index > last) out.push(s.slice(last, m.index));
    const k = out.length;
    if (m[1] !== undefined || m[2] !== undefined) out.push(<strong key={k}>{inline(m[1] ?? m[2])}</strong>);
    else if (m[3] !== undefined || m[4] !== undefined) out.push(<em key={k}>{inline(m[3] ?? m[4])}</em>);
    else if (m[5] !== undefined) out.push(<code key={k}>{m[5]}</code>);
    else
      out.push(
        /^https?:\/\//i.test(m[7]) ? (
          <a key={k} href={m[7]} target="_blank" rel="noopener noreferrer">
            {inline(m[6])}
          </a>
        ) : (
          m[6]
        ),
      );
    last = re.lastIndex;
  }
  if (last < s.length) out.push(s.slice(last));
  return out;
}
