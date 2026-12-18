import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, Navigate, useLocation, useNavigate, useParams } from "react-router";
import {
  ArrowLeft,
  Bell,
  Boxes,
  BellOff,
  Check,
  ChevronDown,
  CodeXml,
  Copy,
  Crosshair,
  Mic,
  Pencil,
  TriangleAlert,
  Undo2,
  Volume2,
  Database,
  Download,
  Ellipsis,
  ExternalLink,
  FileDown,
  GitFork,
  ImageDown,
  Info,
  LayoutTemplate,
  LogIn,
  Maximize2,
  MessageSquare,
  RotateCcw,
  RotateCcwClock,
  Share2,
  Trash,
  X,
} from "lucide-react";
import { ApiError, api, errorMessage, type Anchor, type Artifact, type ArtifactDetail, type VersionSummary, type VisualOp } from "../../api";
import { ArtifactIcon, VisibilityBadge } from "../../components/ArtifactBits";
import { useArtifactActions } from "../../components/ArtifactCard";
import { confirm } from "../../components/Confirm";
import { EmojiPicker } from "../../components/EmojiPicker";
import { EmptyState } from "../../components/EmptyState";
import { Menu, MenuItem, MenuLabel, MenuSeparator } from "../../components/Menu";
import { ShareDialog } from "../../components/ShareDialog";
import { MoveToSpaceDialog } from "../../components/SpaceDialogs";
import { Tip } from "../../components/Tooltip";
import { copyText } from "../../lib/clipboard";
import { relativeTime, slug, viaLabel } from "../../lib/format";
import { loginUrl, useAuth } from "../../lib/auth";
import { modKey, useHotkey } from "../../lib/hooks";
import { useInstance } from "../../lib/instance";
import { useTheme } from "../../lib/theme";
import { useToast } from "../../lib/toast";
import { invalidateViewUrl, viewUrl } from "../../lib/viewTokens";
import { CommentsPanel } from "./CommentsPanel";
import { DataPanel } from "./DataPanel";
import { EditReview } from "./EditReview";
import { HistoryPanel } from "./HistoryPanel";
import { InfoPanel } from "./InfoPanel";
import { usePageBridge } from "./pageBridge";
import { Facepile, othersFrom, PeoplePopover, type PresencePeer } from "./People";
import { SeenBy } from "./SeenBy";
import { Stage, type StageEdit, type StageHandle } from "./Stage";

const CodePanel = lazy(() => import("./CodePanel"));

export type PanelId = "comments" | "history" | "code" | "data" | "info";

// Visual edit mode: the page opened at a pinned version, the changes made so far, and whether they are under review.
type EditState = { url: string; version: { id: string; number: number }; ops: VisualOp[]; ready: boolean; saving: boolean; review: boolean };

export default function Viewer() {
  const { id = "", n } = useParams();
  const pinned = n ? Number(n) : undefined;
  const nav = useNavigate();
  const toast = useToast();
  const { theme } = useTheme();
  const { instance } = useInstance();
  const { user } = useAuth();
  // Signed-out visitors of a public page get a read-only viewer.
  const anon = !user;
  const loc = useLocation();
  const signIn = loginUrl(loc.pathname + loc.search);
  const stage = useRef<StageHandle>(null);

  const [a, setA] = useState<ArtifactDetail | null>(null);
  const [err, setErr] = useState<ApiError | null>(null);
  const [url, setUrl] = useState<string | null>(null);
  const [panel, setPanel] = useState<PanelId | null>(() => {
    const p = (new URLSearchParams(location.search).get("panel") as PanelId) || null;
    return anon && p === "data" ? null : p;
  });
  const [shareOpen, setShareOpen] = useState(false);
  const [moveOpen, setMoveOpen] = useState(false);
  const [picking, setPicking] = useState(false);
  const [picked, setPicked] = useState<Anchor | null>(null);
  const [ticks, setTicks] = useState({ comments: 0, versions: 0, data: 0 });
  const [versions, setVersions] = useState<VersionSummary[] | null>(null);
  const [peers, setPeers] = useState<Record<string, PresencePeer>>({});
  const [following, setFollowing] = useState<boolean | null>(null);
  const [peopleOpen, setPeopleOpen] = useState(false);
  const [emojiAnchor, setEmojiAnchor] = useState<{ x: number; y: number; w: number; h: number } | null>(null);
  const [exporting, setExporting] = useState(false);
  const [edit, setEdit] = useState<EditState | null>(null);
  const pinnedRef = useRef(pinned);
  pinnedRef.current = pinned;
  const panelRef = useRef(panel);
  panelRef.current = panel;
  const [draftRev, setDraftRev] = useState(0);
  const draftTimer = useRef(0);
  // A visual save toasts once: the live event for it stays quiet.
  const ownSave = useRef(false);

  const canEdit = (a?.role === "owner" || a?.role === "editor") && !a?.read_only;
  const latest = a?.version?.number ?? 0;
  const viewing = pinned ?? latest;
  const isOld = !!pinned && pinned !== latest;
  const isCanvas = a?.kind === "canvas";
  const canVisual = canEdit && !anon && !isOld && !a?.deleted_at && (a?.kind === "html" || a?.kind === "markdown" || isCanvas);
  const stale = !!edit && !!a && a.version.id !== edit.version.id;
  // Editors with the code open preview unsaved live edits.
  const draft = panel === "code" && canEdit && !isOld;
  const onDraft = useCallback(() => {
    clearTimeout(draftTimer.current);
    draftTimer.current = window.setTimeout(() => setDraftRev((r) => r + 1), 700);
  }, []);

  const load = useCallback(async () => {
    try {
      const d = await api.get(id, { quiet401: anon });
      setA(d);
      setErr(null);
      return d;
    } catch (e) {
      setErr(e instanceof ApiError ? e : new ApiError(0, "internal", errorMessage(e)));
      return null;
    }
  }, [id, anon]);

  useEffect(() => {
    setA(null);
    setUrl(null);
    setVersions(null);
    setEdit(null);
    load();
  }, [load]);

  useEffect(() => {
    if (!a) return;
    viewUrl(a.id, pinned, draft)
      .then(setUrl)
      .catch((e) => toast.error(errorMessage(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [a?.id, pinned, a?.version?.id, draft]);

  useEffect(() => {
    if (a) document.title = `${a.title || "Untitled"} · ${instance.name || "Vitrine"}`;
    return () => {
      document.title = instance.name || "Vitrine";
    };
  }, [a?.title, instance.name, a]);

  useEffect(() => {
    setFollowing(null);
    if (!a?.id || anon) return;
    api
      .following(a.id)
      .then(setFollowing)
      .catch(() => {});
  }, [a?.id, anon]);

  // Live updates: new versions, comments, data, metadata.
  useEffect(() => {
    if (!a?.id) return;
    setPeers({});
    const es = new EventSource(`/api/artifacts/${encodeURIComponent(a.id)}/events`);
    // Who else is viewing: a fresh list on each (re)connection, then joins and leaves.
    es.addEventListener("presence", (ev) => {
      try {
        const d = JSON.parse((ev as MessageEvent).data) as { type: string; peers?: PresencePeer[]; peer?: PresencePeer; id?: string };
        setPeers((cur) => {
          if (d.type === "hello") return Object.fromEntries((d.peers ?? []).map((p) => [p.id, p]));
          if (d.type === "peer" && d.peer) return { ...cur, [d.peer.id]: d.peer };
          if (d.type === "leave" && d.id) {
            const next = { ...cur };
            delete next[d.id];
            return next;
          }
          return cur;
        });
      } catch {
        /* ignore malformed events */
      }
    });
    es.addEventListener("version", (ev) => {
      try {
        const d = JSON.parse((ev as MessageEvent).data) as { artifact: Artifact; version: VersionSummary };
        invalidateViewUrl(d.artifact.id);
        setA((prev) => (prev ? { ...prev, ...d.artifact } : prev));
        setTicks((t) => ({ ...t, versions: t.versions + 1 }));
        setVersions(null);
        api.get(d.artifact.id).then((full) => setA(full)).catch(() => {});
        const by = d.version.author?.name || "Someone";
        const via = d.version.via !== "web" ? ` · ${viaLabel(d.version.via, d.version.client)}` : "";
        // The code panel already shows live saves.
        if (d.version.via === "live" && panelRef.current === "code") return;
        if (ownSave.current && d.version.author?.id === user?.id) return;
        if (pinnedRef.current) {
          toast.show(`v${d.version.number} published by ${by}${via}`, "info", { action: { label: "View", onClick: () => nav(`/a/${d.artifact.id}`) } });
        } else {
          toast.show(`v${d.version.number} published by ${by}${via}`, "success");
        }
      } catch {
        /* ignore malformed events */
      }
    });
    es.addEventListener("meta", (ev) => {
      try {
        const d = JSON.parse((ev as MessageEvent).data) as Artifact;
        setA((prev) => (prev ? { ...prev, ...d } : prev));
      } catch {
        /* ignore */
      }
    });
    es.addEventListener("comment", () => setTicks((t) => ({ ...t, comments: t.comments + 1 })));
    es.addEventListener("kv", () => setTicks((t) => ({ ...t, data: t.data + 1 })));
    es.addEventListener("db", () => setTicks((t) => ({ ...t, data: t.data + 1 })));
    return () => es.close();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [a?.id]);

  const toggle = (p: PanelId) => setPanel((cur) => (cur === p ? null : p));

  useHotkey("escape", () => {
    if (bridge.voice.mode !== "idle") bridge.voice.stop();
    else if (peopleOpen) setPeopleOpen(false);
    else if (picking) {
      stage.current?.post("pick:stop");
      setPicking(false);
    } else if (panel) setPanel(null);
  });
  useHotkey("c", () => toggle("comments"), !!a);
  useHotkey("h", () => toggle("history"), !!a);
  useHotkey("i", () => toggle("info"), !!a);
  useHotkey("f", () => fullscreen(), !!a);
  useHotkey("e", () => startEdit(), canVisual && !edit);
  useHotkey(
    "mod+z",
    (e) => {
      if ((e.target as HTMLElement | null)?.closest?.("input, textarea, [contenteditable]")) return;
      e.preventDefault();
      stage.current?.postEdit("edit:undo");
    },
    !!edit,
  );

  const fullscreen = () => {
    const el = stage.current?.element();
    if (!el) return;
    if (document.fullscreenElement) document.exitFullscreen();
    else el.requestFullscreen?.().catch(() => {});
  };

  const startPick = () => {
    setPanel("comments");
    setPicking(true);
    stage.current?.post("pick:start");
  };
  const stopPick = () => {
    setPicking(false);
    stage.current?.post("pick:stop");
  };

  const exportPage = async (format: "pdf" | "png") => {
    if (!a || !stage.current) return;
    const title = a.title || "Untitled";
    const tab = document.title;
    // Save as PDF proposes the tab's title as the file name.
    if (format === "pdf") document.title = title;
    else setExporting(true);
    try {
      const r = await stage.current.exportPage(format, { title, name: slug(title) });
      if (r.clipped) toast.show("This page is very long: the PNG stops partway down.");
    } catch (e) {
      toast.error(`Couldn't export as ${format.toUpperCase()}: ${errorMessage(e)}.`);
    } finally {
      if (format === "pdf") document.title = tab;
      else setExporting(false);
    }
  };

  const startEdit = async () => {
    if (!a || edit) return;
    try {
      const r = await api.viewToken(a.id, { edit: true, version: a.version.id });
      if (!r.version) throw new Error("This page can't be edited visually");
      if (picking) stopPick();
      setPanel(null);
      setEdit({ url: r.url, version: r.version, ops: [], ready: false, saving: false, review: false });
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) {
        toast.show("A newer version was just published: loading it.");
        load();
      } else toast.error(errorMessage(e));
    }
  };

  const cancelEdit = async () => {
    if (!edit || edit.saving) return;
    const n = edit.ops.length;
    if (n && !(await confirm({ title: "Discard your changes?", message: `${n} ${n === 1 ? "change" : "changes"} will be lost.`, confirmLabel: "Discard", danger: true }))) return;
    setEdit(null);
  };

  const reloadEdit = () => {
    setEdit(null);
    load();
  };

  // The pinned version's source, fetched once per file: the review list and the save checks read the same bytes.
  const sources = useRef({ key: "", files: new Map<string, Promise<Uint8Array>>() });
  const editId = edit ? a?.id : undefined;
  const editN = edit?.version.number;
  const loadSources = useCallback(
    async (files: string[]) => {
      if (!editId || !editN) throw new Error("not editing");
      const c = sources.current;
      if (c.key !== `${editId}@${editN}`) {
        c.key = `${editId}@${editN}`;
        c.files = new Map();
      }
      const out = new Map<string, Uint8Array>();
      await Promise.all(
        files.map(async (f) => {
          let p = c.files.get(f);
          if (!p) {
            p = api.fileBytes(editId, editN, f).then((b) => new Uint8Array(b));
            c.files.set(f, p);
            p.catch(() => c.files.delete(f));
          }
          out.set(f, await p);
        }),
      );
      return out;
    },
    [editId, editN],
  );

  // Done opens the review list, and only the list saves.
  const reviewEdit = () => {
    if (!edit || edit.saving || !edit.ready) return;
    if (!edit.ops.length) return setEdit(null);
    setEdit({ ...edit, review: true });
  };

  const saveEdit = async (ops: VisualOp[]) => {
    if (!a || !edit || edit.saving || !ops.length) return;
    const cur = edit;
    setEdit({ ...cur, saving: true });
    try {
      // Each change carries the source it was made on, so the server refuses it if that moved on.
      const bytes = await loadSources([...new Set(ops.map((o) => o.file))]);
      const dec = new TextDecoder("utf-8", { ignoreBOM: true });
      const slice = (f: string, s: number, e: number) => dec.decode(bytes.get(f)!.subarray(s, e));
      const sent = ops.map((o) => ({ ...o, expect: slice(o.file, o.start, o.end), ref: o.ref && { ...o.ref, expect: slice(o.file, o.ref.start, o.ref.end) } }));
      ownSave.current = true;
      const r = await api.visualEdit(a.id, { base_version: cur.version.id, ops: sent, message: "Visual edits" });
      setEdit(null);
      toast.success(`Saved as v${r.version.number}`);
      onPublished(r.artifact);
    } catch (e) {
      setEdit((x) => (x ? { ...x, saving: false } : x));
      if (e instanceof ApiError && e.status === 409) {
        const ok = await confirm({
          title: "This page changed while you were editing",
          message: "Someone saved a newer version, so your changes can't be applied safely. Reload to edit the latest version (your changes will be lost).",
          confirmLabel: "Reload",
        });
        if (ok) reloadEdit();
      } else toast.error(`Couldn't save: ${errorMessage(e)}`);
    } finally {
      setTimeout(() => (ownSave.current = false), 3000);
    }
  };

  const stageEdit = useMemo<StageEdit | null>(
    () =>
      edit
        ? {
            accent: instance.accent_color,
            onReady: () => setEdit((x) => (x ? { ...x, ready: true } : x)),
            onOps: (ops) => setEdit((x) => (x && !x.saving ? { ...x, ops } : x)),
            onError: () => {
              toast.error("The editor couldn't start on this page.");
              setEdit(null);
            },
          }
        : null,
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [!!edit, instance.accent_color],
  );

  const others = useMemo(() => othersFrom(peers, user?.id), [peers, user?.id]);

  const bridge = usePageBridge({
    people: others,
    peopleOpen,
    setPeopleOpen,
    artifact: a,
    viewing,
    user,
    url,
    stage,
    shareOpen,
    panel,
    picking,
    openShare: () => (anon ? nav(signIn) : setShareOpen(true)),
    openComments: (anchor) => {
      if (anchor) setPicked(anchor);
      setPanel("comments");
    },
    closeComments: () => {
      if (picking) stopPick();
      setPanel((p) => (p === "comments" ? null : p));
    },
  });

  const update = async (patch: Parameters<typeof api.update>[1]) => {
    if (!a) return;
    const prev = a;
    setA({ ...a, ...patch } as ArtifactDetail);
    try {
      const u = await api.update(a.id, patch);
      setA((cur) => (cur ? { ...cur, ...u } : cur));
    } catch (e) {
      setA(prev);
      toast.error(errorMessage(e));
    }
  };

  const actions = useArtifactActions({
    onChange: (x) => setA((cur) => (cur ? { ...cur, ...x } : cur)),
    onRemove: () => nav("/"),
  });

  const onPublished = (art: Artifact) => {
    invalidateViewUrl(art.id);
    setA((cur) => (cur ? { ...cur, ...art } : cur));
    setTicks((t) => ({ ...t, versions: t.versions + 1 }));
    setVersions(null);
    api.get(art.id).then(setA).catch(() => {});
    if (pinned) nav(`/a/${art.id}`);
  };

  const loadVersions = () => {
    if (!a || versions) return;
    api
      .versions(a.id)
      .then(setVersions)
      .catch(() => setVersions([]));
  };

  if (err) {
    // Signed out, anything but a public page asks to sign in, as before.
    if (anon && [401, 403, 404].includes(err.status)) return <Navigate to={signIn} replace />;
    const gone = err.status === 404 || err.status === 403;
    return (
      <div className="viewer-missing">
        <EmptyState
          title={gone ? "This artifact isn’t available" : "Couldn’t load this artifact"}
          actions={
            <>
              <Link to="/" className="btn btn-secondary">
                <ArrowLeft /> Back home
              </Link>
              {!gone && (
                <button className="btn btn-primary" onClick={load}>
                  Try again
                </button>
              )}
            </>
          }
        >
          {gone ? "It may have been deleted, or it hasn’t been shared with you. Ask its owner for access." : err.message}
        </EmptyState>
      </div>
    );
  }

  const panelOpen = panel !== null;

  return (
    <div className={`viewer ${panelOpen ? "with-panel" : ""} ${panel === "code" ? "wide-panel" : ""}`}>
      {edit && a ? (
        <EditBar
          count={edit.ops.length}
          ready={edit.ready}
          saving={edit.saving}
          stale={stale}
          review={edit.review}
          onUndo={() => stage.current?.postEdit("edit:undo")}
          onCancel={cancelEdit}
          onDone={reviewEdit}
          onCount={() => setEdit((x) => (x && !x.saving ? { ...x, review: !x.review } : x))}
          onReload={reloadEdit}
        />
      ) : (
      <header className="vbar">
        <div className="vbar-left">
          {!anon && (
            <>
              <Tip label="Back">
                <button className="btn btn-ghost btn-icon" onClick={() => (history.length > 1 ? nav(-1) : nav("/"))} aria-label="Back">
                  <ArrowLeft />
                </button>
              </Tip>
              <span className="vbar-sep" />
            </>
          )}
          {a ? (
            <>
              <button
                className="vbar-icon"
                disabled={!canEdit}
                onClick={(e) => {
                  const r = e.currentTarget.getBoundingClientRect();
                  setEmojiAnchor({ x: r.left, y: r.top, w: r.width, h: r.height });
                }}
                aria-label="Change icon"
              >
                <ArtifactIcon a={a} size={18} />
              </button>
              <TitleInput value={a.title} editable={canEdit} onSave={(title) => update({ title })} />
              <Menu
                width={300}
                trigger={(p) => (
                  <button
                    {...p}
                    className={`vpill ${isOld ? "old" : ""}`}
                    onClick={(e) => {
                      loadVersions();
                      p.onClick(e);
                    }}
                  >
                    v{viewing}
                    {isOld && <span className="faint">of {latest}</span>}
                    <ChevronDown />
                  </button>
                )}
              >
                <MenuLabel>Versions</MenuLabel>
                {!versions && <div className="skeleton" style={{ height: 28, margin: 4 }} />}
                {versions?.slice(0, 8).map((v) => (
                  <MenuItem
                    key={v.id}
                    icon={v.number === viewing ? <Check /> : <span style={{ width: 15 }} />}
                    onSelect={() => nav(v.number === latest ? `/a/${a.id}` : `/a/${a.id}/v/${v.number}`)}
                  >
                    <span className="vmenu-item">
                      <b>v{v.number}</b>
                      <span className="truncate">{v.label || v.message || "No description"}</span>
                      <span className="faint">{relativeTime(v.created_at)}</span>
                    </span>
                  </MenuItem>
                ))}
                <MenuSeparator />
                <MenuItem icon={<RotateCcwClock />} onSelect={() => setPanel("history")}>
                  Open history
                </MenuItem>
              </Menu>
              <span className="vbar-vis">
                <VisibilityBadge v={a.visibility} />
              </span>
            </>
          ) : (
            <div className="skeleton" style={{ width: 220, height: 18 }} />
          )}
        </div>

        {a && (
          <div className="vbar-right">
            <div className="vbar-tools">
              {!bridge.claims.has("comment") && (
                <Tip label="Comments" shortcut="C">
                  <button className="btn btn-ghost btn-sm vtool" data-active={panel === "comments"} onClick={() => toggle("comments")} aria-label="Comments">
                    <MessageSquare />
                    {a.comment_count > 0 && <span className="vtool-count">{a.comment_count}</span>}
                  </button>
                </Tip>
              )}
              {canVisual && (
                <Tip label="Edit page" shortcut="E">
                  <button className="btn btn-ghost btn-icon btn-sm" onClick={startEdit} aria-label="Edit page">
                    <Pencil />
                  </button>
                </Tip>
              )}
              <Tip label="History" shortcut="H">
                <button className="btn btn-ghost btn-icon btn-sm" data-active={panel === "history"} onClick={() => toggle("history")} aria-label="History">
                  <RotateCcwClock />
                </button>
              </Tip>
              <Tip label="Code">
                <button className="btn btn-ghost btn-icon btn-sm" data-active={panel === "code"} onClick={() => toggle("code")} aria-label="Code">
                  <CodeXml />
                </button>
              </Tip>
              {!anon && (
                <Tip label="Data">
                  <button className="btn btn-ghost btn-icon btn-sm" data-active={panel === "data"} onClick={() => toggle("data")} aria-label="Stored data">
                    <Database />
                  </button>
                </Tip>
              )}
              <Tip label="Details" shortcut="I">
                <button className="btn btn-ghost btn-icon btn-sm" data-active={panel === "info"} onClick={() => toggle("info")} aria-label="Details">
                  <Info />
                </button>
              </Tip>
              <Tip label="Full screen" shortcut="F">
                <button className="btn btn-ghost btn-icon btn-sm" onClick={fullscreen} aria-label="Full screen">
                  <Maximize2 />
                </button>
              </Tip>
            </div>
            {a.viewer_count !== undefined && (
              <>
                <span className="vbar-sep" />
                <SeenBy id={a.id} count={a.viewer_count} />
              </>
            )}
            {others.length > 0 && !bridge.claims.has("people") && (
              <>
                <span className="vbar-sep" />
                <Facepile people={others} open={peopleOpen} onToggle={() => setPeopleOpen((o) => !o)} />
              </>
            )}
            {anon ? (
              <>
                <span className="vbar-sep" />
                <Link to={signIn} className="btn btn-primary btn-sm">
                  <LogIn /> Sign in
                </Link>
              </>
            ) : (
              !bridge.claims.has("share") && (
                <>
                  <span className="vbar-sep" />
                  <button className="btn btn-secondary btn-sm" onClick={() => setShareOpen(true)}>
                    <Share2 /> Share
                  </button>
                </>
              )
            )}
            <Menu
              align="end"
              width={232}
              trigger={(p) => (
                <button {...p} className="btn btn-ghost btn-icon btn-sm" aria-label="More">
                  <Ellipsis />
                </button>
              )}
            >
              {bridge.claims.has("share") && !anon && (
                <MenuItem icon={<Share2 />} onSelect={() => setShareOpen(true)}>
                  Share…
                </MenuItem>
              )}
              {following !== null && (
                <MenuItem
                  icon={following ? <BellOff /> : <Bell />}
                  onSelect={async () => {
                    try {
                      const r = await api.follow(a.id, !following);
                      setFollowing(r.following);
                      toast.success(r.following ? "You'll be notified of new comments and versions" : "You won't be notified about this artifact");
                    } catch (e) {
                      toast.error(errorMessage(e));
                    }
                  }}
                >
                  {following ? "Unfollow" : "Follow"}
                </MenuItem>
              )}
              {!anon && (
                <MenuItem icon={a.is_template ? <LayoutTemplate /> : <GitFork />} onSelect={() => actions.fork(a)}>
                  {a.is_template ? "Use this template" : "Duplicate"}
                </MenuItem>
              )}
              <MenuItem icon={<Download />} onSelect={() => window.location.assign(api.downloadUrl(a.id, pinned))}>
                Download .zip
              </MenuItem>
              <MenuItem icon={<FileDown />} disabled={!url || exporting} onSelect={() => exportPage("pdf")}>
                Download as PDF…
              </MenuItem>
              <MenuItem icon={<ImageDown />} disabled={!url || exporting} onSelect={() => exportPage("png")}>
                Download as PNG
              </MenuItem>
              <MenuItem icon={<ExternalLink />} disabled={!url} onSelect={() => url && window.open(url, "_blank", "noopener")}>
                Open in new tab
              </MenuItem>
              <MenuItem
                icon={<Copy />}
                onSelect={async () => {
                  await copyText(a.url || `${location.origin}/a/${a.id}`);
                  toast.success("Link copied");
                }}
              >
                Copy link
              </MenuItem>
              {a.visibility !== "private" && (
                <MenuItem
                  icon={<CodeXml />}
                  onSelect={async () => {
                    await copyText(`<iframe src="${instance.public_url}/embed/${a.id}" width="100%" height="600" style="border:0;border-radius:12px" allow="clipboard-write; fullscreen"></iframe>`);
                    toast.success("Embed code copied");
                  }}
                >
                  Copy embed code
                </MenuItem>
              )}
              {canEdit && (
                <>
                  <MenuSeparator />
                  <MenuItem icon={<LayoutTemplate />} onSelect={() => update({ is_template: !a.is_template })}>
                    {a.is_template ? "Stop offering as template" : "Offer as template"}
                  </MenuItem>
                </>
              )}
              {a.role === "owner" && (
                <>
                  <MenuSeparator />
                  <MenuItem icon={<Boxes />} onSelect={() => setMoveOpen(true)}>
                    {a.space ? "Move to another space…" : "Move to space…"}
                  </MenuItem>
                  <MenuItem icon={<Trash />} danger onSelect={() => actions.trash(a)}>
                    Move to trash
                  </MenuItem>
                </>
              )}
            </Menu>
          </div>
        )}
      </header>
      )}

      <div className="vbody">
        <Stage
          ref={stage}
          url={edit ? edit.url : url && draft && draftRev ? `${url}?draft=${draftRev}` : url}
          edit={stageEdit}
          canvas={a && isCanvas ? { artifactId: a.id, version: viewing } : undefined}
          theme={theme}
          onPick={(anchor) => {
            setPicked(anchor);
            setPicking(false);
            setPanel("comments");
          }}
          onPickCancel={() => setPicking(false)}
          host={bridge.host}
          onRequest={bridge.onRequest}
        >
          {peopleOpen && <PeoplePopover people={others} low={bridge.claims.has("people")} onClose={() => setPeopleOpen(false)} />}
          {bridge.voice.mode !== "idle" && (
            <div className="stage-hint voice-pill" role="status">
              {bridge.voice.mode === "listening" ? <Mic /> : <Volume2 />}
              {{ listening: "Listening…", speaking: "Reading aloud", paused: "Paused" }[bridge.voice.mode]}
              {bridge.voice.mode !== "listening" && (
                <button className="btn btn-sm stage-hint-btn" onClick={bridge.voice.mode === "paused" ? bridge.voice.resume : bridge.voice.pause}>
                  {bridge.voice.mode === "paused" ? "Resume" : "Pause"}
                </button>
              )}
              <button className="btn btn-sm stage-hint-btn" onClick={bridge.voice.stop}>
                Stop <span className="kbd">esc</span>
              </button>
            </div>
          )}
          {exporting && (
            <div className="stage-hint export-pill" role="status">
              <span className="spinner" /> Exporting PNG…
            </div>
          )}
          {picking && (
            <div className="stage-hint">
              <Crosshair /> Click anything on the page to pin your comment
              <button className="btn btn-sm stage-hint-btn" onClick={stopPick}>
                Cancel <span className="kbd">esc</span>
              </button>
            </div>
          )}
          {a?.deleted_at && (
            <div className="stage-banner">
              <Trash /> This artifact is in the trash.
              <button
                className="btn btn-sm btn-dark"
                onClick={() =>
                  api
                    .restore(a.id)
                    .then(() => (load(), toast.success("Restored")))
                    .catch((e) => toast.error(errorMessage(e)))
                }
              >
                <RotateCcw /> Restore
              </button>
            </div>
          )}
          {a && isOld && (
            <div className="stage-banner">
              <RotateCcwClock /> Viewing v{pinned} — an older version.
              {canEdit && (
                <button
                  className="btn btn-sm btn-secondary"
                  onClick={async () => {
                    try {
                      const r = await api.restoreVersion(a.id, pinned!);
                      toast.success(`Restored as v${r.version.number}`);
                      onPublished(r.artifact);
                    } catch (e) {
                      toast.error(errorMessage(e));
                    }
                  }}
                >
                  Restore this version
                </button>
              )}
              <Link to={`/a/${a.id}`} className="btn btn-sm btn-dark">
                Back to latest
              </Link>
            </div>
          )}
        </Stage>

        {edit?.review ? (
          <EditReview
            ops={edit.ops}
            load={loadSources}
            saving={edit.saving}
            stale={stale}
            onSave={saveEdit}
            onBack={() => setEdit((x) => (x && !x.saving ? { ...x, review: false } : x))}
            onHighlight={(op) => stage.current?.postEdit("edit:highlight", { file: op.file, start: op.start, end: op.end })}
          />
        ) : panelOpen && a && (
          <aside className="vpanel" aria-label={panel ?? ""}>
            <div className="vpanel-head">
              <h2>{{ comments: "Comments", history: "History", code: "Code", data: "Stored data", info: "Details" }[panel!]}</h2>
              <button className="btn btn-ghost btn-icon btn-sm" onClick={() => setPanel(null)} aria-label="Close panel">
                <X />
              </button>
            </div>
            {panel === "comments" && (
              <CommentsPanel
                artifact={a}
                viewing={viewing}
                tick={ticks.comments}
                picking={picking}
                picked={picked}
                onPick={() => (picking ? stopPick() : startPick())}
                onClearPick={() => setPicked(null)}
                onHighlight={(anchor) => stage.current?.post("highlight", { anchor })}
                onCount={(count) => setA((cur) => (cur && cur.comment_count !== count ? { ...cur, comment_count: count } : cur))}
              />
            )}
            {panel === "history" && (
              <HistoryPanel
                artifact={a}
                viewing={viewing}
                tick={ticks.versions}
                canEdit={canEdit}
                onSelect={(num) => nav(num === latest ? `/a/${a.id}` : `/a/${a.id}/v/${num}`)}
                onRestored={onPublished}
              />
            )}
            {panel === "code" && (
              <Suspense fallback={<div className="vpanel-loading"><span className="spinner" /></div>}>
                <CodePanel artifact={a} viewing={viewing} isOld={isOld} canEdit={canEdit} onPublished={onPublished} onDraft={onDraft} />
              </Suspense>
            )}
            {panel === "data" && !anon && <DataPanel artifact={a} tick={ticks.data} />}
            {panel === "info" && <InfoPanel artifact={a} canEdit={canEdit} onUpdate={update} onMove={a.role === "owner" ? () => setMoveOpen(true) : undefined} />}
          </aside>
        )}
      </div>

      {!anon && (
        <ShareDialog artifact={a} open={shareOpen} onClose={() => setShareOpen(false)} onChange={(x) => setA((cur) => (cur ? { ...cur, ...x } : cur))} />
      )}
      {moveOpen && a && <MoveToSpaceDialog artifact={a} onClose={() => setMoveOpen(false)} onMoved={(x) => setA((cur) => (cur ? { ...cur, ...x, space: x.space } : cur))} />}
      <EmojiPicker anchor={emojiAnchor} onClose={() => setEmojiAnchor(null)} onPick={(icon) => update({ icon })} />
    </div>
  );
}

function EditBar(p: {
  count: number;
  ready: boolean;
  saving: boolean;
  stale: boolean;
  review: boolean;
  onUndo: () => void;
  onCancel: () => void;
  onDone: () => void;
  onCount: () => void;
  onReload: () => void;
}) {
  return (
    <header className="vbar editbar" role="toolbar" aria-label="Visual editing">
      <div className="editbar-left">
        <span className="editbar-mark">
          <Pencil />
        </span>
        <b>Editing</b>
        <span className="faint">·</span>
        <span className="editbar-count" aria-live="polite">
          {!p.ready ? (
            "Loading the editor…"
          ) : p.count ? (
            <button type="button" className="editbar-count-btn" aria-haspopup="dialog" aria-expanded={p.review} title="Review the changes" onClick={p.onCount} disabled={p.saving}>
              {p.count} {p.count === 1 ? "change" : "changes"}
            </button>
          ) : (
            "No changes yet"
          )}
        </span>
        {p.stale ? (
          <span className="editbar-stale" role="alert">
            <TriangleAlert /> A newer version was published: these changes can’t be saved.
            <button className="btn btn-sm btn-secondary" onClick={p.onReload}>
              Reload
            </button>
          </span>
        ) : (
          <span className="editbar-help">Double-click a text to edit it · drag a block by its handle to move it</span>
        )}
      </div>
      <div className="editbar-right">
        <Tip label="Undo" shortcut={`${modKey}Z`}>
          <button className="btn btn-ghost btn-icon btn-sm" onClick={p.onUndo} disabled={!p.count || p.saving} aria-label="Undo">
            <Undo2 />
          </button>
        </Tip>
        <button className="btn btn-secondary btn-sm" onClick={p.onCancel} disabled={p.saving}>
          Cancel
        </button>
        <button className="btn btn-primary btn-sm" onClick={p.onDone} disabled={!p.ready || p.saving || p.stale}>
          {p.saving ? <span className="spinner" /> : <Check />} Done
        </button>
      </div>
    </header>
  );
}

function TitleInput({ value, editable, onSave }: { value: string; editable: boolean; onSave: (v: string) => void }) {
  const [v, setV] = useState(value);
  useEffect(() => setV(value), [value]);
  if (!editable) return <h1 className="vtitle truncate">{value || "Untitled"}</h1>;
  const commit = () => {
    const t = v.trim();
    if (!t) return setV(value);
    if (t !== value) onSave(t);
  };
  return (
    <span className="vtitle-wrap" data-value={v || " "}>
    <input
      className="vtitle vtitle-input"
      value={v}
      size={1}
      onChange={(e) => setV(e.target.value)}
      onBlur={commit}
      onKeyDown={(e) => {
        if (e.key === "Enter") (e.target as HTMLInputElement).blur();
        if (e.key === "Escape") {
          setV(value);
          (e.target as HTMLInputElement).blur();
        }
      }}
      aria-label="Title"
    />
    </span>
  );
}
