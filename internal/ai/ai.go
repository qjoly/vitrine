// Package ai proxies completions for artifacts (vitrine.ai / window.claude.complete).
// Anthropic goes through the official SDK; "openai" targets OpenAI-compatible gateways.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/qjoly/vitrine/internal/config"
)

type Message struct {
	Role    string `json:"role"` // user | assistant
	Content string `json:"content"`
}

type Request struct {
	System    string
	Messages  []Message
	MaxTokens int
}

type Client interface {
	Complete(ctx context.Context, r Request) (string, error)
}

var ErrRefused = errors.New("the model declined this request")

func New(cfg config.AI) Client {
	switch {
	case !cfg.Enabled():
		return nil
	case cfg.Provider == "anthropic":
		opts := []option.RequestOption{option.WithAPIKey(cfg.APIKey)}
		if cfg.BaseURL != "" {
			opts = append(opts, option.WithBaseURL(cfg.BaseURL))
		}
		return &anthropicClient{c: anthropic.NewClient(opts...), model: cfg.Model, effort: cfg.Effort}
	default:
		return &openAIClient{base: cfg.BaseURL, key: cfg.APIKey, model: cfg.Model, http: &http.Client{Timeout: 120 * time.Second}}
	}
}

type anthropicClient struct {
	c      anthropic.Client
	model  string
	effort string
}

// Models with server-side refusal fallbacks.
var fallbackModels = map[string]bool{
	"claude-fable-5-2": true, "claude-fable-5-1": true, "claude-opus-5-5": true, "claude-opus-5": true, "claude-sonnet-5-5": true,
}

func (a *anthropicClient) Complete(ctx context.Context, r Request) (string, error) {
	msgs := make([]anthropic.BetaMessageParam, 0, len(r.Messages))
	for _, m := range r.Messages {
		if m.Role == "assistant" {
			msgs = append(msgs, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{
				Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(m.Content)}}})
			continue
		}
		msgs = append(msgs, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(m.Content)))
	}
	p := anthropic.BetaMessageNewParams{Model: anthropic.Model(a.model), MaxTokens: int64(r.MaxTokens), Messages: msgs}
	if r.System != "" {
		p.System = []anthropic.BetaTextBlockParam{{Text: r.System}}
	}
	if a.effort != "" && a.effort != "none" {
		p.OutputConfig = anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffort(a.effort)}
	}
	if fallbackModels[a.model] {
		p.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
		p.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	}
	resp, err := a.c.Beta.Messages.New(ctx, p)
	if err != nil {
		return "", err
	}
	if resp.StopReason == anthropic.BetaStopReasonRefusal {
		return "", ErrRefused
	}
	var out strings.Builder
	for _, b := range resp.Content {
		if t, ok := b.AsAny().(anthropic.BetaTextBlock); ok {
			out.WriteString(t.Text)
		}
	}
	return out.String(), nil
}

type openAIClient struct {
	base, key, model string
	http             *http.Client
}

func (o *openAIClient) Complete(ctx context.Context, r Request) (string, error) {
	msgs := []Message{}
	if r.System != "" {
		msgs = append(msgs, Message{Role: "system", Content: r.System})
	}
	msgs = append(msgs, r.Messages...)
	body, _ := json.Marshal(map[string]any{"model": o.model, "messages": msgs, "max_tokens": r.MaxTokens})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+o.key)
	resp, err := o.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("provider returned %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return "", errors.New("unexpected provider response")
	}
	return out.Choices[0].Message.Content, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Limiter is a per-key sliding window rate limiter.
type Limiter struct {
	mu     sync.Mutex
	per    int
	window time.Duration
	hits   map[string][]time.Time
	swept  time.Time
}

func NewLimiter(per int, window time.Duration) *Limiter {
	return &Limiter{per: per, window: window, hits: map[string][]time.Time{}}
}

// Allow records a hit for key and reports whether it is within the limit.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	h := l.recent(key, now)
	if len(h) >= l.per {
		return false
	}
	l.hits[key] = append(h, now)
	return true
}

// Exceeded reports whether key is over the limit, without recording a hit.
func (l *Limiter) Exceeded(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(key, time.Now())) >= l.per
}

func (l *Limiter) recent(key string, now time.Time) []time.Time {
	if now.Sub(l.swept) > l.window {
		// Forget idle keys so spoofed or one-off keys cannot grow the map forever.
		for k, h := range l.hits {
			if len(h) == 0 || now.Sub(h[len(h)-1]) >= l.window {
				delete(l.hits, k)
			}
		}
		l.swept = now
	}
	h := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			h = append(h, t)
		}
	}
	if len(h) == 0 {
		delete(l.hits, key)
		return nil
	}
	l.hits[key] = h
	return h
}
