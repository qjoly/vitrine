package server_test

import (
	"bufio"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/qjoly/vitrine/internal/app"
)

func TestViewers(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	users := map[string]*client{}
	for _, name := range []string{"alice", "bob", "carol", "dan", "eve"} {
		c := newClient(t, base)
		if code, _, _ := c.do("POST", "/api/auth/signup", map[string]any{"email": name + "@example.com", "name": strings.ToUpper(name[:1]) + name[1:], "password": name + " password 12"}); code != 201 {
			t.Fatalf("signup %s: %d", name, code)
		}
		users[name] = c
	}
	alice, bob, carol, dan, eve := users["alice"], users["bob"], users["carol"], users["dan"], users["eve"]
	anon := newClient(t, base)
	create := func(title, vis string) string {
		_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": title, "visibility": vis, "files": []map[string]string{{"path": "index.html", "content": "<p>x</p>"}}})
		return str(a, "id")
	}
	id, secret := create("Plan", "public"), create("Secret", "private")
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "editor"})
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "carol@example.com", "role": "viewer"})

	// Opening the page counts signed-in people once each; the owner and anonymous visitors do not count.
	for _, c := range []*client{alice, bob, carol, dan, dan, anon} {
		if code, _, _ := c.do("POST", "/api/artifacts/"+id+"/view-token", map[string]any{}); code != 200 {
			t.Fatalf("view: %d", code)
		}
		time.Sleep(2 * time.Millisecond)
	}
	for who, c := range map[string]*client{"owner": alice, "editor": bob} {
		if _, a, _ := c.do("GET", "/api/artifacts/"+id, nil); a["viewer_count"] != float64(3) {
			t.Fatalf("%s: viewer_count = %v", who, a["viewer_count"])
		}
	}
	for who, c := range map[string]*client{"viewer": carol, "anonymous": anon} {
		if _, a, _ := c.do("GET", "/api/artifacts/"+id, nil); a["viewer_count"] != nil {
			t.Fatalf("%s sees viewer_count %v", who, a["viewer_count"])
		}
	}
	_, list, _ := alice.do("GET", "/api/artifacts?filter=mine", nil)
	for _, it := range list["items"].([]any) {
		if a := it.(map[string]any); str(a, "id") == id && a["viewer_count"] != float64(3) {
			t.Fatalf("list: %v", a["viewer_count"])
		}
	}

	code, out, _ := alice.do("GET", "/api/artifacts/"+id+"/viewers", nil)
	vs, _ := out["viewers"].([]any)
	if code != 200 || out["count"] != float64(3) || len(vs) != 3 {
		t.Fatalf("viewers: %d %v", code, out)
	}
	first := vs[0].(map[string]any)
	if str(first, "user", "name") != "Dan" || str(first, "user", "email") != "dan@example.com" || str(first, "viewed_at") == "" {
		t.Fatalf("most recent first: %v", first)
	}
	for who, c := range map[string]*client{"editor": bob} {
		if code, _, _ := c.do("GET", "/api/artifacts/"+id+"/viewers", nil); code != 200 {
			t.Fatalf("%s: %d", who, code)
		}
	}
	for _, c := range []struct {
		who  string
		c    *client
		id   string
		want int
	}{{"viewer", carol, id, 403}, {"org member", dan, id, 403}, {"anonymous", anon, id, 401}, {"stranger", eve, secret, 404}} {
		if code, _, _ := c.c.do("GET", "/api/artifacts/"+c.id+"/viewers", nil); code != c.want {
			t.Fatalf("%s: %d, want %d", c.who, code, c.want)
		}
	}

	// Live metadata goes to every viewer: it must not carry the count.
	res, err := carol.http.Get(base + "/api/artifacts/" + id + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(res.Body)
		meta := false
		for sc.Scan() {
			line := sc.Text()
			if line == "event: meta" {
				meta = true
			} else if meta && strings.HasPrefix(line, "data: ") {
				got <- line
				return
			}
		}
	}()
	time.Sleep(100 * time.Millisecond)
	alice.do("PATCH", "/api/artifacts/"+id, map[string]any{"title": "Plan v2"})
	select {
	case line := <-got:
		if !strings.Contains(line, "Plan v2") || strings.Contains(line, "viewer_count") {
			t.Fatalf("meta event: %s", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no meta event")
	}
}

func TestDigestOnRequest(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	mails := &fakeMail{}
	base := setupWith(t, nil, func(s *app.Service) { s.Mail = mails })
	alice, bob := newClient(t, base), newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	bob.do("POST", "/api/auth/signup", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "bob password 12"})
	bob.do("POST", "/api/artifacts", map[string]any{"title": "Roadmap", "visibility": "org", "files": []map[string]string{{"path": "index.html", "content": "<p>x</p>"}}})
	time.Sleep(2 * time.Millisecond)

	code, p, _ := alice.do("GET", "/api/notifications/prefs", nil)
	if code != 200 || p["digest"] != true || p["digest_available"] != true || str(p, "digest_schedule") != "Monday 08:00 UTC" {
		t.Fatalf("prefs: %d %v", code, p)
	}
	if _, p, _ = alice.do("PUT", "/api/notifications/prefs", map[string]any{"digest": false}); p["digest"] != false || p["email"] != true {
		t.Fatalf("turn off: %v", p)
	}

	// Sent to the requester only, whatever the weekly setting.
	if code, out, _ := alice.do("POST", "/api/notifications/digest", map[string]any{}); code != 200 || out["sent"] != true {
		t.Fatalf("send: %d %v", code, out)
	}
	m := mails.take()
	if len(m) != 1 || m[0].To != "alice@example.com" || m[0].Subject != "This week on Vitrine" || !strings.Contains(m[0].Body, "Roadmap, by Bob") || !strings.Contains(m[0].HTML, "Roadmap") {
		t.Fatalf("digest mail: %+v", m)
	}
	if code, out, _ := bob.do("POST", "/api/notifications/digest", map[string]any{}); code != 200 || out["sent"] != false || len(mails.take()) != 0 {
		t.Fatalf("nothing for bob: %d %v", code, out)
	}
	for i := 0; i < 4; i++ {
		alice.do("POST", "/api/notifications/digest", map[string]any{})
	}
	if code, _, _ := alice.do("POST", "/api/notifications/digest", map[string]any{}); code != http.StatusTooManyRequests {
		t.Fatalf("rate limit: %d", code)
	}
}

func TestDigestWithoutMail(t *testing.T) {
	base := setup(t)
	c := newClient(t, base)
	t.Setenv("VITRINE_SIGNUP", "true")
	c.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	if _, p, _ := c.do("GET", "/api/notifications/prefs", nil); p["digest_available"] != false || str(p, "digest_schedule") != "" {
		t.Fatalf("prefs: %v", p)
	}
	if code, _, _ := c.do("POST", "/api/notifications/digest", map[string]any{}); code != 400 {
		t.Fatalf("send without mail: %d", code)
	}
}
