package ai

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"
)

type anthropicClient struct {
	c      anthropic.Client
	model  string
	effort string
}

// Models with server-side refusal fallbacks.
var fallbackModels = map[string]bool{
	"claude-fable-5-2": true, "claude-fable-5-1": true, "claude-opus-5-5": true, "claude-opus-5": true, "claude-sonnet-5-5": true,
}

func (a *anthropicClient) Sample(ctx context.Context, r Request) (*Result, error) {
	model := r.Model
	if model == "" {
		model = a.model
	}
	p := anthropic.BetaMessageNewParams{Model: anthropic.Model(model), MaxTokens: int64(r.MaxTokens), Messages: anthropicMessages(r.Messages)}
	if r.System != "" {
		p.System = []anthropic.BetaTextBlockParam{{Text: r.System}}
	}
	if a.effort != "" && a.effort != "none" {
		p.OutputConfig = anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffort(a.effort)}
	}
	if fallbackModels[model] {
		p.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
		p.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	}
	for _, t := range r.Tools {
		p.Tools = append(p.Tools, anthropic.BetaToolUnionParam{OfTool: &anthropic.BetaToolParam{
			Name: t.Name, Description: anthropic.String(t.Description), InputSchema: anthropicSchema(t.InputSchema)}})
	}

	stream := a.c.Beta.Messages.NewStreaming(ctx, p)
	defer func() { _ = stream.Close() }()
	msg := anthropic.BetaMessage{}
	for stream.Next() {
		ev := stream.Current()
		if err := msg.Accumulate(ev); err != nil {
			return nil, err
		}
		if d, ok := ev.AsAny().(anthropic.BetaRawContentBlockDeltaEvent); ok && r.OnText != nil {
			if t, ok := d.Delta.AsAny().(anthropic.BetaTextDelta); ok && t.Text != "" {
				r.OnText(t.Text)
			}
		}
	}
	if err := stream.Err(); err != nil {
		return nil, err
	}
	if msg.StopReason == anthropic.BetaStopReasonRefusal {
		return nil, ErrRefused
	}
	res := &Result{Truncated: msg.StopReason == anthropic.BetaStopReasonMaxTokens}
	var text strings.Builder
	for _, b := range msg.Content {
		switch v := b.AsAny().(type) {
		case anthropic.BetaTextBlock:
			text.WriteString(v.Text)
		case anthropic.BetaToolUseBlock:
			in, _ := json.Marshal(v.Input)
			res.ToolCalls = append(res.ToolCalls, ToolCall{ID: v.ID, Name: v.Name, Input: in})
		}
	}
	res.Text = text.String()
	if len(res.ToolCalls) > 0 {
		// Replayed verbatim so thinking blocks stay valid on the next request.
		res.Raw, _ = json.Marshal(msg.ToParam().OfAssistant)
	}
	return res, nil
}

func anthropicMessages(in []Message) []anthropic.BetaMessageParam {
	out := make([]anthropic.BetaMessageParam, 0, len(in))
	for _, m := range in {
		if m.Role == "assistant" {
			if len(m.Raw) > 0 {
				raw := param.Override[anthropic.BetaAssistantMessageParam](m.Raw)
				out = append(out, anthropic.BetaMessageParam{OfAssistant: &raw})
				continue
			}
			out = append(out, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{
				Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(m.Content)}}})
			continue
		}
		var blocks []anthropic.BetaContentBlockParamUnion
		for _, tr := range m.Results {
			blocks = append(blocks, anthropic.NewBetaToolResultBlock(tr.ID, tr.Content, tr.IsError))
		}
		for _, img := range m.Images {
			blocks = append(blocks, anthropic.NewBetaImageBlock(anthropic.BetaBase64ImageSourceParam{
				Data: img.Data, MediaType: anthropic.BetaBase64ImageSourceMediaType(img.MediaType)}))
		}
		if m.Content != "" || len(blocks) == 0 {
			blocks = append(blocks, anthropic.NewBetaTextBlock(m.Content))
		}
		out = append(out, anthropic.NewBetaUserMessage(blocks...))
	}
	return out
}

func anthropicSchema(s map[string]any) anthropic.BetaToolInputSchemaParam {
	out := anthropic.BetaToolInputSchemaParam{Properties: map[string]any{}}
	extra := map[string]any{}
	for k, v := range s {
		switch k {
		case "type":
		case "properties":
			out.Properties = v
		case "required":
			if l, ok := v.([]any); ok {
				for _, x := range l {
					if n, ok := x.(string); ok {
						out.Required = append(out.Required, n)
					}
				}
			}
		default:
			extra[k] = v
		}
	}
	if len(extra) > 0 {
		out.ExtraFields = extra
	}
	return out
}
