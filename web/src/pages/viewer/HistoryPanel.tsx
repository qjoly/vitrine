import { useEffect, useState } from "react";
import { Bot, GitCompareArrows, RotateCcw } from "lucide-react";
import { api, errorMessage, type Artifact, type VersionSummary } from "../../api";
import { Avatar } from "../../components/Avatar";
import { confirm } from "../../components/Confirm";
import { formatBytes, formatDate, relativeTime, viaLabel } from "../../lib/format";
import { useToast } from "../../lib/toast";
import { DiffModal } from "./DiffModal";

export function HistoryPanel({
  artifact,
  viewing,
  tick,
  canEdit,
  onSelect,
  onRestored,
}: {
  artifact: Artifact;
  viewing: number;
  tick: number;
  canEdit: boolean;
  onSelect: (n: number) => void;
  onRestored: (a: Artifact) => void;
}) {
  const toast = useToast();
  const [versions, setVersions] = useState<VersionSummary[] | null>(null);
  const [diff, setDiff] = useState<{ from: number | null; to: number } | null>(null);
  const latest = artifact.version?.number;

  useEffect(() => {
    api
      .versions(artifact.id)
      .then(setVersions)
      .catch((e) => {
        setVersions([]);
        toast.error(errorMessage(e));
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [artifact.id, tick]);

  const restore = async (v: VersionSummary) => {
    const ok = await confirm({
      title: `Restore v${v.number}?`,
      message: `This publishes a new version (v${(latest ?? 0) + 1}) with the content of v${v.number}. Nothing is lost.`,
      confirmLabel: "Restore",
    });
    if (!ok) return;
    try {
      const r = await api.restoreVersion(artifact.id, v.number);
      toast.success(`Restored as v${r.version.number}`);
      onRestored(r.artifact);
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  return (
    <div className="hpanel">
      {versions === null && (
        <div className="stack" style={{ padding: 16 }}>
          {[0, 1, 2].map((i) => (
            <div key={i} className="skeleton" style={{ height: 54 }} />
          ))}
        </div>
      )}
      <ol className="timeline">
        {versions?.map((v) => {
          const ai = v.via === "mcp" || v.via === "api" || v.via === "cli";
          return (
            <li key={v.id} className={`tl-item ${v.number === viewing ? "current" : ""}`}>
              <span className="tl-rail">
                <span className="tl-dot">{v.number === latest ? "" : null}</span>
              </span>
              <div className="tl-card" role="button" tabIndex={0} onClick={() => onSelect(v.number)} onKeyDown={(e) => e.key === "Enter" && onSelect(v.number)}>
                <div className="tl-top">
                  <span className="tl-num">v{v.number}</span>
                  {v.number === latest && <span className="badge badge-success">Latest</span>}
                  {v.label && <span className="badge">{v.label}</span>}
                  <span className="spacer" />
                  <span className="faint tl-time" title={formatDate(v.created_at)}>
                    {relativeTime(v.created_at)}
                  </span>
                </div>
                <p className="tl-msg">{v.message || <span className="faint">No description</span>}</p>
                <div className="tl-meta">
                  <Avatar user={v.author} size={16} />
                  <span className="truncate">{v.author?.name || v.author?.email}</span>
                  <span className={`via ${ai ? "ai" : ""}`}>
                    {ai && <Bot />}
                    {viaLabel(v.via, v.client)}
                  </span>
                  <span className="faint">{formatBytes(v.size)}</span>
                </div>
                <div className="tl-actions" onClick={(e) => e.stopPropagation()}>
                  <button className="btn btn-ghost btn-sm" onClick={() => setDiff({ from: v.number > 1 ? v.number - 1 : null, to: v.number })}>
                    <GitCompareArrows /> {v.number > 1 ? "Changes" : "Files"}
                  </button>
                  {canEdit && v.number !== latest && (
                    <button className="btn btn-ghost btn-sm" onClick={() => restore(v)}>
                      <RotateCcw /> Restore
                    </button>
                  )}
                </div>
              </div>
            </li>
          );
        })}
      </ol>
      {diff && <DiffModal artifactId={artifact.id} from={diff.from} to={diff.to} onClose={() => setDiff(null)} />}
    </div>
  );
}
