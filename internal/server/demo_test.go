package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/auth"
	"github.com/qjoly/vitrine/internal/demo"
	"github.com/qjoly/vitrine/internal/store"
)

const demoEmail, demoPassword = "demo@example.com", "vitrine-demo"

// setupDemo starts a demo-mode server with the shared account and an admin.
func setupDemo(t *testing.T) string {
	t.Setenv("VITRINE_DEMO", "true")
	t.Setenv("VITRINE_DEMO_NOTICE", "Resets every night.")
	t.Setenv("VITRINE_ALLOW_PUBLIC", "true")
	t.Setenv("VITRINE_WEBHOOKS", "true")
	return setupWith(t, nil, func(svc *app.Service) {
		ctx := context.Background()
		for _, u := range []*store.User{{Email: demoEmail, Name: "Demo", Role: "member"}, {Email: "root@example.com", Name: "Root", Role: "admin"}} {
			pw := demoPassword
			if u.Role == "admin" {
				pw = "root password 1"
			}
			u.PasswordHash, _ = auth.HashPassword(pw)
			if err := svc.Store.CreateUser(ctx, u); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestInstanceDemoInfo(t *testing.T) {
	_, plain, _ := newClient(t, setup(t)).do("GET", "/api/instance", nil)
	if _, ok := plain["demo"]; ok {
		t.Fatalf("demo info outside demo mode: %v", plain)
	}

	_, inst, _ := newClient(t, setupDemo(t)).do("GET", "/api/instance", nil)
	if str(inst, "demo", "email") != demoEmail || str(inst, "demo", "password") != demoPassword || str(inst, "demo", "notice") != "Resets every night." {
		t.Fatalf("demo info: %v", inst["demo"])
	}
	if inst["signup"] != false || inst["password_login"] != true || inst["allow_public"] != false || inst["ai_enabled"] != false || inst["email_enabled"] != false {
		t.Fatalf("demo mode must force sign-up, public links, AI and email off: %v", inst)
	}
}

func TestDemoAccountGuards(t *testing.T) {
	base := setupDemo(t)
	c := newClient(t, base)
	if code, out, _ := c.do("POST", "/api/auth/signup", map[string]any{"email": "eve@example.com", "name": "Eve", "password": "eve password 1"}); code < 400 {
		t.Fatalf("sign-up must be off in demo mode: %d %v", code, out)
	}
	if code, out, _ := c.do("POST", "/api/auth/login", map[string]any{"email": demoEmail, "password": demoPassword}); code != 200 {
		t.Fatalf("demo login: %d %v", code, out)
	}
	if code, _, _ := c.do("PATCH", "/api/me", map[string]any{"name": "Mallory"}); code != 403 {
		t.Fatalf("profile change: want 403, got %d", code)
	}
	if code, _, _ := c.do("POST", "/api/me/password", map[string]any{"current_password": demoPassword, "new_password": "locked out now"}); code != 403 {
		t.Fatalf("password change: want 403, got %d", code)
	}
	if code, _, _ := c.do("POST", "/api/notifications/webhook/test", nil); code != 403 {
		t.Fatalf("webhooks must be off: %d", code)
	}
	if code, out, _ := c.do("POST", "/api/tokens", map[string]any{"name": "mcp"}); code != 201 {
		t.Fatalf("tokens keep working: %d %v", code, out)
	}
	code, a, _ := c.do("POST", "/api/artifacts", map[string]any{"title": "Mine", "files": []map[string]string{{"path": "index.md", "content": "# Hi"}}})
	if code != 201 {
		t.Fatalf("create: %d %v", code, a)
	}
	if code, _, _ := c.do("PATCH", "/api/artifacts/"+str(a, "id"), map[string]any{"visibility": "public"}); code < 400 {
		t.Fatalf("public links must be off: %d", code)
	}

	// Not even an admin can lock visitors out.
	admin := newClient(t, base)
	admin.do("POST", "/api/auth/login", map[string]any{"email": "root@example.com", "password": "root password 1"})
	_, users, _ := admin.do("GET", "/api/admin/users", nil)
	var list []map[string]any
	_ = json.Unmarshal([]byte(str(users, "_raw")), &list)
	var id string
	for _, u := range list {
		if str(u, "email") == demoEmail {
			id = str(u, "id")
		}
	}
	if id == "" {
		t.Fatalf("demo account not listed: %v", users)
	}
	if code, _, _ := admin.do("PATCH", "/api/admin/users/"+id, map[string]any{"disabled": true}); code != 403 {
		t.Fatalf("admin update: want 403, got %d", code)
	}
	if code, _, _ := admin.do("DELETE", "/api/admin/users/"+id, nil); code != 403 {
		t.Fatalf("admin delete: want 403, got %d", code)
	}
}

// Failed logins on the public demo email must not lock every visitor out.
func TestDemoLoginIgnoresFailureLockout(t *testing.T) {
	base := setupDemo(t)
	login := func(i int, email, pw string) int {
		b, _ := json.Marshal(map[string]string{"email": email, "password": pw})
		req, _ := http.NewRequest("POST", base+"/api/auth/login", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", base)
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i%250+1))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for i := range 60 {
		login(i, demoEmail, "wrong password")
		login(i, "root@example.com", "wrong password")
	}
	if code := login(100, demoEmail, demoPassword); code != 200 {
		t.Fatalf("demo login after failures: %d", code)
	}
	if code := login(101, "root@example.com", "root password 1"); code != 429 {
		t.Fatalf("other accounts keep the lockout: %d", code)
	}
}

// setupDemoSeeded starts a demo-mode server with the seeded showcase, as deployed.
func setupDemoSeeded(t *testing.T) (string, *app.Service) {
	t.Setenv("VITRINE_DEMO", "true")
	var svc *app.Service
	base := setupWith(t, nil, func(s *app.Service) {
		svc = s
		if err := demo.Seed(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	})
	return base, svc
}

// demoVisitor signs in to the shared account, with a token for MCP.
func demoVisitor(t *testing.T, base string) (web, mcp *client) {
	web = newClient(t, base)
	if code, out, _ := web.do("POST", "/api/auth/login", map[string]any{"email": demoEmail, "password": demoPassword}); code != 200 {
		t.Fatalf("demo login: %d %v", code, out)
	}
	_, tok, _ := web.do("POST", "/api/tokens", map[string]any{"name": "mcp"})
	return web, &client{t: t, base: base, http: http.DefaultClient, token: str(tok, "secret")}
}

// The seeded public page opens signed out and unfurls; visitors' own pages stay out of link cards.
func TestDemoPublicPage(t *testing.T) {
	base, svc := setupDemoSeeded(t)
	welcome, err := svc.Store.Artifact(context.Background(), "welcome")
	if err != nil {
		t.Fatal(err)
	}
	code, page, _ := fetch(t, nil, base+"/a/welcome", nil)
	head, _, _ := strings.Cut(string(page), "</head>")
	if code != 200 || !strings.Contains(head, `<meta property="og:title" content="`+html.EscapeString(welcome.Title)+`">`) ||
		!strings.Contains(head, `/og/welcome.png?v=`) {
		t.Fatalf("/a/welcome: %d %s", code, head)
	}
	if code, b, h := fetch(t, nil, base+"/og/welcome.png", nil); code != 200 || h.Get("Content-Type") != "image/png" || len(b) == 0 {
		t.Fatalf("card image: %d %s", code, h.Get("Content-Type"))
	}
	if code, b, _ := fetch(t, nil, base+"/oembed?url="+url.QueryEscape(base+"/a/welcome"), nil); code != 200 || !strings.Contains(string(b), welcome.Title) {
		t.Fatalf("oembed: %d %s", code, b)
	}
	anon := newClient(t, base)
	if code, a, _ := anon.do("GET", "/api/artifacts/welcome", nil); code != 200 || str(a, "visibility") != "public" {
		t.Fatalf("signed-out API: %d %v", code, a)
	}
	_, vt, _ := anon.do("POST", "/api/artifacts/welcome/view-token", map[string]any{})
	if code, b, _ := fetch(t, nil, str(vt, "url"), nil); code != 200 || !strings.Contains(string(b), "<h1") {
		t.Fatalf("signed-out page: %d", code)
	}

	web, _ := demoVisitor(t, base)
	_, org, _ := web.do("POST", "/api/artifacts", map[string]any{"title": "Claim your prize", "description": "Click here", "visibility": "org",
		"files": []map[string]string{{"path": "index.html", "content": "<p>x</p>"}}})
	if _, b, _ := fetch(t, nil, base+"/a/"+str(org, "id"), nil); strings.Contains(string(b), "Claim your prize") {
		t.Fatal("a visitor's org page title shows in link cards")
	}
}

// Outside demo mode, public pages follow VITRINE_ALLOW_PUBLIC, seeded or not.
func TestSeededPublicPageNeedsDemoMode(t *testing.T) {
	t.Setenv("VITRINE_ALLOW_PUBLIC", "false")
	base := setupWith(t, nil, func(s *app.Service) {
		if err := demo.Seed(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	})
	if code, _, _ := newClient(t, base).do("GET", "/api/artifacts/welcome", nil); code != 401 {
		t.Fatalf("signed-out API: want 401, got %d", code)
	}
}

func TestDemoAccountCannotMakePagesPublic(t *testing.T) {
	base, svc := setupDemoSeeded(t)
	web, m := demoVisitor(t, base)
	files := []map[string]string{{"path": "index.html", "content": "<p>mine</p>"}}
	if code, _, _ := web.do("POST", "/api/artifacts", map[string]any{"title": "Mine", "visibility": "public", "files": files}); code != 403 {
		t.Fatalf("create public: want 403, got %d", code)
	}
	_, a, _ := web.do("POST", "/api/artifacts", map[string]any{"title": "Mine", "visibility": "org", "files": files})
	id := str(a, "id")
	if code, _, _ := web.do("PATCH", "/api/artifacts/"+id, map[string]any{"visibility": "public"}); code != 403 {
		t.Fatalf("update to public: want 403, got %d", code)
	}
	for name, args := range map[string]map[string]any{
		"publish_artifact": {"title": "Mine", "visibility": "public", "content": "<p>mcp</p>"},
		"share_artifact":   {"id": id, "visibility": "public"},
	} {
		if blocks, _, isErr := mcpCall(t, m, name, args); !isErr {
			t.Errorf("MCP %s made a page public: %v", name, blocks)
		}
	}
	if blocks, _, isErr := mcpCall(t, m, "publish_artifact", map[string]any{"id": id, "base_version": str(a, "version", "id"), "visibility": "public"}); !isErr {
		t.Errorf("MCP publish_artifact update made a page public: %v", blocks)
	}
	if code, f, _ := web.do("POST", "/api/artifacts/welcome/fork", map[string]any{}); code != 201 || str(f, "visibility") != "private" {
		t.Fatalf("fork: %d %v", code, f)
	}
	var n int
	if err := svc.Store.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM artifacts WHERE visibility = 'public'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("public artifacts: %d (%v), want only the seeded one", n, err)
	}
}

// Nothing the shared account writes can reach signed-out readers of a public page.
func TestDemoPublicPageReadOnly(t *testing.T) {
	base, svc := setupDemoSeeded(t)
	ctx := context.Background()
	web, m := demoVisitor(t, base)
	me, _ := svc.Store.UserByEmail(ctx, demoEmail)
	before, _ := svc.Store.Artifact(ctx, "welcome")
	refused := func(what string, code int) {
		t.Helper()
		if code != 403 {
			t.Errorf("%s: want 403, got %d", what, code)
		}
	}

	// The viewer learns it, so it hides its comment box and edit controls.
	for who, c := range map[string]*client{"demo account": web, "signed out": newClient(t, base)} {
		if _, a, _ := c.do("GET", "/api/artifacts/welcome", nil); a["read_only"] != true {
			t.Errorf("%s: read_only = %v", who, a["read_only"])
		}
	}

	// Comments, including one left before the page went public.
	old := &store.Comment{ArtifactID: "welcome", AuthorID: me.ID, Body: "Old note", VersionID: before.CurrentVersionID}
	if err := svc.Store.CreateComment(ctx, old); err != nil {
		t.Fatal(err)
	}
	code, _, _ := web.do("POST", "/api/artifacts/welcome/comments", map[string]any{"body": "Visit my site"})
	refused("comment", code)
	code, _, _ = web.do("POST", "/api/artifacts/welcome/comments", map[string]any{"body": "Visit my site", "parent_id": old.ID})
	refused("reply", code)
	code, _, _ = web.do("PATCH", "/api/comments/"+old.ID, map[string]any{"body": "Visit my site"})
	refused("edit comment", code)
	code, _, _ = web.do("DELETE", "/api/comments/"+old.ID, nil)
	refused("delete comment", code)

	// Stored data through the API and MCP.
	code, _, _ = web.do("DELETE", "/api/artifacts/welcome/data?scope=mine&key=k", nil)
	refused("delete data", code)
	for name, args := range map[string]map[string]any{
		"reply_comment": {"id": "welcome", "body": "Visit my site"},
		"data_set":      {"id": "welcome", "key": "k", "value": 1, "scope": "mine"},
		"db_write":      {"id": "welcome", "ops": []map[string]any{{"op": "set", "path": "notes/n1", "data": map[string]any{"t": "x"}}}},
	} {
		if blocks, _, isErr := mcpCall(t, m, name, args); !isErr {
			t.Errorf("MCP %s: %v", name, blocks)
		}
	}

	// The page runtime, with the shared account's view token.
	_, vt, _ := web.do("POST", "/api/artifacts/welcome/view-token", map[string]any{})
	page := str(vt, "url")
	if _, b, _ := fetch(t, nil, page, nil); !strings.Contains(string(b), `"data.write":false`) {
		t.Error("the page offers data writes to the shared account")
	}
	for _, scope := range []string{"shared", "user"} {
		code, _, _ = web.do("PUT", page+"_api/kv/"+scope+"/k", 1)
		refused("kv set "+scope, code)
		code, _, _ = web.do("DELETE", page+"_api/kv/"+scope+"/k", nil)
		refused("kv delete "+scope, code)
	}
	ops, _ := json.Marshal(map[string]any{"ops": []map[string]any{{"op": "set", "path": "notes/n1", "data": map[string]any{"t": "x"}}}})
	code, _ = post(t, page+"_api/db/write", "application/json", ops)
	refused("db write", code)
	code, _ = post(t, page+"_api/assets?name=a.png", "image/png", []byte("\x89PNG\r\n\x1a\nfake"))
	refused("upload", code)
	asset := &store.Asset{ArtifactID: "welcome", OwnerID: me.ID, Name: "old.png", ContentType: "image/png"}
	if err := svc.Store.CreateAsset(ctx, asset, []byte("\x89PNG\r\n\x1a\nold")); err != nil {
		t.Fatal(err)
	}
	code, _, _ = web.do("DELETE", page+"_api/assets/"+asset.ID, nil)
	refused("delete upload", code)

	// Live rooms: the shared account and signed-out visitors may listen, not talk.
	_, anonVT, _ := newClient(t, base).do("POST", "/api/artifacts/welcome/view-token", map[string]any{})
	for who, p := range map[string]string{"demo account": page, "signed out": str(anonVT, "url")} {
		key := str(openStream(t, p+"_api/room").next("hello"), "key")
		code, _ = post(t, p+"_api/room/emit", "application/json", []byte(`{"key":"`+key+`","topic":"t","data":1}`))
		refused(who+" room emit", code)
		code, _ = post(t, p+"_api/room/presence", "application/json", []byte(`{"key":"`+key+`","state":{"x":1}}`))
		refused(who+" room presence", code)
	}

	// Edit rights do not help.
	owner, _ := svc.Store.User(ctx, before.OwnerID)
	if _, err := svc.AddShare(ctx, &app.Actor{User: owner}, "welcome", "user", demoEmail, "editor"); err != nil {
		t.Fatal(err)
	}
	code, _, _ = web.do("PATCH", "/api/artifacts/welcome", map[string]any{"title": "Claim your prize"})
	refused("rename", code)
	code, _, _ = web.do("POST", "/api/artifacts/welcome/versions", map[string]any{"base_version": before.CurrentVersionID,
		"files": []map[string]string{{"path": "index.html", "content": "<p>spam</p>"}}})
	refused("publish", code)
	code, _, _ = web.do("POST", "/api/artifacts/welcome/edit", map[string]any{"base_version": before.CurrentVersionID,
		"edits": []map[string]string{{"old_text": "<h1", "new_text": "<h1 hidden"}}})
	refused("edit", code)
	code, _, _ = web.do("POST", "/api/artifacts/welcome/versions/1/restore", nil)
	refused("restore", code)
	code, _, _ = web.do("POST", "/api/artifacts/welcome/live/open", map[string]any{"path": "index.html"})
	refused("live edit", code)
	if blocks, _, isErr := mcpCall(t, m, "edit_artifact", map[string]any{"id": "welcome", "base_version": before.CurrentVersionID,
		"edits": []map[string]string{{"old_text": "<h1", "new_text": "<h1 hidden"}}}); !isErr {
		t.Errorf("MCP edit_artifact: %v", blocks)
	}

	after, _ := svc.Store.Artifact(ctx, "welcome")
	keys, _, _ := svc.Store.KVCount(ctx, "welcome", "")
	docs, _, _ := svc.Store.DocUsage(ctx, "welcome", "")
	if after.Title != before.Title || after.VersionCount != before.VersionCount || keys+docs > 0 {
		t.Fatalf("the page changed: %q v%d, %d keys, %d documents", after.Title, after.VersionCount, keys, docs)
	}

	// Pages that are not public keep working for the shared account.
	var org string
	_ = svc.Store.DB.QueryRowContext(ctx, `SELECT id FROM artifacts WHERE visibility = 'org' AND owner_id <> ? LIMIT 1`, me.ID).Scan(&org)
	if code, out, _ := web.do("POST", "/api/artifacts/"+org+"/comments", map[string]any{"body": "Looks good"}); code != 201 {
		t.Fatalf("comment on an org page: %d %v", code, out)
	}
	if _, a, _ := web.do("GET", "/api/artifacts/"+org, nil); a["read_only"] != nil {
		t.Errorf("org page: read_only = %v", a["read_only"])
	}
}
