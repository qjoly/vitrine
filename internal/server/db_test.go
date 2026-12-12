package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPageDatabase(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	alice, bob := newClient(t, base), newClient(t, base)
	_, me, _ := alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	_, bm, _ := bob.do("POST", "/api/auth/signup", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "bob password 12"})
	aid, bid := str(me, "id"), str(bm, "id")
	_, tok, _ := alice.do("POST", "/api/tokens", map[string]any{"name": "ci"})
	m := &client{t: t, base: base, http: http.DefaultClient, token: str(tok, "secret")}

	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Poll", "files": []map[string]string{{"path": "index.html", "content": "<p>poll</p>"}}})
	id := str(a, "id")
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "viewer"})

	// All read, each writes their own vote; only the owner tidies.
	_, sc, isErr := mcpCall(t, m, "db_rules_set", map[string]any{"id": id, "rules": []map[string]any{
		{"path": "votes", "read": "view", "write": "owner"}, {"path": "votes/{self}", "write": "interact"},
	}})
	if isErr || sc["count"] != float64(2) {
		t.Fatalf("rules: %v", sc)
	}
	if code, _, _ := bob.do("GET", "/api/artifacts/"+id+"/db/rules", nil); code != 403 {
		t.Fatalf("viewers cannot read rules: %d", code)
	}

	_, vt, _ := bob.do("POST", "/api/artifacts/"+id+"/view-token", nil)
	page := str(vt, "url") + "_api/db/"
	events := openStream(t, str(vt, "url")+"_api/events")
	write := func(ops ...map[string]any) (int, map[string]any) {
		b, _ := json.Marshal(map[string]any{"ops": ops})
		return post(t, page+"write", "application/json", b)
	}
	if code, out := write(map[string]any{"op": "set", "path": "votes/" + bid, "data": map[string]any{"pick": "red", "n": 2}}); code != 200 {
		t.Fatalf("own vote: %d %v", code, out)
	}
	if ev := events.next("db"); str(ev, "path") != "votes/"+bid || ev["version"] != float64(1) {
		t.Fatalf("event: %v", ev)
	}
	if code, _ := write(map[string]any{"op": "set", "path": "votes/" + aid, "data": map[string]any{"pick": "blue"}}); code != 403 {
		t.Fatalf("someone else's vote: %d", code)
	}
	if code, _ := write(map[string]any{"op": "set", "path": "data/users/" + bid + "/n1", "data": map[string]any{"text": "secret"}}); code != 200 {
		t.Fatalf("private note: %d", code)
	}
	events.next("db")

	// The MCP side: strict versions, queries, text edits, levels.
	if _, sc, isErr := mcpCall(t, m, "db_write", map[string]any{"id": id, "ops": []map[string]any{
		{"op": "set", "path": "votes/" + aid, "data": map[string]any{"pick": "blue", "n": 5}},
		{"op": "set", "path": "data/users/" + aid + "/draft", "data": map[string]any{"text": "mine"}},
	}}); isErr {
		t.Fatalf("owner writes: %v", sc)
	}
	if ev := events.next("db"); str(ev, "path") != "votes/"+aid {
		t.Fatalf("bob sees the vote, not alice's private draft: %v", ev)
	}
	blocks, _, isErr := mcpCall(t, m, "db_write", map[string]any{"id": id, "ops": []map[string]any{{"op": "merge", "path": "votes/" + bid, "data": map[string]any{"n": 3}}}})
	if !isErr || !strings.Contains(str(blocks[0], "text"), "if_version") {
		t.Fatalf("an existing document needs if_version: %v", blocks)
	}
	if _, _, isErr := mcpCall(t, m, "db_write", map[string]any{"id": id, "ops": []map[string]any{{"op": "merge", "path": "votes/" + bid, "data": map[string]any{"n": 3}, "if_version": 1}}}); isErr {
		t.Fatal("merge with if_version")
	}
	if _, _, isErr := mcpCall(t, m, "db_write", map[string]any{"id": id, "as_level": "viewer", "ops": []map[string]any{{"op": "delete", "path": "votes/" + bid, "if_version": 2}}}); !isErr {
		t.Fatal("as a viewer, alice cannot delete bob's vote")
	}
	_, sc, _ = mcpCall(t, m, "db_query", map[string]any{"id": id, "collection": "votes", "where": []map[string]any{{"field": "n", "op": ">=", "value": 3}}, "order_by": "-n"})
	if docs := sc["docs"].([]any); len(docs) != 2 || str(docs[0].(map[string]any), "path") != "votes/"+aid {
		t.Fatalf("query: %v", sc)
	}
	_, sc, _ = mcpCall(t, m, "db_get", map[string]any{"id": id, "path": "votes/" + bid})
	if d := sc["doc"].(map[string]any)["data"].(map[string]any); d["pick"] != "red" || d["n"] != float64(3) {
		t.Fatalf("merged: %v", sc)
	}
	if _, sc, _ := mcpCall(t, m, "db_str_replace", map[string]any{"id": id, "path": "votes/" + aid, "field": "pick", "old_str": "blue", "new_str": "green"}); sc["version"] != float64(2) {
		t.Fatalf("str_replace: %v", sc)
	}
	if _, sc, _ := mcpCall(t, m, "db_get", map[string]any{"id": id, "path": "data/users/" + bid + "/n1"}); sc["exists"] != false {
		t.Fatalf("bob's notes are private, even from the owner: %v", sc)
	}
	if _, sc, _ := mcpCall(t, m, "db_usage", map[string]any{"id": id}); sc["documents"] != float64(4) {
		t.Fatalf("usage: %v", sc)
	}
	if _, sc, _ := mcpCall(t, m, "db_profiles", map[string]any{"id": id, "ids": []string{bid, "nobody"}}); len(sc["profiles"].(map[string]any)) != 1 {
		t.Fatalf("profiles: %v", sc)
	}

	// The page reads what the rules allow; the panel lists the same for its viewer.
	b, _ := json.Marshal(map[string]any{"collection": "votes", "where": map[string]any{"pick": "green"}})
	if code, out := post(t, page+"query", "application/json", b); code != 200 || len(out["docs"].([]any)) != 1 {
		t.Fatalf("page query: %d %v", code, out)
	}
	_, list, _ := alice.do("GET", "/api/artifacts/"+id+"/db", nil)
	for _, d := range list["docs"].([]any) {
		if strings.HasPrefix(str(d.(map[string]any), "path"), "data/users/"+bid) {
			t.Fatalf("panel shows bob's private data to alice: %v", d)
		}
	}
	if code, _, _ := newClient(t, base).do("GET", "/api/artifacts/"+id+"/db", nil); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}

	// Forks keep the rules.
	_, f, _ := alice.do("POST", "/api/artifacts/"+id+"/fork", map[string]any{})
	if _, sc, _ := mcpCall(t, m, "db_rules_get", map[string]any{"id": str(f, "id")}); sc["count"] != float64(2) {
		t.Fatalf("fork rules: %v", sc)
	}
	for {
		select {
		case ev := <-events.ch:
			if strings.Contains(ev[1], "data/users/"+aid) {
				t.Fatalf("bob got alice's private path: %v", ev)
			}
			continue
		case <-time.After(300 * time.Millisecond):
		}
		break
	}
}
