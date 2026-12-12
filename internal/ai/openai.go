package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

type openAIClient struct {
	base, key, model string
	http             *http.Client
}

type oaToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func (o *openAIClient) Sample(ctx context.Context, r Request) (*Result, error) {
	model := r.Model
	if model == "" {
		model = o.model
	}
	body := map[string]any{"model": model, "messages": openAIMessages(r), "max_tokens": r.MaxTokens, "stream": true}
	if len(r.Tools) > 0 {
		tools := make([]map[string]any, 0, len(r.Tools))
		for _, t := range r.Tools {
			schema := t.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			tools = append(tools, map[string]any{"type": "function", "function": map[string]any{
				"name": t.Name, "description": t.Description, "parameters": schema}})
		}
		body["tools"] = tools
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.base+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+o.key)
	resp, err := o.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return nil, fmt.Errorf("provider returned %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}

	var text strings.Builder
	calls := map[int]*oaToolCall{}
	finish := ""
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content   string       `json:"content"`
					ToolCalls []oaToolCall `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(line), &chunk) != nil || len(chunk.Choices) == 0 {
			continue
		}
		c := chunk.Choices[0]
		if c.Delta.Content != "" {
			text.WriteString(c.Delta.Content)
			if r.OnText != nil {
				r.OnText(c.Delta.Content)
			}
		}
		for _, tc := range c.Delta.ToolCalls {
			cur := calls[tc.Index]
			if cur == nil {
				cur = &oaToolCall{Index: tc.Index}
				calls[tc.Index] = cur
			}
			if tc.ID != "" {
				cur.ID = tc.ID
			}
			if tc.Function.Name != "" {
				cur.Function.Name = tc.Function.Name
			}
			cur.Function.Arguments += tc.Function.Arguments
		}
		if c.FinishReason != "" {
			finish = c.FinishReason
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if finish == "" && text.Len() == 0 && len(calls) == 0 {
		return nil, errors.New("unexpected provider response")
	}
	if finish == "content_filter" {
		return nil, ErrRefused
	}
	res := &Result{Text: text.String(), Truncated: finish == "length"}
	if len(calls) > 0 {
		list := make([]*oaToolCall, 0, len(calls))
		for _, c := range calls {
			list = append(list, c)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Index < list[j].Index })
		replay := make([]map[string]any, 0, len(list))
		for _, c := range list {
			replay = append(replay, map[string]any{"id": c.ID, "type": "function",
				"function": map[string]string{"name": c.Function.Name, "arguments": c.Function.Arguments}})
			in := json.RawMessage(c.Function.Arguments)
			if !json.Valid(in) {
				in = json.RawMessage("{}")
			}
			res.ToolCalls = append(res.ToolCalls, ToolCall{ID: c.ID, Name: c.Function.Name, Input: in})
		}
		turn := map[string]any{"role": "assistant", "tool_calls": replay}
		if res.Text != "" {
			turn["content"] = res.Text
		}
		res.Raw, _ = json.Marshal(turn)
	}
	return res, nil
}

func openAIMessages(r Request) []any {
	var out []any
	if r.System != "" {
		out = append(out, map[string]any{"role": "system", "content": r.System})
	}
	for _, m := range r.Messages {
		if m.Role == "assistant" {
			if len(m.Raw) > 0 {
				out = append(out, m.Raw)
			} else {
				out = append(out, map[string]any{"role": "assistant", "content": m.Content})
			}
			continue
		}
		for _, tr := range m.Results {
			content := tr.Content
			if tr.IsError {
				content = "Error: " + content
			}
			out = append(out, map[string]any{"role": "tool", "tool_call_id": tr.ID, "content": content})
		}
		if len(m.Images) == 0 {
			if m.Content != "" || len(m.Results) == 0 {
				out = append(out, map[string]any{"role": "user", "content": m.Content})
			}
			continue
		}
		parts := []any{}
		if m.Content != "" {
			parts = append(parts, map[string]any{"type": "text", "text": m.Content})
		}
		for _, img := range m.Images {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + img.MediaType + ";base64," + img.Data}})
		}
		out = append(out, map[string]any{"role": "user", "content": parts})
	}
	return out
}
