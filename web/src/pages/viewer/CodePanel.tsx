import { useEffect, useMemo, useState } from "react";
import { Copy, FileCode, FilePlus, Lock, Undo2 } from "lucide-react";
import { useNavigate } from "react-router";
import { ApiError, api, errorMessage, type Artifact, type ArtifactDetail, type FileEntry } from "../../api";
import CodeEditor, { langFromPath } from "../../components/CodeEditor";
import { CopyToDialog } from "../../components/CopyToDialog";
import { formatBytes } from "../../lib/format";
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
}: {
  artifact: ArtifactDetail;
  viewing: number;
  isOld: boolean;
  canEdit: boolean;
  onPublished: (a: Artifact) => void;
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
  const editable = canEdit && !isOld;

  useEffect(() => {
    if (!isOld) return setFiles(artifact.files);
    api
      .version(artifact.id, viewing)
      .then((v) => setFiles(v.files))
      .catch(() => setFiles([]));
  }, [artifact.id, artifact.files, viewing, isOld]);

  const all = useMemo(() => [...(files ?? []), ...added.map((p) => ({ path: p, size: 0, content_type: "text/plain" }))], [files, added]);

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
  const copyable = !isOld && !!path && path !== entry && (files ?? []).some((f) => f.path === path);

  useEffect(() => {
    if (!path || !file || orig[path] !== undefined || added.includes(path) || !isText(file)) return;
    api
      .fileText(artifact.id, viewing, path)
      .then((t) => setOrig((o) => ({ ...o, [path]: String(t) })))
      .catch((e) => toast.error(errorMessage(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path, file, artifact.id, viewing]);

  const dirty = Object.keys(edits).filter((p) => edits[p] !== (orig[p] ?? ""));
  const value = path ? (edits[path] ?? orig[path] ?? (added.includes(path) ? "" : undefined)) : undefined;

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
                  if (p && !all.some((f) => f.path === p)) {
                    setAdded((a) => [...a, p]);
                    setEdits((x) => ({ ...x, [p]: "" }));
                    setPath(p);
                  }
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

      {editable && dirty.length > 0 && (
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
