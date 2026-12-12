package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func getJSON(t *testing.T, url string, out any) string {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s: %d %s", url, res.StatusCode, raw)
		}
	}
	return string(raw)
}

func TestGuests(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})

	_, st, _ := alice.do("GET", "/api/admin/settings", nil)
	st["default_role"] = "guest"
	if code, _, _ := alice.do("PUT", "/api/admin/settings", st); code != 200 {
		t.Fatalf("save settings: %d", code)
	}
	bob := newClient(t, base)
	if _, me, _ := bob.do("POST", "/api/auth/signup", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "bob password 12"}); str(me, "role") != "guest" {
		t.Fatalf("new accounts must join as guests: %v", me["role"])
	}

	create := func(title, vis string) string {
		_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": title, "visibility": vis, "files": []map[string]string{{"path": "index.html", "content": "<p>x</p>"}}})
		return str(a, "id")
	}
	org, pub, shared := create("Org", "org"), create("Pub", "public"), create("Shared", "private")
	if code, _, _ := alice.do("POST", "/api/artifacts/"+shared+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "editor"}); code != 201 {
		t.Fatalf("share: %d", code)
	}

	if code, _, _ := bob.do("GET", "/api/artifacts/"+org, nil); code != 404 {
		t.Fatalf("org artifact: want 404 for a guest, got %d", code)
	}
	if code, _, _ := bob.do("GET", "/api/artifacts/"+pub, nil); code != 200 {
		t.Fatalf("public artifact: want 200, got %d", code)
	}
	code, a, _ := bob.do("GET", "/api/artifacts/"+shared, nil)
	if code != 200 || str(a, "role") != "editor" {
		t.Fatalf("shared artifact: %d %v", code, a["role"])
	}
	if str(a, "owner", "email") != "" {
		t.Fatalf("guests must not see emails: %v", a["owner"])
	}
	for _, filter := range []string{"all", "org", "templates"} {
		_, list, _ := bob.do("GET", "/api/artifacts?filter="+filter, nil)
		items, _ := list["items"].([]any)
		for _, it := range items {
			if id := str(it.(map[string]any), "id"); id != shared {
				t.Fatalf("filter %s lists %s to a guest", filter, id)
			}
		}
	}
	if code, _, _ := bob.do("POST", "/api/artifacts", map[string]any{"title": "Mine", "files": []map[string]string{{"path": "index.html", "content": "x"}}}); code != 403 {
		t.Fatalf("guest create: want 403, got %d", code)
	}
	if code, _, _ := bob.do("POST", "/api/artifacts/"+shared+"/fork", map[string]any{}); code != 403 {
		t.Fatalf("guest fork: want 403, got %d", code)
	}
	for _, p := range []string{"/api/users/search?q=a", "/api/groups"} {
		if code, _, _ := bob.do("GET", p, nil); code != 403 {
			t.Fatalf("%s: want 403 for a guest, got %d", p, code)
		}
	}
	alice.do("POST", "/api/admin/users", map[string]any{"email": "carol@example.com", "name": "Carol", "role": "member"})
	alice.do("POST", "/api/artifacts/"+shared+"/shares", map[string]any{"type": "user", "principal": "carol@example.com"})
	if _, sh, _ := bob.do("GET", "/api/artifacts/"+shared+"/shares", nil); strings.Contains(str(sh, "_raw"), "carol@") {
		t.Fatalf("shares leak emails to a guest: %s", str(sh, "_raw"))
	}

	t.Run("pages see the guest flag and no emails", func(t *testing.T) {
		_, vt, _ := bob.do("POST", "/api/artifacts/"+shared+"/view-token", nil)
		view := str(vt, "url")
		var me map[string]any
		getJSON(t, view+"_api/me", &me)
		if me["guest"] != true || str(me, "email") != "" {
			t.Fatalf("guest viewer: %v", me)
		}
		if page := getJSON(t, view, nil); !strings.Contains(page, `"files.write":true`) || !strings.Contains(page, `"people.add":false`) {
			t.Fatal("boot must tell an editor what they may do")
		}
		_, owner, _ := alice.do("GET", "/api/me", nil)
		var people map[string]map[string]any
		raw := getJSON(t, view+"_api/people?ids="+str(owner, "id")+",nobody", &people)
		if str(people[str(owner, "id")], "name") != "Alice" || len(people) != 1 || strings.Contains(raw, "@") {
			t.Fatalf("profiles: %s", raw)
		}
		var hits []map[string]any
		if getJSON(t, view+"_api/people?q=ali", &hits); len(hits) != 0 {
			t.Fatalf("guests cannot search the directory: %v", hits)
		}
		_, avt, _ := alice.do("POST", "/api/artifacts/"+shared+"/view-token", nil)
		if raw := getJSON(t, str(avt, "url")+"_api/people?q=bo", &hits); len(hits) != 1 || hits[0]["guest"] != true || strings.Contains(raw, "@") {
			t.Fatalf("member search: %s", raw)
		}
	})

	_, me, _ := bob.do("GET", "/api/me", nil)
	if code, _, _ := alice.do("PATCH", "/api/admin/users/"+str(me, "id"), map[string]any{"role": "member"}); code != 200 {
		t.Fatalf("promote: %d", code)
	}
	if code, _, _ := bob.do("GET", "/api/artifacts/"+org, nil); code != 200 {
		t.Fatalf("members see org artifacts: got %d", code)
	}
}
