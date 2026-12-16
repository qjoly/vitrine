import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { Boxes, Download, Ellipsis, ExternalLink, Eye, GitFork, LayoutTemplate, MessageSquare, RotateCcw, Share2, Star, Trash } from "lucide-react";
import { api, errorMessage, type Artifact } from "../api";
import { relativeTime } from "../lib/format";
import { useToast } from "../lib/toast";
import { invalidateViewUrl } from "../lib/viewTokens";
import { Avatar } from "./Avatar";
import { confirm } from "./Confirm";
import { Menu, MenuItem, MenuPopover, MenuSeparator } from "./Menu";
import { Thumbnail } from "./Thumbnail";
import { ArtifactIcon, VISIBILITY } from "./ArtifactBits";

export type CardHandlers = {
  onChange: (a: Artifact) => void;
  onRemove: (id: string) => void;
  onShare: (a: Artifact) => void;
  onMove?: (a: Artifact) => void;
};

export function useArtifactActions({ onChange, onRemove }: Pick<CardHandlers, "onChange" | "onRemove">) {
  const toast = useToast();
  const nav = useNavigate();
  return {
    favorite: async (a: Artifact) => {
      onChange({ ...a, favorite: !a.favorite });
      try {
        await api.favorite(a.id, !a.favorite);
      } catch (e) {
        onChange(a);
        toast.error(errorMessage(e));
      }
    },
    fork: async (a: Artifact) => {
      try {
        const f = await api.fork(a.id, a.is_template ? a.title : `${a.title} (copy)`);
        toast.success(a.is_template ? "Created from template" : "Duplicated");
        nav(`/a/${f.id}`);
      } catch (e) {
        toast.error(errorMessage(e));
      }
    },
    download: (a: Artifact) => {
      window.location.assign(api.downloadUrl(a.id));
    },
    trash: async (a: Artifact) => {
      try {
        await api.trash(a.id);
        onRemove(a.id);
        toast.show(`Moved “${a.title}” to trash`, "info", {
          action: {
            label: "Undo",
            onClick: async () => {
              try {
                onChange(await api.restore(a.id));
              } catch (e) {
                toast.error(errorMessage(e));
              }
            },
          },
        });
      } catch (e) {
        toast.error(errorMessage(e));
      }
    },
    restore: async (a: Artifact) => {
      try {
        await api.restore(a.id);
        onRemove(a.id);
        toast.success(`Restored “${a.title}”`);
      } catch (e) {
        toast.error(errorMessage(e));
      }
    },
    purge: async (a: Artifact) => {
      const ok = await confirm({
        title: `Delete “${a.title}” forever?`,
        message: "All versions, comments and stored data will be permanently removed. This cannot be undone.",
        confirmLabel: "Delete forever",
        danger: true,
      });
      if (!ok) return;
      try {
        await api.purge(a.id);
        invalidateViewUrl(a.id);
        onRemove(a.id);
        toast.success("Deleted permanently");
      } catch (e) {
        toast.error(errorMessage(e));
      }
    },
  };
}

function CardMenuItems({
  a,
  actions,
  onShare,
  onMove,
  trash,
}: {
  a: Artifact;
  actions: ReturnType<typeof useArtifactActions>;
  onShare: (a: Artifact) => void;
  onMove?: (a: Artifact) => void;
  trash?: boolean;
}) {
  if (trash)
    return (
      <>
        <MenuItem icon={<RotateCcw />} onSelect={() => actions.restore(a)}>
          Restore
        </MenuItem>
        {a.role === "owner" && (
          <MenuItem icon={<Trash />} danger onSelect={() => actions.purge(a)}>
            Delete forever
          </MenuItem>
        )}
      </>
    );
  return (
    <>
      <MenuItem icon={<ExternalLink />} href={`/a/${a.id}`}>
        Open
      </MenuItem>
      <MenuItem icon={<Star />} onSelect={() => actions.favorite(a)}>
        {a.favorite ? "Remove from favorites" : "Add to favorites"}
      </MenuItem>
      {a.role !== "viewer" && (
        <MenuItem icon={<Share2 />} onSelect={() => onShare(a)}>
          Share…
        </MenuItem>
      )}
      {a.role === "owner" && onMove && (
        <MenuItem icon={<Boxes />} onSelect={() => onMove(a)}>
          Move to space…
        </MenuItem>
      )}
      <MenuSeparator />
      <MenuItem icon={a.is_template ? <LayoutTemplate /> : <GitFork />} onSelect={() => actions.fork(a)}>
        {a.is_template ? "Use this template" : "Duplicate"}
      </MenuItem>
      <MenuItem icon={<Download />} onSelect={() => actions.download(a)}>
        Download .zip
      </MenuItem>
      {a.role === "owner" && (
        <>
          <MenuSeparator />
          <MenuItem icon={<Trash />} danger onSelect={() => actions.trash(a)}>
            Move to trash
          </MenuItem>
        </>
      )}
    </>
  );
}

export function ArtifactCard({ a, onChange, onRemove, onShare, onMove, trash }: CardHandlers & { a: Artifact; trash?: boolean }) {
  const actions = useArtifactActions({ onChange, onRemove });
  const [ctx, setCtx] = useState<{ x: number; y: number; w: number; h: number } | null>(null);
  const V = VISIBILITY[a.visibility];
  const href = trash ? undefined : `/a/${a.id}`;

  return (
    <article
      className="acard"
      onContextMenu={(e) => {
        e.preventDefault();
        setCtx({ x: e.clientX, y: e.clientY, w: 0, h: 0 });
      }}
    >
      <Link to={href ?? "#"} className="acard-thumb" onClick={(e) => !href && e.preventDefault()} aria-label={a.title} tabIndex={trash ? -1 : 0}>
        <Thumbnail a={a} live={!trash} />
        <div className="acard-flags">
          {a.is_template && (
            <span className="flag">
              <LayoutTemplate /> Template
            </span>
          )}
          {a.visibility !== "private" && (
            <span className="flag">
              <V.icon /> {a.visibility === "org" ? "Org" : "Public"}
            </span>
          )}
          {a.space && (
            <span className="flag" title={`In the space ${a.space.name}`}>
              <Boxes /> <span className="truncate">{a.space.name}</span>
            </span>
          )}
          {!!a.viewer_count && !trash && (
            <span className="flag" title={a.viewer_count === 1 ? "Seen by 1 person" : `Seen by ${a.viewer_count} people`}>
              <Eye /> {a.viewer_count}
            </span>
          )}
        </div>
      </Link>
      {!trash && (
        <button
          className={`acard-star ${a.favorite ? "on" : ""}`}
          onClick={() => actions.favorite(a)}
          aria-label={a.favorite ? "Remove from favorites" : "Add to favorites"}
          aria-pressed={a.favorite}
        >
          <Star />
        </button>
      )}
      <div className="acard-body">
        <span className="acard-icon">
          <ArtifactIcon a={a} size={16} />
        </span>
        <div className="acard-text">
          <Link to={href ?? "#"} className="acard-title truncate" onClick={(e) => !href && e.preventDefault()}>
            {a.title || "Untitled"}
          </Link>
          <div className="acard-meta">
            <Avatar user={a.owner} size={14} />
            <span className="truncate">{a.role === "owner" ? "You" : a.owner.name || a.owner.email}</span>
            <span className="dot" />
            <span title={a.updated_at}>{relativeTime(trash ? a.deleted_at : a.updated_at)}</span>
            {a.comment_count > 0 && (
              <>
                <span className="dot" />
                <span className="acard-count" title={`${a.comment_count} open comments`}>
                  <MessageSquare /> {a.comment_count}
                </span>
              </>
            )}
          </div>
        </div>
        <Menu
          align="end"
          trigger={(p) => (
            <button {...p} className="btn btn-ghost btn-icon btn-sm acard-more" aria-label="More actions">
              <Ellipsis />
            </button>
          )}
        >
          <CardMenuItems a={a} actions={actions} onShare={onShare} onMove={onMove} trash={trash} />
        </Menu>
      </div>
      <MenuPopover anchor={ctx} onClose={() => setCtx(null)}>
        <CardMenuItems a={a} actions={actions} onShare={onShare} onMove={onMove} trash={trash} />
      </MenuPopover>
    </article>
  );
}

export function ArtifactRow({ a, onChange, onRemove, onShare, onMove, trash }: CardHandlers & { a: Artifact; trash?: boolean }) {
  const actions = useArtifactActions({ onChange, onRemove });
  const nav = useNavigate();
  const V = VISIBILITY[a.visibility];
  return (
    <div
      className="arow"
      role="row"
      tabIndex={0}
      onClick={() => !trash && nav(`/a/${a.id}`)}
      onKeyDown={(e) => e.key === "Enter" && !trash && nav(`/a/${a.id}`)}
    >
      <span className="arow-icon">
        <ArtifactIcon a={a} size={16} />
      </span>
      <div className="arow-title">
        <span className="truncate">{a.title || "Untitled"}</span>
        {a.description && <span className="truncate faint">{a.description}</span>}
      </div>
      <div className="arow-owner">
        <Avatar user={a.owner} size={18} />
        <span className="truncate">{a.role === "owner" ? "You" : a.owner.name}</span>
      </div>
      <div className="arow-vis" title={V.hint}>
        <V.icon />
        <span>{V.label}</span>
      </div>
      <div className="arow-ver mono">v{a.version?.number ?? 1}</div>
      <div className="arow-time">{relativeTime(trash ? a.deleted_at : a.updated_at)}</div>
      <div className="arow-actions" onClick={(e) => e.stopPropagation()}>
        {!trash && (
          <button className={`btn btn-ghost btn-icon btn-sm star-btn ${a.favorite ? "on" : ""}`} onClick={() => actions.favorite(a)} aria-label="Favorite">
            <Star />
          </button>
        )}
        <Menu
          align="end"
          trigger={(p) => (
            <button {...p} className="btn btn-ghost btn-icon btn-sm" aria-label="More actions">
              <Ellipsis />
            </button>
          )}
        >
          <CardMenuItems a={a} actions={actions} onShare={onShare} onMove={onMove} trash={trash} />
        </Menu>
      </div>
    </div>
  );
}
