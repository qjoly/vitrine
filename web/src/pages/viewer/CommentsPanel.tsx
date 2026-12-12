import { useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import { ArrowUp, Check, Crosshair, Ellipsis, LogIn, MessageSquare, Quote, RotateCcw, Trash, X } from "lucide-react";
import { api, errorMessage, type Anchor, type Artifact, type Comment } from "../../api";
import { Avatar } from "../../components/Avatar";
import { Switch } from "../../components/Controls";
import { Menu, MenuItem } from "../../components/Menu";
import { loginUrl, useAuth } from "../../lib/auth";
import { relativeTime } from "../../lib/format";
import { modKey } from "../../lib/hooks";
import { useToast } from "../../lib/toast";

type Props = {
  artifact: Artifact;
  viewing: number;
  tick: number;
  picking: boolean;
  picked: Anchor | null;
  onPick: () => void;
  onClearPick: () => void;
  onHighlight: (a: Anchor) => void;
  onCount: (n: number) => void;
};

export function CommentsPanel({ artifact, viewing, tick, picking, picked, onPick, onClearPick, onHighlight, onCount }: Props) {
  const toast = useToast();
  const { user } = useAuth();
  const canComment = !!user && !artifact.read_only;
  const [threads, setThreads] = useState<Comment[] | null>(null);
  const [showResolved, setShowResolved] = useState(false);
  const countRef = useRef(onCount);
  countRef.current = onCount;

  const load = () =>
    api
      .comments(artifact.id, showResolved)
      .then((c) => {
        setThreads(c);
        countRef.current(c.filter((t) => !t.resolved).length);
      })
      .catch((e) => {
        setThreads([]);
        toast.error(errorMessage(e));
      });

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [artifact.id, showResolved, tick]);

  const post = async (body: string, parent_id?: string) => {
    const c = await api.addComment(artifact.id, { body, parent_id, anchor: parent_id ? undefined : (picked ?? undefined), version: viewing });
    if (!parent_id) onClearPick();
    setThreads((ts) => {
      const list = ts ?? [];
      if (parent_id) return list.map((t) => (t.id === parent_id ? { ...t, replies: [...(t.replies ?? []), c] } : t));
      return [...list, { ...c, replies: c.replies ?? [] }];
    });
    if (!parent_id) countRef.current((threads?.filter((t) => !t.resolved).length ?? 0) + 1);
  };

  const patch = async (c: Comment, b: { resolved?: boolean; body?: string }) => {
    try {
      const u = await api.updateComment(c.id, b);
      setThreads((ts) => {
        const next = (ts ?? [])
          .map((t) => (t.id === c.id ? { ...t, ...u, replies: t.replies } : { ...t, replies: t.replies.map((r) => (r.id === c.id ? { ...r, ...u } : r)) }))
          .filter((t) => showResolved || !t.resolved);
        countRef.current(next.filter((t) => !t.resolved).length);
        return next;
      });
      if (b.resolved) toast.success("Thread resolved", { action: { label: "Undo", onClick: () => patch({ ...c, ...u }, { resolved: false }).then(load) } });
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  const remove = async (c: Comment) => {
    try {
      await api.deleteComment(c.id);
      setThreads((ts) => {
        const next = (ts ?? []).filter((t) => t.id !== c.id).map((t) => ({ ...t, replies: t.replies.filter((r) => r.id !== c.id) }));
        countRef.current(next.filter((t) => !t.resolved).length);
        return next;
      });
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  const sorted = [...(threads ?? [])].sort((x, y) => Number(x.resolved) - Number(y.resolved) || x.created_at.localeCompare(y.created_at));

  return (
    <div className="cpanel">
      <div className="cpanel-filter">
        <label className="row" style={{ gap: 8, cursor: "pointer" }}>
          <Switch checked={showResolved} onChange={setShowResolved} label="Show resolved" />
          <span className="muted">Show resolved</span>
        </label>
      </div>
      <div className="cpanel-list">
        {threads === null && (
          <div className="stack" style={{ padding: 16 }}>
            <div className="skeleton" style={{ height: 72 }} />
            <div className="skeleton" style={{ height: 56 }} />
          </div>
        )}
        {threads?.length === 0 && (
          <div className="panel-empty">
            <div className="panel-empty-icon">
              <MessageSquare />
            </div>
            <h3>No comments yet</h3>
            <p>
              {canComment
                ? "Leave feedback on the whole page, or pin it to a precise element. Your AI assistant can read and resolve these threads."
                : artifact.read_only
                  ? "Comments are closed on this page."
                  : "Sign in to leave feedback on this page."}
            </p>
          </div>
        )}
        {sorted.map((t) => (
          <Thread key={t.id} t={t} artifact={artifact} readOnly={!canComment} onReply={(b) => post(b, t.id)} onPatch={patch} onDelete={remove} onHighlight={onHighlight} />
        ))}
      </div>
      {canComment ? (
        <Composer
          placeholder="Add a comment…"
          onSubmit={(b) => post(b)}
          top={
            picked ? (
              <div className="anchor-chip">
                <Quote />
                <span className="truncate">{picked.text || picked.selector}</span>
                <button onClick={onClearPick} aria-label="Remove pin">
                  <X />
                </button>
              </div>
            ) : null
          }
          extra={
            <button className={`btn btn-ghost btn-sm ${picking ? "picking" : ""}`} data-active={picking} onClick={onPick} type="button" title="Pin to an element on the page">
              <Crosshair /> {picking ? "Picking…" : "Pin to element"}
            </button>
          }
        />
      ) : artifact.read_only ? (
        <div className="composer composer-signin">
          <span className="muted">Comments are closed on this page.</span>
        </div>
      ) : (
        <div className="composer composer-signin">
          <span className="muted">Sign in to comment.</span>
          <Link to={loginUrl()} className="btn btn-secondary btn-sm">
            <LogIn /> Sign in
          </Link>
        </div>
      )}
    </div>
  );
}

function Thread({
  t,
  artifact,
  readOnly,
  onReply,
  onPatch,
  onDelete,
  onHighlight,
}: {
  t: Comment;
  artifact: Artifact;
  readOnly: boolean;
  onReply: (b: string) => Promise<void>;
  onPatch: (c: Comment, b: { resolved?: boolean }) => void;
  onDelete: (c: Comment) => void;
  onHighlight: (a: Anchor) => void;
}) {
  const [replying, setReplying] = useState(false);
  return (
    <article className={`thread ${t.resolved ? "resolved" : ""}`}>
      <CommentItem c={t} artifact={artifact} onDelete={onDelete} onHighlight={onHighlight}>
        {readOnly ? null : !t.resolved ? (
          <button className="btn btn-ghost btn-icon btn-sm" onClick={() => onPatch(t, { resolved: true })} aria-label="Resolve" title="Resolve">
            <Check />
          </button>
        ) : (
          <button className="btn btn-ghost btn-icon btn-sm" onClick={() => onPatch(t, { resolved: false })} aria-label="Reopen" title="Reopen">
            <RotateCcw />
          </button>
        )}
      </CommentItem>
      {t.replies?.length > 0 && (
        <div className="replies">
          {t.replies.map((r) => (
            <CommentItem key={r.id} c={r} artifact={artifact} onDelete={onDelete} onHighlight={onHighlight} reply />
          ))}
        </div>
      )}
      {t.resolved && t.resolved_by && (
        <div className="thread-resolved">
          <Check /> Resolved by {t.resolved_by.name} · {relativeTime(t.resolved_at)}
        </div>
      )}
      {!t.resolved &&
        !readOnly &&
        (replying ? (
          <Composer
            compact
            autoFocus
            placeholder="Reply…"
            onSubmit={async (b) => {
              await onReply(b);
              setReplying(false);
            }}
            onCancel={() => setReplying(false)}
          />
        ) : (
          <button className="thread-reply" onClick={() => setReplying(true)}>
            Reply
          </button>
        ))}
    </article>
  );
}

function CommentItem({
  c,
  artifact,
  onDelete,
  onHighlight,
  reply,
  children,
}: {
  c: Comment;
  artifact: Artifact;
  onDelete: (c: Comment) => void;
  onHighlight: (a: Anchor) => void;
  reply?: boolean;
  children?: React.ReactNode;
}) {
  const { user: me } = useAuth();
  const canDelete = !!me && !artifact.read_only && (c.author.id === me.id || artifact.role !== "viewer");
  return (
    <div className={`comment ${reply ? "reply" : ""}`}>
      <div className="comment-head">
        <Avatar user={c.author} size={reply ? 20 : 24} />
        <span className="comment-author truncate">{c.author.name || c.author.email}</span>
        <span className="comment-time" title={c.created_at}>
          {relativeTime(c.created_at)}
        </span>
        {!reply && c.version && <span className="comment-ver">v{c.version.number}</span>}
        <span className="spacer" />
        <span className="comment-actions">
          {children}
          {canDelete && (
            <Menu
              align="end"
              trigger={(p) => (
                <button {...p} className="btn btn-ghost btn-icon btn-sm" aria-label="Comment actions">
                  <Ellipsis />
                </button>
              )}
            >
              <MenuItem icon={<Trash />} danger onSelect={() => onDelete(c)}>
                Delete
              </MenuItem>
            </Menu>
          )}
        </span>
      </div>
      {c.anchor && (
        <button className="comment-anchor" onClick={() => onHighlight(c.anchor!)} title="Show on page">
          <Crosshair />
          <span className="truncate">{c.anchor.text || c.anchor.selector}</span>
        </button>
      )}
      <div className="comment-body">{c.body}</div>
    </div>
  );
}

function Composer({
  placeholder,
  onSubmit,
  onCancel,
  extra,
  top,
  compact,
  autoFocus,
}: {
  placeholder: string;
  onSubmit: (body: string) => Promise<void>;
  onCancel?: () => void;
  extra?: React.ReactNode;
  top?: React.ReactNode;
  compact?: boolean;
  autoFocus?: boolean;
}) {
  const [v, setV] = useState("");
  const [busy, setBusy] = useState(false);
  const ta = useRef<HTMLTextAreaElement>(null);
  const toast = useToast();

  useEffect(() => {
    const el = ta.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 200)}px`;
  }, [v]);

  const submit = async () => {
    if (!v.trim() || busy) return;
    setBusy(true);
    try {
      await onSubmit(v.trim());
      setV("");
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className={`composer ${compact ? "compact" : ""}`}>
      {top}
      <textarea
        ref={ta}
        rows={compact ? 1 : 2}
        autoFocus={autoFocus}
        placeholder={placeholder}
        value={v}
        onChange={(e) => setV(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            submit();
          } else if (e.key === "Escape" && onCancel) {
            e.stopPropagation();
            onCancel();
          }
        }}
      />
      <div className="composer-bar">
        {extra}
        <span className="spacer" />
        {!compact && <span className="faint composer-hint">{modKey}↵ to send</span>}
        {onCancel && (
          <button className="btn btn-ghost btn-sm" onClick={onCancel} type="button">
            Cancel
          </button>
        )}
        <button className="btn btn-primary btn-icon btn-sm composer-send" disabled={!v.trim() || busy} onClick={submit} aria-label="Send">
          <ArrowUp />
        </button>
      </div>
    </div>
  );
}
