import { useEffect, useState } from "react";
import { Link } from "react-router";
import { Bot, Boxes, Check, Copy, GitFork, X } from "lucide-react";
import type { Artifact, ArtifactDetail } from "../../api";
import { Avatar } from "../../components/Avatar";
import { KindBadge, VisibilityBadge } from "../../components/ArtifactBits";
import { copyText } from "../../lib/clipboard";
import { formatBytes, formatDate } from "../../lib/format";

export function InfoPanel({
  artifact,
  canEdit,
  onUpdate,
  onMove,
}: {
  artifact: ArtifactDetail;
  canEdit: boolean;
  onUpdate: (p: Partial<Artifact>) => void;
  onMove?: () => void;
}) {
  const [desc, setDesc] = useState(artifact.description);
  const [tag, setTag] = useState("");
  const [copied, setCopied] = useState(false);
  useEffect(() => setDesc(artifact.description), [artifact.description]);

  const total = artifact.files?.reduce((n, f) => n + f.size, 0) ?? artifact.version?.size ?? 0;
  const prompt = `Read the open comments on the Vitrine artifact "${artifact.title}" (id ${artifact.id}), then publish a new version that addresses them and reply to each thread.`;

  const addTag = () => {
    const t = tag.trim().toLowerCase().replace(/^#/, "");
    if (t && !artifact.tags.includes(t)) onUpdate({ tags: [...artifact.tags, t] });
    setTag("");
  };

  return (
    <div className="ipanel">
      <section>
        <div className="label">Description</div>
        {canEdit ? (
          <textarea
            className="textarea"
            placeholder="What is this artifact about?"
            value={desc}
            onChange={(e) => setDesc(e.target.value)}
            onBlur={() => desc !== artifact.description && onUpdate({ description: desc })}
          />
        ) : (
          <p className="ipanel-desc">{artifact.description || <span className="faint">No description</span>}</p>
        )}
      </section>

      <section>
        <div className="label">Tags</div>
        <div className="tags-edit">
          {artifact.tags.map((t) => (
            <span className="chip" key={t}>
              <Link to={`/tags/${encodeURIComponent(t)}`}>#{t}</Link>
              {canEdit && (
                <button onClick={() => onUpdate({ tags: artifact.tags.filter((x) => x !== t) })} aria-label={`Remove ${t}`}>
                  <X />
                </button>
              )}
            </span>
          ))}
          {canEdit && (
            <input
              className="tag-input"
              placeholder={artifact.tags.length ? "Add…" : "Add a tag…"}
              value={tag}
              onChange={(e) => setTag(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === ",") {
                  e.preventDefault();
                  addTag();
                } else if (e.key === "Backspace" && !tag && artifact.tags.length) onUpdate({ tags: artifact.tags.slice(0, -1) });
              }}
              onBlur={addTag}
            />
          )}
          {!canEdit && !artifact.tags.length && <span className="faint">No tags</span>}
        </div>
      </section>

      <section>
        <dl className="details">
          <dt>Owner</dt>
          <dd>
            <Avatar user={artifact.owner} size={18} /> {artifact.owner.name || artifact.owner.email}
          </dd>
          <dt>Access</dt>
          <dd>
            <VisibilityBadge v={artifact.visibility} />
          </dd>
          {(artifact.space || onMove) && (
            <>
              <dt>Space</dt>
              <dd>
                {artifact.space ? (
                  <Link to={`/s/${artifact.space.id}`} className="link">
                    <Boxes size={13} /> {artifact.space.name}
                  </Link>
                ) : (
                  <span className="faint">None</span>
                )}
                {onMove && (
                  <button className="btn btn-ghost btn-sm" style={{ marginLeft: "auto" }} onClick={onMove}>
                    Move…
                  </button>
                )}
              </dd>
            </>
          )}
          <dt>Type</dt>
          <dd>
            <KindBadge kind={artifact.kind} />
          </dd>
          <dt>Versions</dt>
          <dd>{artifact.version_count}</dd>
          <dt>Size</dt>
          <dd>{formatBytes(total)}</dd>
          <dt>Created</dt>
          <dd>{formatDate(artifact.created_at)}</dd>
          <dt>Updated</dt>
          <dd>{formatDate(artifact.updated_at)}</dd>
          {artifact.forked_from && (
            <>
              <dt>Forked from</dt>
              <dd>
                <Link to={`/a/${artifact.forked_from.id}`} className="link">
                  <GitFork size={13} /> {artifact.forked_from.title}
                </Link>
              </dd>
            </>
          )}
          <dt>ID</dt>
          <dd className="mono faint" style={{ fontSize: 11.5 }}>
            {artifact.id}
          </dd>
        </dl>
      </section>

      {artifact.files?.length > 0 && (
        <section>
          <div className="label">Files</div>
          <ul className="filelist">
            {artifact.files.map((f) => (
              <li key={f.path}>
                <span className="mono truncate">{f.path}</span>
                <span className="faint">{formatBytes(f.size)}</span>
              </li>
            ))}
          </ul>
        </section>
      )}

      <section className="ai-card">
        <div className="ai-card-head">
          <Bot /> Iterate with your AI
        </div>
        <p>Paste this into Claude or any assistant connected to Vitrine:</p>
        <div className="codeblock">
          <pre>{prompt}</pre>
          <button
            className="btn btn-ghost btn-icon btn-sm"
            aria-label="Copy prompt"
            onClick={async () => {
              await copyText(prompt);
              setCopied(true);
              setTimeout(() => setCopied(false), 1500);
            }}
          >
            {copied ? <Check /> : <Copy />}
          </button>
        </div>
      </section>
    </div>
  );
}
