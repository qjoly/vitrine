package server

import (
	"context"
	"log/slog"
	"net/http/httptest"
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

func newTestServer(t *testing.T) *Server {
	t.Helper()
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
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	svc := &app.Service{Cfg: cfg, Store: store.New(d), Events: events.New(), Log: slog.New(slog.DiscardHandler), Secret: []byte(cfg.Secret)}
	return New(Options{Service: svc})
}

func TestOIDCRelinkOnIssuerChange(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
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

func TestOIDCLinkRevokesPreRegisteredPassword(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	squatter := &store.User{Email: "ceo@example.com", PasswordHash: "x"}
	if err := s.store.CreateUser(ctx, squatter); err != nil {
		t.Fatal(err)
	}
	if err := s.store.CreateToken(ctx, &store.Token{UserID: squatter.ID, Name: "t", Kind: "pat", Prefix: "vt_x"}, "vt_squatter"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.upsertOIDCUser(ctx, &auth.Identity{Issuer: "https://idp", Subject: "n", Email: "new@example.com", EmailVerified: false}); err == nil {
		t.Fatal("new account with an unverified email: want an error")
	}
	u, err := s.upsertOIDCUser(ctx, &auth.Identity{Issuer: "https://idp", Subject: "ceo", Email: "ceo@example.com", EmailVerified: true})
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != squatter.ID || u.PasswordHash != "" {
		t.Fatalf("link must drop the password: %+v", u)
	}
	if _, _, err := s.store.TokenBySecret(ctx, "vt_squatter", "pat"); err == nil {
		t.Fatal("tokens minted before the link must be revoked")
	}
	// Later logins with an unverified email keep the stored address.
	u, err = s.upsertOIDCUser(ctx, &auth.Identity{Issuer: "https://idp", Subject: "ceo", Email: "cfo@example.com", EmailVerified: false})
	if err != nil || u.Email != "ceo@example.com" {
		t.Fatalf("unverified email change: %v %v", u.Email, err)
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"/a/x?y=1":         "/a/x?y=1",
		"":                 "/",
		"https://evil":     "/",
		"//evil":           "/",
		"/\\evil":          "/",
		"/\t/evil.example": "/",
		"/\n/evil.example": "/",
		"javascript:alert": "/",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClientIP(t *testing.T) {
	for _, c := range []struct{ remote, xff, want string }{
		{"203.0.113.9:1", "1.2.3.4", "203.0.113.9"},             // public peer: headers ignored
		{"10.0.0.5:1", "1.2.3.4, 198.51.100.7", "198.51.100.7"}, // proxy appended the real client
		{"10.0.0.5:1", "198.51.100.7, 10.0.0.9", "198.51.100.7"},
		{"10.0.0.5:1", "192.168.1.20", "192.168.1.20"},
		{"10.0.0.5:1", "", "10.0.0.5"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := clientIP(r); got != c.want {
			t.Errorf("clientIP(%s, %q) = %s, want %s", c.remote, c.xff, got, c.want)
		}
	}
}

func TestOIDCCannotClaimDemoAccount(t *testing.T) {
	t.Setenv("VITRINE_DEMO", "true")
	s := newTestServer(t)
	id := &auth.Identity{Issuer: "https://idp", Subject: "x", Email: "Demo@Example.com", EmailVerified: true}
	if _, err := s.upsertOIDCUser(context.Background(), id); err == nil {
		t.Fatal("an SSO login must not link to the shared demo account")
	}
}
