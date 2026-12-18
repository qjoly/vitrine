import { useEffect, useMemo, useState } from "react";
import { Link as RouterLink } from "react-router";
import { Boxes, Check, Code, Copy, Link, Users, X } from "lucide-react";
import { api, errorMessage, type Artifact, type Share, type Visibility } from "../api";
import { copyText } from "../lib/clipboard";
import { useInstance } from "../lib/instance";
import { useToast } from "../lib/toast";
import { Avatar } from "./Avatar";
import { VISIBILITY } from "./ArtifactBits";
import { Modal } from "./Modal";
import { PrincipalPicker, type Suggestion } from "./PrincipalPicker";

const SHARE_ROLES = [
  { value: "viewer" as const, label: "Can view" },
  { value: "editor" as const, label: "Can edit" },
];

export function ShareDialog({ artifact, open, onClose, onChange }: { artifact: Artifact | null; open: boolean; onClose: () => void; onChange?: (a: Artifact) => void }) {
  const { instance } = useInstance();
  const toast = useToast();
  const [vis, setVis] = useState<Visibility>("private");
  const [shares, setShares] = useState<Share[] | null>(null);
  const [role, setRole] = useState<"viewer" | "editor">("viewer");
  const [showEmbed, setShowEmbed] = useState(false);
  const [copied, setCopied] = useState<"link" | "embed" | null>(null);
  const canManage = artifact?.role === "owner" || artifact?.role === "editor";

  useEffect(() => {
    if (!open || !artifact) return;
    setVis(artifact.visibility);
    setShares(null);
    setShowEmbed(false);
    api.shares(artifact.id).then(setShares).catch(() => setShares([]));
  }, [open, artifact]);

  const taken = useMemo(() => new Set((shares ?? []).map((s) => `${s.type}:${s.principal.toLowerCase()}`)), [shares]);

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
      return true;
    } catch (e) {
      toast.error(errorMessage(e));
      return false;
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

        {canManage && <PrincipalPicker roles={SHARE_ROLES} role={role} onRole={setRole} taken={taken} exclude={[artifact.owner.id]} onAdd={add} />}

        {artifact.space && (
          <p className="share-space faint">
            <Boxes /> In the space{" "}
            <RouterLink to={`/s/${artifact.space.id}`} className="link" onClick={onClose}>
              {artifact.space.name}
            </RouterLink>
            : its members can open it too.
          </p>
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

