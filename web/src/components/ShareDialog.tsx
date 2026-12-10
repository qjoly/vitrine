import { useEffect, useMemo, useRef, useState } from "react";
import { Check, Code, Copy, Link, Users, X } from "lucide-react";
import { api, errorMessage, type Artifact, type Share, type UserRef, type Visibility } from "../api";
import { copyText } from "../lib/clipboard";
import { useDebounced } from "../lib/hooks";
import { useInstance } from "../lib/instance";
import { useToast } from "../lib/toast";
import { Avatar } from "./Avatar";
import { VISIBILITY } from "./ArtifactBits";
import { Modal } from "./Modal";

type Suggestion = { type: "user"; user: UserRef } | { type: "group"; name: string };

export function ShareDialog({ artifact, open, onClose, onChange }: { artifact: Artifact | null; open: boolean; onClose: () => void; onChange?: (a: Artifact) => void }) {
  const { instance } = useInstance();
  const toast = useToast();
  const [vis, setVis] = useState<Visibility>("private");
  const [shares, setShares] = useState<Share[] | null>(null);
  const [groups, setGroups] = useState<string[]>([]);
  const [q, setQ] = useState("");
  const [role, setRole] = useState<"viewer" | "editor">("viewer");
  const [users, setUsers] = useState<UserRef[]>([]);
  const [focus, setFocus] = useState(0);
  const [showEmbed, setShowEmbed] = useState(false);
  const [copied, setCopied] = useState<"link" | "embed" | null>(null);
  const dq = useDebounced(q, 180);
  const inputRef = useRef<HTMLInputElement>(null);
  const canManage = artifact?.role === "owner" || artifact?.role === "editor";

  useEffect(() => {
    if (!open || !artifact) return;
    setVis(artifact.visibility);
    setShares(null);
    setQ("");
    setShowEmbed(false);
    api.shares(artifact.id).then(setShares).catch(() => setShares([]));
    api.groups().then(setGroups).catch(() => setGroups([]));
  }, [open, artifact]);

  useEffect(() => {
    if (!dq.trim()) return setUsers([]);
    let alive = true;
    api
      .searchUsers(dq.trim())
      .then((u) => alive && setUsers(u))
      .catch(() => alive && setUsers([]));
    return () => {
      alive = false;
    };
  }, [dq]);

  const suggestions: Suggestion[] = useMemo(() => {
    if (!q.trim()) return [];
    const taken = new Set((shares ?? []).map((s) => `${s.type}:${s.principal.toLowerCase()}`));
    const ql = q.trim().toLowerCase();
    const u: Suggestion[] = users
      .filter((x) => x.id !== artifact?.owner.id && !taken.has(`user:${x.email.toLowerCase()}`) && !taken.has(`user:${x.id}`))
      .slice(0, 6)
      .map((user) => ({ type: "user", user }));
    const g: Suggestion[] = groups
      .filter((n) => n.toLowerCase().includes(ql) && !taken.has(`group:${n.toLowerCase()}`))
      .slice(0, 4)
      .map((name) => ({ type: "group", name }));
    return [...u, ...g];
  }, [q, users, groups, shares, artifact]);

  useEffect(() => setFocus(0), [suggestions.length]);

  if (!artifact) return null;
  const link = artifact.url || `${instance.public_url}/a/${artifact.id}`;
  const embed = `<iframe src="${instance.public_url}/embed/${artifact.id}" width="100%" height="600" style="border:0;border-radius:12px" allow="clipboard-write; fullscreen"></iframe>`;

  const setVisibility = async (v: Visibility) => {
    const prev = vis;
    setVis(v);
    try {
      const a = await api.update(artifact.id, { visibility: v });
      onChange?.(a);
    } catch (e) {
      setVis(prev);
      toast.error(errorMessage(e));
    }
  };

  const add = async (s: Suggestion) => {
    const body = s.type === "user" ? { type: "user" as const, principal: s.user.email, role } : { type: "group" as const, principal: s.name, role };
    try {
      const created = await api.addShare(artifact.id, body);
      setShares((l) => [...(l ?? []).filter((x) => !(x.type === created.type && x.principal === created.principal)), created]);
      setQ("");
      inputRef.current?.focus();
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  const changeRole = async (s: Share, r: "viewer" | "editor") => {
    try {
      const principal = s.type === "user" ? (s.user?.email ?? s.principal) : s.principal;
      const updated = await api.addShare(artifact.id, { type: s.type, principal, role: r });
      setShares((l) => (l ?? []).map((x) => (x.type === s.type && x.principal === s.principal ? updated : x)));
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  const remove = async (s: Share) => {
    try {
      await api.removeShare(artifact.id, s.type, s.principal);
      setShares((l) => (l ?? []).filter((x) => !(x.type === s.type && x.principal === s.principal)));
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  const copy = async (what: "link" | "embed") => {
    await copyText(what === "link" ? link : embed);
    setCopied(what);
    setTimeout(() => setCopied(null), 1600);
  };

  const options: Visibility[] = instance.allow_public || vis === "public" ? ["private", "org", "public"] : ["private", "org"];

  return (
    <Modal
      open={open}
      onClose={onClose}
      size="lg"
      title={<>Share “{artifact.title}”</>}
      description="Choose who can open this artifact. Editors can publish new versions."
      footer={
        <>
          {(vis === "org" || vis === "public") && (
            <button className="btn btn-ghost" onClick={() => setShowEmbed((s) => !s)} data-active={showEmbed}>
              <Code /> Embed
            </button>
          )}
          <div className="spacer" />
          <button className="btn btn-secondary" onClick={() => copy("link")}>
            {copied === "link" ? <Check /> : <Link />} {copied === "link" ? "Copied" : "Copy link"}
          </button>
          <button className="btn btn-primary" onClick={onClose}>
            Done
          </button>
        </>
      }
    >
      <div className="modal-body share">
        <div className="share-vis">
          {options.map((v) => {
            const V = VISIBILITY[v];
            return (
              <button key={v} className="share-vis-opt" aria-pressed={vis === v} disabled={!canManage} onClick={() => vis !== v && setVisibility(v)}>
                <span className="share-vis-icon">
                  <V.icon />
                </span>
                <span className="share-vis-label">{V.label}</span>
                <span className="share-vis-hint">{v === "org" ? `Everyone at ${instance.name || "your organization"}` : V.hint}</span>
              </button>
            );
          })}
        </div>

        {canManage && (
          <div className="share-add">
            <div className="share-input">
              <Users />
              <input
                ref={inputRef}
                className="input"
                placeholder="Add people by name or email, or a group…"
                value={q}
                onChange={(e) => setQ(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "ArrowDown") {
                    e.preventDefault();
                    setFocus((f) => Math.min(f + 1, suggestions.length - 1));
                  } else if (e.key === "ArrowUp") {
                    e.preventDefault();
                    setFocus((f) => Math.max(f - 1, 0));
                  } else if (e.key === "Enter" && suggestions[focus]) {
                    e.preventDefault();
                    add(suggestions[focus]);
                  }
                }}
              />
              <select className="select share-role" value={role} onChange={(e) => setRole(e.target.value as "viewer" | "editor")} aria-label="Role">
                <option value="viewer">Can view</option>
                <option value="editor">Can edit</option>
              </select>
              {suggestions.length > 0 && (
                <div className="share-suggest" role="listbox">
                  {suggestions.map((s, i) => (
                    <button
                      key={s.type === "user" ? s.user.id : `g:${s.name}`}
                      className="share-suggest-item"
                      data-focus={i === focus}
                      onMouseEnter={() => setFocus(i)}
                      onClick={() => add(s)}
                      role="option"
                      aria-selected={i === focus}
                    >
                      {s.type === "user" ? (
                        <>
                          <Avatar user={s.user} size={24} />
                          <span className="share-who">
                            <span>{s.user.name || s.user.email}</span>
                            <span className="faint">{s.user.email}</span>
                          </span>
                        </>
                      ) : (
                        <>
                          <span className="group-avatar">
                            <Users />
                          </span>
                          <span className="share-who">
                            <span>{s.name}</span>
                            <span className="faint">Group</span>
                          </span>
                        </>
                      )}
                    </button>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}

        <div className="share-list">
          <div className="share-item">
            <Avatar user={artifact.owner} size={30} />
            <span className="share-who">
              <span>{artifact.owner.name || artifact.owner.email}</span>
              <span className="faint">{artifact.owner.email}</span>
            </span>
            <span className="share-owner">Owner</span>
          </div>
          {shares === null && <div className="skeleton" style={{ height: 42, margin: "4px 0" }} />}
          {shares?.map((s) => (
            <div className="share-item" key={`${s.type}:${s.principal}`}>
              {s.type === "user" ? (
                <Avatar user={s.user ?? { id: s.principal, name: s.principal, email: s.principal, avatar_url: "" }} size={30} />
              ) : (
                <span className="group-avatar lg">
                  <Users />
                </span>
              )}
              <span className="share-who">
                <span>{s.type === "user" ? s.user?.name || s.user?.email || s.principal : s.principal}</span>
                <span className="faint">{s.type === "user" ? s.user?.email : "Group"}</span>
              </span>
              {canManage ? (
                <>
                  <select className="select share-role" value={s.role} onChange={(e) => changeRole(s, e.target.value as "viewer" | "editor")} aria-label="Role">
                    <option value="viewer">Can view</option>
                    <option value="editor">Can edit</option>
                  </select>
                  <button className="btn btn-ghost btn-icon btn-sm" onClick={() => remove(s)} aria-label="Remove access">
                    <X />
                  </button>
                </>
              ) : (
                <span className="share-owner">{s.role === "editor" ? "Can edit" : "Can view"}</span>
              )}
            </div>
          ))}
        </div>

        {showEmbed && (
          <div className="share-embed">
            <div className="label">Embed code</div>
            <div className="codeblock">
              <pre>{embed}</pre>
              <button className="btn btn-ghost btn-icon btn-sm" onClick={() => copy("embed")} aria-label="Copy embed code">
                {copied === "embed" ? <Check /> : <Copy />}
              </button>
            </div>
            {vis === "org" && <p className="hint faint">Viewers must be signed in to {instance.name || "Vitrine"} to see it.</p>}
          </div>
        )}
      </div>
    </Modal>
  );
}

