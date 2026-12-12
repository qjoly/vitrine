import { useEffect, useState } from "react";
import { ChevronRight, Copy, Database, Download, FileUp, Trash, Users } from "lucide-react";
import { api, errorMessage, type Artifact, type AssetEntry, type DBListing, type DocEntry, type KVEntry } from "../../api";
import { Avatar } from "../../components/Avatar";
import { CopyToDialog } from "../../components/CopyToDialog";
import { Segmented } from "../../components/Controls";
import { copyText, downloadBlob } from "../../lib/clipboard";
import { formatBytes, relativeTime } from "../../lib/format";
import { useToast } from "../../lib/toast";

type Scope = "all" | "shared" | "mine" | "db" | "files";

function preview(v: unknown): string {
  const s = typeof v === "string" ? v : JSON.stringify(v);
  return s && s.length > 80 ? `${s.slice(0, 80)}…` : (s ?? "null");
}

export function DataPanel({ artifact, tick }: { artifact: Artifact; tick: number }) {
  const toast = useToast();
  const manager = artifact.role !== "viewer";
  const [scope, setScope] = useState<Scope>(manager ? "all" : "shared");
  const [rows, setRows] = useState<KVEntry[] | null>(null);
  const [open, setOpen] = useState<string | null>(null);

  useEffect(() => {
    if (scope === "files" || scope === "db") return;
    api
      .data(artifact.id, scope)
      .then(setRows)
      .catch((e) => {
        setRows([]);
        toast.error(errorMessage(e));
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [artifact.id, scope, tick]);

  const del = async (r: KVEntry) => {
    try {
      await api.deleteData(artifact.id, r.scope, r.key);
      setRows((l) => (l ?? []).filter((x) => !(x.scope === r.scope && x.key === r.key)));
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  const exportJson = () => {
    const name = `${(artifact.title || "artifact").replace(/[^\w-]+/g, "-").toLowerCase()}-data.json`;
    downloadBlob(name, JSON.stringify(rows ?? [], null, 2));
  };

  const opts = [
    ...(manager ? [{ value: "all" as Scope, label: "All" }] : []),
    { value: "shared" as Scope, label: "Shared" },
    { value: "mine" as Scope, label: "Mine" },
    { value: "db" as Scope, label: "Database" },
    { value: "files" as Scope, label: "Files" },
  ];

  if (scope === "files" || scope === "db") {
    return (
      <div className="dpanel">
        <div className="dpanel-bar">
          <Segmented value={scope} onChange={setScope} options={opts} label="Scope" />
        </div>
        {scope === "files" ? <FileList artifact={artifact} tick={tick} /> : <DocList artifact={artifact} tick={tick} manager={manager} />}
      </div>
    );
  }

  return (
    <div className="dpanel">
      <div className="dpanel-bar">
        <Segmented value={scope} onChange={setScope} options={opts} label="Scope" />
        <span className="spacer" />
        <button className="btn btn-ghost btn-sm" onClick={exportJson} disabled={!rows?.length}>
          <Download /> Export
        </button>
      </div>
      {rows === null && (
        <div className="stack" style={{ padding: 16 }}>
          <div className="skeleton" style={{ height: 36 }} />
          <div className="skeleton" style={{ height: 36 }} />
        </div>
      )}
      {rows?.length === 0 && (
        <div className="panel-empty">
          <div className="panel-empty-icon">
            <Database />
          </div>
          <h3>No stored data</h3>
          <p>Artifacts can save data between visits — form answers, votes, settings — through the built-in storage API.</p>
          <pre className="panel-snippet">{`await vitrine.storage.set("votes", n, { shared: true })\nawait vitrine.storage.get("draft")`}</pre>
        </div>
      )}
      <div className="kv-list">
        {rows?.map((r) => {
          const k = `${r.scope}:${r.key}`;
          const shared = r.scope === "shared";
          return (
            <div key={k} className={`kv ${open === k ? "open" : ""}`}>
              <button className="kv-row" onClick={() => setOpen(open === k ? null : k)} aria-expanded={open === k}>
                <ChevronRight className="kv-chev" />
                <span className="kv-key mono truncate">{r.key}</span>
                <span className="kv-scope" title={shared ? "Shared by all viewers" : `Personal to ${r.updated_by?.name ?? "a user"}`}>
                  {shared ? <Users /> : <Avatar user={r.updated_by} size={16} />}
                </span>
                <span className="kv-time faint">{relativeTime(r.updated_at)}</span>
              </button>
              {open !== k && <div className="kv-preview mono truncate">{preview(r.value)}</div>}
              {open === k && (
                <div className="kv-detail">
                  <pre className="mono">{JSON.stringify(r.value, null, 2)}</pre>
                  <div className="row">
                    <span className="faint">
                      {shared ? "Shared" : "Personal"} · updated by {r.updated_by?.name ?? "anonymous"}
                    </span>
                    <span className="spacer" />
                    {manager && !artifact.read_only && (
                      <button className="btn btn-danger-ghost btn-sm" onClick={() => del(r)}>
                        <Trash /> Delete
                      </button>
                    )}
                  </div>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

// FileList shows files the page uploaded (vitrine.assets): all of them to editors, their own to viewers.
function FileList({ artifact, tick }: { artifact: Artifact; tick: number }) {
  const toast = useToast();
  const [files, setFiles] = useState<AssetEntry[] | null>(null);
  const [copying, setCopying] = useState<AssetEntry | null>(null);

  useEffect(() => {
    api
      .assets(artifact.id)
      .then(setFiles)
      .catch((e) => {
        setFiles([]);
        toast.error(errorMessage(e));
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [artifact.id, tick]);

  const del = async (f: AssetEntry) => {
    if (!window.confirm(`Delete ${f.name || "this file"} for good? Pages that show it will lose it.`)) return;
    try {
      await api.deleteAsset(artifact.id, f.id);
      setFiles((l) => (l ?? []).filter((x) => x.id !== f.id));
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  if (files === null) {
    return (
      <div className="stack" style={{ padding: 16 }}>
        <div className="skeleton" style={{ height: 36 }} />
      </div>
    );
  }
  if (files.length === 0) {
    return (
      <div className="panel-empty">
        <div className="panel-empty-icon">
          <FileUp />
        </div>
        <h3>No uploaded files</h3>
        <p>Pages can let people upload images, videos or documents, kept with the artifact.</p>
        <pre className="panel-snippet">{`const { id, url } = await vitrine.assets.upload(file)`}</pre>
      </div>
    );
  }
  return (
    <div className="kv-list">
      {files.map((f) => (
        <div key={f.id} className="kv">
          <div className="kv-row">
            <span className="kv-key truncate" title={f.name}>
              {f.name || f.id}
            </span>
            <span className="kv-scope" title={`Uploaded by ${f.uploaded_by?.name ?? "a former user"}`}>
              <Avatar user={f.uploaded_by} size={16} />
            </span>
            <span className="kv-time faint">{relativeTime(f.created_at)}</span>
          </div>
          <div className="row" style={{ padding: "0 12px 8px" }}>
            <span className="faint mono">
              {f.content_type} · {formatBytes(f.size)}
            </span>
            <span className="spacer" />
            <button className="btn btn-ghost btn-sm" onClick={() => setCopying(f)} title="Copy this file into another artifact">
              <Copy /> Copy to…
            </button>
            <button className="btn btn-danger-ghost btn-sm" onClick={() => del(f)}>
              <Trash /> Delete
            </button>
          </div>
        </div>
      ))}
      <CopyToDialog
        open={copying !== null}
        onClose={() => setCopying(null)}
        sourceId={artifact.id}
        what={copying?.name || "file"}
        onPick={async (dest) => {
          const [c] = await api.copyAssets(dest.id, { from: artifact.id, ids: [copying!.id] });
          toast.success(c.existing ? `${dest.title} already has this file` : `Copied to ${dest.title}`, {
            action: { label: "Copy path", onClick: () => copyText(c.path) },
          });
        }}
      />
    </div>
  );
}

// DocList shows the page database (claude.use("db")): the documents this viewer may read.
function DocList({ artifact, tick, manager }: { artifact: Artifact; tick: number; manager: boolean }) {
  const toast = useToast();
  const [db, setDb] = useState<DBListing | null>(null);
  const [open, setOpen] = useState<string | null>(null);

  useEffect(() => {
    api
      .db(artifact.id)
      .then(setDb)
      .catch((e) => {
        setDb({ docs: [], usage: { documents: 0, bytes: 0, max_documents: 0, max_bytes: 0 }, user_id: "" });
        toast.error(errorMessage(e));
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [artifact.id, tick]);

  const del = async (d: DocEntry) => {
    try {
      await api.deleteDoc(artifact.id, d.path, d.version);
      setDb((x) => x && { ...x, docs: x.docs.filter((y) => y.path !== d.path) });
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  if (db === null) {
    return (
      <div className="stack" style={{ padding: 16 }}>
        <div className="skeleton" style={{ height: 36 }} />
      </div>
    );
  }
  if (db.docs.length === 0) {
    return (
      <div className="panel-empty">
        <div className="panel-empty-icon">
          <Database />
        </div>
        <h3>No documents</h3>
        <p>Pages keep shared rows and per-person state in a database guarded by the artifact's rules.</p>
        <pre className="panel-snippet">{`const db = await claude.use("db")\nawait db.collection("tasks").add({ title, done: false })`}</pre>
      </div>
    );
  }
  return (
    <>
      <div className="dpanel-note faint">
        {db.usage.documents} documents · {formatBytes(db.usage.bytes)} of {formatBytes(db.usage.max_bytes)}
      </div>
      <div className="kv-list">
        {db.docs.map((d) => (
          <div key={d.path} className={`kv ${open === d.path ? "open" : ""}`}>
            <button className="kv-row" onClick={() => setOpen(open === d.path ? null : d.path)} aria-expanded={open === d.path}>
              <ChevronRight className="kv-chev" />
              <span className="kv-key mono truncate">{d.path}</span>
              <span className="kv-time faint">{relativeTime(d.updated_at)}</span>
            </button>
            {open !== d.path && <div className="kv-preview mono truncate">{preview(d.data)}</div>}
            {open === d.path && (
              <div className="kv-detail">
                <pre className="mono">{JSON.stringify(d.data, null, 2)}</pre>
                <div className="row">
                  <span className="faint">Version {d.version}</span>
                  <span className="spacer" />
                  {manager && !artifact.read_only && (
                    <button className="btn btn-danger-ghost btn-sm" onClick={() => del(d)}>
                      <Trash /> Delete
                    </button>
                  )}
                </div>
              </div>
            )}
          </div>
        ))}
      </div>
    </>
  );
}
