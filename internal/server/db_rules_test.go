package server_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// Rules belong to versions: a page runs with its version's rules, or the live ones when it declares none.
func TestDBRulesTravelWithVersions(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	alice, bob := newClient(t, base), newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	bob.do("POST", "/api/auth/signup", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "bob password 12"})
	_, tok, _ := alice.do("POST", "/api/tokens", map[string]any{"name": "ci"})
	m := &client{t: t, base: base, http: http.DefaultClient, token: str(tok, "secret")}
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Board", "files": []map[string]string{{"path": "index.html", "content": "<p>v1</p>"}}})
	id := str(a, "id")
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "viewer"})

	type page struct {
		url    string
		events *sse
	}
	open := func() page {
		_, vt, _ := bob.do("POST", "/api/artifacts/"+id+"/view-token", nil)
		return page{str(vt, "url"), openStream(t, str(vt, "url")+"_api/events")}
	}
	write := func(p page) int {
		b, _ := json.Marshal(map[string]any{"ops": []map[string]any{{"op": "set", "path": "notes/n1", "data": map[string]any{"t": "hi"}}}})
		code, _ := post(t, p.url+"_api/db/write", "application/json", b)
		return code
	}
	quiet := func(p page) {
		t.Helper()
		select {
		case ev := <-p.events.ch:
			t.Fatalf("unexpected event %v", ev)
		case <-time.After(400 * time.Millisecond):
		}
	}
	live := func() string {
		_, d, _ := alice.do("GET", "/api/artifacts/"+id, nil)
		return str(d, "version", "id")
	}

	v1 := open()
	if code := write(v1); code != 200 {
		t.Fatalf("defaults: %d", code)
	}
	v1.events.next("db")
	// v1 declares no rules, so new live rules reach its viewers at once.
	if _, sc, isErr := mcpCall(t, m, "publish_artifact", map[string]any{"id": id, "base_version": live(), "content": "<p>v2</p>",
		"db_rules": []map[string]any{{"path": "notes", "write": "owner"}}}); isErr {
		t.Fatalf("publish v2: %v", sc)
	}
	v1.events.next("dbrules")
	if code := write(v1); code != 403 {
		t.Fatalf("v1 follows the live rules: %d", code)
	}

	// v2 declares its own rules: its pages keep them when v3 opens the path.
	v2 := open()
	if code, out, _ := alice.do("POST", "/api/artifacts/"+id+"/versions", map[string]any{"base_version": live(), "db_rules": []any{}}); code != 200 {
		t.Fatalf("publish v3: %d %v", code, out)
	}
	v1.events.next("dbrules")
	v2.events.next("dbrules")
	if write(v2) != 403 || write(v1) != 200 {
		t.Fatal("v2 keeps its rules, v1 takes v3's")
	}
	v1.events.next("db")
	v2.events.next("db")
	_, sc, _ := mcpCall(t, m, "db_rules_get", map[string]any{"id": id, "version": "1"})
	if sc["inherited"] != true || sc["version"] != float64(1) || sc["count"] != float64(0) {
		t.Fatalf("rules of v1: %v", sc)
	}

	// An older version never grants more than the live rules: v3's pages lose what v4 locks.
	v3 := open()
	if _, sc, isErr := mcpCall(t, m, "edit_artifact", map[string]any{"id": id, "base_version": live(), "edits": []map[string]any{{"old_text": "v2", "new_text": "v4"}},
		"db_rules": []map[string]any{{"path": "notes", "write": "editor"}}}); isErr {
		t.Fatalf("edit: %v", sc)
	}
	for _, p := range []page{v1, v2, v3} {
		p.events.next("dbrules")
	}
	if write(v3) != 403 || write(v1) != 403 {
		t.Fatal("v4 locks notes for every page")
	}

	// db_rules_set changes the live version in place; the same rules again reach nobody.
	for range 2 {
		if _, sc, isErr := mcpCall(t, m, "db_rules_set", map[string]any{"id": id, "rules": []any{}}); isErr {
			t.Fatalf("set: %v", sc)
		}
	}
	for _, p := range []page{v1, v2, v3} {
		p.events.next("dbrules")
		quiet(p)
	}
	if code, r, _ := alice.do("GET", "/api/artifacts/"+id+"/db/rules", nil); code != 200 || r["version"] != float64(4) || len(r["rules"].([]any)) != 0 {
		t.Fatalf("live rules: %d %v", code, r)
	}
	if write(v3) != 200 || write(v2) != 403 {
		t.Fatal("open again, except where v2 locks")
	}

	// The agent takes a lease through db_write.
	_, sc, isErr := mcpCall(t, m, "db_write", map[string]any{"id": id, "ops": []map[string]any{{"op": "acquire", "path": "locks/seed", "holder": "agent", "ttl_ms": 5000}}})
	if res, _ := sc["results"].([]any); isErr || len(res) != 1 || res[0].(map[string]any)["acquired"] != true {
		t.Fatalf("acquire: %v", sc)
	}
}
