# Vitrine — architecture & contract

Self-hosted, open-source take on Claude Artifacts for companies. A single Go binary serves
the API, the web app (React SPA embedded with `go:embed`), the sandboxed artifact content,
and an MCP server so any LLM client can publish and iterate on pages.

## Layout

```
cmd/vitrine/            CLI: serve, user (create/passwd), version
internal/config         env configuration (VITRINE_*)
internal/db             SQLite (default) / Postgres, migrations, rebind
internal/store          data access
internal/auth           passwords (argon2id), sessions, OIDC, tokens
internal/server         HTTP routes, JSON API, content origin, SSE
internal/render         entry detection, React (esbuild) and Markdown wrappers
internal/og             link preview card images (pure Go, embedded Inter TTF)
internal/mcp            MCP Streamable HTTP server + tools
internal/mcp/guides     guide topics served to LLMs (*.md, embedded)
internal/oauth          OAuth 2.1 authorization server for MCP clients
internal/kit/assets     kit.css, runtime.js, fonts, vendor (served under /_kit/)
internal/templates      seed templates (one folder per template)
internal/demo           demo mode showcase (manifest + pages), seeded on an empty database
web/                    React + Vite SPA, built into web/dist, embedded by web/embed.go
skills/vitrine          Agent skill (SKILL.md) for Claude Code & co
deploy/                 docker-compose, Helm chart
```

## Origins and sandboxing

- **App origin** `VITRINE_PUBLIC_URL`: SPA, `/api`, `/auth`, `/oauth`, `/mcp`, `/embed`.
- **Content origin** `VITRINE_CONTENT_URL` (defaults to the app origin): `/c/{token}/...` and `/_kit/...`.
- Every artifact response carries `Content-Security-Policy: sandbox allow-scripts allow-forms
  allow-popups allow-popups-to-escape-sandbox allow-modals allow-downloads` so content always
  runs in an opaque origin, even when opened top-level or served from the app host.
- The viewer iframes `/c/{token}/` with the same sandbox flags (never `allow-same-origin`).
- `token` = `base64url(json payload) "." base64url(hmac)`; payload `{a: artifactId, v: versionId,
  u: userId|"" , e: unixExpiry, m: embed?}`. Relative URLs inside a multi-file artifact keep the token.
- HTML files get the boot config + runtime injected right after `<head>`.
- Canvas artifacts (root `.canvas` files, JSON Canvas, one tab each): the viewer reads them through the API and runs
  every page on them in its own stage (`/c/{token}/<file>`, same token), so pinning, highlights, visual edits, theme and
  page requests reach each page; anchors from a page get its `file`. PNG export asks the page in use, PDF prints the
  tab from the viewer, a sheet per page. Opened alone, `/c/{token}/` lists the canvases.

## Data model (SQL, portable SQLite/Postgres)

users, sessions, api_tokens, oauth_clients, oauth_codes, artifacts, artifact_shares,
versions, version_files, blobs (content-addressed sha256, stored in DB), comments, kv,
favorites, artifact_views, audit_log, settings, spaces, space_members (`artifacts.space_id`, nullable).

Timestamps are unix ms in DB and RFC 3339 strings in JSON.

## JSON API (app origin, `/api`)

Auth: session cookie `vitrine_session` (HttpOnly, SameSite=Lax) or `Authorization: Bearer vt_…`.
Mutations with a cookie must send `Content-Type: application/json` (or multipart for imports)
and a same-origin `Origin` header. Errors: `{"error": {"code": "not_found", "message": "…"}}`.
Codes: `bad_request`, `unauthorized`, `forbidden`, `not_found`, `conflict`, `too_large`, `internal`.
Signed out, an artifact that is not public answers `401` whether it exists or not; public ones open read-only
in the viewer (`/a/{id}`), and live events reach such visitors without emails.

### Shapes

```ts
type UserRef = { id: string; name: string; email: string; avatar_url: string };
type User = UserRef & {
  role: "admin" | "member" | "guest"; groups: string[]; auth: "password" | "oidc";
  disabled: boolean; created_at: string; last_login_at: string | null;
};
type VersionSummary = {
  id: string; number: number; label: string; message: string;
  author: UserRef; via: "web" | "mcp" | "api" | "cli"; client: string; // e.g. "Claude Code"
  size: number; file_count: number; created_at: string;
};
type Artifact = {
  id: string; title: string; description: string; icon: string; // emoji or ""
  tags: string[]; visibility: "private" | "org" | "public"; is_template: boolean;
  kind: "html" | "react" | "markdown" | "svg" | "files" | "canvas"; // detected entry type
  owner: UserRef; role: "owner" | "editor" | "viewer";
  version: VersionSummary; version_count: number;
  forked_from: { id: string; title: string } | null;
  space?: { id: string; name: string }; // only when the caller can see the space
  favorite: boolean; comment_count: number; // open threads
  viewer_count?: number; // signed-in people who opened it, owner excluded; owner and editors only
  created_at: string; updated_at: string; deleted_at: string | null;
  url: string; // absolute viewer URL
};
type FileEntry = { path: string; size: number; content_type: string };
type Share = { type: "user" | "group"; principal: string; role: "viewer" | "editor"; user?: UserRef };
type Space = { id: string; name: string; description: string; icon: string;
  role: "viewer" | "editor" | "manager" | ""; // the caller's membership ("" for admins outside it)
  can_manage: boolean; created_by: UserRef; created_at: string; updated_at: string;
  members?: SpaceMember[] }; // GET /api/spaces/{id} only
type SpaceMember = { type: "user" | "group"; principal: string; role: "viewer" | "editor" | "manager"; user?: UserRef };
type Anchor = { selector: string; text: string; file?: string; x?: number; y?: number }; // file: the canvas page it is on
type Comment = {
  id: string; parent_id: string | null; body: string; anchor: Anchor | null;
  version: { id: string; number: number } | null; author: UserRef;
  resolved: boolean; resolved_at: string | null; resolved_by: UserRef | null;
  created_at: string; updated_at: string; replies: Comment[];
};
type KVEntry = { scope: "shared" | string /* "user:<id>" */; key: string; value: unknown;
  updated_at: string; updated_by: UserRef | null };
type Token = { id: string; name: string; prefix: string; kind: "pat" | "oauth";
  client_name: string; created_at: string; last_used_at: string | null; expires_at: string | null };
type FileInput = { path: string; content: string; encoding?: "utf8" | "base64" };
```

### Endpoints

Public / auth
- `GET  /api/instance` → `{name, version, revision, public_url, content_url, mcp_url, accent_color, logo_url,
  password_login, signup, oidc: {enabled, name, auto_redirect}, ai_enabled, allow_public, email_enabled,
  demo?: {email, password, notice}}` (`demo` only in demo mode)
- `POST /api/auth/login {email, password}` → `User` (sets cookie)
- `POST /api/auth/signup {email, name, password}` → `User` (when enabled)
- `POST /api/auth/logout` → 204
- `GET  /auth/oidc/login?next=/path` → 302 to IdP; `GET /auth/oidc/callback` → 302 to `next`
- `GET  /api/me` → `User` | 401; `PATCH /api/me {name?, avatar_url?}`; `POST /api/me/password {current_password, new_password}`

Tokens & connected apps
- `GET /api/tokens` → `Token[]`; `POST /api/tokens {name, expires_in_days?}` → `{token: Token, secret}`;
  `DELETE /api/tokens/{id}`

Artifacts
- `GET /api/artifacts?filter=all|mine|shared|org|favorites|recent|templates|trash&q=&tag=&space=<id>|none&sort=updated|created|title&limit=&cursor=`
  → `{items: Artifact[], next_cursor: string|null}`. `all` = everything the caller can open. `space` narrows to a
  space (404 when the caller cannot see it) or to personal artifacts (`none`).
- `POST /api/artifacts {title, description?, icon?, tags?, visibility?, files: FileInput[], message?, space_id?, db_rules?}` → 201 `Artifact`
- `POST /api/artifacts/import` multipart (`file`: .zip/.html/.md/.jsx/.tsx/.svg, `title?`) → 201 `Artifact`
- `GET /api/artifacts/{id}` → `Artifact & {files: FileEntry[]}`
- `PATCH /api/artifacts/{id} {title?, description?, icon?, tags?, visibility?, is_template?}` → `Artifact`
- `DELETE /api/artifacts/{id}` → 204 (moves to trash); `POST /api/artifacts/{id}/restore` → `Artifact`;
  `DELETE /api/artifacts/{id}?purge=true` → 204 (owner, from trash)
- `POST /api/artifacts/{id}/versions {base_version, files?: FileInput[], remove?: string[], mode?: "patch"|"replace", message?, label?, db_rules?}`
  → `{artifact, version}`; 409 `{error:{code:"conflict", current_version}}`
- `POST /api/artifacts/{id}/import` multipart (`file`, `base_version`) → `{artifact, version}`
- `POST /api/artifacts/{id}/edit {base_version, path?, edits: [{old_text, new_text}], message?, db_rules?}` → `{artifact, version}`
- `GET /api/artifacts/{id}/versions` → `VersionSummary[]` (newest first)
- `GET /api/artifacts/{id}/versions/{n}` → `VersionSummary & {files: FileEntry[]}` (`n` = number or id)
- `GET /api/artifacts/{id}/versions/{n}/files/{path...}[?draft=1]` → raw bytes (`draft`: the editor's unsaved live edit, if any)
- `POST /api/artifacts/{id}/versions/{n}/restore` → `{artifact, version}`
- `POST /api/artifacts/{id}/fork {title?}` → 201 `Artifact`
- `POST /api/artifacts/{id}/assets/copy {from, ids?: string[] | paths?: string[]}` (1-10, editor on `id`) →
  `{assets: [{id, path: "_blob/<id>", name, content_type, size, from_id | from_path, existing}]}`. Uploaded files
  keep their id; a file the destination already has is reused; blobs are shared.
- `POST /api/artifacts/{id}/files/copy {base_version, from, files: [{from_path, as?}], message?}` (1-6) →
  `{artifact, version}`: published files of `from` in a new version. Entry documents are neither copied nor replaced.
- `GET /api/artifacts/{id}/download?version=n` → zip
- `POST /api/artifacts/{id}/view-token {version?: number, embed?: boolean, draft?: boolean, edit?: boolean}` → `{url, expires_at}`
  (`url` is the iframe src on the content origin, ends with `/`). `draft` (editors, live version) serves unsaved
  live edits over the version's files, uncached. `edit` (editors, HTML and Markdown artifacts) pins the live
  version (`version` = its id or number, else 409) and serves it marked for the visual editor; it also returns `version {id, number}`.
- `POST /api/artifacts/{id}/visual-edit {base_version, ops: VisualOp[], message?}` (editors) → `{artifact, version}`;
  409 `conflict` when `base_version` is not the live version or an `expect` no longer matches. `VisualOp` =
  `{op: text|move|delete|duplicate, file, start, end, expect, text?: string[], markdown?, ref?: {start, end, expect}, place?: before|after}`.
- `PUT|DELETE /api/artifacts/{id}/favorite` → 204
- `GET /api/artifacts/{id}/shares` → `Share[]`; `POST /api/artifacts/{id}/shares {type, principal, role}`
  (`principal` = email for users, name for groups) → `Share`; `DELETE /api/artifacts/{id}/shares/{type}/{principal}` → 204
- `PUT /api/artifacts/{id}/space {space_id: string | null}` → `Artifact`. Moving in needs the artifact's owner and
  editor+ on the space; moving out (`null`), the owner or a manager of the current space. Admins may do both.
- `GET /api/artifacts/{id}/events` → SSE: `version` (`{artifact, version}`), `meta` (`Artifact`),
  `comment` (`Comment`), `kv` (`{scope, key}`)
- `GET /api/artifacts/{id}/comments?resolved=true` → `Comment[]` (threads, replies nested)
- Live co-editing (editors, live version only), see below:
  `GET /api/artifacts/{id}/live` → SSE `presence {type: hello (with your room key)|peer|leave, …}` (peer `state` is
  `{path, anchor, head}`), `updates {path, from, updates}`, `saved {id, number}`, `file {path}`, `gone {path}`, `error {message}`;
  `POST …/live/open {path}` → `{path, text, version, base, new?, pending}` (a missing text file is created);
  `GET …/live/pull?path&version` → `{path, from, updates}`; `POST …/live/push {path, version, updates}` → `{version}`
  or 409 `behind` (pull, then push again) / `live_closed` | `live_reset` (open the file again);
  `POST …/live/cursor {key, path, anchor, head}` → 204; `POST …/live/save {message?}` → `{saved, version?}`
- `GET|PUT /api/artifacts/{id}/follow {following}` → `{following}` (owners follow by default)
- `GET /api/artifacts/{id}/viewers` (owner, editors) → `{count, viewers: {user: UserRef, viewed_at}[]}`: the 50 latest
  signed-in viewers, owner excluded; anonymous visits are not counted
- `GET /api/notifications?unread=1&limit=30` → `{notifications: Notification[], unread}`;
  `GET /api/notifications/unread` → `{unread}`; `POST /api/notifications/read {ids?}` (all when empty) → 204.
  `kind` is `comment | reply | version | share | space`; a `space` notification (a user added directly to a space)
  carries `space: {id, name}` instead of `artifact`, and so does its webhook event
- `GET|PUT /api/notifications/prefs {email?, digest?, webhook_url?, webhook_format?}` →
  `{email, email_available, digest, digest_available, digest_schedule, webhook: {url, format, secret, status, at} | null,
  webhook_available}`; an empty `webhook_url` removes the webhook. `POST /api/notifications/webhook/test` → `{status}`
- `POST /api/notifications/digest` → `{sent}`: emails the caller their digest for the last 7 days (5 per hour). The weekly
  digest lists new pages by others that the reader can open, and new viewers and comments on their own pages
- `POST /api/artifacts/{id}/comments {body, parent_id?, anchor?, version?: number}` → `Comment`
- `PATCH /api/comments/{id} {body?, resolved?}` → `Comment`; `DELETE /api/comments/{id}` → 204
- `GET /api/artifacts/{id}/data?scope=shared|mine|all` → `KVEntry[]`; `DELETE /api/artifacts/{id}/data?scope=&key=` → 204
- `GET /api/tags` → `{tag, count}[]`; `GET /api/users/search?q=` → `UserRef[]`; `GET /api/groups` → `string[]`

Spaces (shared containers of artifacts; an artifact is in zero or one space)
- `GET /api/spaces` → `Space[]`: the caller's spaces (by user or group), every space for admins
- `POST /api/spaces {name, description?, icon?}` → 201 `Space` (not guests; the creator becomes manager)
- `GET /api/spaces/{id}` → `Space` with `members`; 404 for non-members (admins excepted)
- `PATCH /api/spaces/{id} {name?, description?, icon?}` → `Space`; `DELETE /api/spaces/{id}` → 204: its artifacts
  leave the space and stay with their owners (managers and admins)
- `PUT /api/spaces/{id}/members {type, principal, role}` (`principal` = email for users, name for groups; upsert) →
  `SpaceMember`; `DELETE /api/spaces/{id}/members/{type}/{principal}` → 204 (managers and admins; anyone may remove
  themselves). Removing or demoting the last manager → 409 `conflict`.
- `GET|PUT /api/spaces/{id}/webhook {url, format?}` → `{webhook: {url, format, secret, status, at} | null, available}`
  (managers and admins; an empty `url` removes it). `POST /api/spaces/{id}/webhook/test` → `{status}`

Access: a member gets `viewer`/`editor`/`editor` (for `viewer`/`editor`/`manager`) on every artifact of the space.
The role on an artifact is owner, else the best of explicit shares and space membership, else `viewer` for
`org`/`public` visibility. Guests reach a space only as members (user or group) and never manage one. Spaces change
no visibility: nothing becomes public through them.

OAuth consent (used by the SPA route `/oauth/consent`)
- `GET /api/oauth/authorize?{query of /oauth/authorize}` → `{client_name, redirect_uri, scope}`
- `POST /api/oauth/authorize {query: string, approve: boolean}` → `{redirect}`

Admin (role admin)
- `GET /api/admin/users?q=` → `(User & {artifact_count})[]`; `POST /api/admin/users {email, name, password?, role}`;
  `PATCH /api/admin/users/{id} {name?, role?, disabled?, groups?, password?}`; `DELETE /api/admin/users/{id}`
- `GET /api/admin/audit?limit=&cursor=&action=&actor=` → `{items: {id, at, actor: UserRef|null, action, target_type, target_id, target_label, ip, details}[], next_cursor}`
- `GET /api/admin/settings` / `PUT /api/admin/settings` → `{instance_name, accent_color, logo_url, allow_public, signup, default_role, hide_org_link_previews}`
- `GET /api/admin/stats` → `{users, artifacts, versions, comments, storage_bytes}`

Other
- `GET /api/skill.zip` → agent skill bundle with this instance's URLs filled in
- `GET /embed/{id}` → minimal frameable page for `org`/`public` artifacts

Link previews (no auth; decided from what an anonymous visitor may see, never from the session)
- `/a/{id}` HTML carries Open Graph / Twitter tags and an oEmbed `<link>`. Public pages show title, description
  and owner; org pages title and description unless `hide_org_link_previews`; anything else (private, shared,
  deleted, unknown) a generic "A page on <instance>" card, identical for every such id.
- `GET /og/{id}.png` → 1200×630 card (ETag; `?v=` busts caches), same rules.
- `GET /oembed?url=<page or embed URL>&format=json&maxwidth=&maxheight=` → `rich` oEmbed with an `/embed/{id}`
  iframe; 404 for hidden, unknown or other hosts' URLs.

## Content origin

- `GET /c/{token}/{path...}` → file of the pinned version (`/` → entry document).
- `GET|PUT|DELETE /c/{token}/_api/kv/{scope}/{key}`, `GET /c/{token}/_api/kv/{scope}?prefix=`
  (`scope` = `shared` | `user`), body/value = JSON. CORS `*`, no cookies.
- `GET /c/{token}/_api/events` → SSE `kv` events for this artifact, `db {path, version, deleted?}` for documents the
  viewer may read, `dbrules` when the rules this page runs with change.
- `GET /c/{token}/_api/db/doc?path=` → `{exists, doc?}`; `POST …/_api/db/query {collection, where?, order_by?, limit?, cursor?}`
  → `{docs, next_cursor}`; `POST …/_api/db/write {ops: [{op, path, data?, if_version?}]}` → `{results}`, or one
  `{op: "acquire", path, holder, ttl_ms?, data?}` alone → `{results: [{path, acquired, version?, expires_at?, holder?}]}`.
  Signed-in viewers only.
- `POST /c/{token}/_api/ai {prompt? | messages?, system?, max_tokens?, model_tier?, images?, tools?, turns?, stream?}`
  → `{text, truncated, tool_calls?, turn?}`, or with `stream: true` SSE `text {delta}` … `done {…}` | `error {code, message}`.
  `images`: `[{media_type, data (base64)}]` on the last user message. A tool call returns a sealed `turn`
  (HMAC, bound to user and artifact, 1 h); the page replays it in `turns: [{turn, results: [{id, content, is_error?}]}]`.
- `GET /c/{token}/_api/room?name=` → SSE `hello {you, key, peers}`, `peer`, `leave`, `msg {topic, data, from}`;
  `POST …/_api/room/emit {key, topic, data}` and `…/room/presence {key, state}`. In memory, one process.
- `POST /c/{token}/_api/assets?name=` (raw body, `Content-Type` = file type) → `{id, url, …}`;
  `GET …/_api/assets`, `DELETE …/_api/assets/{id}`; files served at `/c/{token}/_blob/{id}` (sandbox CSP).
- `GET /c/{token}/_api/people?ids=a,b` → `{[id]: {id, name, avatar_url, guest}}`; `?q=` → up to 8 people
  (members only, `[]` for guests and anonymous). Never emails.
- `POST /c/{token}/_api/visual/markdown {file, start, end, markdown}` → `{html}`: a Markdown block's new source
  rendered and checked as a save would be (edit tokens of editors only).
- `GET /_kit/kit.css`, `/_kit/runtime.js`, `/_kit/edit.js` (visual editor, loaded in edit mode), `/_kit/fonts/*`,
  `/_kit/vendor/*` (modern-screenshot, loaded on PNG export).

## Runtime (`window.vitrine`, injected in every HTML page)

```js
vitrine.artifact            // {id, title, version}
vitrine.user()              // Promise<{id, name, email, avatar_url, guest} | null>
vitrine.user.isOwner() / canEdit() / can(name) / me() / id() / profiles(ids) / search(q)  // claude.use("user")
vitrine.comments.openComposer({element}) / anchorFor(el) / create({anchor, text}) / reply / resolve / delete
vitrine.ui.share({at, change}) / comment(…) / people(…) / claim(list|"all")  // + <claude-header|share|comment>
vitrine.storage.get(key, {shared})          // Promise<value | null>
vitrine.storage.set(key, value, {shared})
vitrine.storage.delete(key, {shared})
vitrine.storage.list(prefix, {shared})      // Promise<{key, value, updated_at}[]>
vitrine.storage.subscribe(cb)               // shared changes, returns unsubscribe
vitrine.sample(input, {system, maxTokens, modelTier, onText, signal, images, tools}) // Promise<{text, truncated}> | null
vitrine.sample.json(input, opts) / vitrine.sample.limits()
vitrine.ai.available / vitrine.ai.complete(promptOrMessages, {system, max_tokens}) // Promise<string>
vitrine.theme / vitrine.onTheme(cb)         // "light" | "dark"
vitrine.room.on(topic, cb) / emit(topic, data) / presence(patch) / onPeers(cb) / join(name) / leave()
vitrine.assets.upload(blob) / list() / delete(id) / url(id)   // files kept outside versions
vitrine.db.doc(path) / collection(path) / batch() / deleteField() / uid   // claude.use("db"), Firestore-like
vitrine.db.doc(path).acquire({holder, ttlMs, data})  // lease; query snapshots have docChanges()
claude.use("dictation")  // start/stop/onPartial/onFinal/onState, through the viewer
claude.use("tts")        // speak/add/stop/pause/resume/setRate/onState/onLine/onPosition, through the viewer
vitrine.downloads.save({filename, data})  // claude.use("downloads"), the viewer confirms and saves
```
Compat shims: `window.storage` (Claude artifact storage API), `window.claude.complete`, `window.claude.use`,
and a persistent per-user `localStorage` (snapshot inlined at serve time, writes synced back).

### postMessage (viewer ⇄ iframe), messages carry `{vitrine: 1, type, …}`

iframe → parent: `ready {title}`, `pick:result {anchor}`, `pick:cancel`, `resize {height}`,
`comments:compose|create|reply|resolve|delete {rid, …}`, `ui:claim {claims}`, `ui:watch {control}`, `ui:set {control, patch}`,
`dictation:start {rid, language}`, `dictation:stop {rid}`, `tts:speak {rid, lines, append}`, `tts:stop|pause|resume|rate|languages {rid, …}`, `downloads:save {rid, filename, data: Blob}`,
`export:done {id, clipped?}`, `export:error {id, message}`, `edit:ready`, `edit:ops {ops}`, `edit:error`
parent → iframe: `theme {theme}`, `host {host: {comments, ui, dictation, tts, downloads}}`, `reply {rid, value | error}`, `ui:state {control, state}`,
`dictation {kind: state|partial|final, …}`, `tts {kind: state|line|position, …}`, `pick:start`, `pick:stop`, `highlight {anchor}`, `reload`,
`export {id, format: pdf|png, title, name}`, `edit:start {accent}`, `edit:undo`, `edit:highlight {file, start, end}`

Export runs inside the page (the viewer cannot read the sandboxed frame), on a menu click, in the frame on
screen only. `pdf` prints with the artifact title as document and tab title (Chrome names the PDF after the tab),
without the runtime's controls, on light paper. `png` lazy-loads modern-screenshot, inlines the loaded web fonts
(fetched with CORS: stylesheets are cross-origin to the page) and downloads the full page at 2× from the frame
(lower scale, then cut, past 16384 px a side or 64 M pixels). The viewer shows its own messages, never the page's.

Visual editing: an edit token serves the live version with `data-vitrine-src="<file>:<start>-<end>"` on each
element whose source range maps exactly to the browser's tree (x/net/html tokens checked against a parse of the
page; goldmark block positions for Markdown). Once that frame is on screen and ready, the viewer posts `edit:start`;
the runtime loads `/_kit/edit.js`, which changes the page at once and reports the whole op list as `edit:ops`.
Content that scripts made or changed (element signatures, MutationObserver) shows "Generated by code" and stays
put. Done first opens a review list that the viewer writes from the ops it will send and the pinned version's
source, never from the frame's words (page scripts can post `edit:ops` too); clicking a line posts `edit:highlight`,
a display hint. Save sends exactly the listed ops with the source slices they expect; the server checks role, base
version and each slice, applies them to the source (text escaped, moves among siblings, one element's exact range),
re-parses the result to refuse side effects, and saves one version through the usual path. Nothing from the frame
is trusted.

### Live co-editing

Editors of the live version edit its text files together in the Code panel (CodeMirror `@codemirror/collab`).
`internal/live` keeps each open file as text plus the updates since it was opened; updates are CodeMirror
ChangeSet JSON with UTF-16 lengths. The server is the authority: a push made against an older version gets 409
`behind`, and the client rebases with `receiveUpdates` before pushing again. Sessions live in memory (one
process) and are saved as a normal version (`via: live`, author: last editor) on "Save version", after a minute
without edits, when the last editor leaves, and on shutdown. Any other write (publish, `edit`, restore, file
copy) first saves pending live edits, so a stale `base_version` conflicts; afterwards the open files follow the
new version through a server update. MCP reads of the live version save pending edits first.

`GET /api/artifacts/{id}/events` also sends `presence {type: hello|peer|leave, …}` to signed-in viewers: who else
has the artifact open (names and avatars only). The viewer shows them and feeds `ui.people`.
Forks copy the source's uploaded files with the same ids (assets are keyed by artifact and id).

The viewer answers `comments:*` with the viewer's session after a one-time consent per artifact, and only for
threads of this artifact. Embeds and pages opened in their own tab get no `host`, so these resolve `null`.
Dictation and reading aloud run in the viewer with the browser's Web Speech API (`SpeechRecognition`,
`speechSynthesis`): the page never gets the microphone or the sound, only words, and the viewer shows a Stop
control. Dictation asks once per artifact; both are offered to signed-in viewers only. Nothing goes through the server.

Notifications: followers get new threads and versions (unread versions coalesce into one), thread participants
get replies, a user added to an artifact gets `share`. Muting an artifact (`following: false`) stops all of it.
Nobody hears about their own actions or about artifacts they cannot open. New ones are emailed when SMTP is set
and the user kept email on; kept 90 days.

Page database: JSON documents at slash paths (even segment counts are documents), 256 KB each, 10 000 documents
and 20 MB per artifact. Rules (`[{path, read?, write?}]`, levels `viewer` < `editor` < `owner`, plus `self` that
nobody holds, `{self}` = caller's id) pick per level the longest matching rule; default viewer for both.
`data/users/<id>/…` belongs to that user alone.
Rules belong to versions (`versions.db_rules`, NULL when a version declares none). A page runs with the rules of the
version its token pins, or the live version's when that one has none; REST and MCP use the live version's. Viewers
can open any version, so an older version's rules are narrowed by the live ones: both must allow the access.
A publish with `db_rules` sets them (omitted carries the live ones forward, `[]` declares the defaults);
`PUT …/db/rules` changes the live version in place. Restore brings back the rules the restored version ran with;
forks copy the live ones. On each new version or rules change, streams reload their viewer's rules and send
`dbrules` if they differ.
Leases (`acquire`) live in `db_leases`. One conditional upsert grants a path unless another holder's lease is
running, so concurrent callers cannot both win; the same holder renews. At most 1000 active leases per artifact.
REST: `GET /api/artifacts/{id}/db` (readable documents and usage), `GET|POST /api/artifacts/{id}/db/{doc|query|write}`,
`GET /api/artifacts/{id}/db/rules?version=` → `{rules, version, inherited?}`, `PUT /api/artifacts/{id}/db/rules {rules}`.

Webhooks (members only): each new notification is POSTed to the user's https URL as `chat` (`{text}`, Slack,
Mattermost, Google Chat), `discord` (`{content}`), `text` (ntfy: plain body, `Title` and `Click` headers) or `json`
(`{id, event, title, excerpt, url, artifact, space?, actor, version?, comment_id?, created_at}`). Every request carries
`X-Vitrine-Event`, `X-Vitrine-Delivery` (the event's `id`, the same on retries) and
`X-Vitrine-Signature: sha256=<hex HMAC of the body with the webhook's secret>`.
A space can have a webhook too, set by its managers: it gets every `version` (the first one included, so new pages
show up), `comment` and `reply` on the space's pages, whoever follows them and whoever acted, plus `removed` when a
page goes to the trash or leaves the space. Its events carry both `artifact` and `space`. Private,
loopback and link-local addresses are refused after DNS resolution, redirects are not followed, and failures
(network, 5xx, 429) are retried twice; the last status shows in Settings.

Guests (`role: guest`) see only what is shared with them or in their spaces (plus public links), cannot create or fork artifacts or spaces,
cannot list users or groups, and get no emails. `default_role` in admin settings applies to new accounts.

The parent must check `event.source === iframe.contentWindow`.

## MCP

`POST /mcp` (Streamable HTTP, stateless; JSON responses, SSE for `events/stream`). Auth: PAT or OAuth access token.
Protocol `2026-07-28` (`server/discover`, version and client in `_meta`, headers checked against the body) and the
earlier revisions that open with `initialize`.
Unauthenticated calls get `401` + `WWW-Authenticate: Bearer resource_metadata=".../.well-known/oauth-protected-resource"`.
Tools: `guide`, `whoami`, `list_artifacts`, `get_artifact`, `read_artifact`, `publish_artifact`,
`list_files`, `read_file`, `follow_artifact`, `favorite_artifact`, `list_spaces`,
`edit_artifact`, `delete_artifact`, `share_artifact`, `list_versions`, `read_comments`, `read_all_comments`,
`reply_comment`, `resolve_comment`, `data_list`, `data_get`, `data_set`, `list_assets`, `upload_asset`,
`read_asset`, `delete_asset`, `copy_asset`, `copy_file`, `list_templates`, `create_from_template`, `db_whoami`,
`db_get`, `db_list`, `db_query`, `db_write`, `db_str_replace`, `db_usage`, `db_rules_get`, `db_rules_set`, `db_profiles`.

Events ([`io.modelcontextprotocol/events`](https://github.com/modelcontextprotocol/ext-events), push only, `2026-07-28` only):
`comment.created {id, session}` (artifact id) → `{session, comment_id, thread_id, artifact_id, artifact_title, author, agent?, excerpt,
url, created_at}`; `agent` is the MCP or API client that posted it, if one did.
Comments are read from the database, the broker only wakes the stream, so a reconnection with its cursor
(`<ms>.<comment id>`) gets what it missed. An agent comments as its user, so it names its `session` to
subscribe and in `reply_comment`, and each event repeats it: its own comments do not wake it. One made over MCP
without a session counts as the subscriber's when the author is the same user. Access and token are checked before each delivery and heartbeat.

## Visual identity (shared by app and kit)

- Fonts: Inter Variable (UI/body), Instrument Serif (display headings), JetBrains Mono (code).
  All bundled locally, no external font calls.
- Warm neutrals. Light: bg `#FBFAF8`, surface `#FFFFFF`, ink `#1B1A17`, muted `#6B6760`, border `#E8E5DF`.
  Dark: bg `#111110`, surface `#1A1918`, ink `#EDEBE7`, muted `#9A968F`, border `#2A2826`.
- Accent default `#E2553A` (vermilion), overridable by admins (`accent_color`).
- Radii 6/10/14/20, soft layered shadows, motion 160–240ms `cubic-bezier(.2,.8,.2,1)`.
- The app chrome stays quiet so artifacts are the hero.
