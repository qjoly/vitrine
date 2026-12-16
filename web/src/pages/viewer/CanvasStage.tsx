import { forwardRef, useCallback, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { FileText, Maximize2, Minus, Plus, Scan } from "lucide-react";
import { api, errorMessage, type Anchor, type VisualOp } from "../../api";
import type { PageRequest } from "./pageBridge";
import { FrameStage, type StageEdit, type StageHandle, type StageProps } from "./Stage";

// Canvas artifacts: JSON Canvas files (https://jsoncanvas.org/spec/1.0/) at the artifact root, one tab
// each. The viewer lays out their nodes and runs every page on them in its own stage, so comments,
// visual edits, theme, exports and the page's requests work in each page as on a single page.

type NodeType = "text" | "file" | "link" | "group";
type Side = "top" | "right" | "bottom" | "left";
type CNode = { id: string; type: NodeType; x: number; y: number; w: number; h: number; color?: string; text?: string; file?: string; url?: string; label?: string; background?: string; backgroundStyle?: string };
type CEdge = { id: string; from: string; to: string; fromSide?: Side; toSide?: Side; fromEnd: boolean; toEnd: boolean; color?: string; label?: string };
type Doc = { nodes: CNode[]; edges: CEdge[] };
type View = { z: number; tx: number; ty: number };
// A page on a canvas: its tab and node.
type Page = { tab: string; node: CNode; key: string };

const PRESETS: Record<string, string> = { "1": "#e5484d", "2": "#f76b15", "3": "#f5b82e", "4": "#30a46c", "5": "#00a2c7", "6": "#8e4ec6" };
const SIDES = new Set(["top", "right", "bottom", "left"]);
// Printing a canvas puts each page on a sheet, scaled to fit (CSS px of a landscape A4 inside its margins).
const PRINT_W = 1000;
const PRINT_H = 640;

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

// The canvases at the root, as tabs: index.canvas first, then by name with numbers compared as
// numbers (the server orders them the same way: render.CanvasFiles).
function canvasFiles(paths: string[]) {
  const coll = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });
  return paths
    .filter((p) => !p.includes("/") && p.toLowerCase().endsWith(".canvas"))
    .sort((a, b) => (a === "index.canvas" ? -1 : b === "index.canvas" ? 1 : coll.compare(a, b)));
}
// A tab's name: the file name without the extension or a leading order number (render.CanvasLabel).
function canvasLabel(p: string) {
  const name = p.replace(/\.canvas$/i, "");
  if (name === "index") return "Overview";
  return name.replace(/^\d+[\s._-]*/, "") || name;
}

// What a file node shows: pages run in a stage, pictures and videos are shown as they are.
function fileKind(f: string) {
  const ext = f.slice(f.lastIndexOf(".") + 1).toLowerCase();
  if (["html", "htm", "md"].includes(ext)) return "page";
  if (["png", "jpg", "jpeg", "gif", "webp", "avif", "svg"].includes(ext)) return "image";
  if (["mp4", "webm"].includes(ext)) return "video";
  return "other";
}

const baseName = (f: string) => f.slice(f.lastIndexOf("/") + 1).replace(/\.[^.]+$/, "");

type Props = Omit<StageProps, "canvas"> & { artifactId: string; version: number };

export const CanvasStage = forwardRef<StageHandle, Props>(function CanvasStage(p, ref) {
  const [tabs, setTabs] = useState<string[]>([]);
  const [docs, setDocs] = useState<Record<string, Doc>>({});
  const [err, setErr] = useState<string | null>(null);
  const [tab, setTab] = useState<string | null>(null);
  const [loaded, setLoaded] = useState<Set<string>>(() => new Set());
  const [titles, setTitles] = useState<Record<string, string>>({});
  const [active, setActive] = useState<string | null>(null);
  const [picking, setPicking] = useState(false);
  const [full, setFull] = useState<{ key: string; W: number; H: number } | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const vp = useRef<HTMLDivElement>(null);
  const worlds = useRef(new Map<string, HTMLDivElement>());
  const zoomLabel = useRef<HTMLSpanElement>(null);
  const views = useRef(new Map<string, View>());
  const stages = useRef(new Map<string, StageHandle>());
  const wraps = useRef(new Map<string, HTMLDivElement>());
  const ready = useRef(new Set<string>());
  // Messages for a page that is not ready yet (a comment shown before its page loaded).
  const queued = useRef(new Map<string, { edit: boolean; type: string; payload: Record<string, unknown> }[]>());
  const waiters = useRef(new Map<string, (() => void)[]>());
  // One ref callback per page. A stage hands a new handle when its own state changes: the page stays
  // ready across those, it only reloads with a new URL (and says so again).
  const stageRefs = useRef(new Map<string, (h: StageHandle | null) => void>());
  const stageRef = (key: string) => {
    let f = stageRefs.current.get(key);
    if (!f) {
      f = (h) => {
        if (h) stages.current.set(key, h);
        else stages.current.delete(key);
      };
      stageRefs.current.set(key, f);
    }
    return f;
  };
  // Visual edits: each page's changes, and the pages in the order they changed, for undo.
  const ops = useRef(new Map<string, VisualOp[]>());
  const edited = useRef<string[]>([]);
  const cb = useRef(p);
  cb.current = p;
  const st = useRef({ tabs, docs, tab, loaded, picking, active });
  st.current = { tabs, docs, tab, loaded, picking, active };
  const viewKey = (t: string) => `vitrine:canvas-view:${p.artifactId}:${t}`;
  const draft = !!p.url?.includes("?");

  // The canvases, read through the API; with the code panel open, its unsaved edits.
  const rev = p.url?.split("?")[1] ?? "";
  useEffect(() => {
    let gone = false;
    (async () => {
      const v = await api.version(p.artifactId, p.version);
      const files = canvasFiles(v.files.map((f) => f.path));
      const out: Record<string, Doc> = {};
      await Promise.all(
        files.map(async (f) => {
          try {
            out[f] = parseCanvas(JSON.parse(new TextDecoder().decode(await api.fileBytes(p.artifactId, p.version, f, draft))));
          } catch (e) {
            out[f] = { nodes: [{ id: "error", type: "text", x: 0, y: 0, w: 900, h: 200, text: `**${f}** can't be shown: ${errorMessage(e)}` }], edges: [] };
          }
        }),
      );
      return { files, out };
    })()
      .then(({ files, out }) => {
        if (gone) return;
        if (!files.length) throw new Error("this version has no .canvas file");
        setErr(null);
        setTabs(files);
        setDocs(out);
        setTab((t) => (t && files.includes(t) ? t : files[0]));
      })
      .catch((e) => !gone && setErr(errorMessage(e)));
    return () => {
      gone = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [p.artifactId, p.version, rev]);

  const pages = useMemo(() => {
    const out: Page[] = [];
    for (const t of tabs) for (const n of docs[t]?.nodes ?? []) if (n.type === "file" && fileKind(n.file!) === "page") out.push({ tab: t, node: n, key: `${t}#${n.id}` });
    return out;
  }, [tabs, docs]);
  const pagesRef = useRef(pages);
  pagesRef.current = pages;

  const src = useCallback(
    (file: string) => {
      if (!p.url) return null;
      const [base, q] = p.url.split("?");
      return base + file.split("/").map(encodeURIComponent).join("/") + (q ? `?${q}` : "");
    },
    [p.url],
  );

  // Pages start once on screen and big enough to see, then stay. A timer, not a frame callback:
  // starting them must not wait for the window to paint.
  const timer = useRef(0);
  const scheduleLoad = useCallback(() => {
    if (timer.current) return;
    timer.current = window.setTimeout(() => {
      timer.current = 0;
      const el = vp.current;
      const t = st.current.tab;
      const v = t && views.current.get(t);
      if (!el || !v) return;
      const W = el.clientWidth;
      const H = el.clientHeight;
      const m = 200;
      const add: string[] = [];
      for (const pg of pagesRef.current) {
        const n = pg.node;
        if (pg.tab !== t || st.current.loaded.has(pg.key) || n.w * v.z < 24) continue;
        const x0 = v.tx + n.x * v.z;
        const y0 = v.ty + n.y * v.z;
        if (x0 + n.w * v.z > -m && x0 < W + m && y0 + n.h * v.z > -m && y0 < H + m) add.push(pg.key);
      }
      if (add.length) setLoaded((s) => new Set([...s, ...add]));
    }, 50);
  }, []);
  const load = useCallback((keys: string[]) => setLoaded((s) => (keys.every((k) => s.has(k)) ? s : new Set([...s, ...keys]))), []);

  const apply = useCallback(
    (t = st.current.tab) => {
      const v = t && views.current.get(t);
      const w = t && worlds.current.get(t);
      if (!t || !v || !w) return;
      w.style.transform = `translate(${v.tx}px, ${v.ty}px) scale(${v.z})`;
      // Labels keep a readable size, until far out where they shrink with the canvas.
      w.style.setProperty("--inv", String(Math.min(1 / v.z, 8)));
      if (t === st.current.tab && zoomLabel.current) zoomLabel.current.textContent = `${Math.round(v.z * 100)}%`;
      scheduleLoad();
      try {
        localStorage.setItem(viewKey(t), JSON.stringify(v));
      } catch {
        /* full or unavailable */
      }
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [scheduleLoad, p.artifactId],
  );

  const setView = (v: View, t = st.current.tab) => {
    if (!t) return;
    views.current.set(t, v);
    apply(t);
  };

  const zoomAt = (nz: number, mx: number, my: number) => {
    const v = st.current.tab && views.current.get(st.current.tab);
    if (!v) return;
    nz = Math.max(0.02, Math.min(4, nz));
    setView({ z: nz, tx: mx - ((mx - v.tx) * nz) / v.z, ty: my - ((my - v.ty) * nz) / v.z });
  };

  const fit = (nodes: CNode[], t = st.current.tab) => {
    const el = vp.current;
    if (!el || !nodes.length) return setView({ z: 1, tx: 32, ty: 32 }, t);
    let x0 = Infinity;
    let y0 = Infinity;
    let x1 = -Infinity;
    let y1 = -Infinity;
    for (const n of nodes) {
      x0 = Math.min(x0, n.x);
      y0 = Math.min(y0, n.y - (n.type === "file" ? 40 : 0));
      x1 = Math.max(x1, n.x + n.w);
      y1 = Math.max(y1, n.y + n.h);
    }
    const W = el.clientWidth - 64;
    const H = el.clientHeight - 64 - 44;
    const z = Math.max(0.02, Math.min(1, W / (x1 - x0), H / (y1 - y0)));
    setView({ z, tx: 32 + (W - (x1 - x0) * z) / 2 - x0 * z, ty: 32 + (H - (y1 - y0) * z) / 2 - y0 * z }, t);
  };

  // A tab opens where the viewer left it, else showing everything on it.
  useLayoutEffect(() => {
    if (!tab || !docs[tab]) return;
    if (!views.current.has(tab)) {
      let saved: View | null = null;
      try {
        saved = JSON.parse(localStorage.getItem(viewKey(tab)) || "null");
      } catch {
        /* ignore */
      }
      if (saved && [saved.z, saved.tx, saved.ty].every(Number.isFinite) && saved.z > 0) setView(saved, tab);
      else fit(docs[tab].nodes, tab);
    } else apply(tab);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tab, docs]);

  useEffect(() => {
    const el = vp.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      const v = st.current.tab && views.current.get(st.current.tab);
      if (!v) return;
      e.preventDefault();
      const k = e.deltaMode === 1 ? 16 : 1;
      if (e.ctrlKey || e.metaKey) {
        const r = el.getBoundingClientRect();
        zoomAt(v.z * Math.exp(-e.deltaY * k * 0.0025), e.clientX - r.left, e.clientY - r.top);
      } else setView({ ...v, tx: v.tx - e.deltaX * k, ty: v.ty - e.deltaY * k });
    };
    const ro = new ResizeObserver(scheduleLoad);
    ro.observe(el);
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => {
      el.removeEventListener("wheel", onWheel);
      ro.disconnect();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [scheduleLoad, !!tab]);

  // Drag pans; a click without a drag uses a page (or, off any page, gives the canvas back).
  const drag = useRef<{ x: number; y: number; v: View; moved: boolean; page: string | null } | null>(null);
  const onPointerDown = (e: React.PointerEvent) => {
    const v = st.current.tab && views.current.get(st.current.tab);
    if (!v || e.button !== 0 || (e.target as Element).closest(".cv-ui, button, a, video")) return;
    const page = (e.target as Element).closest<HTMLElement>(".cv-shield")?.dataset.page ?? null;
    drag.current = { x: e.clientX, y: e.clientY, v: { ...v }, moved: false, page };
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
  };
  const onPointerMove = (e: React.PointerEvent) => {
    const d = drag.current;
    if (!d) return;
    const dx = e.clientX - d.x;
    const dy = e.clientY - d.y;
    if (!d.moved && Math.abs(dx) + Math.abs(dy) < 4) return;
    d.moved = true;
    setView({ ...d.v, tx: d.v.tx + dx, ty: d.v.ty + dy });
  };
  const onPointerUp = () => {
    const d = drag.current;
    drag.current = null;
    if (!d || d.moved) return;
    setActive(d.page);
    if (d.page) load([d.page]);
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setActive(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // Runs once the page's stage is ready, starting it if needed.
  const whenReady = (key: string) =>
    new Promise<void>((res) => {
      if (ready.current.has(key)) return res();
      waiters.current.set(key, [...(waiters.current.get(key) ?? []), res]);
      load([key]);
    });
  const onPageReady = (key: string, title: string) => {
    ready.current.add(key);
    const t = title.trim().slice(0, 200);
    if (t) setTitles((x) => (x[key] === t ? x : { ...x, [key]: t }));
    // A page that starts while pinning joins in.
    if (st.current.picking) stages.current.get(key)?.post("pick:start");
    for (const m of queued.current.get(key) ?? []) (m.edit ? stages.current.get(key)?.postEdit : stages.current.get(key)?.post)?.(m.type, m.payload);
    queued.current.delete(key);
    for (const w of waiters.current.get(key) ?? []) w();
    waiters.current.delete(key);
  };
  const sendTo = (key: string, edit: boolean, type: string, payload: Record<string, unknown>) => {
    const s = stages.current.get(key);
    if (s && ready.current.has(key)) return edit ? s.postEdit(type, payload) : s.post(type, payload);
    queued.current.set(key, [...(queued.current.get(key) ?? []), { edit, type, payload }]);
    load([key]);
  };
  const broadcast = (edit: boolean, type: string, payload?: Record<string, unknown>) => {
    for (const s of stages.current.values()) (edit ? s.postEdit : s.post)(type, payload);
  };

  // Shows a page, on its tab, wide enough to read.
  const reveal = (pg: Page) => {
    const el = vp.current;
    if (!el) return;
    if (pg.tab !== st.current.tab) setTab(pg.tab);
    const n = pg.node;
    const W = el.clientWidth;
    const H = el.clientHeight - 44;
    const cur = views.current.get(pg.tab);
    const z = Math.max(cur?.z ?? 0, Math.min(1, (0.8 * W) / n.w));
    setView({ z, tx: W / 2 - (n.x + n.w / 2) * z, ty: n.h * z < H - 80 ? H / 2 - (n.y + n.h / 2) * z : 48 - n.y * z }, pg.tab);
  };
  // The page showing a file: on this tab if it has one.
  const pageFor = (file: unknown) =>
    typeof file === "string" ? (pagesRef.current.find((x) => x.tab === st.current.tab && x.node.file === file) ?? pagesRef.current.find((x) => x.node.file === file)) : undefined;
  // The page an export or a click is about: the one in use, else the one nearest the middle of the screen.
  const centralPage = () => {
    const el = vp.current;
    const t = st.current.tab;
    const v = t && views.current.get(t);
    if (st.current.active) return pagesRef.current.find((x) => x.key === st.current.active);
    if (!el || !v) return undefined;
    const cx = el.clientWidth / 2;
    const cy = el.clientHeight / 2;
    let best: Page | undefined;
    let dist = Infinity;
    for (const pg of pagesRef.current) {
      if (pg.tab !== t) continue;
      const n = pg.node;
      const x = Math.max(v.tx + n.x * v.z, Math.min(cx, v.tx + (n.x + n.w) * v.z));
      const y = Math.max(v.ty + n.y * v.z, Math.min(cy, v.ty + (n.y + n.h) * v.z));
      const d = Math.hypot(x - cx, y - cy);
      if (d < dist) [best, dist] = [pg, d];
    }
    return best;
  };

  // Prints the tab, a sheet per page, once every page on it has started.
  const printTab = async (title: string) => {
    const t = st.current.tab;
    const keys = pagesRef.current.filter((x) => x.tab === t).map((x) => x.key);
    if (!keys.length) throw new Error("there is no page on this canvas");
    await Promise.race([Promise.all(keys.map(whenReady)), new Promise((_, no) => setTimeout(() => no(new Error("its pages are still loading")), 30_000))]);
    const css = document.createElement("style");
    css.textContent = "@page { size: A4 landscape; margin: 12mm; }";
    document.head.appendChild(css);
    document.body.classList.add("cv-printing");
    const tabTitle = document.title;
    document.title = title;
    try {
      // Let the print layout settle before the dialog takes its picture.
      await new Promise((r) => setTimeout(r, 300));
      window.print();
    } finally {
      document.title = tabTitle;
      document.body.classList.remove("cv-printing");
      css.remove();
    }
    return { clipped: false };
  };

  useEffect(() => {
    const onChange = () => {
      const el = document.fullscreenElement;
      const key = [...wraps.current].find(([, w]) => w === el)?.[0];
      setFull(key ? { key, W: window.innerWidth, H: window.innerHeight } : null);
    };
    document.addEventListener("fullscreenchange", onChange);
    window.addEventListener("resize", onChange);
    return () => {
      document.removeEventListener("fullscreenchange", onChange);
      window.removeEventListener("resize", onChange);
    };
  }, []);

  const goFull = (key: string) => {
    load([key]);
    wraps.current
      .get(key)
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
        const pg = type === "highlight" ? pageFor((payload.anchor as Anchor | undefined)?.file) : undefined;
        if (!pg) return broadcast(false, type, payload);
        reveal(pg);
        sendTo(pg.key, false, type, payload);
      },
      postEdit: (type, payload = {}) => {
        if (type === "edit:undo") {
          // The page changed last undoes its last change; its shorter list then drops it from the order.
          const key = edited.current[edited.current.length - 1];
          if (key) stages.current.get(key)?.postEdit(type, payload);
          return;
        }
        const pg = type === "edit:highlight" ? pageFor(payload.file) : undefined;
        if (!pg) return broadcast(true, type, payload);
        reveal(pg);
        sendTo(pg.key, true, type, payload);
      },
      element: () => box.current,
      exportPage: async (format, opts) => {
        if (format === "pdf") return printTab(opts.title);
        const pg = centralPage();
        if (!pg) throw new Error("there is no page on this canvas");
        await whenReady(pg.key);
        return stages.current.get(pg.key)!.exportPage(format, opts);
      },
    }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );

  // Visual edits: every page edits itself; the viewer gets all their changes as one list.
  const editing = !!p.edit;
  useEffect(() => {
    ops.current = new Map();
    edited.current = [];
  }, [editing]);
  const editReady = useRef(false);
  const pageEdits = useMemo(() => {
    editReady.current = false;
    const out = new Map<string, StageEdit>();
    const e = p.edit;
    if (!e) return out;
    for (const pg of pages)
      out.set(pg.key, {
        accent: e.accent,
        onReady: () => {
          if (!editReady.current) e.onReady();
          editReady.current = true;
        },
        onOps: (list) => {
          const before = ops.current.get(pg.key)?.length ?? 0;
          ops.current.set(pg.key, list);
          if (list.length > before) edited.current.push(pg.key);
          else if (list.length < before) {
            const i = edited.current.lastIndexOf(pg.key);
            if (i >= 0) edited.current.splice(i, 1);
          }
          e.onOps(pagesRef.current.flatMap((x) => ops.current.get(x.key) ?? []));
        },
        onError: e.onError,
      });
    return out;
  }, [p.edit, pages]);

  const onRequest = (pg: Page) => (d: PageRequest, reply: Parameters<NonNullable<StageProps["onRequest"]>>[1]) => {
    // Anchors a page sends are on that page: it can't name another.
    const req = d.anchor && typeof d.anchor === "object" ? { ...d, anchor: { ...d.anchor, file: pg.node.file } } : d;
    cb.current.onRequest?.(req, reply);
  };

  const fullStyle = (n: CNode, key: string): React.CSSProperties | undefined => {
    if (full?.key !== key) return undefined;
    // Full screen keeps the page's own size, scaled to the screen. Pages much taller than the screen
    // fit its width (at most 1.5×) and scroll inside.
    let s = Math.min(full.W / n.w, full.H / n.h);
    let h = n.h;
    if (s < 1 && s * n.w < full.W / 2) {
      s = Math.min(full.W / n.w, 1.5);
      h = full.H / s;
    }
    return { "--fs-l": `${(full.W - n.w * s) / 2}px`, "--fs-t": `${Math.max(0, (full.H - h * s) / 2)}px`, "--fs-h": `${h}px`, "--fs-s": s } as React.CSSProperties;
  };

  const shields = !picking && !editing;
  const view = (t: string) => {
    const doc = docs[t];
    const byId = new Map(doc.nodes.map((n) => [n.id, n]));
    // On paper, pages go in reading order.
    const order = new Map(
      doc.nodes
        .filter((n) => n.type === "file")
        .sort((a, b) => a.y - b.y || a.x - b.x)
        .map((n, i) => [n.id, i]),
    );
    return (
      <div
        key={t}
        className={`cv-world ${t === tab ? "cv-current" : ""}`}
        hidden={t !== tab}
        ref={(el) => {
          if (el) worlds.current.set(t, el);
          else worlds.current.delete(t);
        }}
      >
        <Edges doc={doc} byId={byId} />
        {doc.nodes.map((n) => {
          const style = { left: n.x, top: n.y, width: n.w, height: n.h, ...(n.color ? { "--c": n.color } : {}) } as React.CSSProperties;
          if (n.type === "group")
            return (
              <div
                key={n.id}
                className={`cv-node cv-group ${n.color ? "cv-colored" : ""}`}
                style={{
                  ...style,
                  ...(n.background && src(n.background)
                    ? {
                        backgroundImage: `url("${src(n.background)}")`,
                        backgroundSize: n.backgroundStyle === "repeat" ? "auto" : n.backgroundStyle === "ratio" ? "contain" : "cover",
                        backgroundRepeat: n.backgroundStyle === "repeat" ? "repeat" : "no-repeat",
                        backgroundPosition: "center",
                      }
                    : {}),
                }}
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
          if (kind === "image") return <img key={n.id} className="cv-node cv-img" style={style} src={src(n.file!) ?? undefined} alt={baseName(n.file!)} draggable={false} />;
          if (kind === "video") return <video key={n.id} className="cv-node cv-img" style={style} src={src(n.file!) ?? undefined} controls />;
          if (kind === "other")
            return (
              <div key={n.id} className="cv-node cv-card" style={style}>
                <FileText />
                <a href={src(n.file!) ?? undefined} target="_blank" rel="noopener noreferrer">
                  {n.file}
                </a>
              </div>
            );
          const key = `${t}#${n.id}`;
          const pg = pages.find((x) => x.key === key)!;
          const title = titles[key] || baseName(n.file!);
          const s = Math.min(1, PRINT_W / n.w, PRINT_H / n.h);
          return (
            <div
              key={n.id}
              className={`cv-node cv-board ${active === key ? "cv-active" : ""}`}
              style={{ ...style, "--w": `${n.w}px`, "--h": `${n.h}px`, "--print-s": s, "--print-w": `${n.w * s}px`, "--print-h": `${n.h * s}px`, order: order.get(n.id) } as React.CSSProperties}
            >
              <div className="cv-strip">
                <span className="truncate" title={n.file}>
                  {title}
                </span>
                <button type="button" className="cv-full" onClick={() => goFull(key)} aria-label={`Show ${title} full screen`} title="Full screen">
                  <Maximize2 />
                </button>
              </div>
              <div
                className="cv-frame"
                style={fullStyle(n, key)}
                ref={(el) => {
                  if (el) wraps.current.set(key, el);
                  else wraps.current.delete(key);
                }}
              >
                {loaded.has(key) ? (
                  <FrameStage
                    ref={stageRef(key)}
                    url={src(n.file!)}
                    theme={p.theme}
                    host={p.host}
                    edit={pageEdits.get(key) ?? null}
                    onReady={(title) => onPageReady(key, title)}
                    onPick={(a) => {
                      broadcast(false, "pick:stop");
                      setPicking(false);
                      cb.current.onPick?.({ ...a, file: n.file });
                    }}
                    onPickCancel={() => {
                      broadcast(false, "pick:stop");
                      setPicking(false);
                      cb.current.onPickCancel?.();
                    }}
                    onRequest={onRequest(pg)}
                  />
                ) : (
                  <div className="cv-ph">{title}</div>
                )}
                {shields && <div className="cv-shield" data-page={key} title="Click to use this page" />}
              </div>
            </div>
          );
        })}
      </div>
    );
  };

  return (
    <div className={`stage cv ${picking ? "cv-picking" : ""} ${tabs.length > 1 ? "cv-with-tabs" : ""}`} ref={box}>
      {tabs.length > 1 && (
        <nav className="tabs cv-tabs" role="tablist" aria-label="Canvases">
          {tabs.map((t) => (
            <button key={t} type="button" role="tab" aria-selected={t === tab} onClick={() => setTab(t)}>
              {canvasLabel(t)}
            </button>
          ))}
        </nav>
      )}
      <div className="cv-vp" ref={vp} onPointerDown={onPointerDown} onPointerMove={onPointerMove} onPointerUp={onPointerUp} onPointerCancel={() => (drag.current = null)}>
        {tabs.filter((t) => docs[t]).map(view)}
      </div>
      {!tab && <div className="stage-loading">{err ? <p className="faint">Couldn’t open this canvas: {err}</p> : <span className="spinner" />}</div>}
      {tab && (
        <div className="cv-ui">
          <div className="cv-zoom">
            <button type="button" className="btn btn-ghost btn-icon btn-sm" aria-label="Zoom out" onClick={() => zoomAt((views.current.get(tab)?.z ?? 1) / 1.25, vp.current!.clientWidth / 2, vp.current!.clientHeight / 2)}>
              <Minus />
            </button>
            <span ref={zoomLabel} className="cv-pct">
              100%
            </span>
            <button type="button" className="btn btn-ghost btn-icon btn-sm" aria-label="Zoom in" onClick={() => zoomAt((views.current.get(tab)?.z ?? 1) * 1.25, vp.current!.clientWidth / 2, vp.current!.clientHeight / 2)}>
              <Plus />
            </button>
            <button type="button" className="btn btn-ghost btn-icon btn-sm" aria-label="Fit everything" title="Fit everything" onClick={() => fit(docs[tab]?.nodes ?? [])}>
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
  if (!doc.edges.length) return null;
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
