package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/qjoly/vitrine/internal/ai"
	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/store"
)

const (
	aiMaxText       = 1 << 20 // prompt, system and tool results together
	aiMaxImages     = 5
	aiMaxImageBytes = 5 << 20
	aiMaxTools      = 32
	aiMaxTurns      = 10 // tool round trips per sample call
	aiTurnTTL       = time.Hour
)

var (
	aiToolName    = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	aiImageTypes  = []string{"image/jpeg", "image/png", "image/gif", "image/webp"}
	aiModelTiers  = []string{"quick", "default", "complex"}
	aiBodyLimit   = int64(4<<20 + aiMaxImages*(aiMaxImageBytes/3*4+8))
	errAIRequired = app.BadRequest("prompt or messages is required")
)

// aiLimits is what sample.limits() reports, or false when the viewer cannot use AI.
func (s *Server) aiLimits(u *store.User) any {
	if s.ai == nil || u == nil {
		return false
	}
	return map[string]any{
		"images": s.cfg.AI.Images, "maxImages": aiMaxImages, "maxImageBytes": aiMaxImageBytes,
		"tools": true, "stream": true, "modelTiers": aiModelTiers,
	}
}

// aiTurn is an assistant tool-use turn handed to the page and replayed with its results.
// It is sealed so a page cannot inject provider-native content.
type aiTurn struct {
	U   string          `json:"u"`
	A   string          `json:"a"`
	Exp int64           `json:"e"`
	IDs []string        `json:"i"`
	Raw json.RawMessage `json:"r"`
}

type aiInput struct {
	Prompt   string `json:"prompt"`
	Messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"messages"`
	System    string `json:"system"`
	MaxTokens int    `json:"max_tokens"`
	ModelTier string `json:"model_tier"`
	Images    []struct {
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"images"`
	Tools []struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		InputSchema map[string]any `json:"input_schema"`
	} `json:"tools"`
	Turns []struct {
		Turn    string `json:"turn"`
		Results []struct {
			ID      string `json:"id"`
			Content string `json:"content"`
			IsError bool   `json:"is_error"`
		} `json:"results"`
	} `json:"turns"`
	Stream bool `json:"stream"`
}

func (s *Server) runtimeAI(w http.ResponseWriter, r *http.Request, c *app.ViewClaims, u *store.User) {
	if s.ai == nil {
		writeErr(w, &app.Error{Status: 501, Code: "not_configured", Message: "AI is not configured on this instance"})
		return
	}
	if u == nil {
		writeErr(w, app.Unauthorized())
		return
	}
	if !s.aiLimit.Allow(u.ID) {
		writeErr(w, &app.Error{Status: 429, Code: "rate_limited", Message: "too many AI requests, slow down"})
		return
	}
	var in aiInput
	if err := readJSON(r, &in, aiBodyLimit); err != nil {
		writeErr(w, err)
		return
	}
	req, err := s.aiRequest(&in, c, u)
	if err != nil {
		writeErr(w, err)
		return
	}

	if !in.Stream {
		res, err := s.ai.Sample(r.Context(), req)
		if err != nil {
			writeErr(w, s.aiError(err, c))
			return
		}
		s.svc.Audit(r.Context(), &app.Actor{User: u}, "ai.complete", "artifact", c.A, "", nil)
		writeJSON(w, 200, s.aiOutput(res, c, u))
		return
	}

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	send := func(event string, v any) {
		b, _ := json.Marshal(v)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		_ = rc.Flush()
	}
	req.OnText = func(d string) { send("text", map[string]string{"delta": d}) }
	res, err := s.ai.Sample(r.Context(), req)
	if err != nil {
		var e *app.Error
		errors.As(s.aiError(err, c), &e)
		send("error", map[string]string{"code": e.Code, "message": e.Message})
		return
	}
	s.svc.Audit(r.Context(), &app.Actor{User: u}, "ai.complete", "artifact", c.A, "", nil)
	send("done", s.aiOutput(res, c, u))
}

func (s *Server) aiError(err error, c *app.ViewClaims) error {
	if errors.Is(err, context.Canceled) {
		return &app.Error{Status: 499, Code: "aborted", Message: "the request was canceled"}
	}
	s.log.Warn("ai", "err", err, "artifact", c.A)
	msg := "the AI request failed"
	if errors.Is(err, ai.ErrRefused) {
		msg = err.Error()
	}
	return &app.Error{Status: 502, Code: "ai_error", Message: msg}
}

func (s *Server) aiOutput(res *ai.Result, c *app.ViewClaims, u *store.User) map[string]any {
	out := map[string]any{"text": res.Text, "truncated": res.Truncated}
	if len(res.ToolCalls) > 0 {
		ids := make([]string, len(res.ToolCalls))
		for i, tc := range res.ToolCalls {
			ids[i] = tc.ID
		}
		out["tool_calls"] = res.ToolCalls
		out["turn"] = s.sealAs("ai-turn:", aiTurn{U: u.ID, A: c.A, Exp: time.Now().Add(aiTurnTTL).Unix(), IDs: ids, Raw: res.Raw})
	}
	return out
}

func (s *Server) aiRequest(in *aiInput, c *app.ViewClaims, u *store.User) (ai.Request, error) {
	size := len(in.System) + len(in.Prompt)
	var msgs []ai.Message
	for _, m := range in.Messages {
		if m.Role != "user" && m.Role != "assistant" {
			return ai.Request{}, app.BadRequest("message role must be user or assistant")
		}
		text, ok := messageText(m.Content)
		if !ok {
			return ai.Request{}, app.BadRequest("message content must be a string or text blocks")
		}
		size += len(text)
		msgs = append(msgs, ai.Message{Role: m.Role, Content: text})
	}
	if in.Prompt != "" {
		msgs = append(msgs, ai.Message{Role: "user", Content: in.Prompt})
	}
	if len(msgs) == 0 {
		return ai.Request{}, errAIRequired
	}
	last := &msgs[len(msgs)-1]
	if last.Role != "user" {
		return ai.Request{}, app.BadRequest("the last message must come from the user")
	}

	if len(in.Images) > 0 && !s.cfg.AI.Images {
		return ai.Request{}, &app.Error{Status: 400, Code: "images_unsupported", Message: "image inputs are not enabled on this instance"}
	}
	if len(in.Images) > aiMaxImages {
		return ai.Request{}, app.BadRequest("at most %d images", aiMaxImages)
	}
	for _, img := range in.Images {
		if !slices.Contains(aiImageTypes, img.MediaType) {
			return ai.Request{}, app.BadRequest("images must be JPEG, PNG, GIF or WebP")
		}
		raw, err := base64.StdEncoding.DecodeString(img.Data)
		if err != nil {
			return ai.Request{}, app.BadRequest("image data must be base64")
		}
		if len(raw) > aiMaxImageBytes {
			return ai.Request{}, app.BadRequest("images must be at most %d MB each", aiMaxImageBytes>>20)
		}
		last.Images = append(last.Images, ai.Image{MediaType: img.MediaType, Data: img.Data})
	}

	if len(in.Tools) > aiMaxTools {
		return ai.Request{}, app.BadRequest("at most %d tools", aiMaxTools)
	}
	var tools []ai.Tool
	for _, t := range in.Tools {
		if !aiToolName.MatchString(t.Name) {
			return ai.Request{}, app.BadRequest("tool names must match %s", aiToolName)
		}
		if typ, ok := t.InputSchema["type"]; ok && typ != "object" {
			return ai.Request{}, app.BadRequest("tool %s: inputSchema must be an object schema", t.Name)
		}
		size += len(t.Description)
		tools = append(tools, ai.Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema})
	}

	if len(in.Turns) > aiMaxTurns {
		return ai.Request{}, &app.Error{Status: 400, Code: "too_many_turns", Message: fmt.Sprintf("at most %d tool round trips", aiMaxTurns)}
	}
	for _, t := range in.Turns {
		var turn aiTurn
		if !s.unsealAs("ai-turn:", t.Turn, &turn) || turn.U != u.ID || turn.A != c.A || turn.Exp < time.Now().Unix() {
			return ai.Request{}, app.BadRequest("invalid or expired tool turn")
		}
		results := make([]ai.ToolResult, 0, len(t.Results))
		for _, r := range t.Results {
			if !slices.Contains(turn.IDs, r.ID) {
				return ai.Request{}, app.BadRequest("unknown tool call %q", r.ID)
			}
			size += len(r.Content)
			results = append(results, ai.ToolResult{ID: r.ID, Content: r.Content, IsError: r.IsError})
		}
		if len(results) != len(turn.IDs) {
			return ai.Request{}, app.BadRequest("every tool call needs a result")
		}
		msgs = append(msgs, ai.Message{Role: "assistant", Raw: turn.Raw}, ai.Message{Role: "user", Results: results})
	}
	if size > aiMaxText {
		return ai.Request{}, app.BadRequest("the prompt is too large (max %d KB)", aiMaxText>>10)
	}

	if in.MaxTokens <= 0 || in.MaxTokens > 16000 {
		in.MaxTokens = 4096
	}
	return ai.Request{Model: s.cfg.AI.ModelFor(in.ModelTier), System: in.System, Messages: msgs, MaxTokens: in.MaxTokens, Tools: tools}, nil
}

// messageText accepts a string or Claude-style text blocks.
func messageText(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, true
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return "", false
	}
	for _, b := range blocks {
		if b.Type != "text" {
			return "", false
		}
		s += b.Text
	}
	return s, true
}
