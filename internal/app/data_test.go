package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qjoly/vitrine/internal/config"
	"github.com/qjoly/vitrine/internal/db"
	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/store"
)

func TestKVQuotaCountsOverwrites(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open("sqlite://" + filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	s := &Service{Cfg: &config.Config{}, Store: store.New(d), Events: events.New(), Log: slog.New(slog.DiscardHandler)}
	u := &store.User{Email: "ada@example.com"}
	if err := s.Store.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	a := &store.Artifact{OwnerID: u.ID, Title: "t", Visibility: "private"}
	if _, err := s.Store.CreateArtifact(ctx, a, &store.NewVersion{Files: map[string][]byte{"index.html": []byte("x")}, AuthorID: u.ID}); err != nil {
		t.Fatal(err)
	}
	big := json.RawMessage(`"` + strings.Repeat("x", 200<<10) + `"`)
	small := json.RawMessage(`"x"`)
	scope := store.UserScope(u.ID)

	// Each user scope holds 2 MB: the 11th 200 KB value is refused.
	var err2 error
	for i := 0; i < 11 && err2 == nil; i++ {
		err2 = s.kvWrite(ctx, a.ID, scope, string(rune('a'+i)), big, u.ID)
	}
	if AsError(err2).Status != 413 {
		t.Fatalf("user quota: want 413, got %v", err2)
	}
	// Shrinking a value is always allowed, growing it back is counted.
	if err := s.kvWrite(ctx, a.ID, scope, "a", small, u.ID); err != nil {
		t.Fatalf("shrink: %v", err)
	}
	if err := s.kvWrite(ctx, a.ID, scope, "a", big, u.ID); err != nil {
		t.Fatalf("regrow into freed space: %v", err)
	}
	if err := s.kvWrite(ctx, a.ID, scope, "b", json.RawMessage(`"`+strings.Repeat("x", 250<<10)+`"`), u.ID); err == nil {
		t.Fatal("overwrite growth past the quota must fail")
	}
}
