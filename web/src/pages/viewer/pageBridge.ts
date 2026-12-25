import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ApiError, api, errorMessage, type Anchor, type ArtifactDetail, type User } from "../../api";
import { confirm } from "../../components/Confirm";
import { initials } from "../../lib/format";
import { colorFor } from "../../lib/hash";
import { peopleLabel, type Viewer } from "./People";
import { useDownloads } from "./downloads";
import type { StageHandle } from "./Stage";
import { useVoice } from "./voice";

export type PageRequest = { type: string; [k: string]: unknown };
export type PageError = { code: string; message: string };
export type Reply = (value?: unknown, error?: PageError) => void;

type Control = "share" | "comment" | "people";
const CONTROLS: Control[] = ["share", "comment", "people"];
const MAX_WRITES_PER_MINUTE = 20;
const invalid: PageError = { code: "invalid", message: "Text must be 1 to 4096 bytes and the anchor must come from anchorFor()" };

type Options = {
  people: Viewer[];
  peopleOpen: boolean;
  setPeopleOpen: (open: boolean) => void;
  artifact: ArtifactDetail | null;
  viewing: number;
  user: User | null;
  url: string | null;
  stage: React.RefObject<StageHandle | null>;
  shareOpen: boolean;
  panel: string | null;
  picking: boolean;
  openShare: () => void;
  openComments: (anchor?: Anchor) => void;
  closeComments: () => void;
};

function toAnchor(x: unknown): Anchor | null {
  if (!x || typeof x !== "object") return null;
  const o = x as Record<string, unknown>;
  if (typeof o.selector !== "string" || !o.selector) return null;
  const unit = (v: unknown) => (typeof v === "number" && Number.isFinite(v) ? Math.min(1, Math.max(0, v)) : 0.5);
  const file = typeof o.file === "string" && o.file ? o.file.slice(0, 1024) : undefined;
  return { selector: o.selector.slice(0, 1000), text: typeof o.text === "string" ? o.text.slice(0, 500) : "", file, x: unit(o.x), y: unit(o.y) };
}

const validText = (t: string) => t.trim() !== "" && new TextEncoder().encode(t).length <= 4096;

function pageError(e: unknown): PageError {
  if (!(e instanceof ApiError)) return { code: "upstream_error", message: errorMessage(e) };
  const code = { 400: "invalid", 401: "forbidden", 403: "forbidden", 404: "not_found", 429: "rate_limited" }[e.status] ?? "upstream_error";
  return { code, message: e.message };
}

// usePageBridge answers what the artifact page asks the viewer: comments as the viewer, and its Share/Comment controls.
export function usePageBridge(o: Options) {
  const [claims, setClaims] = useState<Set<Control>>(() => new Set());
  const [watches, setWatches] = useState(0);
  const writes = useRef<number[]>([]);
  const consent = useRef<Promise<boolean> | null>(null);
  const cur = useRef(o);
  cur.current = o;

  // A new page or version starts with the viewer's own controls, and asks for consent again if it was refused.
  useEffect(() => {
    setClaims(new Set());
    setWatches(0);
    consent.current = null;
  }, [o.url]);

  const voice = useVoice({ stage: o.stage, artifact: o.artifact, user: o.user, url: o.url });
  const save = useDownloads(o.artifact);
  const readOnly = !!o.artifact?.read_only;
  // Anonymous visitors get no downloads, as outsiders on claude.ai.
  const host = useMemo(
    () => ({ comments: !!o.user && !readOnly, ui: true, downloads: !!o.user, ...voice.host }),
    [o.user, readOnly, voice.host],
  );

  const allowed = useCallback((a: ArtifactDetail) => {
    const key = `vitrine:comment-consent:${a.id}`;
    if (localStorage.getItem(key) === "1") return Promise.resolve(true);
    consent.current ??= confirm({
      title: "Let this page comment as you?",
      message: `“${a.title || "This artifact"}” wants to post comments under your name. They appear in the Comments panel like any other.`,
      confirmLabel: "Allow",
    }).then((ok) => {
      if (ok) localStorage.setItem(key, "1");
      return ok;
    });
    return consent.current;
  }, []);

  const comment = useCallback(
    async (d: PageRequest, reply: Reply) => {
      const { artifact: a, user, viewing } = cur.current;
      if (!a || !user) return reply(undefined, { code: "forbidden", message: "Sign in to comment" });
      if (a.read_only) return reply(undefined, { code: "forbidden", message: "Comments are closed on this page" });
      const now = Date.now();
      writes.current = writes.current.filter((t) => now - t < 60_000);
      if (writes.current.length >= MAX_WRITES_PER_MINUTE) return reply(undefined, { code: "rate_limited", message: "Too many comments from this page" });
      const text = typeof d.text === "string" ? d.text : "";
      const thread = typeof d.threadId === "string" ? d.threadId : "";
      try {
        if (!(await allowed(a))) return reply(undefined, { code: "consent_required", message: "The viewer did not let this page comment" });
        writes.current.push(Date.now());
        switch (d.type) {
          case "comments:create": {
            const anchor = toAnchor(d.anchor);
            if (!anchor || !validText(text)) return reply(undefined, invalid);
            const c = await api.addComment(a.id, { body: text, anchor, version: viewing });
            return reply({ threadId: c.id, commentId: c.id });
          }
          case "comments:reply": {
            if (!thread || !validText(text)) return reply(undefined, invalid);
            const c = await api.addComment(a.id, { body: text, parent_id: thread });
            return reply({ commentId: c.id });
          }
          case "comments:resolve":
          case "comments:delete": {
            // The comment API checks access to the comment's own artifact: keep the page to this one.
            const threads = await api.comments(a.id, true);
            if (!threads.some((t) => t.id === thread)) return reply(undefined, { code: "not_found", message: "No such thread" });
            if (d.type === "comments:resolve") await api.updateComment(thread, { resolved: d.resolved === true });
            else await api.deleteComment(thread);
            return reply(null);
          }
        }
        reply(undefined, { code: "invalid", message: "Unknown request" });
      } catch (e) {
        reply(undefined, pageError(e));
      }
    },
    [allowed],
  );

  const onRequest = useCallback(
    (d: PageRequest, reply: Reply) => {
      if (voice.handle(d, reply)) return;
      switch (d.type) {
        case "ui:claim":
          setClaims(new Set(Array.isArray(d.claims) ? d.claims.filter((c): c is Control => CONTROLS.includes(c as Control)) : []));
          return;
        case "ui:watch":
          setWatches((n) => n + 1);
          return;
        case "ui:set": {
          const p = (d.patch ?? {}) as Record<string, unknown>;
          if (d.control === "share" && p.open === true) cur.current.openShare();
          if (d.control === "comment" && p.open === true) cur.current.openComments();
          if (d.control === "comment" && (p.open === false || p.list === false)) cur.current.closeComments();
          if (d.control === "people" && typeof p.open === "boolean") cur.current.setPeopleOpen(p.open);
          return;
        }
        case "comments:compose": {
          const anchor = toAnchor(d.anchor);
          if (!cur.current.user || !anchor) return reply({ opened: false });
          cur.current.openComments(anchor);
          return reply({ opened: true });
        }
        case "downloads:save":
          if (!cur.current.user) return reply(undefined, { code: "unavailable", message: "Sign in to save files from pages" });
          void save(d, reply);
          return;
      }
      if (d.type.startsWith("comments:")) void comment(d, reply);
    },
    [comment, save, voice.handle],
  );

  const a = o.artifact;
  const count = a?.comment_count ?? 0;
  const states = useMemo(() => {
    if (!a) return null;
    const desc = { private: "Only people it is shared with", org: "Everyone in the organization", public: "Anyone with the link" }[a.visibility];
    return {
      share: { action: "share", access: a.visibility === "private" ? undefined : a.visibility, label: "Share", description: desc, open: o.shareOpen },
      comment: {
        label: "Comment",
        description: count > 0 ? `Comment (${count})` : undefined,
        open: o.panel === "comments" || o.picking,
        mode: o.picking,
        list: o.panel === "comments",
        covers: false,
        count,
        shortcut: "c",
        disabled: o.user ? undefined : "Sign in to comment",
      },
      // Null while nobody else is here, as on claude.ai.
      people: o.people.length
        ? {
            faces: o.people.slice(0, 5).map((u) => ({
              name: u.name,
              initials: initials(u.name),
              color: colorFor(u.id),
              photo: u.avatar_url?.startsWith("https:") ? u.avatar_url : undefined,
            })),
            total: o.people.length,
            label: peopleLabel(o.people.length),
            open: o.peopleOpen,
          }
        : null,
    };
  }, [a, count, o.shareOpen, o.panel, o.picking, o.user, o.people, o.peopleOpen]);

  useEffect(() => {
    if (!watches || !states) return;
    for (const c of CONTROLS) o.stage.current?.post("ui:state", { control: c, state: states[c] });
  }, [watches, states, o.stage]);

  return { host, onRequest, claims, voice };
}
