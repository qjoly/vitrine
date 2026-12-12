package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/qjoly/vitrine/internal/ai"
	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/config"
	"github.com/qjoly/vitrine/internal/db"
	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/kit"
	"github.com/qjoly/vitrine/internal/server"
	"github.com/qjoly/vitrine/internal/store"
	"github.com/qjoly/vitrine/skills"
	"github.com/qjoly/vitrine/web"
)

type client struct {
	t     *testing.T
	base  string
	http  *http.Client
	token string
}

func (c *client) do(method, path string, body any) (int, map[string]any, http.Header) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	url := path
	if !strings.HasPrefix(path, "http") {
		url = c.base + path
	}
	req, _ := http.NewRequest(method, url, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", c.base)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		out = map[string]any{"_raw": string(raw)}
	}
	return res.StatusCode, out, res.Header
}

func newClient(t *testing.T, base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: base, http: &http.Client{Jar: jar}}
}

func setup(t *testing.T) string { return setupAI(t, nil) }

// setupAI starts a server whose AI client is fake, or built from the env when nil.
func setupAI(t *testing.T, fake ai.Client) string { return setupWith(t, fake, nil) }

// setupWith lets a test adjust the service before the server starts.
func setupWith(t *testing.T, fake ai.Client, tweak func(*app.Service)) string {
	ts := httptest.NewUnstartedServer(nil)
	base := "http://" + ts.Listener.Addr().String()
	t.Setenv("VITRINE_PUBLIC_URL", base)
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
	if tweak != nil {
		tweak(svc)
	}
	spa, _ := fs.Sub(web.Dist, "dist")
	// CI's Go job does not build the web app: stand in for its index so page routes still render.
	if _, err := fs.Stat(spa, "index.html"); err != nil {
		spa = fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html><head><title>Vitrine</title></head><body></body></html>")}}
	}
	kitFS, _ := fs.Sub(kit.FS, "assets")
	skillFS, _ := fs.Sub(skills.FS, "vitrine")
	client := fake
	if client == nil {
		client = ai.New(cfg.AI)
	}
	ts.Config.Handler = server.New(server.Options{Service: svc, AI: client, SPA: spa, Kit: kitFS, Skill: skillFS}).Handler()
	ts.Start()
	t.Cleanup(ts.Close)
	return base
}

func str(m map[string]any, keys ...string) string {
	var v any = m
	for _, k := range keys {
		mm, _ := v.(map[string]any)
		v = mm[k]
	}
	s, _ := v.(string)
	return s
}

func TestEndToEnd(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)

	code, me, _ := alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	if code != 201 && code != 200 {
		t.Fatalf("signup: %d %v", code, me)
	}
	if me["role"] != "admin" {
		t.Fatalf("first user must be admin, got %v", me["role"])
	}

	code, a, _ := alice.do("POST", "/api/artifacts", map[string]any{
		"title": "Board",
		"files": []map[string]string{{"path": "index.html", "content": "<html><head></head><body><p>one</p><p>one</p></body></html>"}},
	})
	if code != 201 {
		t.Fatalf("create: %d %v", code, a)
	}
	id, v1 := str(a, "id"), str(a, "version", "id")

	// Publishing on a stale base must conflict and name the live version.
	code, _, _ = alice.do("POST", "/api/artifacts/"+id+"/versions", map[string]any{"base_version": v1, "files": []map[string]string{{"path": "index.html", "content": "<p>two</p>"}}})
	if code != 200 {
		t.Fatalf("publish v2: %d", code)
	}
	code, conflict, _ := alice.do("POST", "/api/artifacts/"+id+"/versions", map[string]any{"base_version": v1, "files": []map[string]string{{"path": "index.html", "content": "<p>three</p>"}}})
	if code != 409 || str(conflict, "error", "current_version", "id") == "" {
		t.Fatalf("stale publish: want 409 with current_version, got %d %v", code, conflict)
	}

	code, vt, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", nil)
	if code != 200 {
		t.Fatalf("view-token: %d %v", code, vt)
	}
	viewURL := str(vt, "url")
	res, err := http.Get(viewURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox allow-scripts") || strings.Contains(res.Header.Get("Content-Security-Policy"), "allow-same-origin") {
		t.Fatalf("content must be sandboxed without same-origin: %q", res.Header.Get("Content-Security-Policy"))
	}
	if !strings.Contains(string(body), "window.__VITRINE__") || !strings.Contains(string(body), "<p>two</p>") {
		t.Fatalf("content not injected: %s", body)
	}

	// The runtime API is reachable with the capability URL alone.
	anon := newClient(t, base)
	if code, _, _ := anon.do("PUT", viewURL+"_api/kv/shared/votes", 3); code != 204 {
		t.Fatalf("kv put: %d", code)
	}
	if code, kv, _ := anon.do("GET", viewURL+"_api/kv/shared/votes", nil); code != 200 || kv["value"] != float64(3) {
		t.Fatalf("kv get: %d %v", code, kv)
	}
	tampered := viewURL[:strings.LastIndex(viewURL, ".")] + ".AAAA/"
	if code, _, _ := anon.do("GET", tampered, nil); code != 403 {
		t.Fatalf("tampered token: want 403, got %d", code)
	}

	// A colleague cannot see a private artifact until it is shared.
	if code, _, _ := alice.do("POST", "/api/admin/users", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "bob password 1", "role": "member"}); code != 201 {
		t.Fatalf("create bob: %d", code)
	}
	bob := newClient(t, base)
	if code, _, _ := bob.do("POST", "/api/auth/login", map[string]any{"email": "bob@example.com", "password": "bob password 1"}); code != 200 {
		t.Fatalf("bob login: %d", code)
	}
	if code, _, _ := bob.do("GET", "/api/artifacts/"+id, nil); code != 404 {
		t.Fatalf("private artifact leaked to bob: %d", code)
	}
	if code, _, _ := alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "viewer"}); code != 201 {
		t.Fatalf("share: %d", code)
	}
	if code, _, _ := bob.do("GET", "/api/artifacts/"+id, nil); code != 200 {
		t.Fatalf("shared artifact: %d", code)
	}
	if code, _, _ := bob.do("POST", "/api/artifacts/"+id+"/versions", map[string]any{"files": []map[string]string{{"path": "index.html", "content": "x"}}}); code != 403 {
		t.Fatalf("viewer published: %d", code)
	}

	// Published to the organization, it shows in Explore for everyone, its owner included.
	if code, _, _ := alice.do("PATCH", "/api/artifacts/"+id, map[string]any{"visibility": "org"}); code != 200 {
		t.Fatalf("visibility org: %d", code)
	}
	for name, c := range map[string]*client{"alice": alice, "bob": bob} {
		_, list, _ := c.do("GET", "/api/artifacts?filter=org", nil)
		if items, _ := list["items"].([]any); len(items) != 1 {
			t.Fatalf("explore for %s: %v", name, list)
		}
	}

	// Cookie mutations from another site are rejected.
	req, _ := http.NewRequest("PATCH", base+"/api/artifacts/"+id, strings.NewReader(`{"title":"pwned"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	if res, err := alice.http.Do(req); err != nil || res.StatusCode != 403 {
		t.Fatalf("cross-site PATCH must be rejected: %v %v", err, res.StatusCode)
	}
}

func TestMCP(t *testing.T) {
	base := setup(t)
	c := newClient(t, base)
	c.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	code, tok, _ := c.do("POST", "/api/tokens", map[string]any{"name": "ci"})
	if code != 201 {
		t.Fatalf("token: %d %v", code, tok)
	}
	m := &client{t: t, base: base, http: http.DefaultClient, token: str(tok, "secret")}

	if code, _, h := newClient(t, base).do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}); code != 401 || !strings.Contains(h.Get("WWW-Authenticate"), "resource_metadata") {
		t.Fatalf("unauthenticated MCP: %d %q", code, h.Get("WWW-Authenticate"))
	}
	call := func(name string, args map[string]any) (string, bool) {
		t.Helper()
		_, out, _ := m.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		res, _ := out["result"].(map[string]any)
		content, _ := res["content"].([]any)
		if len(content) == 0 {
			t.Fatalf("%s: no content: %v", name, out)
		}
		if sc, ok := res["structuredContent"]; ok {
			if _, obj := sc.(map[string]any); !obj {
				t.Fatalf("%s: structuredContent must be an object, got %T", name, sc)
			}
		}
		isErr, _ := res["isError"].(bool)
		return str(content[0].(map[string]any), "text"), isErr
	}

	_, init, _ := m.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18"}})
	if str(init, "result", "protocolVersion") != "2025-06-18" {
		t.Fatalf("initialize: %v", init)
	}
	text, isErr := call("publish_artifact", map[string]any{"title": "Doc", "content": "# Hello\n\nworld", "path": "index.md"})
	if isErr || !strings.Contains(text, "/a/") {
		t.Fatalf("publish: %s", text)
	}
	_, list, _ := c.do("GET", "/api/artifacts?filter=mine", nil)
	items, _ := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("want 1 artifact, got %v", list)
	}
	art := items[0].(map[string]any)
	id, v1 := str(art, "id"), str(art, "version", "id")
	if str(art, "kind") != "markdown" {
		t.Fatalf("kind: %v", art["kind"])
	}

	if text, isErr := call("edit_artifact", map[string]any{"id": id, "base_version": v1, "edits": []map[string]string{{"old_text": "nope", "new_text": "x"}}}); !isErr || !strings.Contains(text, "not found") {
		t.Fatalf("missing old_text must fail clearly: %s", text)
	}
	if text, isErr := call("edit_artifact", map[string]any{"id": id, "base_version": v1, "edits": []map[string]string{{"old_text": "world", "new_text": "team"}}}); isErr {
		t.Fatalf("edit: %s", text)
	}
	if text, _ := call("read_artifact", map[string]any{"id": id}); !strings.Contains(text, "team") {
		t.Fatalf("read after edit: %s", text)
	}
	if text, isErr := call("edit_artifact", map[string]any{"id": id, "base_version": v1, "edits": []map[string]string{{"old_text": "team", "new_text": "x"}}}); !isErr || !strings.Contains(text, "live version") {
		t.Fatalf("stale edit must conflict: %s", text)
	}
	if text, isErr := call("data_list", map[string]any{"id": id}); isErr || !strings.Contains(text, "0 entries") {
		t.Fatalf("data_list: %s", text)
	}
	_, vs, _ := c.do("GET", "/api/artifacts/"+id, nil)
	if str(vs, "version", "via") != "mcp" {
		t.Fatalf("version must be attributed to mcp: %v", vs["version"])
	}
}
