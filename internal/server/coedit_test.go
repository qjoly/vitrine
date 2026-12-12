package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestLiveCoediting(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	for _, u := range []string{"bob", "carol"} {
		alice.do("POST", "/api/admin/users", map[string]any{"email": u + "@example.com", "name": u, "password": u + " password 12", "role": "member"})
	}
	login := func(u string) *client {
		c := newClient(t, base)
		c.do("POST", "/api/auth/login", map[string]any{"email": u + "@example.com", "password": u + " password 12"})
		return c
	}
	bob, carol := login("bob"), login("carol")
	text := "<h1>Hi</h1>\n<p>é 👋</p>"
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Doc", "files": []map[string]string{{"path": "index.html", "content": text}}})
	id := str(a, "id")
	v1 := str(a, "version", "id")
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "editor"})
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "carol@example.com", "role": "viewer"})
	live := "/api/artifacts/" + id + "/live"

	if code, _, _ := carol.do("POST", live+"/open", map[string]any{"path": "index.html"}); code != 403 {
		t.Fatalf("viewers cannot edit live: %d", code)
	}
	as := openStreamWith(t, alice.http, base+live)
	hello := as.next("presence")
	key := str(hello, "key")
	if key == "" {
		t.Fatalf("editors get their room key: %v", hello)
	}
	bs := openStreamWith(t, bob.http, base+live)
	bs.next("presence")
	as.next("presence")

	_, f, _ := alice.do("POST", live+"/open", map[string]any{"path": "index.html"})
	if str(f, "text") != text || f["version"] != float64(0) || str(f, "base") != v1 {
		t.Fatalf("open: %v", f)
	}
	n := len(utf16.Encode([]rune(text)))
	push := func(c *client, version int, changes string) (int, map[string]any) {
		code, out, _ := c.do("POST", live+"/push", map[string]any{"path": "index.html", "version": version,
			"updates": []map[string]any{{"clientID": "c", "changes": json.RawMessage(changes)}}})
		return code, out
	}
	// The emoji counts as two UTF-16 units, as in the browser.
	if code, out := push(alice, 0, `[`+itoa(n)+`,[0,"!"]]`); code != 200 || out["version"] != float64(1) {
		t.Fatalf("push: %d %v", code, out)
	}
	if ev := bs.next("updates"); ev["from"] != float64(0) || str(ev, "path") != "index.html" {
		t.Fatalf("relayed: %v", ev)
	}
	as.next("updates")
	if code, out := push(bob, 0, `[[0,"<!-- b -->"],`+itoa(n)+`]`); code != 409 || str(out, "error", "code") != "behind" {
		t.Fatalf("a stale push is refused: %d %v", code, out)
	}
	if _, out, _ := bob.do("GET", live+"/pull?path=index.html&version=0", nil); len(out["updates"].([]any)) != 1 {
		t.Fatalf("pull: %v", out)
	}
	if code, _ := push(bob, 1, `[[0,"<!-- b -->"],`+itoa(n+1)+`]`); code != 200 {
		t.Fatalf("rebased push: %d", code)
	}
	as.next("updates")
	bs.next("updates")
	draft := "<!-- b -->" + text + "!"

	if code, _, _ := alice.do("POST", live+"/cursor", map[string]any{"key": key, "path": "index.html", "anchor": 3, "head": 5}); code != 204 {
		t.Fatalf("cursor: %d", code)
	}
	if ev := bs.next("presence"); str(ev, "peer", "state", "path") != "index.html" {
		t.Fatalf("cursor relayed: %v", ev)
	}

	// Editors can preview the unsaved text; plain view tokens keep the saved version.
	page := func(c *client, body map[string]any) string {
		_, vt, _ := c.do("POST", "/api/artifacts/"+id+"/view-token", body)
		res, err := http.Get(str(vt, "url"))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	if p := page(alice, map[string]any{"draft": true}); !strings.Contains(p, "<!-- b -->") {
		t.Fatalf("draft preview: %s", p)
	}
	if p := page(alice, nil); strings.Contains(p, "<!-- b -->") {
		t.Fatal("saved version")
	}
	if p := page(carol, map[string]any{"draft": true}); strings.Contains(p, "<!-- b -->") {
		t.Fatal("viewers never see drafts")
	}

	// A write from outside saves the live edits first, so a stale base conflicts and a fresh one merges.
	edit := func(base string) (int, map[string]any) {
		code, out, _ := alice.do("POST", "/api/artifacts/"+id+"/edit", map[string]any{"base_version": base,
			"edits": []map[string]string{{"old_text": "<h1>Hi</h1>", "new_text": "<h1>Hello</h1>"}}})
		return code, out
	}
	if code, _ := edit(v1); code != 409 {
		t.Fatalf("stale base: %d", code)
	}
	saved := as.next("saved")
	bs.next("saved")
	if code, out := edit(str(saved, "id")); code != 200 {
		t.Fatalf("edit on top of live edits: %d %v", code, out)
	}
	if ev := bs.next("updates"); str(ev["updates"].([]any)[0].(map[string]any), "clientID") != "server" {
		t.Fatalf("editors follow the edit: %v", ev)
	}
	_, f, _ = bob.do("POST", live+"/open", map[string]any{"path": "index.html"})
	if want := strings.Replace(draft, "Hi", "Hello", 1); str(f, "text") != want {
		t.Fatalf("merged: %q, want %q", str(f, "text"), want)
	}

	// Saving, then leaving, flushes what is pending and ends the session.
	if _, out, _ := alice.do("POST", live+"/save", map[string]any{}); out["saved"] != false {
		t.Fatalf("nothing to save: %v", out)
	}
	ver := int(f["version"].(float64))
	m := len(utf16.Encode([]rune(str(f, "text"))))
	if code, _ := push(bob, ver, `[`+itoa(m)+`,[0,"?"]]`); code != 200 {
		t.Fatalf("push: %d", code)
	}
	_, out, _ := alice.do("POST", live+"/save", map[string]any{"message": "Typo"})
	if out["saved"] != true || out["version"].(map[string]any)["number"] != float64(4) {
		t.Fatalf("save: %v", out)
	}
	if code, _ := push(bob, ver+1, `[`+itoa(m+1)+`,[0,"."]]`); code != 200 {
		t.Fatalf("push: %d", code)
	}
	_ = as.close()
	_ = bs.close()
	waitFor(t, func() bool {
		_, a, _ := alice.do("GET", "/api/artifacts/"+id, nil)
		return a["version"].(map[string]any)["number"] == float64(5)
	})
	if code, out := push(bob, ver+2, `[`+itoa(m+2)+`,[0,"x"]]`); code != 409 || str(out, "error", "code") != "live_closed" {
		t.Fatalf("the session ended: %d %v", code, out)
	}
	_, vs, _ := alice.do("GET", "/api/artifacts/"+id+"/versions/5/files/index.html", nil)
	if raw := str(vs, "_raw"); !strings.HasSuffix(raw, "?.") {
		t.Fatalf("last edits saved on leave: %q", raw)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 50 {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timed out")
}
