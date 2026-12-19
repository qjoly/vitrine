package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDigestMigration(t *testing.T) {
	ctx := context.Background()
	d, err := Open("sqlite://" + filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = all[:6]
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	q := d.Q()
	for _, s := range []string{
		`INSERT INTO users (id, email, created_at) VALUES ('u', 'u@example.com', 1), ('v', 'v@example.com', 1)`,
		`INSERT INTO artifacts (id, owner_id, title, created_at, updated_at) VALUES ('a', 'u', 'A', 1, 1)`,
		`INSERT INTO notify_prefs (user_id, email) VALUES ('u', 0), ('v', 1)`,
		`INSERT INTO artifact_views (user_id, artifact_id, viewed_at) VALUES ('v', 'a', 42)`,
	} {
		if _, err := q.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	migrations = all
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	// Whoever turned email off does not start getting a digest.
	var u, v int
	var first int64
	if err := q.Row(ctx, `SELECT (SELECT digest FROM notify_prefs WHERE user_id = 'u'), (SELECT digest FROM notify_prefs WHERE user_id = 'v'),
		(SELECT first_viewed_at FROM artifact_views)`).Scan(&u, &v, &first); err != nil || u != 0 || v != 1 || first != 42 {
		t.Fatalf("digest u=%d v=%d first=%d %v", u, v, first, err)
	}
}

func TestAssetsKeyMigration(t *testing.T) {
	ctx := context.Background()
	// VITRINE_TEST_POSTGRES runs it against an empty Postgres database instead.
	url := os.Getenv("VITRINE_TEST_POSTGRES")
	if url == "" {
		url = "sqlite://" + filepath.Join(t.TempDir(), "m.db")
	}
	d, err := Open(url)
	if err != nil {
		t.Fatal(err)
	}
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = all[:2]
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	q := d.Q()
	for _, s := range []string{
		`INSERT INTO users (id, email, created_at) VALUES ('u', 'u@example.com', 1)`,
		`INSERT INTO artifacts (id, owner_id, title, created_at, updated_at) VALUES ('a', 'u', 'A', 1, 1)`,
		`INSERT INTO artifacts (id, owner_id, title, created_at, updated_at) VALUES ('b', 'u', 'B', 1, 1)`,
		`INSERT INTO assets (id, artifact_id, content_type, size, blob_sha, created_at) VALUES ('x', 'a', 'image/png', 3, 'sha', 1)`,
	} {
		if _, err := q.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	migrations = all
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	// The same id may now live in two artifacts, and existing rows survive.
	if _, err := q.Exec(ctx, `INSERT INTO assets (id, artifact_id, content_type, size, blob_sha, created_at) VALUES ('x', 'b', 'image/png', 3, 'sha', 1)`); err != nil {
		t.Fatalf("same id in another artifact: %v", err)
	}
	if _, err := q.Exec(ctx, `INSERT INTO assets (id, artifact_id, content_type, size, blob_sha, created_at) VALUES ('x', 'a', 'image/png', 3, 'sha', 1)`); err == nil {
		t.Fatal("ids must stay unique within an artifact")
	}
	var n int
	if err := q.Row(ctx, `SELECT COUNT(*) FROM assets`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("rows: %d %v", n, err)
	}
	if _, err := q.Exec(ctx, `DELETE FROM artifacts WHERE id = 'a'`); err != nil {
		t.Fatal(err)
	}
	if err := q.Row(ctx, `SELECT COUNT(*) FROM assets`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("cascade: %d %v", n, err)
	}
}

func TestSpacesMigration(t *testing.T) {
	ctx := context.Background()
	url := os.Getenv("VITRINE_TEST_POSTGRES")
	if url == "" {
		url = "sqlite://" + filepath.Join(t.TempDir(), "m.db")
	}
	d, err := Open(url)
	if err != nil {
		t.Fatal(err)
	}
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = all[:7]
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	q := d.Q()
	for _, s := range []string{
		`INSERT INTO users (id, email, created_at) VALUES ('u', 'u@example.com', 1)`,
		`INSERT INTO artifacts (id, owner_id, title, created_at, updated_at) VALUES ('a', 'u', 'A', 1, 1)`,
	} {
		if _, err := q.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	migrations = all
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	// Existing artifacts stay personal.
	var n int
	if err := q.Row(ctx, `SELECT COUNT(*) FROM artifacts WHERE space_id IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("space_id: %d %v", n, err)
	}
	for _, s := range []string{
		`INSERT INTO spaces (id, name, created_at, updated_at) VALUES ('s', 'S', 1, 1)`,
		`INSERT INTO space_members (space_id, principal_type, principal, role, created_at) VALUES ('s', 'user', 'u', 'manager', 1)`,
		`UPDATE artifacts SET space_id = 's' WHERE id = 'a'`,
	} {
		if _, err := q.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := q.Exec(ctx, `INSERT INTO space_members (space_id, principal_type, principal, role, created_at) VALUES ('s', 'user', 'u', 'viewer', 1)`); err == nil {
		t.Fatal("a principal is a member once")
	}
}

func TestNotificationsSpaceMigration(t *testing.T) {
	ctx := context.Background()
	d, err := Open("sqlite://" + filepath.Join(t.TempDir(), "n.db"))
	if err != nil {
		t.Fatal(err)
	}
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = all[:8]
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	q := d.Q()
	for _, s := range []string{
		`INSERT INTO users (id, email, created_at) VALUES ('u', 'u@example.com', 1)`,
		`INSERT INTO artifacts (id, owner_id, title, created_at, updated_at) VALUES ('a', 'u', 'A', 1, 1)`,
		`INSERT INTO notifications (id, user_id, artifact_id, kind, ref, created_at) VALUES ('n', 'u', 'a', 'version', '2', 7)`,
	} {
		if _, err := q.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	migrations = all
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var art, ref string
	var created int64
	if err := q.Row(ctx, `SELECT artifact_id, ref, created_at FROM notifications WHERE id = 'n'`).Scan(&art, &ref, &created); err != nil || art != "a" || ref != "2" || created != 7 {
		t.Fatalf("kept notification: %q %q %d %v", art, ref, created, err)
	}
	// Space notifications cascade with their space; artifact ones still cascade with theirs.
	for _, s := range []string{
		`INSERT INTO spaces (id, name, created_at, updated_at) VALUES ('s', 'S', 1, 1)`,
		`INSERT INTO notifications (id, user_id, space_id, kind, created_at) VALUES ('m', 'u', 's', 'space', 8)`,
		`DELETE FROM spaces WHERE id = 's'`,
		`DELETE FROM artifacts WHERE id = 'a'`,
	} {
		if _, err := q.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := q.Row(ctx, `SELECT COUNT(*) FROM notifications`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("cascade: %d left, %v", n, err)
	}
}

func TestVersionedRulesMigration(t *testing.T) {
	ctx := context.Background()
	url := os.Getenv("VITRINE_TEST_POSTGRES")
	if url == "" {
		url = "sqlite://" + filepath.Join(t.TempDir(), "m.db")
	}
	d, err := Open(url)
	if err != nil {
		t.Fatal(err)
	}
	all := migrations
	t.Cleanup(func() { migrations = all })
	migrations = all[:9]
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	q := d.Q()
	for _, s := range []string{
		`INSERT INTO users (id, email, created_at) VALUES ('u', 'u@example.com', 1)`,
		`INSERT INTO artifacts (id, owner_id, title, current_version_id, created_at, updated_at) VALUES ('a', 'u', 'A', 'a2', 1, 1), ('b', 'u', 'B', 'b1', 1, 1)`,
		`INSERT INTO versions (id, artifact_id, number, author_id, created_at) VALUES ('a1', 'a', 1, 'u', 1), ('a2', 'a', 2, 'u', 1), ('b1', 'b', 1, 'u', 1)`,
		`INSERT INTO db_rules (artifact_id, rules, updated_at) VALUES ('a', '[{"path":"votes","write":"owner"}]', 1)`,
	} {
		if _, err := q.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	migrations = all
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	// The rules land on the live version; older versions declare none, so they keep running with them.
	rows, err := q.Query(ctx, `SELECT id, COALESCE(db_rules, 'none') FROM versions ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for rows.Next() {
		var id, rules string
		if err := rows.Scan(&id, &rules); err != nil {
			t.Fatal(err)
		}
		got[id] = rules
	}
	rows.Close()
	if got["a2"] != `[{"path":"votes","write":"owner"}]` || got["a1"] != "none" || got["b1"] != "none" {
		t.Fatalf("rules: %v", got)
	}
	if _, err := q.Exec(ctx, `SELECT 1 FROM db_rules`); err == nil {
		t.Fatal("db_rules is gone")
	}
	if _, err := q.Exec(ctx, `INSERT INTO db_leases (artifact_id, path, holder, expires_at) VALUES ('a', 'x/y', 'h', 1)`); err != nil {
		t.Fatal(err)
	}
}
