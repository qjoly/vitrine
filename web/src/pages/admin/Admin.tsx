import { useEffect, useRef, useState } from "react";
import { NavLink, Navigate, useParams } from "react-router";
import { Activity, ChartColumn, Ellipsis, FileText, HardDrive, KeyRound, MessageSquare, Plus, Search, Settings2, ShieldCheck, Trash, UserRound, Users } from "lucide-react";
import { api, errorMessage, type AdminSettings, type AdminUser, type AuditEntry, type Stats, type UserRole } from "../../api";
import { Avatar } from "../../components/Avatar";
import { confirm } from "../../components/Confirm";
import { Switch } from "../../components/Controls";
import { Menu, MenuItem, MenuSeparator } from "../../components/Menu";
import { Modal } from "../../components/Modal";
import { useUser } from "../../lib/auth";
import { formatBytes, formatDate, formatNumber, relativeTime } from "../../lib/format";
import { useDebounced } from "../../lib/hooks";
import { applyAccent, useInstance } from "../../lib/instance";
import { useToast } from "../../lib/toast";

const TABS = [
  { id: "overview", label: "Overview", icon: ChartColumn },
  { id: "users", label: "Users", icon: Users },
  { id: "audit", label: "Audit log", icon: Activity },
  { id: "instance", label: "Instance", icon: Settings2 },
];

export default function Admin() {
  const { tab = "overview" } = useParams();
  if (!TABS.some((t) => t.id === tab)) return <Navigate to="/admin" replace />;
  return (
    <div className="page">
      <header className="page-head simple">
        <div>
          <h1 className="display page-display">Administration</h1>
          <p className="muted">Manage people, review activity and configure this workspace.</p>
        </div>
      </header>
      <nav className="tabs">
        {TABS.map(({ id, label, icon: I }) => (
          <NavLink key={id} to={id === "overview" ? "/admin" : `/admin/${id}`} end aria-current={tab === id ? "page" : undefined}>
            <I /> {label}
          </NavLink>
        ))}
      </nav>
      <div className="admin-body">
        {tab === "overview" && <Overview />}
        {tab === "users" && <UsersTab />}
        {tab === "audit" && <Audit />}
        {tab === "instance" && <Instance />}
      </div>
    </div>
  );
}

function Overview() {
  const [s, setS] = useState<Stats | null>(null);
  const [recent, setRecent] = useState<AuditEntry[] | null>(null);
  useEffect(() => {
    api.admin.stats().then(setS).catch(() => {});
    api.admin
      .audit({ limit: 8 })
      .then((p) => setRecent(p.items))
      .catch(() => setRecent([]));
  }, []);
  const cards = [
    { label: "People", value: s?.users, icon: UserRound },
    { label: "Artifacts", value: s?.artifacts, icon: FileText },
    { label: "Versions", value: s?.versions, icon: Activity },
    { label: "Comments", value: s?.comments, icon: MessageSquare },
    { label: "Storage", value: s ? formatBytes(s.storage_bytes) : undefined, icon: HardDrive },
  ];
  return (
    <div className="stack" style={{ gap: 28 }}>
      <div className="stats">
        {cards.map(({ label, value, icon: I }) => (
          <div key={label} className="stat">
            <div className="stat-label">
              <I /> {label}
            </div>
            <div className="stat-value">{value === undefined ? <span className="skeleton" style={{ display: "block", width: 60, height: 28 }} /> : typeof value === "number" ? formatNumber(value) : value}</div>
          </div>
        ))}
      </div>
      <div>
        <div className="section-head">
          <h2>Recent activity</h2>
          <NavLink to="/admin/audit" className="btn btn-ghost btn-sm">
            View all
          </NavLink>
        </div>
        <AuditTable items={recent} />
      </div>
    </div>
  );
}

function UsersTab() {
  const me = useUser();
  const toast = useToast();
  const [q, setQ] = useState("");
  const dq = useDebounced(q, 200);
  const [users, setUsers] = useState<AdminUser[] | null>(null);
  const [editing, setEditing] = useState<AdminUser | "new" | null>(null);

  const load = () =>
    api.admin
      .users(dq || undefined)
      .then(setUsers)
      .catch((e) => {
        setUsers([]);
        toast.error(errorMessage(e));
      });
  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dq]);

  const patch = async (u: AdminUser, b: Parameters<typeof api.admin.updateUser>[1]) => {
    try {
      const r = await api.admin.updateUser(u.id, b);
      setUsers((l) => (l ?? []).map((x) => (x.id === u.id ? { ...x, ...r } : x)));
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  const del = async (u: AdminUser) => {
    const ok = await confirm({
      title: `Delete ${u.name || u.email}?`,
      message: `Their ${u.artifact_count} artifact${u.artifact_count === 1 ? "" : "s"} will be deleted too. Consider disabling the account instead.`,
      confirmLabel: "Delete user",
      danger: true,
    });
    if (!ok) return;
    try {
      await api.admin.deleteUser(u.id);
      setUsers((l) => (l ?? []).filter((x) => x.id !== u.id));
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  return (
    <div className="stack">
      <div className="row">
        <div className="input-with-icon" style={{ width: 300 }}>
          <Search />
          <input className="input" placeholder="Search people…" value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        <span className="spacer" />
        <button className="btn btn-primary" onClick={() => setEditing("new")}>
          <Plus /> Add user
        </button>
      </div>
      <div className="table-wrap">
        <table className="table">
          <thead>
            <tr>
              <th>Person</th>
              <th>Role</th>
              <th>Sign-in</th>
              <th>Groups</th>
              <th>Artifacts</th>
              <th>Last active</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {!users &&
              [0, 1, 2].map((i) => (
                <tr key={i}>
                  <td colSpan={7}>
                    <div className="skeleton" style={{ height: 28 }} />
                  </td>
                </tr>
              ))}
            {users?.map((u) => (
              <tr key={u.id} className={u.disabled ? "disabled-row" : ""}>
                <td>
                  <div className="person">
                    <Avatar user={u} size={30} />
                    <span className="person-text">
                      <span>
                        {u.name || "—"} {u.id === me.id && <span className="badge">You</span>}
                      </span>
                      <span className="faint">{u.email}</span>
                    </span>
                  </div>
                </td>
                <td>
                  {u.role === "admin" ? (
                    <span className="badge badge-accent">
                      <ShieldCheck /> Admin
                    </span>
                  ) : u.role === "guest" ? (
                    <span className="badge">Guest</span>
                  ) : (
                    <span className="muted">Member</span>
                  )}
                </td>
                <td>
                  <span className="badge">{u.auth === "oidc" ? <><KeyRound /> SSO</> : "Password"}</span>
                  {u.disabled && <span className="badge badge-danger" style={{ marginLeft: 6 }}>Disabled</span>}
                </td>
                <td className="muted truncate" style={{ maxWidth: 200 }}>
                  {u.groups.length ? u.groups.join(", ") : "—"}
                </td>
                <td className="muted">{u.artifact_count}</td>
                <td className="muted">{relativeTime(u.last_login_at)}</td>
                <td style={{ textAlign: "right" }}>
                  <Menu
                    align="end"
                    trigger={(p) => (
                      <button {...p} className="btn btn-ghost btn-icon btn-sm" aria-label="User actions">
                        <Ellipsis />
                      </button>
                    )}
                  >
                    <MenuItem icon={<Settings2 />} onSelect={() => setEditing(u)}>
                      Edit…
                    </MenuItem>
                    {u.id !== me.id && (
                      <>
                        {(["member", "guest", "admin"] as const)
                          .filter((r) => r !== u.role)
                          .map((r) => (
                            <MenuItem key={r} icon={<ShieldCheck />} onSelect={() => patch(u, { role: r })}>
                              Make {r}
                            </MenuItem>
                          ))}
                        <MenuItem icon={<UserRound />} onSelect={() => patch(u, { disabled: !u.disabled })}>
                          {u.disabled ? "Enable account" : "Disable account"}
                        </MenuItem>
                        <MenuSeparator />
                        <MenuItem icon={<Trash />} danger onSelect={() => del(u)}>
                          Delete user
                        </MenuItem>
                      </>
                    )}
                  </Menu>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {editing && (
        <UserModal
          user={editing === "new" ? null : editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            load();
          }}
        />
      )}
    </div>
  );
}

function UserModal({ user, onClose, onSaved }: { user: AdminUser | null; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const [email, setEmail] = useState(user?.email ?? "");
  const [name, setName] = useState(user?.name ?? "");
  const [role, setRole] = useState<UserRole>(user?.role ?? "member");
  const [groups, setGroups] = useState(user?.groups.join(", ") ?? "");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const g = groups
        .split(",")
        .map((x) => x.trim())
        .filter(Boolean);
      if (user) await api.admin.updateUser(user.id, { name, role, groups: g, password: password || undefined });
      else {
        const u = await api.admin.createUser({ email, name, role, password: password || undefined });
        if (g.length) await api.admin.updateUser(u.id, { groups: g });
      }
      toast.success(user ? "User updated" : "User created");
      onSaved();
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
      title={user ? `Edit ${user.name || user.email}` : "Add a user"}
      description={user ? undefined : "They can sign in with this email and password, or through SSO if it matches."}
      footer={
        <>
          <button className="btn btn-secondary" onClick={onClose}>
            Cancel
          </button>
          <button className="btn btn-primary" form="usermodal" disabled={busy}>
            {user ? "Save" : "Create user"}
          </button>
        </>
      }
    >
      <form id="usermodal" className="modal-body stack" onSubmit={save}>
        {!user && (
          <div className="field">
            <label htmlFor="uemail">Email</label>
            <input id="uemail" type="email" className="input" value={email} onChange={(e) => setEmail(e.target.value)} required autoFocus />
          </div>
        )}
        <div className="field">
          <label htmlFor="uname">Name</label>
          <input id="uname" className="input" value={name} onChange={(e) => setName(e.target.value)} required />
        </div>
        <div className="field">
          <label htmlFor="urole">Role</label>
          <select id="urole" className="select" value={role} onChange={(e) => setRole(e.target.value as UserRole)}>
            <option value="member">Member</option>
            <option value="guest">Guest: only sees what is shared with them</option>
            <option value="admin">Admin</option>
          </select>
        </div>
        <div className="field">
          <label htmlFor="ugroups">Groups</label>
          <input id="ugroups" className="input" placeholder="design, engineering" value={groups} onChange={(e) => setGroups(e.target.value)} />
          <span className="hint">{user?.auth === "oidc" ? "Synced from your identity provider at each sign-in." : "Comma-separated. Used for sharing."}</span>
        </div>
        {(!user || user.auth === "password") && (
          <div className="field">
            <label htmlFor="upw">{user ? "Reset password" : "Password"}</label>
            <input id="upw" type="password" className="input" autoComplete="new-password" minLength={8} placeholder={user ? "Leave empty to keep" : "At least 8 characters"} value={password} onChange={(e) => setPassword(e.target.value)} />
          </div>
        )}
      </form>
    </Modal>
  );
}

const ACTIONS = ["", "auth.login", "auth.login_failed", "artifact.create", "artifact.version", "artifact.share", "artifact.visibility", "artifact.delete", "user.create", "user.update", "token.create", "oauth.authorize", "settings.update"];

function Audit() {
  const [action, setAction] = useState("");
  const [items, setItems] = useState<AuditEntry[] | null>(null);
  const [cursor, setCursor] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const sentinel = useRef<HTMLDivElement>(null);

  useEffect(() => {
    setItems(null);
    api.admin
      .audit({ limit: 50, action: action || undefined })
      .then((p) => {
        setItems(p.items);
        setCursor(p.next_cursor);
      })
      .catch(() => setItems([]));
  }, [action]);

  useEffect(() => {
    if (!cursor || !sentinel.current) return;
    const io = new IntersectionObserver(async ([e]) => {
      if (!e.isIntersecting || busy) return;
      setBusy(true);
      try {
        const p = await api.admin.audit({ limit: 50, cursor, action: action || undefined });
        setItems((l) => [...(l ?? []), ...p.items]);
        setCursor(p.next_cursor);
      } finally {
        setBusy(false);
      }
    });
    io.observe(sentinel.current);
    return () => io.disconnect();
  }, [cursor, action, busy]);

  return (
    <div className="stack">
      <div className="row">
        <select className="select" style={{ width: 240 }} value={action} onChange={(e) => setAction(e.target.value)} aria-label="Filter by action">
          {ACTIONS.map((a) => (
            <option key={a} value={a}>
              {a || "All actions"}
            </option>
          ))}
        </select>
      </div>
      <AuditTable items={items} />
      {cursor && <div ref={sentinel} style={{ height: 1 }} />}
    </div>
  );
}

function actionTone(a: string): string {
  if (a.includes("failed") || a.includes("delete") || a.includes("revoke")) return "badge-danger";
  if (a.startsWith("auth.")) return "badge-info";
  if (a.includes("share") || a.includes("visibility")) return "badge-warning";
  if (a.includes("create") || a.includes("version")) return "badge-success";
  return "";
}

function AuditTable({ items }: { items: AuditEntry[] | null }) {
  if (items && !items.length) return <div className="empty-inline small">No activity recorded yet.</div>;
  return (
    <div className="table-wrap">
      <table className="table">
        <thead>
          <tr>
            <th>When</th>
            <th>Who</th>
            <th>Action</th>
            <th>Target</th>
            <th>IP</th>
          </tr>
        </thead>
        <tbody>
          {!items &&
            [0, 1, 2, 3].map((i) => (
              <tr key={i}>
                <td colSpan={5}>
                  <div className="skeleton" style={{ height: 20 }} />
                </td>
              </tr>
            ))}
          {items?.map((e) => (
            <tr key={e.id}>
              <td className="muted" title={formatDate(e.at)} style={{ whiteSpace: "nowrap" }}>
                {relativeTime(e.at)}
              </td>
              <td>
                {e.actor ? (
                  <div className="person">
                    <Avatar user={e.actor} size={20} />
                    <span className="truncate">{e.actor.name || e.actor.email}</span>
                  </div>
                ) : (
                  <span className="faint">System</span>
                )}
              </td>
              <td>
                <span className={`badge mono ${actionTone(e.action)}`}>{e.action}</span>
              </td>
              <td className="truncate" style={{ maxWidth: 280 }} title={e.details ? JSON.stringify(e.details) : undefined}>
                {e.target_label || e.target_id ? (
                  <>
                    <span className="faint">{e.target_type} </span>
                    {e.target_type === "artifact" && e.target_id ? <NavLink to={`/a/${e.target_id}`} className="link">{e.target_label || e.target_id}</NavLink> : e.target_label || e.target_id}
                  </>
                ) : (
                  <span className="faint">—</span>
                )}
              </td>
              <td className="mono faint" style={{ fontSize: 12 }}>
                {e.ip || "—"}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

const SWATCHES = ["#E2553A", "#D9473F", "#E0891B", "#2C8A57", "#0F8A8A", "#3A6BD6", "#5B5BD6", "#8E4EC6", "#C2418A", "#1B1A17"];

function Instance() {
  const toast = useToast();
  const { instance, refresh } = useInstance();
  const [s, setS] = useState<AdminSettings | null>(null);
  const [busy, setBusy] = useState(false);
  const saved = useRef(instance.accent_color);

  useEffect(() => {
    api.admin
      .settings()
      .then((x) => {
        saved.current = x.accent_color;
        setS(x);
      })
      .catch((e) => toast.error(errorMessage(e)));
    // Restore the saved accent if the admin leaves without saving.
    return () => applyAccent(saved.current);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (!s) return <div className="skeleton" style={{ height: 240, borderRadius: 14 }} />;

  const set = (p: Partial<AdminSettings>) => {
    setS({ ...s, ...p });
    if (p.accent_color) applyAccent(p.accent_color);
  };

  const save = async () => {
    setBusy(true);
    try {
      const r = await api.admin.saveSettings(s);
      saved.current = r.accent_color;
      setS(r);
      refresh();
      toast.success("Settings saved");
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="stack" style={{ gap: 0 }}>
      <section className="setting">
        <div className="setting-label">
          <h3>Workspace name</h3>
          <p className="muted">Shown on the sign-in page, in the sidebar and in shared links.</p>
        </div>
        <div className="setting-control">
          <input className="input" style={{ maxWidth: 360 }} value={s.instance_name} onChange={(e) => set({ instance_name: e.target.value })} />
        </div>
      </section>
      <section className="setting">
        <div className="setting-label">
          <h3>Accent color</h3>
          <p className="muted">Used for primary actions and highlights across the app. Artifacts using the Vitrine kit pick it up too.</p>
        </div>
        <div className="setting-control">
          <div className="swatches">
            {SWATCHES.map((c) => (
              <button key={c} className="swatch" style={{ background: c }} aria-pressed={s.accent_color.toLowerCase() === c.toLowerCase()} onClick={() => set({ accent_color: c })} aria-label={c} />
            ))}
            <label className="swatch custom" title="Custom color">
              <input type="color" value={/^#[0-9a-f]{6}$/i.test(s.accent_color) ? s.accent_color : "#e2553a"} onChange={(e) => set({ accent_color: e.target.value })} />
            </label>
            <input className="input mono" style={{ width: 110 }} value={s.accent_color} onChange={(e) => set({ accent_color: e.target.value })} aria-label="Hex color" />
          </div>
          <div className="accent-preview">
            <button className="btn btn-primary btn-sm">Primary action</button>
            <span className="badge badge-accent">Badge</span>
            <span className="link">A link</span>
            <Switch checked onChange={() => {}} label="Preview" />
          </div>
        </div>
      </section>
      <section className="setting">
        <div className="setting-label">
          <h3>Logo</h3>
          <p className="muted">Square image URL. Leave empty to use the Vitrine mark.</p>
        </div>
        <div className="setting-control">
          <input className="input" style={{ maxWidth: 480 }} placeholder="https://…/logo.svg" value={s.logo_url} onChange={(e) => set({ logo_url: e.target.value })} />
        </div>
      </section>
      <section className="setting">
        <div className="setting-label">
          <h3>Public links</h3>
          <p className="muted">Allow people to share artifacts with anyone who has the link, without signing in.</p>
        </div>
        <div className="setting-control">
          <Switch checked={s.allow_public} onChange={(v) => set({ allow_public: v })} label="Allow public links" />
        </div>
      </section>
      <section className="setting">
        <div className="setting-label">
          <h3>Link previews</h3>
          <p className="muted">Slack, Teams and other apps show the title and description of pages visible to the whole organization. Public pages always do.</p>
        </div>
        <div className="setting-control">
          <Switch checked={!s.hide_org_link_previews} onChange={(v) => set({ hide_org_link_previews: !v })} label="Show titles in link previews" />
        </div>
      </section>
      <section className="setting">
        <div className="setting-label">
          <h3>Self sign-up</h3>
          <p className="muted">Let anyone reaching this instance create an email and password account.</p>
        </div>
        <div className="setting-control">
          <Switch checked={s.signup} onChange={(v) => set({ signup: v })} label="Allow sign-up" />
        </div>
      </section>
      <section className="setting">
        <div className="setting-label">
          <h3>New accounts</h3>
          <p className="muted">Guests only see what is shared with them and cannot create artifacts. Use it when anyone can sign up.</p>
        </div>
        <div className="setting-control">
          <select className="select" value={s.default_role ?? "member"} onChange={(e) => set({ default_role: e.target.value as "member" | "guest" })} aria-label="Role of new accounts">
            <option value="member">Join as members</option>
            <option value="guest">Join as guests</option>
          </select>
        </div>
      </section>
      <div className="settings-save">
        <button className="btn btn-primary" onClick={save} disabled={busy}>
          {busy ? "Saving…" : "Save settings"}
        </button>
      </div>
    </div>
  );
}
