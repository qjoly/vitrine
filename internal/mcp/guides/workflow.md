# Workflow and tool reference

## The loop

1. **Prepare** (once per session): `guide {topic: "pages"}`, `guide {topic: "design"}`, then the topic for
   the shape you build (`canvas`, `kit`, `react`, `markdown`, `dataviz`, `slides`…). Consider `list_templates` for a head start.
2. **Publish**: `publish_artifact {title, content}` → returns `id`, `version {id, number}`, `url`.
   New artifacts are private to the user. Give the user the `url` every time.
3. **Share** only when asked: `share_artifact {id, visibility: "org"}` or add people/groups.
4. **Iterate**:
   - Small change → `edit_artifact {id, base_version, edits: [{old_text, new_text}]}`. `old_text` must
     match exactly once: copy it from `read_artifact`, include enough surrounding lines to be unique.
   - Several files or a rewrite → `publish_artifact {id, base_version, files, mode: "patch"}`
     (`patch` keeps unlisted files; `replace` drops them; `remove` deletes paths).
   - Always pass `base_version` = the version id from your last result. On `conflict` someone else
     published: `read_artifact` again, re-apply your change on the new content, retry.
5. **Feedback**: `read_comments {id}` (or `read_all_comments` across artifacts) → fix → `reply_comment {id, parent_id, session, body: "Fixed in v4: …"}` →
   `resolve_comment {comment_id}`. Comments may carry an `anchor` (CSS selector + quoted text) pointing at
   the element they are about; versions tell you which version the reviewer saw.
   If you can subscribe to MCP events, subscribe to `comment.created {id, session}` once per artifact: a new comment, from
   a person or another agent, then wakes you. `session` (8+ random characters, always the same,
   repeated in each event) keeps your own replies out. Don't answer another agent just to acknowledge.
6. **Data**: pages that collect input store it in artifact storage. `data_list {id, scope: "shared"}` to read
   responses, then summarize or build a results page.

Prefer one artifact per deliverable and new versions over new artifacts: links stay stable and history is kept.

## Tools

| Tool | Input | Notes |
|---|---|---|
| `guide` | `{topic?}` | No topic → index. Topics: pages, design, canvas, kit, runtime, react, markdown, dataviz, diagrams, editorial, slides, workflow |
| `whoami` | `{}` | Current user, instance URLs |
| `list_artifacts` | `{query?, filter?: all\|mine\|shared\|org\|favorites\|recent\|templates, tag?, space?, limit?}` | Find existing work before creating duplicates. `space`: a space id, or `none` for personal ones |
| `list_spaces` | `{}` | Team spaces the user belongs to, with their role. Space members get access to every artifact in it |
| `get_artifact` | `{id}` | Metadata, current version, files, url |
| `read_artifact` | `{id, path?, version?, offset?, limit?}` | File content (default entry file, current version). `offset`/`limit` in lines for big files |
| `list_files` | `{id, version?}` | Files of a version with `size`, `content_type`, `sha256`, and the `entry` |
| `read_file` | `{id, path \| paths, version?, offset?, limit?, max_bytes?, byte_offset?}` | Text as text, pictures as images, other files as base64; `paths` reads up to 32 files whole |
| `publish_artifact` | `{id?, base_version?, title?, description?, icon?, tags?, visibility?: private\|org\|public, content?, path?, files?: [{path, content, encoding?: utf8\|base64}], remove?: [path], mode?: patch\|replace, message?, space?, db_rules?}` | Omit `id` to create. `content` = shortcut for one file at `path` (default `index.html`). `message` = short changelog line. `space` = space id (`none` takes it out), only when asked: needs owner + editor of the space |
| `edit_artifact` | `{id, base_version, path?, edits: [{old_text, new_text}], message?, db_rules?}` | Exact string replacement, applied in order, each `old_text` must match once |
| `restore_version` | `{id, version}` | Creates a new version from an old one |
| `delete_artifact` | `{id}` | Moves to trash. Only when the user explicitly asks |
| `share_artifact` | `{id, visibility?, add?: [{email? \| group?, role?: viewer\|editor}], remove?: [{email? \| group?}]}` | Only when the user asks. `public` = anyone with the link (if the admin allows) |
| `list_versions` | `{id}` | Version history with authors and messages |
| `follow_artifact` | `{id, following?}` | Notifications for new comments and versions (app, email, webhook). `false` mutes. Only when asked |
| `favorite_artifact` | `{id, favorite?}` | Adds to the user's Favorites; `false` removes. Only when asked |
| `read_comments` | `{id, include_resolved?}` | Threads with replies, anchors, versions |
| `read_all_comments` | `{include_resolved?, since?, limit?}` | Open threads on every artifact you own or edit, most recent first. Pass the previous `read_at` as `since` |
| `reply_comment` | `{id, body, parent_id?, session?}` | `id` = artifact. Without `parent_id` starts a new thread. `session` = the one you subscribed to `comment.created` with |
| `resolve_comment` | `{comment_id, resolved?}` | `resolved: false` reopens |
| `data_list` | `{id, scope?: shared\|all, prefix?}` | Storage entries `{scope, key, value, updated_at, updated_by}` |
| `data_get` | `{id, key, scope?}` | `scope` defaults to `shared` |
| `data_set` | `{id, key, value, scope?}` | Seed or fix data (e.g. initial poll options) |
| `data_delete` | `{id, key, scope?}` | |
| `db_get` / `db_list` / `db_query` | `{id, path}` / `{id, collection, limit?, cursor?}` / `{…, where?, order_by?}` | Page database documents you may read, each with its `version`. `as_level?: viewer\|editor` tests the rules |
| `db_write` | `{id, ops: [{op: set\|merge\|update\|delete, path, data?, if_version?}]}` | All or none. `if_version` is required on documents that exist. `{op: acquire, path, holder, ttl_ms?, data?}` alone takes a lease |
| `db_str_replace` | `{id, path, field, old_str, new_str, replace_all?, if_version?}` | Edit one text field in place |
| `db_rules_get` / `db_rules_set` | `{id, version?}` / `{id, rules: [{path, read?, write?}]}` | Who reads and writes which path (editors), per version; set changes the live version in place. See the `runtime` guide |
| `db_whoami` / `db_usage` / `db_profiles` | `{id}` / `{id}` / `{id, ids}` | Your id and level, document count and limits, names behind user ids |
| `list_assets` | `{id}` | Uploaded files `{id, path, name, content_type, size}`; use `path` (`_blob/<id>`) in the page |
| `upload_asset` | `{id, files: [{name, content, encoding?: utf8\|base64}]}` | Add 1-10 files outside versions; returns each `path` |
| `read_asset` | `{id, asset_id, byte_offset?, max_bytes?}` | Text as text, pictures as images, other types as base64; large files in parts (`next_byte_offset`, `sha256`) |
| `delete_asset` | `{id, asset_id}` | Deletes the file for every page using it. Only when asked |
| `copy_asset` | `{id, from, ids? \| paths?}` | Copy 1-10 uploaded files (`ids`) or published pictures, fonts, media, JSON (`paths`) of `from` into `id`'s files. Returns each `path` |
| `copy_file` | `{id, base_version, from, files: [{from_path, as?}], message?}` | Copy 1-6 published files of `from` into `id` as a new version. Not the entry document: fork for that |
| `list_templates` | `{}` | Curated starting points (dashboard, design canvas, poll, RFC, deck, React app, survey…) |
| `create_from_template` | `{template_id, title?}` | Copies a template into a new private artifact you can edit |

Results include `id`, `version` (`id` + `number`) and `url`.

## Etiquette

- Say what you published and give the link: "Published v3 — <url>".
- Write a `message` on each version ("Add churn chart; fix mobile table").
- Don't change `visibility`, sharing, or delete anything unless the user asked.
- Copy files from someone else's artifact only when the user asked for them.
- Don't overwrite someone else's recent version blindly: check `list_versions` when a conflict happens.
- Keep artifacts tidy: `title` as a clear noun phrase, 1–3 `tags`, one emoji `icon` max.
