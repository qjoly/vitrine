package server_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Signed-out visitors of a public page read what the viewer needs, without emails or edit rights.
func TestAnonymousPublicViewer(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	// Bob has no display name: his email would otherwise stand in for it.
	alice.do("POST", "/api/admin/users", map[string]any{"email": "bob@example.com", "password": "bob password 12", "role": "member"})
	bob := newClient(t, base)
	bob.do("POST", "/api/auth/login", map[string]any{"email": "bob@example.com", "password": "bob password 12"})
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Pub", "visibility": "public", "files": []map[string]string{{"path": "index.html", "content": "<p>x</p>"}}})
	id, v1 := str(a, "id"), str(a, "version", "id")
	_, priv, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Priv", "files": []map[string]string{{"path": "index.html", "content": "<p>x</p>"}}})
	bob.do("POST", "/api/artifacts/"+id+"/comments", map[string]any{"body": "Looks good"})

	anon := newClient(t, base)
	noEmail := func(what string, v any) {
		t.Helper()
		if b, _ := json.Marshal(v); strings.Contains(string(b), "@example.com") {
			t.Fatalf("%s leaks an email: %s", what, b)
		}
	}
	for _, p := range []string{"", "/versions", "/versions/1", "/comments"} {
		code, out, _ := anon.do("GET", "/api/artifacts/"+id+p, nil)
		if code != 200 {
			t.Fatalf("GET %s: %d %v", p, code, out)
		}
		noEmail(p, out)
	}
	if code, out, _ := anon.do("POST", "/api/artifacts/"+id+"/view-token", map[string]any{}); code != 200 || str(out, "url") == "" {
		t.Fatalf("view token: %d %v", code, out)
	}
	// Unknown ids answer like private ones, so ids cannot be probed.
	_, unknown, _ := anon.do("GET", "/api/artifacts/doesnotexist", nil)
	code, private, _ := anon.do("GET", "/api/artifacts/"+str(priv, "id"), nil)
	if code != 401 || fmt.Sprint(private) != fmt.Sprint(unknown) {
		t.Fatalf("private %d %v vs unknown %v", code, private, unknown)
	}
	for _, p := range []string{"/follow", "/data", "/shares"} {
		if code, _, _ := anon.do("GET", "/api/artifacts/"+id+p, nil); code != 401 {
			t.Fatalf("GET %s: want 401, got %d", p, code)
		}
	}

	// Live events are rebuilt for each viewer: no emails, and the publisher's role does not leak.
	events := base + "/api/artifacts/" + id + "/events"
	as := openStream(t, events)
	bs := openStreamWith(t, bob.http, events)
	bs.next("presence")
	alice.do("PATCH", "/api/artifacts/"+id, map[string]any{"title": "Pub 2"})
	if m := as.next("meta"); m["role"] != "viewer" || m["title"] != "Pub 2" {
		t.Fatalf("meta for anonymous: %v", m)
	} else {
		noEmail("meta", m)
	}
	alice.do("POST", "/api/artifacts/"+id+"/versions", map[string]any{"base_version": v1, "files": []map[string]string{{"path": "index.html", "content": "<p>two</p>"}}})
	if v := as.next("version"); str(v, "artifact", "role") != "viewer" || v["version"].(map[string]any)["number"] != 2.0 {
		t.Fatalf("version for anonymous: %v", v)
	} else {
		noEmail("version", v)
	}
	bob.do("POST", "/api/artifacts/"+id+"/comments", map[string]any{"body": "Second"})
	if c := as.next("comment"); c["body"] != "Second" || str(c, "author", "name") != "bob" {
		t.Fatalf("comment for anonymous: %v", c)
	} else {
		noEmail("comment", c)
	}
	// Members still get what the API gives them.
	if m := bs.next("meta"); m["role"] != "viewer" || str(m, "owner", "email") != "alice@example.com" {
		t.Fatalf("meta for bob: %v", m)
	}
}
