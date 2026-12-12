package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/store"
)

const visualPage = `<!doctype html><html><head><title>Plan</title></head><body>
<h1>Quarterly plan</h1>
<ul>
  <li>Alpha</li>
  <li>Beta</li>
</ul>
</body></html>`

func fetchPage(t *testing.T, url string) string {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

// marked returns the source range the edit-mode page gives the first element with this tag and text.
func marked(t *testing.T, page, src, tag, text string) map[string]any {
	t.Helper()
	re := regexp.MustCompile(`<` + tag + ` data-vitrine-src="([^":]+):(\d+)-(\d+)"[^>]*>` + regexp.QuoteMeta(text))
	m := re.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("<%s>%s is not marked in %s", tag, text, page)
	}
	s, _ := strconv.Atoi(m[2])
	e, _ := strconv.Atoi(m[3])
	return map[string]any{"file": m[1], "start": s, "end": e, "expect": src[s:e]}
}

func editOp(kind string, r map[string]any, extra map[string]any) map[string]any {
	o := map[string]any{"op": kind}
	for k, v := range r {
		o[k] = v
	}
	for k, v := range extra {
		o[k] = v
	}
	return o
}

func TestVisualEditing(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	login := func(u, role string) *client {
		alice.do("POST", "/api/admin/users", map[string]any{"email": u + "@example.com", "name": u, "password": u + " password 12", "role": role})
		c := newClient(t, base)
		c.do("POST", "/api/auth/login", map[string]any{"email": u + "@example.com", "password": u + " password 12"})
		return c
	}
	bob, carol, dave, gina := login("bob", "member"), login("carol", "member"), login("dave", "member"), login("gina", "guest")
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Plan", "visibility": "public", "files": []map[string]string{{"path": "index.html", "content": visualPage}}})
	id, v1 := str(a, "id"), str(a, "version", "id")
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "editor"})
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "carol@example.com", "role": "viewer"})
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "gina@example.com", "role": "viewer"})
	anon := newClient(t, base)

	// Only editors get the marked page; normal viewing is unchanged.
	code, vt, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", map[string]any{"edit": true, "version": 1})
	if code != 200 || str(vt, "version", "id") != v1 {
		t.Fatalf("edit token: %d %v", code, vt)
	}
	page := fetchPage(t, str(vt, "url"))
	if !strings.Contains(page, `"edit":true`) || !strings.Contains(page, "data-vitrine-src") {
		t.Fatalf("edit mode page: %s", page)
	}
	_, plain, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", nil)
	if p := fetchPage(t, str(plain, "url")); strings.Contains(p, "data-vitrine") || strings.Contains(p, `"edit":true`) {
		t.Fatalf("normal viewing must not be marked: %s", p)
	}
	for name, c := range map[string]*client{"viewer": carol, "guest": gina, "org member": dave, "anonymous": anon} {
		if code, _, _ := c.do("POST", "/api/artifacts/"+id+"/view-token", map[string]any{"edit": true}); code < 400 {
			t.Errorf("%s got an edit token: %d", name, code)
		}
	}
	if code, out, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", map[string]any{"edit": true, "version": 7}); code != 409 {
		t.Errorf("an edit token for another version must conflict: %d %v", code, out)
	}

	h1 := marked(t, page, visualPage, "h1", "Quarterly")
	beta := marked(t, page, visualPage, "li", "Beta")
	alpha := marked(t, page, visualPage, "li", "Alpha")
	save := func(c *client, baseVersion string, ops ...map[string]any) (int, map[string]any) {
		code, out, _ := c.do("POST", "/api/artifacts/"+id+"/visual-edit", map[string]any{"base_version": baseVersion, "ops": ops})
		return code, out
	}
	text := editOp("text", h1, map[string]any{"text": []string{`Plan <img src=x onerror=alert(1)> & co`}})
	move := editOp("move", beta, map[string]any{"ref": alpha, "place": "before"})

	for name, c := range map[string]*client{"viewer": carol, "guest": gina, "org member": dave} {
		if code, _ := save(c, v1, text); code != 403 && code != 404 {
			t.Errorf("%s may not save visual edits: %d", name, code)
		}
	}
	if code, _ := save(anon, v1, text); code != 401 {
		t.Errorf("anonymous visitors may not save visual edits: %d", code)
	}

	code, out := save(bob, v1, text, move)
	if code != 200 || str(out, "version", "message") != "Visual edits" || str(out, "version", "author", "email") != "bob@example.com" {
		t.Fatalf("editor save: %d %v", code, out)
	}
	_, v, _ := alice.do("GET", "/api/artifacts/"+id+"/versions/2/files/index.html", nil)
	src := str(v, "_raw")
	if !strings.Contains(src, "<h1>Plan &lt;img src=x onerror=alert(1)&gt; &amp; co</h1>") || strings.Contains(src, "<img") {
		t.Fatalf("text must be escaped: %s", src)
	}
	if !strings.Contains(src, "<li>Beta</li>\n  <li>Alpha</li>") {
		t.Fatalf("move: %s", src)
	}

	// The same changes against the old version conflict instead of overwriting.
	code, out = save(alice, v1, editOp("delete", alpha, nil))
	v2 := str(out, "error", "current_version", "id")
	if code != 409 || v2 == "" {
		t.Fatalf("stale base: %d %v", code, out)
	}
	// On the live version, v1's offsets no longer hold what the editor expects.
	if code, out := save(alice, v2, editOp("delete", alpha, nil)); code != 409 || str(out, "error", "code") != "conflict" {
		t.Fatalf("mismatched expected slice: %d %v", code, out)
	}

	// Ranges of another artifact are refused.
	_, b, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Other", "files": []map[string]string{
		{"path": "index.html", "content": "<!doctype html><html><body><p>x</p><p>Elsewhere</p></body></html>"},
		{"path": "other.html", "content": visualPage}}})
	_, bt, _ := alice.do("POST", "/api/artifacts/"+str(b, "id")+"/view-token", map[string]any{"edit": true})
	other := fetchPage(t, str(bt, "url"))
	foreign := marked(t, other, "<!doctype html><html><body><p>x</p><p>Elsewhere</p></body></html>", "p", "Elsewhere")
	if code, out := save(alice, v2, editOp("delete", foreign, nil)); code < 400 {
		t.Fatalf("a range of another artifact was applied: %d %v", code, out)
	}
	if code, out := save(alice, v2, editOp("delete", map[string]any{"file": "other.html", "start": 0, "end": 5, "expect": "<!doc"}, nil)); code != 400 {
		t.Fatalf("a file of another artifact: %d %v", code, out)
	}
	if code, out := save(alice, v2, map[string]any{"op": "replace", "file": "index.html", "start": 0, "end": 1, "expect": "<"}); code != 400 {
		t.Fatalf("unknown change: %d %v", code, out)
	}
}

func TestVisualEditMarkdown(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	src := "# Notes\n\nFirst point.\n\n- one\n- two\n"
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Notes", "files": []map[string]string{{"path": "index.md", "content": src}}})
	id, v1 := str(a, "id"), str(a, "version", "id")
	_, vt, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", map[string]any{"edit": true})
	page := fetchPage(t, str(vt, "url"))
	p := marked(t, page, src, "p", "First")

	// The editor previews a block through the page's token, checked like a save.
	code, prev, _ := alice.do("POST", str(vt, "url")+"_api/visual/markdown", map[string]any{"file": "index.md", "start": p["start"], "end": p["end"], "markdown": "First **point**."})
	if code != 200 || str(prev, "html") != "<p>First <strong>point</strong>.</p>\n" {
		t.Fatalf("preview: %d %v", code, prev)
	}
	if code, _, _ := alice.do("POST", str(vt, "url")+"_api/visual/markdown", map[string]any{"file": "index.md", "start": p["start"], "end": p["end"], "markdown": "<script>x</script>"}); code != 400 {
		t.Fatalf("raw HTML preview: %d", code)
	}
	_, plain, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", nil)
	if code, _, _ := alice.do("POST", str(plain, "url")+"_api/visual/markdown", map[string]any{"file": "index.md", "start": p["start"], "end": p["end"], "markdown": "x"}); code != 403 {
		t.Fatalf("preview needs an edit token: %d", code)
	}

	md := "First **point**."
	code, out, _ := alice.do("POST", "/api/artifacts/"+id+"/visual-edit", map[string]any{"base_version": v1, "ops": []map[string]any{editOp("text", p, map[string]any{"markdown": md})}})
	if code != 200 {
		t.Fatalf("save: %d %v", code, out)
	}
	_, f, _ := alice.do("GET", "/api/artifacts/"+id+"/versions/2/files/index.md", nil)
	if str(f, "_raw") != "# Notes\n\nFirst **point**.\n\n- one\n- two\n" {
		t.Fatalf("saved: %q", str(f, "_raw"))
	}
}

// Pending live co-edits are saved first, so a visual save on the old version conflicts.
func TestVisualEditAfterLiveEdits(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Plan", "files": []map[string]string{{"path": "index.html", "content": visualPage}}})
	id, v1 := str(a, "id"), str(a, "version", "id")
	_, vt, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", map[string]any{"edit": true})
	h1 := marked(t, fetchPage(t, str(vt, "url")), visualPage, "h1", "Quarterly")

	live := "/api/artifacts/" + id + "/live"
	alice.do("POST", live+"/open", map[string]any{"path": "index.html"})
	n := len(visualPage)
	if code, out, _ := alice.do("POST", live+"/push", map[string]any{"path": "index.html", "version": 0,
		"updates": []map[string]any{{"clientID": "c", "changes": json.RawMessage(`[[0,"<!-- live -->"],` + itoa(n) + `]`)}}}); code != 200 {
		t.Fatalf("push: %d %v", code, out)
	}
	code, out, _ := alice.do("POST", "/api/artifacts/"+id+"/visual-edit", map[string]any{"base_version": v1,
		"ops": []map[string]any{editOp("text", h1, map[string]any{"text": []string{"Overwrite"}})}})
	if code != 409 {
		t.Fatalf("visual edits must not overwrite live edits: %d %v", code, out)
	}
	_, f, _ := alice.do("GET", "/api/artifacts/"+id+"/versions/2/files/index.html", nil)
	if !strings.HasPrefix(str(f, "_raw"), "<!-- live -->") || strings.Contains(str(f, "_raw"), "Overwrite") {
		t.Fatalf("live edits: %q", str(f, "_raw"))
	}
}

func TestVisualEditDemoAccount(t *testing.T) {
	base := setupDemo(t)
	root := newClient(t, base)
	root.do("POST", "/api/auth/login", map[string]any{"email": "root@example.com", "password": "root password 1"})
	_, a, _ := root.do("POST", "/api/artifacts", map[string]any{"title": "Showcase", "visibility": "org", "files": []map[string]string{{"path": "index.html", "content": visualPage}}})
	id, v1 := str(a, "id"), str(a, "version", "id")
	_, vt, _ := root.do("POST", "/api/artifacts/"+id+"/view-token", map[string]any{"edit": true})
	h1 := marked(t, fetchPage(t, str(vt, "url")), visualPage, "h1", "Quarterly")

	demo := newClient(t, base)
	demo.do("POST", "/api/auth/login", map[string]any{"email": demoEmail, "password": demoPassword})
	if code, _, _ := demo.do("POST", "/api/artifacts/"+id+"/view-token", map[string]any{"edit": true}); code != 403 {
		t.Fatalf("the demo account cannot open others' pages for editing: %d", code)
	}
	op := editOp("text", h1, map[string]any{"text": []string{"Defaced"}})
	if code, _, _ := demo.do("POST", "/api/artifacts/"+id+"/visual-edit", map[string]any{"base_version": v1, "ops": []map[string]any{op}}); code != 403 {
		t.Fatalf("the demo account cannot edit others' pages: %d", code)
	}

	_, mine, _ := demo.do("POST", "/api/artifacts", map[string]any{"title": "Mine", "files": []map[string]string{{"path": "index.html", "content": visualPage}}})
	if code, out, _ := demo.do("POST", "/api/artifacts/"+str(mine, "id")+"/visual-edit", map[string]any{"base_version": str(mine, "version", "id"), "ops": []map[string]any{op}}); code != 200 {
		t.Fatalf("the demo account edits its own pages: %d %v", code, out)
	}
}

// Public demo pages stay read-only for the shared account, even when it is an editor.
func TestVisualEditDemoPublic(t *testing.T) {
	base, svc := setupDemoSeeded(t)
	ctx := context.Background()
	welcome, _ := svc.Store.Artifact(ctx, "welcome")
	u, err := svc.Store.UserByEmail(ctx, demoEmail)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.PutShare(ctx, &store.Share{ArtifactID: welcome.ID, PrincipalType: "user", Principal: u.ID, Role: "editor"}); err != nil {
		t.Fatal(err)
	}
	web, _ := demoVisitor(t, base)
	if code, _, _ := web.do("POST", "/api/artifacts/welcome/view-token", map[string]any{"edit": true}); code != 403 {
		t.Fatalf("edit token on a public demo page: %d", code)
	}
	op := map[string]any{"op": "delete", "file": "index.html", "start": 0, "end": 1, "expect": "<"}
	if code, _, _ := web.do("POST", "/api/artifacts/welcome/visual-edit", map[string]any{"base_version": welcome.CurrentVersionID, "ops": []map[string]any{op}}); code != 403 {
		t.Fatalf("visual edit on a public demo page: %d", code)
	}
	// A token minted outside the API still gets neither marks nor previews.
	url := svc.ContentBase(svc.SignView(app.ViewClaims{A: welcome.ID, V: welcome.CurrentVersionID, U: u.ID, E: time.Now().Add(time.Hour).Unix(), X: true}))
	if page := fetchPage(t, url); !strings.Contains(page, "<h1") || strings.Contains(page, "data-vitrine-src") {
		t.Fatal("public demo page served with edit marks")
	}
	if code, _, _ := web.do("POST", url+"_api/visual/markdown", map[string]any{"file": "index.md", "start": 0, "end": 1, "markdown": "x"}); code != 403 {
		t.Fatalf("preview on a public demo page: %d", code)
	}
}
