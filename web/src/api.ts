// Typed client for the Vitrine JSON API (see docs/architecture.md).

export type UserRef = { id: string; name: string; email: string; avatar_url: string };
export type User = UserRef & {
  role: UserRole;
  groups: string[];
  auth: "password" | "oidc";
  disabled: boolean;
  created_at: string;
  last_login_at: string | null;
};
export type UserRole = "admin" | "member" | "guest";
export type Via = "web" | "mcp" | "api" | "cli" | "live";
export type VersionSummary = {
  id: string;
  number: number;
  label: string;
  message: string;
  author: UserRef;
  via: Via;
  client: string;
  size: number;
  file_count: number;
  entry?: string;
  kind?: ArtifactKind;
  created_at: string;
};
export type Visibility = "private" | "org" | "public";
export type Role = "owner" | "editor" | "viewer";
export type ArtifactKind = "html" | "react" | "markdown" | "svg" | "files" | "canvas";
export type Artifact = {
  id: string;
  title: string;
  description: string;
  icon: string;
  tags: string[];
  visibility: Visibility;
  is_template: boolean;
  kind: ArtifactKind;
  owner: UserRef;
  role: Role;
  version: VersionSummary;
  version_count: number;
  forked_from: { id: string; title: string } | null;
  space?: { id: string; name: string }; // only when the viewer can see the space
  favorite: boolean;
  comment_count: number;
  viewer_count?: number; // owner and editors only
  read_only?: boolean; // no comments or edits for this user, whatever the role
  created_at: string;
  updated_at: string;
  deleted_at: string | null;
  url: string;
};
export type Viewers = { count: number; viewers: { user: UserRef; viewed_at: string }[] };
export type FileEntry = { path: string; size: number; content_type: string };
export type ArtifactDetail = Artifact & { files: FileEntry[] };
export type VersionDetail = VersionSummary & { files: FileEntry[] };
export type Share = { type: "user" | "group"; principal: string; role: "viewer" | "editor"; user?: UserRef };
export type SpaceRole = "viewer" | "editor" | "manager";
export type SpaceMember = { type: "user" | "group"; principal: string; role: SpaceRole; user?: UserRef };
export type Space = {
  id: string;
  name: string;
  description: string;
  icon: string;
  role: SpaceRole | ""; // "" for admins outside the space
  can_manage: boolean;
  created_by: UserRef;
  created_at: string;
  updated_at: string;
  members?: SpaceMember[];
};
// file: the canvas board the anchor is on, for canvases.
export type Anchor = { selector: string; text: string; file?: string; x?: number; y?: number };
export type Comment = {
  id: string;
  parent_id: string | null;
  body: string;
  anchor: Anchor | null;
  version: { id: string; number: number } | null;
  author: UserRef;
  resolved: boolean;
  resolved_at: string | null;
  resolved_by: UserRef | null;
  created_at: string;
  updated_at: string;
  replies: Comment[];
};
export type KVEntry = {
  scope: string;
  key: string;
  value: unknown;
  updated_at: string;
  updated_by: UserRef | null;
};
export type DocEntry = {
  id: string;
  path: string;
  data: Record<string, unknown>;
  version: number;
  updated_at: string;
  updated_by?: string;
};
export type DBListing = {
  docs: DocEntry[];
  usage: { documents: number; bytes: number; max_documents: number; max_bytes: number };
  user_id: string;
};
export type AssetEntry = {
  id: string;
  name: string;
  content_type: string;
  size: number;
  created_at: string;
  uploaded_by: UserRef | null;
};
export type CopiedAsset = {
  id: string;
  path: string;
  name: string;
  content_type: string;
  size: number;
  from_id?: string;
  from_path?: string;
  existing: boolean;
};
export type NotificationKind = "comment" | "reply" | "version" | "share" | "space";
export type Notification = {
  id: string;
  kind: NotificationKind;
  artifact?: { id: string; title: string; icon: string };
  space?: { id: string; name: string };
  actor: UserRef | null;
  comment_id?: string;
  version?: number;
  excerpt: string;
  url: string;
  created_at: string;
  read: boolean;
};
export type WebhookFormat = "chat" | "discord" | "text" | "json";
export type Webhook = { url: string; format: WebhookFormat; secret: string; status: string; at: string | null };
export type SpaceWebhook = { webhook: Webhook | null; available: boolean };
export type NotifyPrefs = {
  email: boolean;
  email_available: boolean;
  digest: boolean;
  digest_available: boolean;
  digest_schedule: string;
  webhook: Webhook | null;
  webhook_available: boolean;
};
export type Token = {
  id: string;
  name: string;
  prefix: string;
  kind: "pat" | "oauth";
  client_name: string;
  created_at: string;
  last_used_at: string | null;
  expires_at: string | null;
};
export type FileInput = { path: string; content: string; encoding?: "utf8" | "base64" };
export type Instance = {
  name: string;
  version: string;
  revision?: string;
  public_url: string;
  content_url: string;
  mcp_url: string;
  accent_color: string;
  logo_url: string;
  password_login: boolean;
  signup: boolean;
  oidc: { enabled: boolean; name: string; auto_redirect: boolean };
  ai_enabled: boolean;
  allow_public: boolean;
  email_enabled: boolean;
  // Only in demo mode: the shared account shown on the login page.
  demo?: { email: string; password: string; notice: string };
};
export type AdminUser = User & { artifact_count: number };
export type AuditEntry = {
  id: string;
  at: string;
  actor: UserRef | null;
  action: string;
  target_type: string;
  target_id: string;
  target_label: string;
  ip: string;
  details: Record<string, unknown> | null;
};
export type AdminSettings = {
  instance_name: string;
  accent_color: string;
  logo_url: string;
  allow_public: boolean;
  signup: boolean;
  default_role: "member" | "guest";
  hide_org_link_previews: boolean;
};
export type Stats = { users: number; artifacts: number; versions: number; comments: number; storage_bytes: number };
export type Page<T> = { items: T[]; next_cursor: string | null };
export type ListFilter = "all" | "mine" | "shared" | "org" | "favorites" | "recent" | "templates" | "trash";
export type ListSort = "updated" | "created" | "title";
export type PublishResult = { artifact: Artifact; version: VersionSummary };
// A change made in the visual editor, on source ranges of the version it was opened at.
export type VisualOp = {
  op: "text" | "move" | "delete" | "duplicate";
  file: string;
  start: number;
  end: number;
  expect?: string;
  text?: string[];
  markdown?: string;
  ref?: { start: number; end: number; expect?: string };
  place?: "before" | "after";
};

export type LiveUpdate = { clientID: string; changes: unknown };
export type LiveBatch = { path: string; from: number; updates: LiveUpdate[] };
export type LiveFile = { path: string; text: string; version: number; base: string; new?: boolean; pending: boolean };

export class ApiError extends Error {
  status: number;
  code: string;
  data: Record<string, unknown>;
  constructor(status: number, code: string, message: string, data: Record<string, unknown> = {}) {
    super(message);
    this.status = status;
    this.code = code;
    this.data = data;
  }
}

type Opts = { method?: string; body?: unknown; form?: FormData; signal?: AbortSignal; raw?: boolean; bytes?: boolean; quiet401?: boolean };

let onUnauthorized: (() => void) | null = null;
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

export async function request<T>(path: string, opts: Opts = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" };
  let body: BodyInit | undefined;
  if (opts.form) body = opts.form;
  else if (opts.body !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(opts.body);
  }
  const res = await fetch(path, {
    method: opts.method ?? (body ? "POST" : "GET"),
    headers,
    body,
    credentials: "same-origin",
    signal: opts.signal,
  });
  if (!res.ok) {
    let code = "internal";
    let message = res.statusText || "Request failed";
    let data: Record<string, unknown> = {};
    try {
      const j = await res.json();
      if (j?.error) {
        code = j.error.code ?? code;
        message = j.error.message ?? message;
        data = j.error;
      }
    } catch {
      /* non-JSON error body */
    }
    if (res.status === 401 && !opts.quiet401 && onUnauthorized) onUnauthorized();
    throw new ApiError(res.status, code, message, data);
  }
  if (res.status === 204) return undefined as T;
  if (opts.raw) return (await res.text()) as T;
  if (opts.bytes) return (await res.arrayBuffer()) as T;
  const ct = res.headers.get("content-type") ?? "";
  if (!ct.includes("json")) return (await res.text()) as T;
  return (await res.json()) as T;
}

const enc = encodeURIComponent;
const qs = (o: Record<string, string | number | boolean | undefined | null>) => {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== null && v !== "") p.set(k, String(v));
  const s = p.toString();
  return s ? `?${s}` : "";
};

export const api = {
  instance: () => request<Instance>("/api/instance", { quiet401: true }),
  me: () => request<User>("/api/me", { quiet401: true }),
  updateMe: (b: { name?: string; avatar_url?: string }) => request<User>("/api/me", { method: "PATCH", body: b }),
  changePassword: (current_password: string, new_password: string) =>
    request<void>("/api/me/password", { body: { current_password, new_password } }),
  login: (email: string, password: string) => request<User>("/api/auth/login", { body: { email, password }, quiet401: true }),
  signup: (email: string, name: string, password: string) =>
    request<User>("/api/auth/signup", { body: { email, name, password }, quiet401: true }),
  logout: () => request<void>("/api/auth/logout", { method: "POST", body: {} }),

  tokens: () => request<Token[]>("/api/tokens"),
  createToken: (name: string, expires_in_days?: number) =>
    request<{ token: Token; secret: string }>("/api/tokens", { body: { name, expires_in_days } }),
  revokeToken: (id: string) => request<void>(`/api/tokens/${enc(id)}`, { method: "DELETE" }),

  list: (p: { filter?: ListFilter; q?: string; tag?: string; space?: string; sort?: ListSort; limit?: number; cursor?: string; signal?: AbortSignal }) =>
    request<Page<Artifact>>(
      `/api/artifacts${qs({ filter: p.filter, q: p.q, tag: p.tag, space: p.space, sort: p.sort, limit: p.limit, cursor: p.cursor })}`,
      { signal: p.signal },
    ),
  create: (b: { title: string; description?: string; icon?: string; tags?: string[]; visibility?: Visibility; files: FileInput[]; message?: string }) =>
    request<Artifact>("/api/artifacts", { body: b }),
  importFile: (file: File, title?: string) => {
    const f = new FormData();
    f.set("file", file);
    if (title) f.set("title", title);
    return request<Artifact>("/api/artifacts/import", { form: f, method: "POST" });
  },
  get: (id: string, o: { quiet401?: boolean } = {}) => request<ArtifactDetail>(`/api/artifacts/${enc(id)}`, o),
  update: (id: string, b: Partial<Pick<Artifact, "title" | "description" | "icon" | "tags" | "visibility" | "is_template">>) =>
    request<Artifact>(`/api/artifacts/${enc(id)}`, { method: "PATCH", body: b }),
  trash: (id: string) => request<void>(`/api/artifacts/${enc(id)}`, { method: "DELETE" }),
  purge: (id: string) => request<void>(`/api/artifacts/${enc(id)}?purge=true`, { method: "DELETE" }),
  restore: (id: string) => request<Artifact>(`/api/artifacts/${enc(id)}/restore`, { body: {} }),
  publish: (id: string, b: { base_version: string; files?: FileInput[]; remove?: string[]; mode?: "patch" | "replace"; message?: string; label?: string }) =>
    request<PublishResult>(`/api/artifacts/${enc(id)}/versions`, { body: b }),
  versions: (id: string) => request<VersionSummary[]>(`/api/artifacts/${enc(id)}/versions`),
  version: (id: string, n: number | string) => request<VersionDetail>(`/api/artifacts/${enc(id)}/versions/${enc(String(n))}`),
  fileText: (id: string, n: number | string, path: string) =>
    request<string>(`/api/artifacts/${enc(id)}/versions/${enc(String(n))}/files/${path.split("/").map(enc).join("/")}`, { raw: true }),
  // draft: an editor's unsaved live edit of the file, if any.
  fileBytes: (id: string, n: number | string, path: string, draft = false) =>
    request<ArrayBuffer>(`/api/artifacts/${enc(id)}/versions/${enc(String(n))}/files/${path.split("/").map(enc).join("/")}${draft ? "?draft=1" : ""}`, { bytes: true }),
  visualEdit: (id: string, b: { base_version: string; ops: VisualOp[]; message?: string }) =>
    request<PublishResult>(`/api/artifacts/${enc(id)}/visual-edit`, { body: b }),
  restoreVersion: (id: string, n: number | string) =>
    request<PublishResult>(`/api/artifacts/${enc(id)}/versions/${enc(String(n))}/restore`, { body: {} }),
  fork: (id: string, title?: string) => request<Artifact>(`/api/artifacts/${enc(id)}/fork`, { body: { title } }),
  downloadUrl: (id: string, version?: number) => `/api/artifacts/${enc(id)}/download${qs({ version })}`,
  liveOpen: (id: string, path: string) => request<LiveFile>(`/api/artifacts/${enc(id)}/live/open`, { body: { path } }),
  livePull: (id: string, path: string, version: number) =>
    request<LiveBatch>(`/api/artifacts/${enc(id)}/live/pull?path=${encodeURIComponent(path)}&version=${version}`),
  livePush: (id: string, b: { path: string; version: number; updates: LiveUpdate[] }) =>
    request<{ version: number }>(`/api/artifacts/${enc(id)}/live/push`, { body: b }),
  liveCursor: (id: string, b: { key: string; path: string; anchor: number; head: number }) =>
    request<void>(`/api/artifacts/${enc(id)}/live/cursor`, { body: b }),
  liveSave: (id: string, message?: string) =>
    request<{ saved: boolean; version?: { id: string; number: number } }>(`/api/artifacts/${enc(id)}/live/save`, { body: { message } }),
  viewToken: (id: string, b: { version?: number | string; embed?: boolean; draft?: boolean; edit?: boolean; preview?: boolean } = {}) =>
    request<{ url: string; expires_at: string; version?: { id: string; number: number } }>(`/api/artifacts/${enc(id)}/view-token`, { body: b }),
  favorite: (id: string, on: boolean) => request<void>(`/api/artifacts/${enc(id)}/favorite`, { method: on ? "PUT" : "DELETE" }),
  shares: (id: string) => request<Share[]>(`/api/artifacts/${enc(id)}/shares`),
  addShare: (id: string, b: { type: "user" | "group"; principal: string; role: "viewer" | "editor" }) =>
    request<Share>(`/api/artifacts/${enc(id)}/shares`, { body: b }),
  removeShare: (id: string, type: string, principal: string) =>
    request<void>(`/api/artifacts/${enc(id)}/shares/${enc(type)}/${enc(principal)}`, { method: "DELETE" }),
  moveToSpace: (id: string, space_id: string | null) => request<Artifact>(`/api/artifacts/${enc(id)}/space`, { method: "PUT", body: { space_id } }),
  spaces: () => request<Space[]>("/api/spaces"),
  space: (id: string) => request<Space>(`/api/spaces/${enc(id)}`),
  createSpace: (b: { name: string; description?: string; icon?: string }) => request<Space>("/api/spaces", { body: b }),
  updateSpace: (id: string, b: { name?: string; description?: string; icon?: string }) =>
    request<Space>(`/api/spaces/${enc(id)}`, { method: "PATCH", body: b }),
  deleteSpace: (id: string) => request<void>(`/api/spaces/${enc(id)}`, { method: "DELETE" }),
  putSpaceMember: (id: string, b: { type: "user" | "group"; principal: string; role: SpaceRole }) =>
    request<SpaceMember>(`/api/spaces/${enc(id)}/members`, { method: "PUT", body: b }),
  removeSpaceMember: (id: string, type: string, principal: string) =>
    request<void>(`/api/spaces/${enc(id)}/members/${enc(type)}/${enc(principal)}`, { method: "DELETE" }),
  spaceWebhook: (id: string) => request<SpaceWebhook>(`/api/spaces/${enc(id)}/webhook`),
  saveSpaceWebhook: (id: string, b: { url: string; format?: WebhookFormat }) =>
    request<SpaceWebhook>(`/api/spaces/${enc(id)}/webhook`, { method: "PUT", body: b }),
  testSpaceWebhook: (id: string) => request<{ status: string }>(`/api/spaces/${enc(id)}/webhook/test`, { body: {} }).then((r) => r.status),
  comments: (id: string, resolved: boolean) => request<Comment[]>(`/api/artifacts/${enc(id)}/comments${qs({ resolved: resolved || undefined })}`),
  addComment: (id: string, b: { body: string; parent_id?: string; anchor?: Anchor; version?: number }) =>
    request<Comment>(`/api/artifacts/${enc(id)}/comments`, { body: b }),
  updateComment: (cid: string, b: { body?: string; resolved?: boolean }) =>
    request<Comment>(`/api/comments/${enc(cid)}`, { method: "PATCH", body: b }),
  deleteComment: (cid: string) => request<void>(`/api/comments/${enc(cid)}`, { method: "DELETE" }),
  data: (id: string, scope: "shared" | "mine" | "all") => request<KVEntry[]>(`/api/artifacts/${enc(id)}/data${qs({ scope })}`),
  deleteData: (id: string, scope: string, key: string) =>
    request<void>(`/api/artifacts/${enc(id)}/data${qs({ scope, key })}`, { method: "DELETE" }),
  db: (id: string) => request<DBListing>(`/api/artifacts/${enc(id)}/db`),
  deleteDoc: (id: string, path: string, version: number) =>
    request<unknown>(`/api/artifacts/${enc(id)}/db/write`, { body: { ops: [{ op: "delete", path, if_version: version }] } }),
  assets: (id: string) => request<{ assets: AssetEntry[] }>(`/api/artifacts/${enc(id)}/assets`).then((r) => r.assets),
  deleteAsset: (id: string, asset: string) =>
    request<void>(`/api/artifacts/${enc(id)}/assets/${enc(asset)}`, { method: "DELETE" }),
  copyAssets: (id: string, b: { from: string; ids?: string[]; paths?: string[] }) =>
    request<{ assets: CopiedAsset[] }>(`/api/artifacts/${enc(id)}/assets/copy`, { body: b }).then((r) => r.assets),
  copyFiles: (id: string, b: { base_version: string; from: string; files: { from_path: string; as?: string }[]; message?: string }) =>
    request<PublishResult>(`/api/artifacts/${enc(id)}/files/copy`, { body: b }),
  following: (id: string) => request<{ following: boolean }>(`/api/artifacts/${enc(id)}/follow`).then((r) => r.following),
  follow: (id: string, following: boolean) => request<{ following: boolean }>(`/api/artifacts/${enc(id)}/follow`, { method: "PUT", body: { following } }),
  notifications: (p: { unread?: boolean; limit?: number } = {}) =>
    request<{ notifications: Notification[]; unread: number }>(`/api/notifications${qs({ unread: p.unread ? 1 : undefined, limit: p.limit })}`),
  unreadNotifications: () => request<{ unread: number }>("/api/notifications/unread", { quiet401: true }).then((r) => r.unread),
  readNotifications: (ids?: string[]) => request<void>("/api/notifications/read", { body: { ids } }),
  notifyPrefs: () => request<NotifyPrefs>("/api/notifications/prefs"),
  saveNotifyPrefs: (b: { email?: boolean; digest?: boolean; webhook_url?: string; webhook_format?: WebhookFormat }) =>
    request<NotifyPrefs>("/api/notifications/prefs", { method: "PUT", body: b }),
  testWebhook: () => request<{ status: string }>("/api/notifications/webhook/test", { body: {} }).then((r) => r.status),
  sendDigest: () => request<{ sent: boolean }>("/api/notifications/digest", { body: {} }).then((r) => r.sent),
  viewers: (id: string) => request<Viewers>(`/api/artifacts/${enc(id)}/viewers`),
  tags: () => request<{ tag: string; count: number }[]>("/api/tags"),
  searchUsers: (q: string) => request<UserRef[]>(`/api/users/search${qs({ q })}`),
  groups: () => request<string[]>("/api/groups"),

  oauthInfo: (query: string) => request<{ client_name: string; redirect_uri: string; scope: string }>(`/api/oauth/authorize?${query}`, { quiet401: true }),
  oauthDecide: (query: string, approve: boolean) => request<{ redirect: string }>("/api/oauth/authorize", { body: { query, approve } }),

  admin: {
    users: (q?: string) => request<AdminUser[]>(`/api/admin/users${qs({ q })}`),
    createUser: (b: { email: string; name: string; password?: string; role: UserRole }) =>
      request<User>("/api/admin/users", { body: b }),
    updateUser: (id: string, b: { name?: string; role?: UserRole; disabled?: boolean; groups?: string[]; password?: string }) =>
      request<User>(`/api/admin/users/${enc(id)}`, { method: "PATCH", body: b }),
    deleteUser: (id: string) => request<void>(`/api/admin/users/${enc(id)}`, { method: "DELETE" }),
    audit: (p: { limit?: number; cursor?: string; action?: string; actor?: string }) =>
      request<Page<AuditEntry>>(`/api/admin/audit${qs(p)}`),
    settings: () => request<AdminSettings>("/api/admin/settings"),
    saveSettings: (b: AdminSettings) => request<AdminSettings>("/api/admin/settings", { method: "PUT", body: b }),
    stats: () => request<Stats>("/api/admin/stats"),
  },
};

export function errorMessage(e: unknown): string {
  if (e instanceof ApiError) return e.message;
  if (e instanceof Error) return e.message;
  return "Something went wrong";
}
