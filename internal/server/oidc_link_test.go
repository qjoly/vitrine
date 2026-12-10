package server

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/auth"
	"github.com/qjoly/vitrine/internal/config"
	"github.com/qjoly/vitrine/internal/db"
	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/store"
)

func TestOIDCRelinkOnIssuerChange(t *testing.T) {
	t.Setenv("VITRINE_PUBLIC_URL", "http://vitrine.test")
	t.Setenv("VITRINE_SECRET", strings.Repeat("s", 40))
	t.Setenv("VITRINE_DATABASE_URL", "sqlite://"+filepath.Join(t.TempDir(), "t.db"))
	cfg, err := config.Load("test")
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	svc := &app.Service{Cfg: cfg, Store: store.New(d), Events: events.New(), Log: slog.New(slog.DiscardHandler), Secret: []byte(cfg.Secret)}
	s := New(Options{Service: svc})

	old := &auth.Identity{Issuer: "https://old", Subject: "a", Email: "ada@example.com", EmailVerified: true}
	u, err := s.upsertOIDCUser(ctx, old)
	if err != nil || u.Role != "admin" {
		t.Fatalf("first login: role=%v err=%v", u, err)
	}

	// Same issuer, other subject: still refused.
	if _, err := s.upsertOIDCUser(ctx, &auth.Identity{Issuer: "https://old", Subject: "b", Email: "ada@example.com", EmailVerified: true}); err == nil {
		t.Fatal("same issuer, new subject: want an error")
	}
	// New issuer, unverified email: refused.
	if _, err := s.upsertOIDCUser(ctx, &auth.Identity{Issuer: "https://new", Subject: "c", Email: "ada@example.com"}); err == nil {
		t.Fatal("unverified email: want an error")
	}
	// New issuer, verified email: same account, role kept.
	got, err := s.upsertOIDCUser(ctx, &auth.Identity{Issuer: "https://new", Subject: "c", Email: "ada@example.com", EmailVerified: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != u.ID || got.Role != "admin" || got.OIDCIssuer != "https://new" || got.OIDCSubject != "c" {
		t.Fatalf("relink: %+v", got)
	}
}
