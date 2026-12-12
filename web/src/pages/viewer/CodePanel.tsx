import { useEffect, useMemo, useRef, useState } from "react";
import { Copy, FileCode, FilePlus, Lock, Undo2 } from "lucide-react";
import { useNavigate } from "react-router";
import { ApiError, api, errorMessage, type Artifact, type ArtifactDetail, type FileEntry, type LiveFile } from "../../api";
import CodeEditor, { langFromPath } from "../../components/CodeEditor";
import { CopyToDialog } from "../../components/CopyToDialog";
import { useAuth } from "../../lib/auth";
import { formatBytes } from "../../lib/format";
import { liveSync, peerColor, useLiveHub, useLivePeers, type LiveHub } from "../../lib/live";
import { useToast } from "../../lib/toast";

const ENTRY = ["index.html", "App.tsx", "App.jsx", "index.tsx", "index.jsx", "main.tsx", "index.md", "README.md"];

const isText = (f: FileEntry) =>
  f.content_type.startsWith("text/") || /json|javascript|xml|svg|typescript|markdown/.test(f.content_type) || /\.(html?|css|m?js|jsx|tsx?|md|json|svg|txt|csv)$/i.test(f.path);

export default function CodePanel({
  artifact,
  viewing,
  isOld,
  canEdit,
  onPublished,
  onDraft,
}: {
  artifact: ArtifactDetail;
  viewing: number;
  isOld: boolean;
  canEdit: boolean;
  onPublished: (a: Artifact) => void;
  // Called when unsaved live text changes, to refresh the preview.
  onDraft?: () => void;
}) {
  const toast = useToast();
  const [files, setFiles] = useState<FileEntry[] | null>(isOld ? null : artifact.files);
  const [path, setPath] = useState<string | null>(null);
  const [orig, setOrig] = useState<Record<string, string>>({});
  const [edits, setEdits] = useState<Record<string, string>>({});
  const [added, setAdded] = useState<string[]>([]);
  const [message, setMessage] = useState("");
  const [saving, setSaving] = useState(false);
  const [newName, setNewName] = useState<string | null>(null);
  const [copying, setCopying] = useState(false);
  const nav = useNavigate();
  const { user } = useAuth();
  const editable = canEdit && !isOld;
  // Editors of the latest version edit together; changes are saved as versions.
  const hub = useLiveHub(editable ? artifact.id : null);
  const peers = useLivePeers(hub);
  const [liveAdded, setLiveAdded] = useState<string[]>([]);
  const [pending, setPending] = useState(false);
  const [saved, setSaved] = useState<number | null>(null);
  const cb = useRef({ onDraft, path });
  cb.current = { onDraft, path };

  useEffect(() => {
    if (!hub) return;
    setLiveAdded([]);
    return hub.on((type, d) => {
      const p = String(d.path ?? "");
      if (type === "updates") {
        setPending(true);
        cb.current.onDraft?.();
      } else if (type === "saved") {
        setPending(false);
        setSaved(Number(d.number));
      } else if (type === "file") {
        setPending(true);
        setLiveAdded((a) => (a.includes(p) ? a : [...a, p]));
      } else if (type === "gone") {
        setLiveAdded((a) => a.filter((x) => x !== p));
        if (cb.current.path === p) setPath(null);
      } else if (type === "error") toast.error(String(d.message ?? "Live editing failed"));
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hub]);

  useEffect(() => {
    if (!isOld) return setFiles(artifact.files);
    api
      .version(artifact.id, viewing)
      .then((v) => setFiles(v.files))
      .catch(() => setFiles([]));
  }, [artifact.id, artifact.files, viewing, isOld]);

  const all = useMemo(() => {
    const extra = [...added, ...liveAdded].filter((p, i, xs) => xs.indexOf(p) === i && !(files ?? []).some((f) => f.path === p));
    return [...(files ?? []), ...extra.map((p) => ({ path: p, size: 0, content_type: "text/plain" }))];
  }, [files, added, liveAdded]);

  useEffect(() => {
    if (!all.length || (path && all.some((f) => f.path === path))) return;
    setPath(ENTRY.find((e) => all.some((f) => f.path === e)) ?? all[0].path);
  }, [all, path]);

  // Reset local edits when the version under the editor changes.
  useEffect(() => {
    setOrig({});
    setEdits({});
    setAdded([]);
  }, [artifact.version?.id, viewing]);

  const file = all.find((f) => f.path === path);
  const entry = ENTRY.find((e) => (files ?? []).some((f) => f.path === e));
  const copyable = !!user && !isOld && !!path && path !== entry && (files ?? []).some((f) => f.path === path);

  useEffect(() => {
    if (hub || !path || !file || orig[path] !== undefined || added.includes(path) || !isText(file)) return;
    api
      .fileText(artifact.id, viewing, path)
      .then((t) => setOrig((o) => ({ ...o, [path]: String(t) })))
      .catch((e) => toast.error(errorMessage(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path, file, artifact.id, viewing]);

  const dirty = Object.keys(edits).filter((p) => edits[p] !== (orig[p] ?? ""));
  const value = path ? (edits[path] ?? orig[path] ?? (added.includes(path) ? "" : undefined)) : undefined;

  const saveLive = async () => {
    setSaving(true);
    try {
      const r = await api.liveSave(artifact.id, message.trim() || undefined);
      if (r.version) toast.success(`Saved v${r.version.number}`);
      else toast.show("Nothing new to save", "info");
      setMessage("");
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  const createFile = (p: string) => {
    if (!hub) {
      setAdded((a) => [...a, p]);
      setEdits((x) => ({ ...x, [p]: "" }));
      setPath(p);
      return;
    }
    api
      .liveOpen(artifact.id, p)
      .then(() => {
        setLiveAdded((a) => (a.includes(p) ? a : [...a, p]));
        setPath(p);
      })
      .catch((e) => toast.error(errorMessage(e)));
  };

  const save = async (base?: string) => {
    if (!dirty.length) return;
    setSaving(true);
    try {
      const r = await api.publish(artifact.id, {
        base_version: base ?? artifact.version.id,
        files: dirty.map((p) => ({ path: p, content: edits[p], encoding: "utf8" })),
        mode: "patch",
        message: message.trim() || `Edited ${dirty.join(", ")}`,
      });
      toast.success(`Published v${r.version.number}`);
      setMessage("");
      onPublished(r.artifact);
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) {
        const cv = e.data.current_version as unknown;
        const cur = typeof cv === "string" ? cv : (cv as { id?: string } | undefined)?.id;
        toast.error("Someone published a newer version while you were editing.", {
          duration: 12000,
          action: cur ? { label: "Overwrite", onClick: () => save(cur) } : undefined,
        });
      } else toast.error(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="codepanel">
      <div className="code-files">
        {all.map((f) => (
          <button key={f.path} className="code-file" aria-pressed={f.path === path} onClick={() => setPath(f.path)} title={`${f.path} · ${formatBytes(f.size)}`}>
            <FileCode />
            <span className="truncate">{f.path}</span>
            {dirty.includes(f.path) && <span className="dirty-dot" aria-label="Modified" />}
            {peers
              .filter((p) => p.state?.path === f.path)
              .map((p) => (
                <span key={p.id} className="peer-dot" style={{ background: peerColor(p.id) }} title={`${p.user.name} is editing`} />
              ))}
          </button>
        ))}
        {editable &&
          (newName !== null ? (
            <input
              className="input code-newfile"
              autoFocus
              placeholder="styles.css"
              value={newName}
              onChange={(e) => setNewName(e.target.value)}
              onBlur={() => setNewName(null)}
              onKeyDown={(e) => {
                if (e.key === "Escape") setNewName(null);
                if (e.key === "Enter") {
                  const p = newName.trim().replace(/^\/+/, "");
                  if (p && !all.some((f) => f.path === p)) createFile(p);
                  setNewName(null);
                }
              }}
            />
          ) : (
            <button className="code-file add" onClick={() => setNewName("")}>
              <FilePlus />
              <span>New file</span>
            </button>
          ))}
        {copyable && (
          <button className="code-file add" onClick={() => setCopying(true)} title={`Copy ${path} into another artifact`}>
            <Copy />
            <span>Copy to…</span>
          </button>
        )}
      </div>
      <CopyToDialog
        open={copying}
        onClose={() => setCopying(false)}
        sourceId={artifact.id}
        what={path ?? "file"}
        onPick={async (dest) => {
          const live = await api.get(dest.id);
          const r = await api.copyFiles(dest.id, { base_version: live.version.id, from: artifact.id, files: [{ from_path: path! }] });
          toast.success(`Copied to ${dest.title} as v${r.version.number}`, { action: { label: "Open", onClick: () => nav(`/a/${dest.id}`) } });
        }}
      />

      <div className="code-main">
        {!editable && (
          <div className="code-ro">
            <Lock /> {isOld ? `Read-only · viewing v${viewing}` : "Read-only · you can view this code"}
          </div>
        )}
        {file && !isText(file) && !added.includes(file.path) ? (
          <div className="diff-empty">Binary file · {formatBytes(file.size)}</div>
        ) : hub && path ? (
          <LiveEditor key={path} hub={hub} path={path} onSave={saveLive} onOpen={(f) => setPending(f.pending)} />
        ) : value === undefined ? (
          <div className="vpanel-loading">
            <span className="spinner" />
          </div>
        ) : (
          <CodeEditor
            key={path}
            value={value}
            lang={langFromPath(path!)}
            readOnly={!editable}
            onChange={(v) => setEdits((x) => ({ ...x, [path!]: v }))}
            onSave={() => save()}
          />
        )}
      </div>

      {hub && (
        <div className="code-save code-live">
          <span className={`live-dot${hub.connected ? " on" : ""}`} aria-hidden />
          <span className="code-live-who">
            {peers.length ? `Live · ${peers.length + 1} editing` : "Live"}
            {peers.map((p) => (
              <span key={p.id} className="peer-chip" style={{ background: peerColor(p.id) }} title={p.user.name}>
                {initials(p.user.name)}
              </span>
            ))}
          </span>
          <span className="code-live-status">{pending ? "Unsaved · saves after a minute idle" : saved ? `Saved as v${saved}` : "Up to date"}</span>
          <input className="input" placeholder="Describe the version (optional)" value={message} onChange={(e) => setMessage(e.target.value)} onKeyDown={(e) => e.key === "Enter" && saveLive()} />
          <button className="btn btn-primary btn-sm" onClick={saveLive} disabled={saving || !pending}>
            {saving ? "Saving…" : "Save version"}
          </button>
        </div>
      )}

      {!hub && editable && dirty.length > 0 && (
        <div className="code-save">
          <input className="input" placeholder="Describe your change (optional)" value={message} onChange={(e) => setMessage(e.target.value)} onKeyDown={(e) => e.key === "Enter" && save()} />
          <button
            className="btn btn-ghost btn-sm"
            onClick={() => {
              setEdits({});
              setAdded([]);
            }}
          >
            <Undo2 /> Discard
          </button>
          <button className="btn btn-primary btn-sm" onClick={() => save()} disabled={saving}>
            {saving ? "Publishing…" : `Publish v${(artifact.version?.number ?? 0) + 1}`}
          </button>
        </div>
      )}
    </div>
  );
}

function initials(name: string) {
  return name
    .split(/\s+/)
    .map((w) => w[0])
    .join("")
    .slice(0, 2)
    .toUpperCase();
}

// LiveEditor edits one file with the others; it reopens the file when the session was reset.
function LiveEditor({ hub, path, onSave, onOpen }: { hub: LiveHub; path: string; onSave: () => void; onOpen: (f: LiveFile) => void }) {
  const toast = useToast();
  const [file, setFile] = useState<LiveFile | null>(null);
  const [gen, setGen] = useState(0);
  const opened = useRef(onOpen);
  opened.current = onOpen;

  useEffect(() => {
    let off = false;
    setFile(null);
    api
      .liveOpen(hub.id, path)
      .then((f) => {
        if (off) return;
        setFile(f);
        opened.current(f);
      })
      .catch((e) => toast.error(errorMessage(e)));
    return () => {
      off = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hub, path, gen]);

  const ext = useMemo(
    () =>
      file &&
      liveSync({
        hub,
        path,
        startVersion: file.version,
        onReset: () => setGen((g) => g + 1),
        onError: (e) => toast.error(errorMessage(e)),
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [file],
  );

  if (!file || !ext) {
    return (
      <div className="vpanel-loading">
        <span className="spinner" />
      </div>
    );
  }
  return <CodeEditor key={gen} value={file.text} lang={langFromPath(path)} extensions={ext} onSave={onSave} />;
}
