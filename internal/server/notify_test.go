package server_test

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/mail"
	"github.com/qjoly/vitrine/internal/webhook"
)

type fakeMail struct {
	mu   sync.Mutex
	sent []mail.Message
}

func (f *fakeMail) Send(m mail.Message) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, m)
}

func (f *fakeMail) take() []mail.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.sent
	f.sent = nil
	return out
}

func inbox(t *testing.T, c *client) ([]map[string]any, int) {
	t.Helper()
	code, out, _ := c.do("GET", "/api/notifications", nil)
	if code != 200 {
		t.Fatalf("notifications: %d %v", code, out)
	}
	var list []map[string]any
	items, _ := out["notifications"].([]any)
	for _, x := range items {
		list = append(list, x.(map[string]any))
	}
	n, _ := out["unread"].(float64)
	return list, int(n)
}

func TestNotifications(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	mails := &fakeMail{}
	base := setupWith(t, nil, func(s *app.Service) { s.Mail = mails })
	alice, bob, carol := newClient(t, base), newClient(t, base), newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	bob.do("POST", "/api/auth/signup", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "bob password 12"})
	carol.do("POST", "/api/auth/signup", map[string]any{"email": "carol@example.com", "name": "Carol", "password": "carol password 12"})

	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Plan", "files": []map[string]string{{"path": "index.html", "content": "<p>1</p>"}}})
	id, v := str(a, "id"), str(a, "version", "id")

	// A direct share tells the new member, once.
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "viewer"})
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "editor"})
	if list, n := inbox(t, bob); n != 1 || str(list[0], "kind") != "share" || str(list[0], "actor", "name") != "Alice" {
		t.Fatalf("bob's inbox after share: %d %v", n, list)
	}
	if m := mails.take(); len(m) != 1 || m[0].To != "bob@example.com" || !strings.Contains(m[0].Subject, "Alice shared Plan with you") {
		t.Fatalf("share email: %+v", m)
	}

	// The owner follows by default; the author is never told about their own comment.
	_, c, _ := bob.do("POST", "/api/artifacts/"+id+"/comments", map[string]any{"body": "Looks good"})
	list, n := inbox(t, alice)
	if n != 1 || str(list[0], "kind") != "comment" || str(list[0], "comment_id") != str(c, "id") || !strings.HasSuffix(str(list[0], "url"), "?panel=comments") {
		t.Fatalf("alice's inbox after a comment: %d %v", n, list)
	}
	if m := mails.take(); len(m) != 1 || m[0].To != "alice@example.com" || !strings.Contains(m[0].Body, "Looks good") {
		t.Fatalf("comment email: %+v", m)
	}

	// A reply reaches the thread's participants.
	alice.do("POST", "/api/artifacts/"+id+"/comments", map[string]any{"body": "Thanks", "parent_id": str(c, "id")})
	if list, n := inbox(t, bob); n != 2 || str(list[0], "kind") != "reply" {
		t.Fatalf("bob's inbox after a reply: %d %v", n, list)
	}
	mails.take()

	// Followers hear about versions; unread ones coalesce, and only the first is emailed.
	if code, out, _ := bob.do("PUT", "/api/artifacts/"+id+"/follow", map[string]any{"following": true}); code != 200 || out["following"] != true {
		t.Fatalf("follow: %d %v", code, out)
	}
	for i, body := range []string{"<p>2</p>", "<p>3</p>"} {
		_, out, _ := alice.do("POST", "/api/artifacts/"+id+"/versions", map[string]any{"base_version": v, "files": []map[string]string{{"path": "index.html", "content": body}}, "message": "step " + body})
		if v = str(out, "version", "id"); v == "" {
			t.Fatalf("publish %d: %v", i, out)
		}
	}
	list, n = inbox(t, bob)
	if n != 3 || str(list[0], "kind") != "version" || list[0]["version"] != float64(3) {
		t.Fatalf("bob's inbox after two versions: %d %v", n, list)
	}
	if m := mails.take(); len(m) != 1 || !strings.Contains(m[0].Subject, "published version 2") {
		t.Fatalf("one version email until read: %+v", m)
	}

	// Carol cannot open the artifact: she hears nothing even when following fails.
	if code, _, _ := carol.do("PUT", "/api/artifacts/"+id+"/follow", map[string]any{"following": true}); code != 404 {
		t.Fatalf("follow without access: %d", code)
	}
	if _, n := inbox(t, carol); n != 0 {
		t.Fatalf("carol's inbox: %d", n)
	}

	// Muting stops everything, emails off stops mail but not the inbox.
	alice.do("PUT", "/api/artifacts/"+id+"/follow", map[string]any{"following": false})
	bob.do("POST", "/api/artifacts/"+id+"/comments", map[string]any{"body": "Another"})
	if _, n := inbox(t, alice); n != 1 {
		t.Fatalf("muted owner still notified: %d", n)
	}
	if code, p, _ := bob.do("PUT", "/api/notifications/prefs", map[string]any{"email": false}); code != 200 || p["email"] != false || p["email_available"] != true {
		t.Fatalf("prefs: %d %v", code, p)
	}
	mails.take()
	alice.do("POST", "/api/artifacts/"+id+"/comments", map[string]any{"body": "Ping", "parent_id": str(c, "id")})
	if _, n := inbox(t, bob); n != 4 {
		t.Fatalf("bob's inbox keeps filling: %d", n)
	}
	if m := mails.take(); len(m) != 0 {
		t.Fatalf("bob turned emails off: %+v", m)
	}

	// Reading, deleting the comment and losing access all clear the inbox.
	if code, _, _ := alice.do("POST", "/api/notifications/read", map[string]any{}); code != 204 {
		t.Fatalf("mark read: %d", code)
	}
	if list, n := inbox(t, alice); n != 0 || list[0]["read"] != true {
		t.Fatalf("alice read everything: %d %v", n, list)
	}
	alice.do("DELETE", "/api/comments/"+str(c, "id"), nil)
	list, _ = inbox(t, bob)
	for _, x := range list {
		if str(x, "kind") == "reply" {
			t.Fatalf("replies of a deleted thread are gone: %v", list)
		}
	}
	alice.do("DELETE", "/api/artifacts/"+id+"/shares/user/bob@example.com", nil)
	if list, n := inbox(t, bob); n != 0 || len(list) != 0 {
		t.Fatalf("no notifications once access is gone: %d %v", n, list)
	}
}

func TestNotificationWebhook(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	got := make(chan map[string]any, 8)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var e map[string]any
		_ = json.NewDecoder(r.Body).Decode(&e)
		e["_sig"] = r.Header.Get("X-Vitrine-Signature")
		got <- e
	}))
	defer sink.Close()
	base := setupWith(t, nil, func(s *app.Service) { s.UseWebhooks(webhook.New(true, slog.New(slog.DiscardHandler))) })
	alice, bob := newClient(t, base), newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	bob.do("POST", "/api/auth/signup", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "bob password 12"})

	if code, _, _ := alice.do("PUT", "/api/notifications/prefs", map[string]any{"webhook_url": sink.URL, "webhook_format": "teams"}); code != 400 {
		t.Fatalf("unknown format: %d", code)
	}
	code, p, _ := alice.do("PUT", "/api/notifications/prefs", map[string]any{"webhook_url": sink.URL})
	secret := str(p, "webhook", "secret")
	if code != 200 || str(p, "webhook", "format") != "json" || len(secret) < 20 || p["email"] != true {
		t.Fatalf("save webhook: %d %v", code, p)
	}
	if code, out, _ := alice.do("POST", "/api/notifications/webhook/test", nil); code != 200 || str(out, "status") != "200 OK" {
		t.Fatalf("test webhook: %d %v", code, out)
	}
	if e := <-got; str(e, "event") != "test" {
		t.Fatalf("test event: %v", e)
	}

	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Plan", "files": []map[string]string{{"path": "index.html", "content": "<p>1</p>"}}})
	alice.do("POST", "/api/artifacts/"+str(a, "id")+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "viewer"})
	bob.do("POST", "/api/artifacts/"+str(a, "id")+"/comments", map[string]any{"body": "Ship it"})
	select {
	case e := <-got:
		if str(e, "event") != "comment" || str(e, "title") != "Bob commented on Plan" || str(e, "excerpt") != "Ship it" || str(e, "artifact", "id") != str(a, "id") {
			t.Fatalf("comment event: %v", e)
		}
		if !strings.HasPrefix(str(e, "_sig"), "sha256=") {
			t.Fatalf("unsigned: %v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no webhook for the comment")
	}
	for i := 0; i < 50; i++ {
		if _, p, _ = alice.do("GET", "/api/notifications/prefs", nil); str(p, "webhook", "status") == "200 OK" && str(p, "webhook", "at") != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if str(p, "webhook", "status") != "200 OK" || str(p, "webhook", "secret") != secret {
		t.Fatalf("last delivery: %v", p)
	}
	if _, p, _ = alice.do("PUT", "/api/notifications/prefs", map[string]any{"webhook_url": ""}); p["webhook"] != nil {
		t.Fatalf("remove webhook: %v", p)
	}
}
