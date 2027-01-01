package db

import (
	"context"
	"fmt"
	"strings"
)

// migrations are applied in order; never edit a released entry, append a new one.
var migrations = []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5, schemaV6, schemaV7, schemaV8, schemaV9, schemaV10, schemaV11, schemaV12}

const schemaV1 = `
CREATE TABLE users (
  id TEXT PRIMARY KEY,
  email TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL DEFAULT '',
  avatar_url TEXT NOT NULL DEFAULT '',
  password_hash TEXT NOT NULL DEFAULT '',
  oidc_issuer TEXT NOT NULL DEFAULT '',
  oidc_subject TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL DEFAULT 'member',
  groups_json TEXT NOT NULL DEFAULT '[]',
  disabled INTEGER NOT NULL DEFAULT 0,
  system INTEGER NOT NULL DEFAULT 0,
  created_at BIGINT NOT NULL,
  last_login_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX users_oidc ON users(oidc_issuer, oidc_subject);

CREATE TABLE sessions (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at BIGINT NOT NULL,
  expires_at BIGINT NOT NULL,
  user_agent TEXT NOT NULL DEFAULT '',
  ip TEXT NOT NULL DEFAULT ''
);
CREATE INDEX sessions_user ON sessions(user_id);

CREATE TABLE api_tokens (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  prefix TEXT NOT NULL DEFAULT '',
  client_id TEXT NOT NULL DEFAULT '',
  grant_id TEXT NOT NULL DEFAULT '',
  created_at BIGINT NOT NULL,
  last_used_at BIGINT NOT NULL DEFAULT 0,
  expires_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX api_tokens_user ON api_tokens(user_id);
CREATE INDEX api_tokens_grant ON api_tokens(grant_id);

CREATE TABLE oauth_clients (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  redirect_uris TEXT NOT NULL,
  created_at BIGINT NOT NULL
);

CREATE TABLE oauth_codes (
  code_hash TEXT PRIMARY KEY,
  client_id TEXT NOT NULL,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  redirect_uri TEXT NOT NULL,
  challenge TEXT NOT NULL,
  scope TEXT NOT NULL DEFAULT '',
  expires_at BIGINT NOT NULL
);

CREATE TABLE artifacts (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL REFERENCES users(id),
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  icon TEXT NOT NULL DEFAULT '',
  tags_json TEXT NOT NULL DEFAULT '[]',
  visibility TEXT NOT NULL DEFAULT 'private',
  is_template INTEGER NOT NULL DEFAULT 0,
  kind TEXT NOT NULL DEFAULT 'html',
  current_version_id TEXT NOT NULL DEFAULT '',
  version_count INTEGER NOT NULL DEFAULT 0,
  forked_from TEXT NOT NULL DEFAULT '',
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  deleted_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX artifacts_owner ON artifacts(owner_id, updated_at);
CREATE INDEX artifacts_visibility ON artifacts(visibility, updated_at);

CREATE TABLE artifact_shares (
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  principal_type TEXT NOT NULL,
  principal TEXT NOT NULL,
  role TEXT NOT NULL,
  created_at BIGINT NOT NULL,
  PRIMARY KEY (artifact_id, principal_type, principal)
);
CREATE INDEX shares_principal ON artifact_shares(principal_type, principal);

CREATE TABLE versions (
  id TEXT PRIMARY KEY,
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  number INTEGER NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  message TEXT NOT NULL DEFAULT '',
  author_id TEXT NOT NULL,
  via TEXT NOT NULL DEFAULT 'web',
  client TEXT NOT NULL DEFAULT '',
  size BIGINT NOT NULL DEFAULT 0,
  file_count INTEGER NOT NULL DEFAULT 0,
  entry TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT 'html',
  created_at BIGINT NOT NULL,
  UNIQUE (artifact_id, number)
);

CREATE TABLE version_files (
  version_id TEXT NOT NULL REFERENCES versions(id) ON DELETE CASCADE,
  path TEXT NOT NULL,
  blob_sha TEXT NOT NULL,
  size BIGINT NOT NULL,
  content_type TEXT NOT NULL,
  PRIMARY KEY (version_id, path)
);
CREATE INDEX version_files_blob ON version_files(blob_sha);

CREATE TABLE blobs (
  sha TEXT PRIMARY KEY,
  size BIGINT NOT NULL,
  data {{BLOB}} NOT NULL
);

CREATE TABLE comments (
  id TEXT PRIMARY KEY,
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  parent_id TEXT NOT NULL DEFAULT '',
  version_id TEXT NOT NULL DEFAULT '',
  author_id TEXT NOT NULL,
  body TEXT NOT NULL,
  anchor_json TEXT NOT NULL DEFAULT '',
  resolved_at BIGINT NOT NULL DEFAULT 0,
  resolved_by TEXT NOT NULL DEFAULT '',
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL
);
CREATE INDEX comments_artifact ON comments(artifact_id, created_at);

CREATE TABLE kv (
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  scope TEXT NOT NULL,
  k TEXT NOT NULL,
  value TEXT NOT NULL,
  updated_at BIGINT NOT NULL,
  updated_by TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (artifact_id, scope, k)
);

CREATE TABLE favorites (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  created_at BIGINT NOT NULL,
  PRIMARY KEY (user_id, artifact_id)
);

CREATE TABLE artifact_views (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  viewed_at BIGINT NOT NULL,
  PRIMARY KEY (user_id, artifact_id)
);
CREATE INDEX artifact_views_user ON artifact_views(user_id, viewed_at);

CREATE TABLE audit_log (
  id {{SERIAL}},
  at BIGINT NOT NULL,
  actor_id TEXT NOT NULL DEFAULT '',
  action TEXT NOT NULL,
  target_type TEXT NOT NULL DEFAULT '',
  target_id TEXT NOT NULL DEFAULT '',
  target_label TEXT NOT NULL DEFAULT '',
  ip TEXT NOT NULL DEFAULT '',
  details TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX audit_log_at ON audit_log(at);

CREATE TABLE settings (
  k TEXT PRIMARY KEY,
  v TEXT NOT NULL
);
`

// schemaV2 adds files uploaded by artifact pages, stored outside versions.
const schemaV2 = `
CREATE TABLE assets (
  id TEXT PRIMARY KEY,
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  owner_id TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  content_type TEXT NOT NULL,
  size BIGINT NOT NULL,
  blob_sha TEXT NOT NULL,
  created_at BIGINT NOT NULL
);
CREATE INDEX assets_artifact ON assets(artifact_id, created_at);
CREATE INDEX assets_blob ON assets(blob_sha);
`

// schemaV3 keys assets by artifact, so a fork keeps the same ids and the page's links still resolve.
const schemaV3 = `
CREATE TABLE assets_v3 (
  id TEXT NOT NULL,
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  owner_id TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  content_type TEXT NOT NULL,
  size BIGINT NOT NULL,
  blob_sha TEXT NOT NULL,
  created_at BIGINT NOT NULL,
  PRIMARY KEY (artifact_id, id)
);
INSERT INTO assets_v3 (id, artifact_id, owner_id, name, content_type, size, blob_sha, created_at)
  SELECT id, artifact_id, owner_id, name, content_type, size, blob_sha, created_at FROM assets;
DROP TABLE assets;
ALTER TABLE assets_v3 RENAME TO assets;
CREATE INDEX assets_artifact ON assets(artifact_id, created_at);
CREATE INDEX assets_blob ON assets(blob_sha);
`

// schemaV4 adds follows, the notification inbox and email preferences.
const schemaV4 = `
CREATE TABLE follows (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  active INTEGER NOT NULL,
  created_at BIGINT NOT NULL,
  PRIMARY KEY (user_id, artifact_id)
);
CREATE INDEX follows_artifact ON follows(artifact_id);

CREATE TABLE notifications (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  actor_id TEXT NOT NULL DEFAULT '',
  ref TEXT NOT NULL DEFAULT '',
  excerpt TEXT NOT NULL DEFAULT '',
  created_at BIGINT NOT NULL,
  read_at BIGINT NOT NULL DEFAULT 0
);
CREATE INDEX notifications_user ON notifications(user_id, created_at);
CREATE INDEX notifications_ref ON notifications(artifact_id, ref);

CREATE TABLE notify_prefs (
  user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  email INTEGER NOT NULL
);
`

// schemaV5 adds a notification webhook per user.
const schemaV5 = `
ALTER TABLE notify_prefs ADD COLUMN webhook_url TEXT NOT NULL DEFAULT '';
ALTER TABLE notify_prefs ADD COLUMN webhook_format TEXT NOT NULL DEFAULT '';
ALTER TABLE notify_prefs ADD COLUMN webhook_secret TEXT NOT NULL DEFAULT '';
ALTER TABLE notify_prefs ADD COLUMN webhook_status TEXT NOT NULL DEFAULT '';
ALTER TABLE notify_prefs ADD COLUMN webhook_at BIGINT NOT NULL DEFAULT 0
`

// schemaV6 adds the page database: JSON documents by path, and per-artifact access rules.
const schemaV6 = `
CREATE TABLE db_docs (
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  path TEXT NOT NULL,
  parent TEXT NOT NULL,
  data TEXT NOT NULL,
  version BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  updated_by TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (artifact_id, path)
);
CREATE INDEX db_docs_parent ON db_docs(artifact_id, parent, path);
CREATE TABLE db_rules (
  artifact_id TEXT PRIMARY KEY REFERENCES artifacts(id) ON DELETE CASCADE,
  rules TEXT NOT NULL,
  updated_at BIGINT NOT NULL,
  updated_by TEXT NOT NULL DEFAULT ''
)
`

// schemaV7 adds the weekly digest preference (off for those who turned email off) and first views.
const schemaV7 = `
ALTER TABLE notify_prefs ADD COLUMN digest INTEGER NOT NULL DEFAULT 1;
UPDATE notify_prefs SET digest = email;
ALTER TABLE artifact_views ADD COLUMN first_viewed_at BIGINT NOT NULL DEFAULT 0;
UPDATE artifact_views SET first_viewed_at = viewed_at;
CREATE INDEX artifact_views_artifact ON artifact_views(artifact_id, viewed_at)
`

// schemaV8 adds spaces: shared containers of artifacts with their own members.
const schemaV8 = `
CREATE TABLE spaces (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  icon TEXT NOT NULL DEFAULT '',
  created_by TEXT NOT NULL DEFAULT '',
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL
);
CREATE TABLE space_members (
  space_id TEXT NOT NULL REFERENCES spaces(id) ON DELETE CASCADE,
  principal_type TEXT NOT NULL,
  principal TEXT NOT NULL,
  role TEXT NOT NULL,
  created_at BIGINT NOT NULL,
  PRIMARY KEY (space_id, principal_type, principal)
);
CREATE INDEX space_members_principal ON space_members(principal_type, principal);
ALTER TABLE artifacts ADD COLUMN space_id TEXT;
CREATE INDEX artifacts_space ON artifacts(space_id, updated_at)
`

// schemaV9 lets a notification point at a space instead of an artifact. SQLite cannot drop
// NOT NULL, so the table is rebuilt.
const schemaV9 = `
CREATE TABLE notifications_v9 (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  artifact_id TEXT REFERENCES artifacts(id) ON DELETE CASCADE,
  space_id TEXT REFERENCES spaces(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  actor_id TEXT NOT NULL DEFAULT '',
  ref TEXT NOT NULL DEFAULT '',
  excerpt TEXT NOT NULL DEFAULT '',
  created_at BIGINT NOT NULL,
  read_at BIGINT NOT NULL DEFAULT 0
);
INSERT INTO notifications_v9 (id, user_id, artifact_id, kind, actor_id, ref, excerpt, created_at, read_at)
  SELECT id, user_id, artifact_id, kind, actor_id, ref, excerpt, created_at, read_at FROM notifications;
DROP TABLE notifications;
ALTER TABLE notifications_v9 RENAME TO notifications;
CREATE INDEX notifications_user ON notifications(user_id, created_at);
CREATE INDEX notifications_ref ON notifications(artifact_id, ref);
CREATE INDEX notifications_space ON notifications(space_id)
`

// schemaV10 moves database rules onto versions (NULL: the version declares none, so the live
// version's apply) and adds document leases. Existing rules land on each artifact's live version.
const schemaV10 = `
ALTER TABLE versions ADD COLUMN db_rules TEXT;
UPDATE versions SET db_rules = (SELECT r.rules FROM db_rules r WHERE r.artifact_id = versions.artifact_id)
  WHERE id IN (SELECT a.current_version_id FROM artifacts a JOIN db_rules r ON r.artifact_id = a.id);
DROP TABLE db_rules;
CREATE TABLE db_leases (
  artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
  path TEXT NOT NULL,
  holder TEXT NOT NULL,
  expires_at BIGINT NOT NULL,
  PRIMARY KEY (artifact_id, path)
)
`

// schemaV11 adds a webhook per space, managed by its managers.
const schemaV11 = `
CREATE TABLE space_webhooks (
  space_id TEXT PRIMARY KEY REFERENCES spaces(id) ON DELETE CASCADE,
  url TEXT NOT NULL,
  format TEXT NOT NULL,
  secret TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT '',
  at BIGINT NOT NULL DEFAULT 0
)
`

// schemaV12 records what posted a comment, so an agent session is not woken by its own.
const schemaV12 = `
ALTER TABLE comments ADD COLUMN via TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN client TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN session TEXT NOT NULL DEFAULT ''
`

func (d *DB) Migrate(ctx context.Context) error {
	q := d.Q()
	if _, err := q.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`); err != nil {
		return err
	}
	var current int
	if err := q.Row(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return err
	}
	for i := current; i < len(migrations); i++ {
		stmts := d.expand(migrations[i])
		err := d.InTx(ctx, func(q Q) error {
			for _, s := range stmts {
				if _, err := q.Exec(ctx, s); err != nil {
					return fmt.Errorf("migration %d: %w\n%s", i+1, err, s)
				}
			}
			_, err := q.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES (?)`, i+1)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) expand(schema string) []string {
	r := strings.NewReplacer("{{BLOB}}", "BLOB", "{{SERIAL}}", "INTEGER PRIMARY KEY AUTOINCREMENT")
	if d.Dialect == Postgres {
		r = strings.NewReplacer("{{BLOB}}", "BYTEA", "{{SERIAL}}", "BIGSERIAL PRIMARY KEY")
	}
	var out []string
	for _, s := range strings.Split(r.Replace(schema), ";") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
