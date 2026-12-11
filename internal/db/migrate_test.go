package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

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
