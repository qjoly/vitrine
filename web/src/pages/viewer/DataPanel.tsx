import { useEffect, useState } from "react";
import { ChevronRight, Database, Download, Trash, Users } from "lucide-react";
import { api, errorMessage, type Artifact, type KVEntry } from "../../api";
import { Avatar } from "../../components/Avatar";
import { Segmented } from "../../components/Controls";
import { downloadBlob } from "../../lib/clipboard";
import { relativeTime } from "../../lib/format";
import { useToast } from "../../lib/toast";

type Scope = "all" | "shared" | "mine";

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
  ];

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
                    {manager && (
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
