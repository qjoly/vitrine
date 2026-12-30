package server_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// modern sends one 2026-07-28 request; headers override the ones mirrored from the body.
func modern(t *testing.T, c *client, method string, params map[string]any, headers map[string]string) *http.Response {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	if params["_meta"] == nil {
		params["_meta"] = map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28",
			"io.modelcontextprotocol/clientInfo": map[string]any{"name": "codex"}, "io.modelcontextprotocol/clientCapabilities": map[string]any{}}
	}
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": method, "params": params})
	req, _ := http.NewRequestWithContext(t.Context(), "POST", c.base+"/mcp", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", method)
	if n, ok := params["name"].(string); ok {
		req.Header.Set("Mcp-Name", n)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func modernJSON(t *testing.T, c *client, method string, params map[string]any, headers map[string]string) (int, map[string]any) {
	t.Helper()
	res := modern(t, c, method, params, headers)
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %d %s", method, res.StatusCode, raw)
	}
	return res.StatusCode, out
}

func errCode(out map[string]any) int {
	e, _ := out["error"].(map[string]any)
	n, _ := e["code"].(float64)
	return int(n)
}

type eventStream struct {
	t  *testing.T
	ch chan map[string]any
	io.Closer
}

func subscribe(t *testing.T, c *client, params map[string]any) *eventStream {
	t.Helper()
	params["name"] = "comment.created"
	res := modern(t, c, "events/stream", params, nil)
	if ct := res.Header.Get("Content-Type"); res.StatusCode != 200 || ct != "text/event-stream" {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("subscribe: %d %s %s", res.StatusCode, ct, b)
	}
	s := &eventStream{t: t, ch: make(chan map[string]any, 32), Closer: res.Body}
	go func() {
		defer close(s.ch)
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var m map[string]any
				_ = json.Unmarshal([]byte(data), &m)
				s.ch <- m
			}
		}
	}()
	return s
}

// next returns the params of the next message, which must be of the given kind ("result" for the final frame).
func (s *eventStream) next(kind string) map[string]any {
	s.t.Helper()
	select {
	case m, ok := <-s.ch:
		if !ok {
			s.t.Fatalf("stream closed, want %s", kind)
		}
		p, _ := m["params"].(map[string]any)
		if kind == "result" {
			p, _ = m["result"].(map[string]any)
		} else if m["method"] != "notifications/events/"+kind {
			s.t.Fatalf("want %s, got %v", kind, m)
		}
		if meta, _ := p["_meta"].(map[string]any); meta["io.modelcontextprotocol/subscriptionId"] != float64(7) {
			s.t.Fatalf("%s without its subscription id: %v", kind, m)
		}
		return p
	case <-time.After(5 * time.Second):
		s.t.Fatalf("no %s", kind)
		return nil
	}
}

func (s *eventStream) quiet() {
	s.t.Helper()
	select {
	case m := <-s.ch:
		s.t.Fatalf("unexpected %v", m)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestMCPModern(t *testing.T) {
	base := setup(t)
	c := newClient(t, base)
	c.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	_, tok, _ := c.do("POST", "/api/tokens", map[string]any{"name": "ci"})
	m := &client{t: t, base: base, http: http.DefaultClient, token: str(tok, "secret")}

	code, out := modernJSON(t, m, "server/discover", nil, nil)
	res, _ := out["result"].(map[string]any)
	caps, _ := res["capabilities"].(map[string]any)
	ext, _ := caps["extensions"].(map[string]any)
	if code != 200 || res["resultType"] != "complete" || ext["io.modelcontextprotocol/events"] == nil || caps["tools"] == nil ||
		!strings.Contains(str(res, "instructions"), "comment.created") || res["ttlMs"] == nil {
		t.Fatalf("discover: %d %v", code, out)
	}
	if _, out = modernJSON(t, m, "events/list", nil, nil); !strings.Contains(string(must(json.Marshal(out))), `"name":"comment.created"`) {
		t.Fatalf("events/list: %v", out)
	}
	_, out = modernJSON(t, m, "tools/call", map[string]any{"name": "publish_artifact", "arguments": map[string]any{"title": "Doc", "content": "# Hi", "path": "index.md"}}, nil)
	if str(out, "result", "resultType") != "complete" || strings.Contains(string(must(json.Marshal(out))), "isError") {
		t.Fatalf("tools/call: %v", out)
	}
	_, list, _ := c.do("GET", "/api/artifacts?filter=mine", nil)
	id := str(list["items"].([]any)[0].(map[string]any), "id")
	if _, a, _ := c.do("GET", "/api/artifacts/"+id, nil); str(a, "version", "client") != "Codex" {
		t.Fatalf("the client comes from _meta: %v", a["version"])
	}

	meta := func(version string) map[string]any {
		return map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": version, "io.modelcontextprotocol/clientCapabilities": map[string]any{}}}
	}
	for name, x := range map[string]struct {
		method  string
		params  map[string]any
		headers map[string]string
		status  int
		code    int
	}{
		"method header":  {"tools/list", nil, map[string]string{"Mcp-Method": "tools/call"}, 400, -32020},
		"name header":    {"tools/call", map[string]any{"name": "whoami"}, map[string]string{"Mcp-Name": "guide"}, 400, -32020},
		"version header": {"tools/list", nil, map[string]string{"MCP-Protocol-Version": "2025-11-25"}, 400, -32020},
		"version":        {"tools/list", meta("2099-01-01"), map[string]string{"MCP-Protocol-Version": "2099-01-01"}, 400, -32022},
		"no meta":        {"tools/list", map[string]any{"_meta": map[string]any{}}, nil, 400, -32602},
		"method":         {"nope", nil, nil, 404, -32601},
		"event name":     {"events/stream", map[string]any{"name": "nope"}, nil, 200, -32023},
		"event args":     {"events/stream", map[string]any{"name": "comment.created"}, nil, 200, -32602},
		"event session":  {"events/stream", map[string]any{"name": "comment.created", "arguments": map[string]any{"id": "nope"}}, nil, 200, -32602},
		"event artifact": {"events/stream", map[string]any{"name": "comment.created", "arguments": map[string]any{"id": "nope", "session": "session-1"}}, nil, 200, -32024},
	} {
		if status, out := modernJSON(t, m, x.method, x.params, x.headers); status != x.status || errCode(out) != x.code {
			t.Errorf("%s: %d %v", name, status, out)
		}
	}
	if status, out := modernJSON(t, m, "tools/call", map[string]any{"name": "whoami"}, map[string]string{"Mcp-Name": "=?base64?d2hvYW1p?="}); status != 200 || out["result"] == nil {
		t.Errorf("encoded name: %d %v", status, out)
	}

	// Earlier revisions neither get events nor a version that has no initialize.
	_, out, _ = m.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2026-07-28"}})
	if str(out, "result", "protocolVersion") != "2025-11-25" {
		t.Errorf("initialize: %v", out)
	}
	if _, out, _ = m.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "events/list"}); errCode(out) != -32601 {
		t.Errorf("legacy events/list: %v", out)
	}
}

func TestMCPCommentEvents(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	alice, bob := newClient(t, base), newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	bob.do("POST", "/api/auth/signup", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "correct horse battery"})
	agent := func(c *client) (*client, string) {
		_, tok, _ := c.do("POST", "/api/tokens", map[string]any{"name": "ci"})
		return &client{t: t, base: base, http: http.DefaultClient, token: str(tok, "secret")}, str(tok, "token", "id")
	}
	ma, tokenID := agent(alice)
	mb, _ := agent(bob)
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Doc", "files": []map[string]string{{"path": "index.md", "content": "# Hi"}}})
	id := str(a, "id")
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "viewer"})
	comment := func(c *client, body, parent string) string {
		t.Helper()
		code, out, _ := c.do("POST", "/api/artifacts/"+id+"/comments", map[string]any{"body": body, "parent_id": parent})
		if code != 200 && code != 201 {
			t.Fatalf("comment: %d %v", code, out)
		}
		return str(out, "id")
	}
	args := map[string]any{"id": id, "session": "session-1"}

	comment(bob, "before", "")
	time.Sleep(5 * time.Millisecond)
	s := subscribe(t, ma, map[string]any{"arguments": args, "heartbeatMs": 1})
	if p := s.next("active"); p["heartbeatMs"] != float64(1000) || p["truncated"] != false || str(p, "cursor") == "" {
		t.Fatalf("active: %v", p)
	}
	thread := comment(bob, "Fix the  title", "")
	ev := s.next("event")
	if str(ev, "eventId") != thread || str(ev, "data", "session") != "session-1" || str(ev, "name") != "comment.created" || str(ev, "data", "thread_id") != thread ||
		str(ev, "data", "author") != "Bob" || str(ev, "data", "agent") != "" || str(ev, "data", "excerpt") != "Fix the title" || !strings.Contains(str(ev, "data", "url"), "/a/"+id) {
		t.Fatalf("event: %v", ev)
	}
	// Alice's own comments count: she is the one the agent works for.
	reply := comment(alice, "Yes, please", thread)
	if ev = s.next("event"); str(ev, "eventId") != reply || str(ev, "data", "thread_id") != thread {
		t.Fatalf("reply: %v", ev)
	}

	// Another session of the same user, and someone else's agent, are news.
	agentReply := func(m *client, session string) {
		t.Helper()
		in := map[string]any{"id": id, "body": "Fixed", "parent_id": thread}
		if session != "" {
			in["session"] = session
		}
		p := map[string]any{"name": "reply_comment", "arguments": in}
		if _, out := modernJSON(t, m, "tools/call", p, nil); out["result"] == nil || strings.Contains(string(must(json.Marshal(out))), "isError") {
			t.Fatalf("reply_comment: %v", out)
		}
	}
	agentReply(ma, "session-2")
	if ev = s.next("event"); str(ev, "data", "agent") != "Codex" || str(ev, "data", "author") != "Alice" {
		t.Fatalf("other session: %v", ev)
	}
	// REST agents are told apart from people too.
	comment(ma, "Fixed", thread)
	if ev = s.next("event"); str(ev, "data", "agent") != "API client" {
		t.Fatalf("REST agent: %v", ev)
	}
	agentReply(mb, "")
	if ev = s.next("event"); str(ev, "data", "author") != "Bob" {
		t.Fatalf("other agent without a session: %v", ev)
	}
	agentReply(mb, "session-1")
	if ev = s.next("event"); str(ev, "data", "author") != "Bob" {
		t.Fatalf("other agent: %v", ev)
	}
	cursor := str(ev, "cursor")

	// The session's own replies, those that may be, and edits are not.
	agentReply(ma, "session-1")
	agentReply(ma, "")
	bob.do("PATCH", "/api/comments/"+thread, map[string]any{"body": "Fix the title!"})
	s.quiet()
	s.next("heartbeat")
	s.Close()

	// What was missed comes back from the cursor, once.
	missed := comment(bob, "Still there?", "")
	s = subscribe(t, ma, map[string]any{"arguments": args, "cursor": cursor})
	s.next("active")
	if ev = s.next("event"); str(ev, "eventId") != missed {
		t.Fatalf("replay: %v", ev)
	}
	s.quiet()
	s.Close()

	s = subscribe(t, ma, map[string]any{"arguments": args, "cursor": cursor, "maxAgeMs": 0})
	if p := s.next("active"); p["truncated"] != true {
		t.Fatalf("maxAgeMs: %v", p)
	}
	s.quiet()
	s.Close()
	s = subscribe(t, ma, map[string]any{"arguments": args, "cursor": "garbage"})
	if p := s.next("active"); p["truncated"] != true {
		t.Fatalf("bad cursor: %v", p)
	}

	// A revoked token closes the stream, a lost access ends the subscription.
	alice.do("DELETE", "/api/tokens/"+tokenID, nil)
	comment(bob, "Unseen", "")
	s.next("result")

	s = subscribe(t, mb, map[string]any{"arguments": args})
	s.next("active")
	alice.do("DELETE", "/api/artifacts/"+id+"/shares/user/bob@example.com", nil)
	comment(alice, "Between us", "")
	if e := s.next("terminated"); e["error"].(map[string]any)["code"] != float64(-32024) {
		t.Fatalf("terminated: %v", e)
	}
	s.next("result")
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
