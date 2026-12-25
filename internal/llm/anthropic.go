package llm

// The Anthropic backend: Claude via the official Anthropic Go SDK, with
// structured outputs (output_config.format) holding the reply to the schema.

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"doodlequest/internal/model"
)

// DefaultModel is used when DQ_LLM_MODEL is unset.
const DefaultModel = "claude-opus-5-5"

// price is USD per million tokens (input, output). Source: Anthropic
// first-party list prices as of 2026-11. Unknown models record cost 0.
var price = map[string][2]float64{
	"claude-opus-5-5":   {4, 20},
	"claude-sonnet-5-5": {2, 10},
	"claude-haiku-5-5":  {0.10, 0.50},
}

// Models with server-side refusal fallbacks (beta server-side-fallback-2026-07-01).
var fallbackModels = map[string]bool{
	"claude-opus-5-5": true, "claude-opus-5": true, "claude-sonnet-5-5": true,
	"claude-fable-5-2": true, "claude-fable-5-1": true,
}

type anthropicBackend struct {
	api   anthropic.Client
	model string
}

// New builds a Claude client for model; opts are passed to the SDK (tests use
// option.WithBaseURL and option.WithAPIKey). It never retries: the game is
// already whole without an answer, and one game is at most one request.
func New(modelID string, opts ...option.RequestOption) *Client {
	opts = append([]option.RequestOption{option.WithMaxRetries(0)}, opts...)
	return &Client{
		b:        &anthropicBackend{api: anthropic.NewClient(opts...), model: modelID},
		provider: "anthropic", model: modelID, images: true,
	}
}

func (c *anthropicBackend) complete(ctx context.Context, req request) (string, *model.LLMUsage, error) {
	var blocks []anthropic.BetaContentBlockParamUnion
	for _, p := range req.parts {
		if p.jpeg != nil {
			blocks = append(blocks, anthropic.NewBetaImageBlock(anthropic.BetaBase64ImageSourceParam{
				Data: base64.StdEncoding.EncodeToString(p.jpeg), MediaType: anthropic.BetaBase64ImageSourceMediaTypeImageJPEG,
			}))
		} else {
			blocks = append(blocks, anthropic.NewBetaTextBlock(p.text))
		}
	}
	params := anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(c.model),
		MaxTokens: 8000,
		System:    []anthropic.BetaTextBlockParam{{Text: req.system}},
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(blocks...)},
		OutputConfig: anthropic.BetaOutputConfigParam{
			Effort: anthropic.BetaOutputConfigEffortLow,
			Format: anthropic.BetaJSONOutputFormatParam{Schema: req.schema},
		},
	}
	if fallbackModels[c.model] {
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}
	start := time.Now()
	resp, err := c.api.Beta.Messages.New(ctx, params)
	usage := &model.LLMUsage{Provider: "anthropic", Model: c.model, LatencyMs: time.Since(start).Milliseconds()}
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			return "", usage, fmt.Errorf("model request failed (HTTP %d): %w", apiErr.StatusCode, err)
		}
		return "", usage, fmt.Errorf("model request failed: %w", err)
	}
	if resp.Model != "" {
		usage.Model = string(resp.Model)
	}
	usage.TokensIn = int(resp.Usage.InputTokens + resp.Usage.CacheCreationInputTokens + resp.Usage.CacheReadInputTokens)
	usage.TokensOut = int(resp.Usage.OutputTokens)
	if p, ok := price[usage.Model]; ok {
		usage.CostUSD = (float64(usage.TokensIn)*p[0] + float64(usage.TokensOut)*p[1]) / 1e6
	}
	switch resp.StopReason {
	case anthropic.BetaStopReasonRefusal:
		return "", usage, fmt.Errorf("the model declined this input (%s)", resp.StopDetails.Category)
	case anthropic.BetaStopReasonMaxTokens:
		return "", usage, fmt.Errorf("model output was truncated")
	}
	var text strings.Builder
	for _, b := range resp.Content {
		if t, ok := b.AsAny().(anthropic.BetaTextBlock); ok {
			text.WriteString(t.Text)
		}
	}
	return text.String(), usage, nil
}
