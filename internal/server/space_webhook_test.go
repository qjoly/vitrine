package server_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/webhook"
)

func TestSpaceWebhook(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	got := make(chan map[string]any, 8)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var e map[string]any
		_ = json.NewDecoder(r.Body).Decode(&e)
		e["_sig"], e["_delivery"] = r.Header.Get("X-Vitrine-Signature"), r.Header.Get("X-Vitrine-Delivery")
		got <- e
	}))
	defer sink.Close()
	next := func(what string) map[string]any {
		t.Helper()
		select {
		case e := <-got:
			return e
		case <-time.After(5 * time.Second):
			t.Fatalf("no webhook for %s", what)
			return nil
		}
	}
	base := setupWith(t, nil, func(s *app.Service) { s.UseWebhooks(webhook.New(true, slog.New(slog.DiscardHandler))) })
	signup := func(email, name string) *client {
		c := newClient(t, base)
		c.do("POST", "/api/auth/signup", map[string]any{"email": email, "name": name, "password": "correct horse battery"})
		return c
	}
	bob, carol, dave := signup("bob@example.com", "Bob"), signup("carol@example.com", "Carol"), signup("dave@example.com", "Dave")
	_, sp, _ := bob.do("POST", "/api/spaces", map[string]any{"name": "Growth"})
	space := str(sp, "id")
	bob.do("PUT", "/api/spaces/"+space+"/members", map[string]any{"type": "user", "principal": "carol@example.com", "role": "editor"})
	hook := "/api/spaces/" + space + "/webhook"

	// Only managers see or set it; outsiders do not learn the space exists.
	if code, _, _ := carol.do("PUT", hook, map[string]any{"url": sink.URL}); code != 403 {
		t.Fatalf("editor set the webhook: %d", code)
	}
	if code, _, _ := dave.do("GET", hook, nil); code != 404 {
		t.Fatalf("outsider read the webhook: %d", code)
	}
	if code, _, _ := bob.do("PUT", hook, map[string]any{"url": sink.URL, "format": "teams"}); code != 400 {
		t.Fatalf("unknown format: %d", code)
	}
	code, h, _ := bob.do("PUT", hook, map[string]any{"url": sink.URL})
	secret := str(h, "webhook", "secret")
	if code != 200 || h["available"] != true || str(h, "webhook", "format") != "json" || len(secret) < 20 {
		t.Fatalf("save: %d %v", code, h)
	}
	if code, out, _ := bob.do("POST", hook+"/test", nil); code != 200 || str(out, "status") != "200 OK" {
		t.Fatalf("test: %d %v", code, out)
	}
	if e := next("the test"); str(e, "event") != "test" || str(e, "space", "id") != space {
		t.Fatalf("test event: %v", e)
	}

	// A new page in the space, a comment by its own author, a new version: nobody follows, all are sent.
	_, a, _ := carol.do("POST", "/api/artifacts", map[string]any{"title": "Plan", "space_id": space,
		"files": []map[string]string{{"path": "index.html", "content": "<p>1</p>"}}})
	id := str(a, "id")
	e := next("the first version")
	if str(e, "event") != "version" || e["version"] != 1.0 || str(e, "artifact", "id") != id || str(e, "space", "id") != space ||
		str(e, "actor", "name") != "Carol" || str(e, "id") == "" || str(e, "id") != str(e, "_delivery") || str(e, "_sig") == "" {
		t.Fatalf("version event: %v", e)
	}
	carol.do("POST", "/api/artifacts/"+id+"/comments", map[string]any{"body": "Ship it"})
	if e := next("the comment"); str(e, "event") != "comment" || str(e, "excerpt") != "Ship it" || str(e, "title") != "Carol commented on Plan" {
		t.Fatalf("comment event: %v", e)
	}

	// Leaving the space is the last thing the space hears about the page.
	if code, _, _ := carol.do("PUT", "/api/artifacts/"+id+"/space", map[string]any{"space_id": nil}); code != 200 {
		t.Fatalf("move out: %d", code)
	}
	if e := next("the move out"); str(e, "event") != "removed" || str(e, "artifact", "id") != id || str(e, "title") != "Carol removed Plan from the space" {
		t.Fatalf("removed event: %v", e)
	}
	carol.do("POST", "/api/artifacts/"+id+"/comments", map[string]any{"body": "After"})
	select {
	case e := <-got:
		t.Fatalf("event after leaving the space: %v", e)
	case <-time.After(200 * time.Millisecond):
	}

	// So is the trash.
	_, a2, _ := carol.do("POST", "/api/artifacts", map[string]any{"title": "Draft", "space_id": space,
		"files": []map[string]string{{"path": "index.html", "content": "<p>1</p>"}}})
	next("the second page")
	if code, _, _ := carol.do("DELETE", "/api/artifacts/"+str(a2, "id"), nil); code != 204 {
		t.Fatalf("trash: %d", code)
	}
	if e := next("the trash"); str(e, "event") != "removed" || str(e, "artifact", "id") != str(a2, "id") {
		t.Fatalf("trash event: %v", e)
	}

	for i := 0; i < 50; i++ {
		if _, h, _ = bob.do("GET", hook, nil); str(h, "webhook", "at") != "" && str(h, "webhook", "status") == "200 OK" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if str(h, "webhook", "status") != "200 OK" || str(h, "webhook", "secret") != secret {
		t.Fatalf("last delivery: %v", h)
	}
	if _, h, _ = bob.do("PUT", hook, map[string]any{"url": ""}); h["webhook"] != nil {
		t.Fatalf("remove: %v", h)
	}
}
