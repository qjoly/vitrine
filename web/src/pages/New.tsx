import { lazy, Suspense, useMemo, useRef, useState } from "react";
import { Link, Navigate, useNavigate } from "react-router";
import { ArrowRight, Bot, ClipboardPaste, LayoutTemplate, Upload } from "lucide-react";
import { api, errorMessage, type ArtifactKind } from "../api";
import { KindBadge } from "../components/ArtifactBits";
import { Segmented } from "../components/Controls";
import { Thumbnail } from "../components/Thumbnail";
import { formatBytes } from "../lib/format";
import { useUser } from "../lib/auth";
import { useToast } from "../lib/toast";
import { useArtifactList } from "../lib/useArtifactList";
import type { Lang } from "../components/CodeEditor";

const CodeEditor = lazy(() => import("../components/CodeEditor"));

type Tab = "paste" | "upload" | "template";

function detect(src: string): { kind: ArtifactKind; path: string; lang: Lang } {
  const s = src.trim();
  if (/^<svg[\s>]/i.test(s) || (/^<\?xml/i.test(s) && /<svg/i.test(s))) return { kind: "svg", path: "image.svg", lang: "svg" };
  if (/^<!doctype html|<html[\s>]|<head[\s>]|<body[\s>]/i.test(s) || /^<(div|main|section|style|script|h1|p)[\s>]/i.test(s)) return { kind: "html", path: "index.html", lang: "html" };
  if (/(^|\n)\s*(import .* from |export default |const \w+ = \(\) =>)/.test(s) || /return\s*\(\s*</.test(s)) {
    const ts = /:\s*(string|number|boolean|React\.)|interface \w+|type \w+ =/.test(s);
    return { kind: "react", path: ts ? "App.tsx" : "App.jsx", lang: ts ? "tsx" : "jsx" };
  }
  return { kind: "markdown", path: "index.md", lang: "markdown" };
}

function guessTitle(src: string): string {
  const t = src.match(/<title>([^<]{1,120})<\/title>/i)?.[1] ?? src.match(/^#\s+(.{1,120})$/m)?.[1] ?? src.match(/<h1[^>]*>([^<]{1,120})<\/h1>/i)?.[1];
  return t?.trim() ?? "";
}

export default function NewArtifact() {
  const user = useUser();
  const [tab, setTab] = useState<Tab>("paste");
  if (user.role === "guest") return <Navigate to="/shared" replace />;
  return (
    <div className="page page-narrow">
      <header className="page-head simple">
        <div>
          <h1 className="display page-display">New artifact</h1>
          <p className="muted">Paste a page, upload files, or start from a template. Your AI assistant can do all of this for you, too.</p>
        </div>
      </header>

      <Link to="/settings/connect" className="ai-banner">
        <span className="ai-banner-icon">
          <Bot />
        </span>
        <span>
          <b>Let your AI build it.</b> Connect Claude, Cursor or any MCP client and just ask: “publish this as an artifact”.
        </span>
        <ArrowRight />
      </Link>

      <Segmented
        value={tab}
        onChange={setTab}
        label="Source"
        options={[
          { value: "paste", label: "Paste code", icon: <ClipboardPaste /> },
          { value: "upload", label: "Upload", icon: <Upload /> },
          { value: "template", label: "From a template", icon: <LayoutTemplate /> },
        ]}
      />

      <div className="new-body">
        {tab === "paste" && <Paste />}
        {tab === "upload" && <UploadTab />}
        {tab === "template" && <Templates />}
      </div>
    </div>
  );
}

function Paste() {
  const nav = useNavigate();
  const toast = useToast();
  const [src, setSrc] = useState("");
  const [title, setTitle] = useState("");
  const [busy, setBusy] = useState(false);
  const d = useMemo(() => detect(src), [src]);

  const create = async () => {
    setBusy(true);
    try {
      const a = await api.create({ title: title.trim() || guessTitle(src) || "Untitled", files: [{ path: d.path, content: src, encoding: "utf8" }], message: "Created from the web editor" });
      nav(`/a/${a.id}`);
    } catch (e) {
      toast.error(errorMessage(e));
      setBusy(false);
    }
  };

  return (
    <div className="card new-paste">
      <div className="new-paste-head">
        <input className="input new-title" placeholder={guessTitle(src) || "Title"} value={title} onChange={(e) => setTitle(e.target.value)} aria-label="Title" />
        {src.trim() && <KindBadge kind={d.kind} />}
      </div>
      <div className="new-editor">
        <Suspense fallback={<div className="vpanel-loading"><span className="spinner" /></div>}>
          <CodeEditor value={src} onChange={setSrc} lang={d.lang} placeholder="Paste HTML, Markdown, a React component or an SVG…" autoFocus onSave={create} />
        </Suspense>
      </div>
      <div className="new-foot">
        <span className="faint">{src.trim() ? `Detected ${d.kind === "react" ? "a React component" : d.kind.toUpperCase()} · saved as ${d.path}` : "Type is detected automatically."}</span>
        <span className="spacer" />
        <button className="btn btn-primary" disabled={!src.trim() || busy} onClick={create}>
          {busy ? "Creating…" : "Create artifact"}
        </button>
      </div>
    </div>
  );
}

function UploadTab() {
  const nav = useNavigate();
  const toast = useToast();
  const input = useRef<HTMLInputElement>(null);
  const [file, setFile] = useState<File | null>(null);
  const [title, setTitle] = useState("");
  const [over, setOver] = useState(false);
  const [busy, setBusy] = useState(false);

  const pick = (f?: File | null) => {
    if (!f) return;
    setFile(f);
    if (!title) setTitle(f.name.replace(/\.(zip|html?|md|jsx|tsx|svg)$/i, "").replace(/[-_]+/g, " "));
  };

  const upload = async () => {
    if (!file) return;
    setBusy(true);
    try {
      const a = await api.importFile(file, title.trim() || undefined);
      nav(`/a/${a.id}`);
    } catch (e) {
      toast.error(errorMessage(e));
      setBusy(false);
    }
  };

  return (
    <div className="stack">
      <label
        className={`dropzone ${over ? "over" : ""} ${file ? "has-file" : ""}`}
        onDragOver={(e) => {
          e.preventDefault();
          setOver(true);
        }}
        onDragLeave={() => setOver(false)}
        onDrop={(e) => {
          e.preventDefault();
          setOver(false);
          pick(e.dataTransfer.files?.[0]);
        }}
      >
        <input ref={input} type="file" hidden accept=".zip,.html,.htm,.md,.jsx,.tsx,.svg" onChange={(e) => pick(e.target.files?.[0])} />
        <span className="dropzone-icon">
          <Upload />
        </span>
        {file ? (
          <>
            <b>{file.name}</b>
            <span className="muted">{formatBytes(file.size)} · click to choose another file</span>
          </>
        ) : (
          <>
            <b>Drop a file here, or click to browse</b>
            <span className="muted">A .zip of a static site (with index.html), or a single .html, .md, .jsx, .tsx or .svg file</span>
          </>
        )}
      </label>
      {file && (
        <div className="row">
          <input className="input" placeholder="Title" value={title} onChange={(e) => setTitle(e.target.value)} style={{ maxWidth: 420 }} />
          <span className="spacer" />
          <button className="btn btn-primary" onClick={upload} disabled={busy}>
            {busy ? "Uploading…" : "Create artifact"}
          </button>
        </div>
      )}
    </div>
  );
}

function Templates() {
  const nav = useNavigate();
  const toast = useToast();
  const list = useArtifactList({ filter: "templates", limit: 48 });
  const [busy, setBusy] = useState<string | null>(null);

  if (list.loaded && !list.items.length)
    return (
      <div className="empty-inline">
        No templates yet. Mark any artifact as a template from its <b>⋯</b> menu to offer it here.
      </div>
    );

  return (
    <div className="tpl-grid">
      {list.loading && !list.items.length && [0, 1, 2].map((i) => <div key={i} className="skeleton" style={{ aspectRatio: "16/11", borderRadius: 14 }} />)}
      {list.items.map((t) => (
        <button
          key={t.id}
          className="tpl-card"
          disabled={!!busy}
          onClick={async () => {
            setBusy(t.id);
            try {
              const a = await api.fork(t.id, t.title);
              nav(`/a/${a.id}`);
            } catch (e) {
              toast.error(errorMessage(e));
              setBusy(null);
            }
          }}
        >
          <Thumbnail a={t} />
          <span className="tpl-body">
            <b className="truncate">
              {t.icon && <span style={{ marginRight: 6 }}>{t.icon}</span>}
              {t.title}
            </b>
            <span className="muted tpl-desc">{t.description || `By ${t.owner.name}`}</span>
          </span>
          <span className="tpl-use">{busy === t.id ? "Creating…" : "Use template"}</span>
        </button>
      ))}
    </div>
  );
}
