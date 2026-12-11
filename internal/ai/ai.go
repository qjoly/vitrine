// Package ai proxies model calls for artifacts (vitrine.sample, vitrine.ai, window.claude).
// Anthropic goes through the official SDK; "openai" targets OpenAI-compatible gateways.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/qjoly/vitrine/internal/config"
)

type Image struct {
	MediaType string // image/jpeg | image/png | image/gif | image/webp
	Data      string // base64
}

type Tool struct {
	Name        string
	Description string
	InputSchema map[string]any
}

type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type ToolResult struct {
	ID      string
	Content string
	IsError bool
}

type Message struct {
	Role    string // user | assistant
	Content string
	Images  []Image
	// Results answers the tool calls of the previous assistant turn.
	Results []ToolResult
	// Raw is a provider-native assistant turn returned by Sample; it must come from this server.
	Raw json.RawMessage
}

type Request struct {
	Model     string // empty: the configured default
	System    string
	Messages  []Message
	MaxTokens int
	Tools     []Tool
	OnText    func(delta string) // streamed text, when set
}

type Result struct {
	Text      string
	Truncated bool
	ToolCalls []ToolCall
	// Raw is the assistant turn to replay with the tool results.
	Raw json.RawMessage
}

type Client interface {
	Sample(ctx context.Context, r Request) (*Result, error)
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
		return &openAIClient{base: cfg.BaseURL, key: cfg.APIKey, model: cfg.Model, http: &http.Client{Timeout: 5 * time.Minute}}
	}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
