package server_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/qjoly/vitrine/internal/ai"
)

type fakeAI struct {
	mu   sync.Mutex
	reqs []ai.Request
	next func(ai.Request) *ai.Result
}

func (f *fakeAI) Sample(_ context.Context, r ai.Request) (*ai.Result, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, r)
	f.mu.Unlock()
	res := f.next(r)
	if r.OnText != nil {
		for _, w := range strings.SplitAfter(res.Text, " ") {
			r.OnText(w)
		}
	}
	return res, nil
}

func (f *fakeAI) last() ai.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reqs[len(f.reqs)-1]
}

func TestRuntimeSample(t *testing.T) {
	t.Setenv("VITRINE_AI_MODEL", "model-default")
	t.Setenv("VITRINE_AI_MODEL_QUICK", "model-quick")
	fake := &fakeAI{next: func(ai.Request) *ai.Result { return &ai.Result{Text: "hello there"} }}
	base := setupAI(t, fake)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "AI", "files": []map[string]string{{"path": "index.html", "content": "<p>x</p>"}}})
	_, vt, _ := alice.do("POST", "/api/artifacts/"+str(a, "id")+"/view-token", nil)
	view := str(vt, "url")
	endpoint := view + "_api/ai"

	res, _ := alice.http.Get(view)
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(page), `"maxImages":5`) {
		t.Fatal("the page must receive sample limits")
	}

	// Tiers map to operator models; unknown tiers fall back to the default.
	if code, out, _ := alice.do("POST", endpoint, map[string]any{"prompt": "hi", "model_tier": "quick"}); code != 200 || out["text"] != "hello there" || out["truncated"] != false {
		t.Fatalf("sample: %d %v", code, out)
	}
	if m := fake.last().Model; m != "model-quick" {
		t.Fatalf("quick tier used %q", m)
	}
	alice.do("POST", endpoint, map[string]any{"prompt": "hi", "model_tier": "claude-fable-5-2"})
	if m := fake.last().Model; m != "model-default" {
		t.Fatalf("page-chosen model must be ignored, got %q", m)
	}

	for name, body := range map[string]map[string]any{
		"assistant last": {"messages": []map[string]string{{"role": "user", "content": "a"}, {"role": "assistant", "content": "b"}}},
		"bad image":      {"prompt": "x", "images": []map[string]string{{"media_type": "image/svg+xml", "data": "PHN2Zz4="}}},
		"too many":       {"prompt": "x", "images": make([]map[string]string, 6)},
		"bad tool":       {"prompt": "x", "tools": []map[string]any{{"name": "no spaces"}}},
		"forged turn":    {"prompt": "x", "turns": []map[string]any{{"turn": "e30.AAAA", "results": []map[string]string{{"id": "t1", "content": "1"}}}}},
	} {
		if code, out, _ := alice.do("POST", endpoint, body); code != 400 {
			t.Errorf("%s: want 400, got %d %v", name, code, out)
		}
	}

	// Streaming with an image: text deltas, then done.
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG fake"))
	b, _ := json.Marshal(map[string]any{"messages": []map[string]any{{"role": "user", "content": []map[string]string{{"type": "text", "text": "what is this?"}}}},
		"images": []map[string]string{{"media_type": "image/png", "data": png}}, "stream": true})
	req, _ := http.NewRequest("POST", endpoint, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	sse, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.Header.Get("Content-Type") != "text/event-stream" || strings.Count(string(sse), "event: text\n") != 2 || !strings.Contains(string(sse), "event: done\ndata: {\"text\":\"hello there\"") {
		t.Fatalf("stream: %s", sse)
	}
	if m := fake.last().Messages; m[0].Content != "what is this?" || len(m[0].Images) != 1 || m[0].Images[0].Data != png {
		t.Fatalf("image not forwarded: %+v", m)
	}

	// Tool loop: the server hands out a sealed turn, the page answers it.
	fake.next = func(r ai.Request) *ai.Result {
		if len(r.Messages) == 1 {
			return &ai.Result{ToolCalls: []ai.ToolCall{{ID: "t1", Name: "add", Input: json.RawMessage(`{"a":1}`)}}, Raw: json.RawMessage(`{"native":true}`)}
		}
		return &ai.Result{Text: "2"}
	}
	tools := []map[string]any{{"name": "add", "description": "Adds", "input_schema": map[string]any{"type": "object"}}}
	code, out, _ := alice.do("POST", endpoint, map[string]any{"prompt": "1+1", "tools": tools})
	calls, _ := out["tool_calls"].([]any)
	turn := str(out, "turn")
	if code != 200 || len(calls) != 1 || turn == "" || len(fake.last().Tools) != 1 {
		t.Fatalf("tool call: %d %v", code, out)
	}
	if code, out, _ := alice.do("POST", endpoint, map[string]any{"prompt": "1+1", "tools": tools,
		"turns": []map[string]any{{"turn": turn, "results": []map[string]string{{"id": "t9", "content": "2"}}}}}); code != 400 {
		t.Fatalf("unknown tool call id: %d %v", code, out)
	}
	code, out, _ = alice.do("POST", endpoint, map[string]any{"prompt": "1+1", "tools": tools,
		"turns": []map[string]any{{"turn": turn, "results": []map[string]string{{"id": "t1", "content": "2"}}}}})
	m := fake.last().Messages
	if code != 200 || out["text"] != "2" || len(m) != 3 || string(m[1].Raw) != `{"native":true}` || m[2].Results[0].Content != "2" {
		t.Fatalf("tool result: %d %v %+v", code, out, m)
	}
}
