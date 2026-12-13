package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// Task checkboxes in rendered markdown persist through POST /_api/publish:
// role enforcement, optimistic concurrency, and the flipped source surviving.
func TestRuntimePublishTaskToggle(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)

	if code, me, _ := alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"}); code != 201 && code != 200 {
		t.Fatalf("signup: %d %v", code, me)
	}
	code, a, _ := alice.do("POST", "/api/artifacts", map[string]any{
		"title": "Deliveries",
		"files": []map[string]string{{"path": "index.md", "content": "# Ops\n\n- [ ] delivery A\n- [x] delivery B\n"}},
	})
	if code != 201 {
		t.Fatalf("create: %d %v", code, a)
	}
	id := str(a, "id")

	// The rendered page ships active, indexed checkboxes and the entry in the boot.
	code, vt, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", nil)
	if code != 200 {
		t.Fatalf("view-token: %d %v", code, vt)
	}
	viewURL := str(vt, "url")
	res, err := http.Get(viewURL)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	// data-off is the byte offset of each box's "[" in index.md.
	for _, want := range []string{`class="vt-task" data-idx="0" data-off="9">`, `class="vt-task" data-idx="1" data-off="26">`, `"entry":"index.md"`} {
		if !strings.Contains(string(page), want) {
			t.Errorf("rendered page misses %q", want)
		}
	}
	if strings.Contains(string(page), `disabled=""`) {
		t.Error("task checkboxes must render active")
	}

	// The capability URL carries the user, so the sandboxed page can publish.
	anon := newClient(t, base)
	code, out, _ := anon.do("POST", viewURL+"_api/publish", map[string]any{
		"doc":     "index.md",
		"content": "# Ops\n\n- [x] delivery A\n- [x] delivery B\n",
		"message": "Check task 1 in index.md",
	})
	if code != 200 {
		t.Fatalf("runtime publish: %d %v", code, out)
	}
	v2 := str(out, "version", "id")
	if v2 == "" || str(out, "version", "message") != "Check task 1 in index.md" {
		t.Fatalf("publish result: %v", out)
	}

	// The now-stale token conflicts instead of clobbering the new version.
	if code, conflict, _ := anon.do("POST", viewURL+"_api/publish", map[string]any{"doc": "index.md", "content": "stale"}); code != 409 {
		t.Fatalf("stale publish: want 409, got %d %v", code, conflict)
	}

	// Chaining on the returned version id is how the injected script keeps going.
	code, out2, _ := anon.do("POST", viewURL+"_api/publish", map[string]any{
		"doc": "index.md", "content": "# Ops\n\n- [ ] delivery A\n- [x] delivery B\n", "base_version": v2,
	})
	if code != 200 {
		t.Fatalf("chained publish: %d %v", code, out2)
	}

	// The flip persisted in the source: a fresh view renders it.
	code, vt2, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", nil)
	if code != 200 {
		t.Fatalf("view-token 2: %d %v", code, vt2)
	}
	if code, raw, _ := alice.do("GET", str(vt2, "url")+"index.md?raw=1", nil); code != 200 || !strings.Contains(str(raw, "_raw"), "- [ ] delivery A") {
		t.Fatalf("persisted source: %d %v", code, raw)
	}

	// Only markdown files inside the artifact.
	if code, _, _ := anon.do("POST", viewURL+"_api/publish", map[string]any{"doc": "index.html", "content": "<p>x</p>"}); code != 400 {
		t.Fatalf("non-markdown doc: want 400, got %d", code)
	}
	if code, _, _ := anon.do("POST", viewURL+"_api/publish", map[string]any{"doc": "../index.md", "content": "x"}); code != 400 {
		t.Fatalf("traversal doc: want 400, got %d", code)
	}

	// Viewers see the checkboxes but cannot persist a toggle.
	if code, _, _ := alice.do("POST", "/api/admin/users", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "bob password 1", "role": "member"}); code != 201 {
		t.Fatalf("create bob: %d", code)
	}
	bob := newClient(t, base)
	if code, _, _ := bob.do("POST", "/api/auth/login", map[string]any{"email": "bob@example.com", "password": "bob password 1"}); code != 200 {
		t.Fatalf("bob login: %d", code)
	}
	if code, _, _ := alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "viewer"}); code != 201 {
		t.Fatalf("share: %d", code)
	}
	code, bvt, _ := bob.do("POST", "/api/artifacts/"+id+"/view-token", nil)
	if code != 200 {
		t.Fatalf("bob view-token: %d %v", code, bvt)
	}
	if code, _, _ := bob.do("POST", str(bvt, "url")+"_api/publish", map[string]any{"doc": "index.md", "content": "nope"}); code != 403 {
		t.Fatalf("viewer publish: want 403, got %d", code)
	}
}
