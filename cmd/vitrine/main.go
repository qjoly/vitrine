// Command vitrine runs the Vitrine server and its admin commands.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/qjoly/vitrine/internal/ai"
	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/auth"
	"github.com/qjoly/vitrine/internal/config"
	"github.com/qjoly/vitrine/internal/db"
	"github.com/qjoly/vitrine/internal/demo"
	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/kit"
	"github.com/qjoly/vitrine/internal/mail"
	"github.com/qjoly/vitrine/internal/server"
	"github.com/qjoly/vitrine/internal/store"
	"github.com/qjoly/vitrine/internal/templates"
	"github.com/qjoly/vitrine/internal/webhook"
	"github.com/qjoly/vitrine/skills"
	"github.com/qjoly/vitrine/web"
)

var (
	version  = "dev"
	revision = "" // commit sha, set at build time
)

// buildRevision falls back to the VCS stamp of a plain go build.
func buildRevision() string {
	if revision != "" {
		return revision
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" {
				return s.Value
			}
		}
	}
	return ""
}

const usage = `Usage: vitrine <command>

Commands:
  serve                                  Run the server (configured with VITRINE_* env vars)
  user create --email E [--name N] [--password P] [--admin]
  user passwd --email E --password P     Reset a password
  token create --email E --name N [--days D]
                                         Issue a personal access token (CI, scripts)
  version                                Print the version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve()
	case "user":
		err = userCmd(os.Args[2:])
	case "token":
		err = tokenCmd(os.Args[2:])
	case "version", "--version", "-v":
		fmt.Println(strings.TrimSpace(version + " " + buildRevision()))
	case "help", "--help", "-h":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func newLogger(format string) *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(os.Getenv("VITRINE_LOG_LEVEL")) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}
	if format == "json" {
		return slog.New(slog.NewJSONHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, opts))
}

// setup opens the database and builds the service.
func setup(ctx context.Context) (*app.Service, error) {
	cfg, err := config.Load(version)
	if err != nil {
		return nil, err
	}
	cfg.Revision = buildRevision()
	log := newLogger(cfg.LogFormat)
	d, err := db.Open(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := d.Migrate(ctx); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	st := store.New(d)
	secret := cfg.Secret
	if secret == "" {
		if secret, err = st.Setting(ctx, "secret"); errors.Is(err, store.ErrNotFound) {
			secret = store.NewID(48)
			if err := st.SetSetting(ctx, "secret", secret); err != nil {
				return nil, err
			}
			log.Warn("VITRINE_SECRET is not set: generated one and stored it in the database")
		} else if err != nil {
			return nil, err
		}
	}
	svc := &app.Service{Cfg: cfg, Store: st, Events: events.New(), Log: log, Secret: []byte(secret)}
	if cfg.SMTP.Enabled() {
		m, err := mail.New(cfg.SMTP, log)
		if err != nil {
			return nil, err
		}
		svc.Mail = m
	}
	if cfg.Webhooks {
		svc.UseWebhooks(webhook.New(cfg.WebhookPrivate, log))
	}
	return svc, nil
}

func serve() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	svc, err := setup(ctx)
	if err != nil {
		return err
	}
	cfg, log := svc.Cfg, svc.Log
	// Before the bootstrap admin: the showcase is only seeded on an empty database.
	if cfg.Demo.Enabled {
		if err := demo.Seed(ctx, svc); err != nil {
			log.Error("seed demo", "err", err)
		}
	}
	if err := bootstrapAdmin(ctx, svc); err != nil {
		return err
	}
	if err := seedTemplates(ctx, svc); err != nil {
		log.Error("seed templates", "err", err)
	}
	if n, _ := svc.Store.CountUsers(ctx); n == 0 && !cfg.OIDC.Enabled() {
		log.Warn("no users yet: open the web app to create the first (admin) account, or set VITRINE_ADMIN_EMAIL and VITRINE_ADMIN_PASSWORD")
	}
	spa, _ := fs.Sub(web.Dist, "dist")
	kitFS, _ := fs.Sub(kit.FS, "assets")
	skillFS, _ := fs.Sub(skills.FS, "vitrine")
	srv := server.New(server.Options{Service: svc, AI: ai.New(cfg.AI), SPA: spa, Kit: kitFS, Skill: skillFS})

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go janitor(ctx, svc)
	digest := "off"
	if svc.DigestAvailable() {
		digest = cfg.Digest.String()
		go svc.DigestLoop(ctx)
	}
	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.ListenAndServe() }()
	log.Info("vitrine started", "version", version, "revision", cfg.Revision, "listen", cfg.Listen, "url", cfg.PublicURL.String(),
		"content_url", cfg.ContentURL.String(), "db", svc.Store.DB.Dialect, "oidc", cfg.OIDC.Enabled(), "ai", cfg.AI.Enabled(),
		"digest", digest, "demo", cfg.Demo.Enabled)
	if !cfg.SplitOrigins() {
		log.Info("artifacts share the app origin; set VITRINE_CONTENT_URL to a separate host for defence in depth")
	}
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	svc.LiveSaveAll(sctx)
	return httpSrv.Shutdown(sctx)
}

// janitor purges expired sessions, old trash and orphan blobs.
func janitor(ctx context.Context, svc *app.Service) {
	run := func() {
		if err := svc.Store.Cleanup(ctx); err != nil {
			svc.Log.Warn("cleanup", "err", err)
		}
		if err := svc.Store.PurgeTrash(ctx, time.Now().Add(-30*24*time.Hour).UnixMilli()); err != nil {
			svc.Log.Warn("purge trash", "err", err)
		}
		if err := svc.Store.GCBlobs(ctx); err != nil {
			svc.Log.Warn("gc blobs", "err", err)
		}
		if err := svc.Store.PruneNotifications(ctx, time.Now().Add(-app.NotificationTTL).UnixMilli()); err != nil {
			svc.Log.Warn("prune notifications", "err", err)
		}
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	run()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

func bootstrapAdmin(ctx context.Context, svc *app.Service) error {
	cfg := svc.Cfg
	if cfg.AdminEmail == "" || cfg.AdminPassword == "" {
		return nil
	}
	if _, err := svc.Store.UserByEmail(ctx, cfg.AdminEmail); err == nil {
		return nil
	}
	if err := auth.ValidatePassword(cfg.AdminPassword); err != nil {
		return fmt.Errorf("VITRINE_ADMIN_PASSWORD: %w", err)
	}
	h, err := auth.HashPassword(cfg.AdminPassword)
	if err != nil {
		return err
	}
	u := &store.User{Email: cfg.AdminEmail, Name: "Administrator", PasswordHash: h, Role: "admin"}
	if err := svc.Store.CreateUser(ctx, u); err != nil {
		return err
	}
	svc.Log.Info("created bootstrap admin", "email", u.Email)
	return nil
}

type templateMeta struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Icon        string   `json:"icon"`
	Tags        []string `json:"tags"`
}

type seededTemplate struct {
	ID   string `json:"id"`
	Hash string `json:"hash"`
}

// seedTemplates installs built-in templates and republishes the ones a new release changed.
// Deleted templates stay deleted; templates edited by people are left alone.
func seedTemplates(ctx context.Context, svc *app.Service) error {
	seeded := map[string]seededTemplate{}
	if raw, err := svc.Store.Setting(ctx, "seeded_templates"); err == nil {
		_ = json.Unmarshal([]byte(raw), &seeded)
	}
	entries, err := fs.ReadDir(templates.FS, "data")
	if err != nil {
		return err
	}
	sys, err := svc.Store.SystemUser(ctx)
	if err != nil {
		return err
	}
	actor := &app.Actor{User: sys, Via: "api", Client: "Vitrine"}
	changed := false
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		meta, files, hash, err := loadTemplate(e.Name())
		if err != nil {
			svc.Log.Warn("skipping template", "template", e.Name(), "err", err)
			continue
		}
		prev, ok := seeded[e.Name()]
		if ok && prev.Hash == hash {
			continue
		}
		if ok {
			a, err := svc.Store.Artifact(ctx, prev.ID)
			if err == nil && a.DeletedAt == 0 && a.OwnerID == sys.ID {
				if cur, err := svc.Store.VersionByID(ctx, a.CurrentVersionID); err == nil && cur.AuthorID == sys.ID {
					_, err := svc.Update(ctx, actor, a.ID, app.PatchInput{Title: &meta.Title, Description: &meta.Description, Icon: &meta.Icon, Tags: &meta.Tags})
					if err == nil {
						_, _, err = svc.Publish(ctx, actor, a.ID, app.PublishInput{
							BaseVersion: a.CurrentVersionID, Files: files, Replace: true, Message: "Updated built-in template",
						})
					}
					if err != nil && !strings.HasPrefix(err.Error(), "no changes") {
						svc.Log.Warn("update template", "template", e.Name(), "err", err)
						continue
					}
				}
			}
			seeded[e.Name()] = seededTemplate{prev.ID, hash}
			changed = true
			continue
		}
		a, err := svc.Create(ctx, actor, app.CreateInput{
			Title: meta.Title, Description: meta.Description, Icon: meta.Icon, Tags: meta.Tags,
			Visibility: "org", IsTemplate: true, Files: files, Message: "Built-in template",
		})
		if err != nil {
			return fmt.Errorf("template %s: %w", e.Name(), err)
		}
		seeded[e.Name()] = seededTemplate{a.ID, hash}
		changed = true
	}
	if !changed {
		return nil
	}
	b, _ := json.Marshal(seeded)
	return svc.Store.SetSetting(ctx, "seeded_templates", string(b))
}

func loadTemplate(name string) (templateMeta, map[string][]byte, string, error) {
	var meta templateMeta
	dir := path.Join("data", name)
	files := map[string][]byte{}
	h := sha256.New()
	err := fs.WalkDir(templates.FS, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(templates.FS, p)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, dir+"/")
		fmt.Fprintf(h, "%s\x00%d\x00", rel, len(data))
		h.Write(data)
		if rel == "meta.json" {
			return json.Unmarshal(data, &meta)
		}
		files[rel] = data
		return nil
	})
	if err == nil && meta.Title == "" {
		err = errors.New("meta.json needs a title")
	}
	return meta, files, hex.EncodeToString(h.Sum(nil)), err
}

func userCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("user needs a subcommand: create or passwd")
	}
	fl := flag.NewFlagSet("user", flag.ExitOnError)
	email := fl.String("email", "", "email address")
	name := fl.String("name", "", "display name")
	password := fl.String("password", os.Getenv("VITRINE_PASSWORD"), "password (or VITRINE_PASSWORD)")
	admin := fl.Bool("admin", false, "grant the admin role")
	_ = fl.Parse(args[1:])
	if *email == "" {
		return errors.New("--email is required")
	}
	ctx := context.Background()
	svc, err := setup(ctx)
	if err != nil {
		return err
	}
	var hash string
	if *password != "" {
		if err := auth.ValidatePassword(*password); err != nil {
			return err
		}
		if hash, err = auth.HashPassword(*password); err != nil {
			return err
		}
	}
	switch args[0] {
	case "create":
		u := &store.User{Email: *email, Name: *name, PasswordHash: hash, Role: "member"}
		if *admin {
			u.Role = "admin"
		}
		if err := svc.Store.CreateUser(ctx, u); err != nil {
			return err
		}
		fmt.Printf("created %s (%s)\n", u.Email, u.Role)
	case "passwd":
		if hash == "" {
			return errors.New("--password is required")
		}
		u, err := svc.Store.UserByEmail(ctx, *email)
		if err != nil {
			return fmt.Errorf("no user %s", *email)
		}
		u.PasswordHash = hash
		if err := svc.Store.UpdateUser(ctx, u); err != nil {
			return err
		}
		_ = svc.Store.DeleteUserSessions(ctx, u.ID)
		fmt.Printf("password updated for %s\n", u.Email)
	default:
		return fmt.Errorf("unknown user subcommand %q", args[0])
	}
	return nil
}

func tokenCmd(args []string) error {
	if len(args) == 0 || args[0] != "create" {
		return errors.New("usage: vitrine token create --email E --name N [--days D]")
	}
	fl := flag.NewFlagSet("token", flag.ExitOnError)
	email := fl.String("email", "", "owner email")
	name := fl.String("name", "cli", "token name")
	days := fl.Int("days", 0, "expiry in days (0 = never)")
	_ = fl.Parse(args[1:])
	ctx := context.Background()
	svc, err := setup(ctx)
	if err != nil {
		return err
	}
	u, err := svc.Store.UserByEmail(ctx, *email)
	if err != nil {
		return fmt.Errorf("no user %s", *email)
	}
	secret := store.RandomToken("vt_")
	t := &store.Token{UserID: u.ID, Name: *name, Kind: "pat", Prefix: secret[:9]}
	if *days > 0 {
		t.ExpiresAt = time.Now().AddDate(0, 0, *days).UnixMilli()
	}
	if err := svc.Store.CreateToken(ctx, t, secret); err != nil {
		return err
	}
	fmt.Println(secret)
	return nil
}
