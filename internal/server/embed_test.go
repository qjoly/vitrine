package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestEmbedURL(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	alice, bob := newClient(t, base), newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	bob.do("POST", "/api/auth/signup", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "bob password 12"})

	page := func(url string) (int, string, string) {
		t.Helper()
		res, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Content-Security-Policy"), string(b)
	}

	_, host, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Host", "files": []map[string]string{
		{"path": "index.html", "content": "<p>host v1</p>"},
		{"path": "boards/a.html", "content": "<p>board a v1</p>"},
	}})
	hostID, hostV := str(host, "id"), str(host, "version", "id")
	_, other, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Other", "files": []map[string]string{{"path": "index.html", "content": "<p>other</p>"}}})
	_, secret, _ := bob.do("POST", "/api/artifacts", map[string]any{"title": "Bob's", "files": []map[string]string{{"path": "index.html", "content": "<p>bob</p>"}}})
	_, vt, _ := alice.do("POST", "/api/artifacts/"+hostID+"/view-token", nil)
	view := str(vt, "url")

	if code, csp, _ := page(view); code != 200 || !strings.Contains(csp, "frame-ancestors "+base) {
		t.Fatalf("a regular view only lets the app frame it: %d %q", code, csp)
	}

	// A new version after the page loaded: its own embeds stay on the version on screen.
	alice.do("POST", "/api/artifacts/"+hostID+"/versions", map[string]any{"base_version": hostV,
		"files": []map[string]string{{"path": "boards/a.html", "content": "<p>board a v2</p>"}}})

	t.Run("own files, pinned to the version on screen", func(t *testing.T) {
		code, out := post(t, view+"_api/embed", "application/json", []byte(`{}`))
		if code != 200 || str(out, "expires_at") == "" {
			t.Fatalf("embed: %d %v", code, out)
		}
		code, csp, body := page(str(out, "url") + "boards/a.html")
		if code != 200 || !strings.Contains(body, "board a v1") {
			t.Fatalf("framed file: %d %s", code, body)
		}
		if !strings.HasPrefix(csp, "sandbox ") || strings.Contains(csp, "frame-ancestors") {
			t.Fatalf("a framed page stays sandboxed, without frame-ancestors: %q", csp)
		}
		if !strings.Contains(body, `"framed":true`) {
			t.Fatalf("the runtime knows the page is framed: %s", body)
		}
		_, out = post(t, view+"_api/embed", "application/json", []byte(`{"version":2}`))
		if _, _, body := page(str(out, "url") + "boards/a.html"); !strings.Contains(body, "board a v2") {
			t.Fatalf("a version by number: %s", body)
		}
	})

	t.Run("other artifacts the viewer can open", func(t *testing.T) {
		code, out := post(t, view+"_api/embed", "application/json", []byte(`{"artifact":"`+str(other, "id")+`"}`))
		if code != 200 {
			t.Fatalf("embed other: %d %v", code, out)
		}
		if _, _, body := page(str(out, "url")); !strings.Contains(body, "<p>other</p>") {
			t.Fatalf("other artifact: %s", body)
		}
		if code, out := post(t, view+"_api/embed", "application/json", []byte(`{"artifact":"`+str(secret, "id")+`"}`)); code < 400 || str(out, "url") != "" {
			t.Fatalf("someone else's private artifact: %d %v", code, out)
		}
		if code, _ := post(t, view+"_api/embed", "application/json", []byte(`{"artifact":"nope"}`)); code != 404 {
			t.Fatalf("unknown artifact: %d", code)
		}
	})

	t.Run("access is checked again when the frame loads", func(t *testing.T) {
		_, shared, _ := bob.do("POST", "/api/artifacts", map[string]any{"title": "Shared", "files": []map[string]string{{"path": "index.html", "content": "<p>shared</p>"}}})
		sid := str(shared, "id")
		bob.do("POST", "/api/artifacts/"+sid+"/shares", map[string]any{"type": "user", "principal": "alice@example.com", "role": "viewer"})
		code, out := post(t, view+"_api/embed", "application/json", []byte(`{"artifact":"`+sid+`"}`))
		if code != 200 {
			t.Fatalf("embed shared: %d %v", code, out)
		}
		bob.do("DELETE", "/api/artifacts/"+sid+"/shares/user/alice@example.com", nil)
		if code, _, _ := page(str(out, "url")); code != 403 {
			t.Fatalf("revoked share: want 403, got %d", code)
		}
	})
}
