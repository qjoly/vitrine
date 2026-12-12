package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qjoly/vitrine/internal/config"
)

// fakeProvider replies with a canned SSE body and keeps the last request body.
func fakeProvider(t *testing.T, sse string) (*httptest.Server, *map[string]any) {
	var got map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = nil
		_ = json.Unmarshal(b, &got)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sse)
	}))
	t.Cleanup(ts.Close)
	return ts, &got
}

func anthropicEvents(events ...string) string {
	var b strings.Builder
	for _, e := range events {
		var v struct{ Type string }
		_ = json.Unmarshal([]byte(e), &v)
		fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", v.Type, e)
	}
	return b.String()
}

func TestAnthropicSample(t *testing.T) {
	ts, got := fakeProvider(t, anthropicEvents(
		`{"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Let me "}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"add."}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"tu1","name":"add","input":{}}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"a\":1}"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}`,
		`{"type":"message_stop"}`,
	))
	c := New(config.AI{Provider: "anthropic", APIKey: "k", BaseURL: ts.URL, Model: "claude-opus-5-5"})
	var streamed strings.Builder
	res, err := c.Sample(context.Background(), Request{
		Model: "claude-haiku-5-5", MaxTokens: 100,
		Messages: []Message{{Role: "user", Content: "look", Images: []Image{{MediaType: "image/png", Data: "AAAA"}}}},
		Tools:    []Tool{{Name: "add", Description: "Adds", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "number"}}, "required": []any{"a"}}}},
		OnText:   func(d string) { streamed.WriteString(d) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if streamed.String() != "Let me add." || res.Text != "Let me add." || len(res.ToolCalls) != 1 || string(res.ToolCalls[0].Input) != `{"a":1}` {
		t.Fatalf("result: %q %+v", streamed.String(), res)
	}
	req := *got
	if req["model"] != "claude-haiku-5-5" || req["stream"] != true {
		t.Fatalf("request: %v", req)
	}
	content := req["messages"].([]any)[0].(map[string]any)["content"].([]any)
	if content[0].(map[string]any)["type"] != "image" || content[1].(map[string]any)["text"] != "look" {
		t.Fatalf("user content: %v", content)
	}
	tool := req["tools"].([]any)[0].(map[string]any)
	if tool["name"] != "add" || tool["input_schema"].(map[string]any)["required"].([]any)[0] != "a" {
		t.Fatalf("tool: %v", tool)
	}

	// The assistant turn is replayed as returned, followed by the tool result.
	_, err = c.Sample(context.Background(), Request{MaxTokens: 100, Messages: []Message{
		{Role: "user", Content: "look"}, {Role: "assistant", Raw: res.Raw}, {Role: "user", Results: []ToolResult{{ID: "tu1", Content: "2"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	msgs := (*got)["messages"].([]any)
	asst := msgs[1].(map[string]any)
	if asst["role"] != "assistant" || asst["content"].([]any)[1].(map[string]any)["id"] != "tu1" {
		t.Fatalf("replayed turn: %v", asst)
	}
	result := msgs[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if result["type"] != "tool_result" || result["tool_use_id"] != "tu1" || len(msgs[2].(map[string]any)["content"].([]any)) != 1 {
		t.Fatalf("tool result: %v", msgs[2])
	}
	if (*got)["model"] != "claude-opus-5-5" {
		t.Fatalf("default model: %v", (*got)["model"])
	}
}

func TestOpenAISample(t *testing.T) {
	ts, got := fakeProvider(t, `data: {"choices":[{"delta":{"content":"Hi "}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"add","arguments":"{\"a\""}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":":1}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`)
	c := New(config.AI{Provider: "openai", APIKey: "k", BaseURL: ts.URL, Model: "gpt"})
	var streamed strings.Builder
	res, err := c.Sample(context.Background(), Request{System: "sys", MaxTokens: 10,
		Messages: []Message{{Role: "user", Content: "look", Images: []Image{{MediaType: "image/png", Data: "AAAA"}}}},
		Tools:    []Tool{{Name: "add"}}, OnText: func(d string) { streamed.WriteString(d) }})
	if err != nil {
		t.Fatal(err)
	}
	if streamed.String() != "Hi " || len(res.ToolCalls) != 1 || string(res.ToolCalls[0].Input) != `{"a":1}` || res.Truncated {
		t.Fatalf("result: %+v", res)
	}
	msgs := (*got)["messages"].([]any)
	parts := msgs[1].(map[string]any)["content"].([]any)
	if msgs[0].(map[string]any)["role"] != "system" || parts[1].(map[string]any)["image_url"].(map[string]any)["url"] != "data:image/png;base64,AAAA" {
		t.Fatalf("messages: %v", msgs)
	}

	_, _ = c.Sample(context.Background(), Request{MaxTokens: 10, Messages: []Message{
		{Role: "user", Content: "look"}, {Role: "assistant", Raw: res.Raw}, {Role: "user", Results: []ToolResult{{ID: "c1", Content: "2"}}},
	}})
	msgs = (*got)["messages"].([]any)
	call := msgs[1].(map[string]any)["tool_calls"].([]any)[0].(map[string]any)
	if len(msgs) != 3 || call["id"] != "c1" || call["index"] != nil || msgs[2].(map[string]any)["role"] != "tool" {
		t.Fatalf("replay: %v", msgs)
	}
}
