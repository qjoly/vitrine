// JSON Canvas (https://jsoncanvas.org/spec/1.0/), as canvas artifacts use it: one tab per root
// .canvas file, pages as file nodes.

export type NodeType = "text" | "file" | "link" | "group";
export type Side = "top" | "right" | "bottom" | "left";
export type CNode = { id: string; type: NodeType; x: number; y: number; w: number; h: number; color?: string; text?: string; file?: string; url?: string; label?: string; background?: string; backgroundStyle?: string };
export type CEdge = { id: string; from: string; to: string; fromSide?: Side; toSide?: Side; fromEnd: boolean; toEnd: boolean; color?: string; label?: string };
export type Doc = { nodes: CNode[]; edges: CEdge[] };

const PRESETS: Record<string, string> = { "1": "#e5484d", "2": "#f76b15", "3": "#f5b82e", "4": "#30a46c", "5": "#00a2c7", "6": "#8e4ec6" };
const SIDES = new Set(["top", "right", "bottom", "left"]);

function color(v: unknown) {
  if (typeof v !== "string") return undefined;
  if (PRESETS[v]) return PRESETS[v];
  return /^#[0-9a-f]{3,8}$/i.test(v) ? v : undefined;
}

// The file is untrusted: keep well-formed nodes and edges only.
export function parseCanvas(raw: unknown): Doc {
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
export function canvasFiles(paths: string[]) {
  const coll = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });
  return paths
    .filter((p) => !p.includes("/") && p.toLowerCase().endsWith(".canvas"))
    .sort((a, b) => (a === "index.canvas" ? -1 : b === "index.canvas" ? 1 : coll.compare(a, b)));
}
// A tab's name: the file name without the extension or a leading order number (render.CanvasLabel).
export function canvasLabel(p: string) {
  const name = p.replace(/\.canvas$/i, "");
  if (name === "index") return "Overview";
  return name.replace(/^\d+[\s._-]*/, "") || name;
}

// What a file node shows: pages run in a stage, pictures and videos are shown as they are.
export function fileKind(f: string) {
  const ext = f.slice(f.lastIndexOf(".") + 1).toLowerCase();
  if (["html", "htm", "md"].includes(ext)) return "page";
  if (["png", "jpg", "jpeg", "gif", "webp", "avif", "svg"].includes(ext)) return "image";
  if (["mp4", "webm"].includes(ext)) return "video";
  return "other";
}

export const baseName = (f: string) => f.slice(f.lastIndexOf("/") + 1).replace(/\.[^.]+$/, "");

// A canvas's pages in reading order (top to bottom, then left to right): the first is its cover.
export function pagesOf(doc: Doc) {
  return doc.nodes.filter((n) => n.type === "file" && fileKind(n.file!) === "page").sort((a, b) => a.y - b.y || a.x - b.x);
}
