package server_test

import (
	"testing"
	"time"
)

func TestRecentSkipsPreviewsAndTemplates(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	alice, bob := newClient(t, base), newClient(t, base)
	for name, c := range map[string]*client{"alice": alice, "bob": bob} {
		if code, _, _ := c.do("POST", "/api/auth/signup", map[string]any{"email": name + "@example.com", "name": name, "password": name + " password 12"}); code != 201 {
			t.Fatalf("signup %s: %d", name, code)
		}
	}
	create := func(title string) string {
		_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": title, "visibility": "org", "files": []map[string]string{{"path": "index.html", "content": "<p>x</p>"}}})
		return str(a, "id")
	}
	opened, scrolled := create("Opened"), create("Scrolled past")
	tpl := create("Template")
	if code, _, _ := alice.do("PATCH", "/api/artifacts/"+tpl, map[string]any{"is_template": true}); code != 200 {
		t.Fatalf("make template: %d", code)
	}

	token := func(c *client, id string, body map[string]any) {
		if code, _, _ := c.do("POST", "/api/artifacts/"+id+"/view-token", body); code != 200 {
			t.Fatalf("view-token %s: %d", id, code)
		}
		time.Sleep(2 * time.Millisecond)
	}
	token(bob, opened, map[string]any{})
	token(bob, scrolled, map[string]any{"preview": true})
	token(bob, tpl, map[string]any{})

	_, recent, _ := bob.do("GET", "/api/artifacts?filter=recent", nil)
	got := []string{}
	for _, it := range recent["items"].([]any) {
		got = append(got, str(it.(map[string]any), "id"))
	}
	if len(got) != 1 || got[0] != opened {
		t.Fatalf("recent = %v, want only %s", got, opened)
	}
	for id, want := range map[string]float64{opened: 1, scrolled: 0} {
		if _, a, _ := alice.do("GET", "/api/artifacts/"+id, nil); a["viewer_count"] != want {
			t.Fatalf("%s viewer_count = %v, want %v", id, a["viewer_count"], want)
		}
	}
}
