import { useEffect, useMemo, useState, type FormEvent } from "react";
import { Boxes, Check, Users, Webhook as WebhookIcon, X } from "lucide-react";
import { api, errorMessage, type Artifact, type Space, type SpaceMember, type SpaceRole, type SpaceWebhook } from "../api";
import { useUser } from "../lib/auth";
import { useToast } from "../lib/toast";
import { Avatar } from "./Avatar";
import { EmojiPicker } from "./EmojiPicker";
import { Modal } from "./Modal";
import { PrincipalPicker, type Suggestion } from "./PrincipalPicker";
import { WebhookForm } from "./WebhookForm";

const SPACE_ROLES: { value: SpaceRole; label: string }[] = [
  { value: "viewer", label: "Can view" },
  { value: "editor", label: "Can edit" },
  { value: "manager", label: "Manager" },
];

// SpaceFormDialog creates a space, or edits one when given.
export function SpaceFormDialog({ space, onClose, onSaved }: { space?: Space; onClose: () => void; onSaved: (s: Space) => void }) {
  const toast = useToast();
  const [name, setName] = useState(space?.name ?? "");
  const [description, setDescription] = useState(space?.description ?? "");
  const [icon, setIcon] = useState(space?.icon ?? "");
  const [picker, setPicker] = useState<{ x: number; y: number; w: number; h: number } | null>(null);
  const [busy, setBusy] = useState(false);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const body = { name: name.trim(), description: description.trim(), icon };
      onSaved(space ? await api.updateSpace(space.id, body) : await api.createSpace(body));
    } catch (err) {
      toast.error(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      icon={<Boxes />}
      title={space ? "Edit space" : "New space"}
      description={space ? undefined : "A shared place for a team's artifacts. Members get access to everything in it."}
      footer={
        <>
          <button className="btn btn-secondary" onClick={onClose}>
            Cancel
          </button>
          <button className="btn btn-primary" form="spaceform" disabled={busy || !name.trim()}>
            {space ? "Save" : "Create space"}
          </button>
        </>
      }
    >
      <form id="spaceform" className="modal-body stack" onSubmit={save}>
        <div className="field">
          <label htmlFor="sname">Name</label>
          <div className="row" style={{ gap: 8 }}>
            <button
              type="button"
              className="btn btn-secondary btn-icon"
              aria-label="Choose an icon"
              onClick={(e) => {
                const r = e.currentTarget.getBoundingClientRect();
                setPicker({ x: r.left, y: r.top, w: r.width, h: r.height });
              }}
            >
              {icon || <Boxes />}
            </button>
            <input id="sname" className="input" value={name} maxLength={100} onChange={(e) => setName(e.target.value)} required autoFocus />
          </div>
        </div>
        <div className="field">
          <label htmlFor="sdesc">Description</label>
          <textarea id="sdesc" className="textarea" value={description} maxLength={2000} onChange={(e) => setDescription(e.target.value)} placeholder="What is this space for?" />
        </div>
      </form>
      <EmojiPicker anchor={picker} onClose={() => setPicker(null)} onPick={(x) => setIcon(x)} />
    </Modal>
  );
}

// SpaceMembersDialog lists a space's members; managers add, change and remove them.
export function SpaceMembersDialog({ space, onClose, onChange }: { space: Space; onClose: () => void; onChange: (s: Space) => void }) {
  const toast = useToast();
  const me = useUser();
  const [role, setRole] = useState<SpaceRole>("viewer");
  const members = useMemo(() => space.members ?? [], [space.members]);
  const taken = useMemo(() => new Set(members.map((m) => `${m.type}:${m.principal.toLowerCase()}`)), [members]);
  const manage = space.can_manage;

  const refresh = async () => onChange(await api.space(space.id));

  const add = async (s: Suggestion) => {
    try {
      await api.putSpaceMember(space.id, s.type === "user" ? { type: "user", principal: s.user.email, role } : { type: "group", principal: s.name, role });
      await refresh();
      return true;
    } catch (e) {
      toast.error(errorMessage(e));
      return false;
    }
  };

  const principalOf = (m: SpaceMember) => (m.type === "user" ? (m.user?.email ?? m.principal) : m.principal);

  const changeRole = async (m: SpaceMember, r: SpaceRole) => {
    try {
      await api.putSpaceMember(space.id, { type: m.type, principal: principalOf(m), role: r });
      await refresh();
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  const remove = async (m: SpaceMember) => {
    try {
      await api.removeSpaceMember(space.id, m.type, m.user?.id ?? m.principal);
      await refresh();
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      size="lg"
      title={<>Members of “{space.name}”</>}
      description="Members can open every artifact in this space. Editors and managers can edit them; managers also manage members."
      footer={
        <button className="btn btn-primary" onClick={onClose}>
          Done
        </button>
      }
    >
      <div className="modal-body share">
        {manage && <PrincipalPicker roles={SPACE_ROLES} role={role} onRole={setRole} taken={taken} onAdd={add} />}
        <div className="share-list">
          {members.map((m) => (
            <div className="share-item" key={`${m.type}:${m.principal}`}>
              {m.type === "user" ? (
                <Avatar user={m.user ?? { id: m.principal, name: m.principal, email: m.principal, avatar_url: "" }} size={30} />
              ) : (
                <span className="group-avatar lg">
                  <Users />
                </span>
              )}
              <span className="share-who">
                <span>
                  {m.type === "user" ? m.user?.name || m.user?.email || m.principal : m.principal}
                  {m.user?.id === me.id && <span className="faint"> (you)</span>}
                </span>
                <span className="faint">{m.type === "user" ? m.user?.email : "Group"}</span>
              </span>
              {manage ? (
                <>
                  <select className="select share-role" value={m.role} onChange={(e) => changeRole(m, e.target.value as SpaceRole)} aria-label="Role">
                    {SPACE_ROLES.map((r) => (
                      <option key={r.value} value={r.value}>
                        {r.label}
                      </option>
                    ))}
                  </select>
                  <button className="btn btn-ghost btn-icon btn-sm" onClick={() => remove(m)} aria-label="Remove member">
                    <X />
                  </button>
                </>
              ) : (
                <span className="share-owner">{SPACE_ROLES.find((r) => r.value === m.role)?.label}</span>
              )}
            </div>
          ))}
        </div>
      </div>
    </Modal>
  );
}

// MoveToSpaceDialog puts an artifact in one of the caller's spaces, or takes it out.
export function MoveToSpaceDialog({ artifact, onClose, onMoved }: { artifact: Artifact; onClose: () => void; onMoved: (a: Artifact) => void }) {
  const toast = useToast();
  const [spaces, setSpaces] = useState<Space[] | null>(null);
  const [pick, setPick] = useState<string>(artifact.space?.id ?? "");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api
      .spaces()
      .then((l) => setSpaces(l.filter((s) => s.role === "editor" || s.role === "manager" || s.can_manage || s.id === artifact.space?.id)))
      .catch(() => setSpaces([]));
  }, [artifact.space?.id]);

  const move = async () => {
    setBusy(true);
    try {
      const a = await api.moveToSpace(artifact.id, pick || null);
      onMoved(a);
      toast.success(a.space ? `Moved to “${a.space.name}”` : "Moved out of the space");
      onClose();
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const options = [{ id: "", name: "No space", hint: "Only the owner and the people it is shared with", icon: "" }, ...(spaces ?? []).map((s) => ({ id: s.id, name: s.name, hint: s.description, icon: s.icon }))];

  return (
    <Modal
      open
      onClose={onClose}
      icon={<Boxes />}
      title={<>Move “{artifact.title}”</>}
      description="Members of a space can open everything in it. Its access and shares stay as they are."
      footer={
        <>
          <button className="btn btn-secondary" onClick={onClose}>
            Cancel
          </button>
          <button className="btn btn-primary" onClick={move} disabled={busy || pick === (artifact.space?.id ?? "")}>
            Move
          </button>
        </>
      }
    >
      <div className="modal-body space-pick" role="radiogroup">
        {spaces === null && <div className="skeleton" style={{ height: 42 }} />}
        {spaces !== null &&
          options.map((o) => (
            <button key={o.id || "none"} className="space-pick-opt" role="radio" aria-checked={pick === o.id} onClick={() => setPick(o.id)}>
              <span className="space-icon">{o.icon || <Boxes />}</span>
              <span className="share-who">
                <span>{o.name}</span>
                {o.hint && <span className="faint truncate">{o.hint}</span>}
              </span>
              {pick === o.id && <Check className="space-pick-check" />}
            </button>
          ))}
        {spaces?.length === 0 && <p className="faint">You can edit no space yet. Create one from the sidebar.</p>}
      </div>
    </Modal>
  );
}

// SpaceWebhookDialog lets a space's managers send every version, comment and reply of its pages to one URL.
export function SpaceWebhookDialog({ space, onClose }: { space: Space; onClose: () => void }) {
  const toast = useToast();
  const [hook, setHook] = useState<SpaceWebhook | null>(null);

  useEffect(() => {
    api
      .spaceWebhook(space.id)
      .then(setHook)
      .catch((e) => {
        toast.error(errorMessage(e));
        onClose();
      });
  }, [space.id]);

  return (
    <Modal
      open
      onClose={onClose}
      icon={<WebhookIcon />}
      title="Space webhook"
      description="Posts every new version, comment and reply on this space's pages, whoever acted, and when a page goes to the trash or leaves the space."
      footer={
        <button className="btn btn-secondary" onClick={onClose}>
          Close
        </button>
      }
    >
      <div className="modal-body">
        {hook && !hook.available && <p className="muted">Webhooks are not available on this instance.</p>}
        {hook?.available && (
          <WebhookForm
            saved={hook.webhook}
            save={async (url, format) => setHook(await api.saveSpaceWebhook(space.id, { url, format }))}
            test={async () => {
              const status = await api.testSpaceWebhook(space.id);
              setHook(await api.spaceWebhook(space.id));
              return status;
            }}
          />
        )}
      </div>
    </Modal>
  );
}
