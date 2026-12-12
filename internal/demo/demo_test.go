package demo

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/auth"
	"github.com/qjoly/vitrine/internal/config"
	"github.com/qjoly/vitrine/internal/db"
	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/store"
)

func newService(t *testing.T) *app.Service {
	t.Helper()
	t.Setenv("VITRINE_SECRET", strings.Repeat("s", 40))
	t.Setenv("VITRINE_DATABASE_URL", "sqlite://"+filepath.Join(t.TempDir(), "t.db"))
	t.Setenv("VITRINE_DEMO", "true")
	cfg, err := config.Load("test")
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &app.Service{Cfg: cfg, Store: store.New(d), Events: events.New(), Log: slog.New(slog.DiscardHandler), Secret: []byte(cfg.Secret)}
}

func TestSeedShowcase(t *testing.T) {
	ctx := context.Background()
	svc := newService(t)
	start := time.Now()
	if err := Seed(ctx, svc); err != nil {
		t.Fatal(err)
	}

	me, err := svc.Store.UserByEmail(ctx, svc.Cfg.Demo.Email)
	if err != nil {
		t.Fatal(err)
	}
	if me.Role != "member" || !auth.CheckPassword(me.PasswordHash, svc.Cfg.Demo.Password) {
		t.Fatalf("demo account: role %q, password must match the config", me.Role)
	}
	other, _ := svc.Store.UserByEmail(ctx, "maya.chen@example.com")
	if other == nil || other.PasswordHash != "" {
		t.Fatal("teammates exist and cannot sign in")
	}

	arts, _, err := svc.Store.ListArtifacts(ctx, store.ListParams{UserID: me.ID, Filter: "all", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(arts) < 8 {
		t.Fatalf("demo account sees %d artifacts", len(arts))
	}
	var resolved, replies int
	for _, a := range arts {
		if a.CreatedAt > a.UpdatedAt || a.UpdatedAt > start.UnixMilli() || a.CreatedAt < start.Add(-31*24*time.Hour).UnixMilli() {
			t.Errorf("%s: timestamps not spread over the past days (%d, %d)", a.Title, a.CreatedAt, a.UpdatedAt)
		}
		vs, err := svc.Store.Versions(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range vs {
			if v.Message == "" {
				t.Errorf("%s v%d has no message", a.Title, v.Number)
			}
			files, _ := svc.Store.Files(ctx, v.ID)
			for _, f := range files {
				_, b, err := svc.Store.ReadFile(ctx, v.ID, f.Path)
				if err != nil {
					t.Fatal(err)
				}
				if m := placeholder.Find(b); m != nil {
					t.Errorf("%s v%d %s: unexpanded %s", a.Title, v.Number, f.Path, m)
				}
			}
		}
		cs, _ := svc.Store.Comments(ctx, a.ID)
		for _, c := range cs {
			if c.ResolvedAt > 0 {
				resolved++
			}
			if c.ParentID != "" {
				replies++
			}
		}
	}
	if resolved == 0 || replies == 0 {
		t.Fatalf("want resolved threads and replies, got %d and %d", resolved, replies)
	}
	for _, f := range []string{"mine", "shared", "favorites", "recent"} {
		got, _, err := svc.Store.ListArtifacts(ctx, store.ListParams{UserID: me.ID, Filter: f, Limit: 100})
		if err != nil || len(got) == 0 {
			t.Errorf("home filter %q is empty (%v)", f, err)
		}
	}

	// A restart must not seed twice.
	if err := Seed(ctx, svc); err != nil {
		t.Fatal(err)
	}
	again, _, _ := svc.Store.ListArtifacts(ctx, store.ListParams{UserID: me.ID, Filter: "all", Limit: 100})
	if len(again) != len(arts) {
		t.Fatalf("second seed changed the artifacts: %d then %d", len(arts), len(again))
	}
}

// The public showcase keeps its link through the nightly reset and stays as seeded.
func TestSeedPublicShowcase(t *testing.T) {
	ctx := context.Background()
	var first *store.Artifact
	for range 2 {
		svc := newService(t) // a fresh database, as after the nightly reset
		if err := Seed(ctx, svc); err != nil {
			t.Fatal(err)
		}
		a, err := svc.Store.Artifact(ctx, "welcome")
		if err != nil {
			t.Fatal(err)
		}
		owner, _ := svc.Store.User(ctx, a.OwnerID)
		// Link cards name the owner: a neutral account, not a made-up person.
		if a.Visibility != "public" || owner == nil || owner.Name != "Vitrine" || owner.PasswordHash != "" {
			t.Fatalf("welcome: visibility %q, owner %v", a.Visibility, owner)
		}
		if n := utf8.RuneCountInString(a.Description); n == 0 || n > 160 {
			t.Fatalf("description for link cards: %d characters", n)
		}
		if role, _ := svc.Role(ctx, a, &app.Actor{}); role != "viewer" {
			t.Fatalf("signed-out role: %q", role)
		}
		keys, _, _ := svc.Store.KVCount(ctx, a.ID, "")
		docs, _, _ := svc.Store.DocUsage(ctx, a.ID, "")
		if keys+docs > 0 {
			t.Fatalf("the showcase is static: %d keys, %d documents", keys, docs)
		}
		if first != nil && (a.Title != first.Title || a.VersionCount != first.VersionCount) {
			t.Fatalf("reseed changed the showcase: %q v%d, then %q v%d", first.Title, first.VersionCount, a.Title, a.VersionCount)
		}
		first = a
	}
}

func TestSeedLeavesUsedDatabaseAlone(t *testing.T) {
	ctx := context.Background()
	svc := newService(t)
	if err := svc.Store.CreateUser(ctx, &store.User{Email: "ada@example.com", Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	if err := Seed(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Store.UserByEmail(ctx, svc.Cfg.Demo.Email); err == nil {
		t.Fatal("the demo account must only be created on an empty database")
	}
	if n, _ := svc.Store.CountUsers(ctx); n != 1 {
		t.Fatalf("users: %d", n)
	}
}

func TestParseAgo(t *testing.T) {
	for in, want := range map[string]time.Duration{"3d4h": 76 * time.Hour, "2h30m": 150 * time.Minute, "45m": 45 * time.Minute, "2d": 48 * time.Hour} {
		if got, err := parseAgo(in); err != nil || got != want {
			t.Errorf("parseAgo(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := parseAgo("soon"); err == nil {
		t.Error("parseAgo must reject garbage")
	}
}
