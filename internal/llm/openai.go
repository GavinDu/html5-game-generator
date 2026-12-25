package llm

// The OpenAI-compatible backend: POST {base}/chat/completions, the
// Chat Completions protocol that most model servers and provider proxies
// speak. It uses only the standard library and no vendor SDK.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"doodlequest/internal/model"
)

// Response formats: how the reply is held to the schema.
const (
	// FormatJSONSchema sends response_format {"type":"json_schema"} with the
	// schema (strict). OpenAI, Ollama, llama-server, LM Studio and vLLM
	// enforce it.
	FormatJSONSchema = "json_schema"
	// FormatJSONObject sends response_format {"type":"json_object"} and the
	// schema in the system prompt, for servers that only know JSON mode.
	FormatJSONObject = "json_object"
	// FormatNone sends no response_format; the schema goes in the system
	// prompt and the first JSON object in the reply is read. For proxies
	// that reject response_format, such as Chat-Gateway.
	FormatNone = "none"
)

// OpenAIConfig configures an OpenAI-compatible backend.
type OpenAIConfig struct {
	// BaseURL is the API root that /chat/completions is appended to,
	// e.g. http://127.0.0.1:8080/v1 or https://api.openai.com/v1.
	BaseURL string
	// APIKey, when set, is sent as "Authorization: Bearer <key>".
	APIKey string
	Model  string
	// ResponseFormat is FormatJSONSchema (default), FormatJSONObject or FormatNone.
	ResponseFormat string
	// Images sends the creator's pictures as image_url data URLs. Only for
	// servers and models that accept images.
	Images bool
	// HTTPClient defaults to a client with no timeout of its own: the
	// caller's context bounds every request.
	HTTPClient *http.Client
}

// OpenAIConfigFromEnv reads DQ_LLM_BASE_URL, DQ_LLM_API_KEY, DQ_LLM_MODEL,
// DQ_LLM_RESPONSE_FORMAT and DQ_LLM_IMAGES. OPENAI_API_KEY is never read,
// so a vendor key cannot leak to a proxy or local server by accident.
func OpenAIConfigFromEnv() (OpenAIConfig, error) {
	cfg := OpenAIConfig{
		BaseURL:        strings.TrimSpace(os.Getenv("DQ_LLM_BASE_URL")),
		APIKey:         strings.TrimSpace(os.Getenv("DQ_LLM_API_KEY")),
		Model:          strings.TrimSpace(os.Getenv("DQ_LLM_MODEL")),
		ResponseFormat: strings.ToLower(strings.TrimSpace(os.Getenv("DQ_LLM_RESPONSE_FORMAT"))),
	}
	switch v := strings.ToLower(strings.TrimSpace(os.Getenv("DQ_LLM_IMAGES"))); v {
	case "", "false", "0", "no":
	case "true", "1", "yes":
		cfg.Images = true
	default:
		return cfg, fmt.Errorf("DQ_LLM_IMAGES %q must be true or false", v)
	}
	return cfg, nil
}

type openaiBackend struct {
	endpoint string
	cfg      OpenAIConfig
	http     *http.Client
}

// NewOpenAI builds a client for an OpenAI-compatible server. Like New, it
// never retries.
func NewOpenAI(cfg OpenAIConfig) (*Client, error) {
	if cfg.Model == "" {
		return nil, errors.New("DQ_LLM_PROVIDER=openai needs DQ_LLM_MODEL")
	}
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		return nil, errors.New("DQ_LLM_PROVIDER=openai needs DQ_LLM_BASE_URL, e.g. http://127.0.0.1:8080/v1")
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("DQ_LLM_BASE_URL %q must be an http or https URL", cfg.BaseURL)
	}
	switch cfg.ResponseFormat {
	case "":
		cfg.ResponseFormat = FormatJSONSchema
	case FormatJSONSchema, FormatJSONObject, FormatNone:
	default:
		return nil, fmt.Errorf("DQ_LLM_RESPONSE_FORMAT %q is not supported (use %s, %s or %s)",
			cfg.ResponseFormat, FormatJSONSchema, FormatJSONObject, FormatNone)
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{}
	}
	return &Client{
		b:        &openaiBackend{endpoint: base + "/chat/completions", cfg: cfg, http: hc},
		provider: "openai", model: cfg.Model, images: cfg.Images,
	}, nil
}

type chatMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"` // string, or []chatPart when pictures go along
}

type chatPart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *chatImageURL `json:"image_url,omitempty"`
}

type chatImageURL struct {
	URL string `json:"url"`
}

type chatRequest struct {
	Model          string         `json:"model"`
	Messages       []chatMessage  `json:"messages"`
	MaxTokens      int            `json:"max_tokens"`
	ResponseFormat map[string]any `json:"response_format,omitempty"`
}

type chatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content *string `json:"content"`
			Refusal *string `json:"refusal"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// maxResponseBytes bounds a reply body; a game's answer is a few KB.
const maxResponseBytes = 4 << 20

func (o *openaiBackend) complete(ctx context.Context, req request) (string, *model.LLMUsage, error) {
	system := req.system
	body := chatRequest{Model: o.cfg.Model, MaxTokens: 8000}
	switch o.cfg.ResponseFormat {
	case FormatJSONSchema:
		body.ResponseFormat = map[string]any{"type": "json_schema", "json_schema": map[string]any{
			"name": req.schemaName, "strict": true, "schema": req.schema,
		}}
	case FormatJSONObject:
		body.ResponseFormat = map[string]any{"type": "json_object"}
		system += schemaInstruction(req.schema)
	default:
		system += schemaInstruction(req.schema)
	}
	body.Messages = []chatMessage{{Role: "system", Content: system}, {Role: "user", Content: userContent(req.parts)}}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", nil, fmt.Errorf("model request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", nil, fmt.Errorf("model request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if o.cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+o.cfg.APIKey)
	}

	start := time.Now()
	resp, err := o.http.Do(httpReq)
	usage := &model.LLMUsage{Provider: "openai", Model: o.cfg.Model}
	if err != nil {
		usage.LatencyMs = time.Since(start).Milliseconds()
		return "", usage, fmt.Errorf("model request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	usage.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		return "", usage, fmt.Errorf("model request failed: reading reply: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		return "", usage, fmt.Errorf("model request failed (HTTP %d): %s", resp.StatusCode, errorText(data))
	}
	var out chatResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return "", usage, fmt.Errorf("model request failed: reply is not a chat completion: %w", err)
	}
	if out.Model != "" {
		usage.Model = out.Model
	}
	if out.Usage != nil {
		usage.TokensIn, usage.TokensOut = out.Usage.PromptTokens, out.Usage.CompletionTokens
	}
	if len(out.Choices) == 0 {
		return "", usage, errors.New("model request failed: reply has no choices")
	}
	choice := out.Choices[0]
	if r := choice.Message.Refusal; r != nil && strings.TrimSpace(*r) != "" {
		return "", usage, fmt.Errorf("the model declined this input (%s)", clipText(*r, 200))
	}
	switch choice.FinishReason {
	case "length":
		return "", usage, errors.New("model output was truncated")
	case "content_filter":
		return "", usage, errors.New("the model declined this input (content_filter)")
	}
	if choice.Message.Content == nil {
		return "", usage, errors.New("model returned no text")
	}
	return *choice.Message.Content, usage, nil
}

// userContent is a plain string when there are no pictures, which every
// compatible server accepts, and content parts otherwise.
func userContent(parts []part) any {
	hasImage := false
	for _, p := range parts {
		if p.jpeg != nil {
			hasImage = true
			break
		}
	}
	if !hasImage {
		texts := make([]string, len(parts))
		for i, p := range parts {
			texts[i] = p.text
		}
		return strings.Join(texts, "\n")
	}
	out := make([]chatPart, len(parts))
	for i, p := range parts {
		if p.jpeg != nil {
			out[i] = chatPart{Type: "image_url", ImageURL: &chatImageURL{
				URL: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(p.jpeg),
			}}
		} else {
			out[i] = chatPart{Type: "text", Text: p.text}
		}
	}
	return out
}

// errorText is the server's error message ({"error":{"message":...}} or
// {"error":"..."}), else the start of the body.
func errorText(data []byte) string {
	var e struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && len(e.Error) > 0 {
		var obj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(e.Error, &obj) == nil && obj.Message != "" {
			return clipText(obj.Message, 300)
		}
		var s string
		if json.Unmarshal(e.Error, &s) == nil && s != "" {
			return clipText(s, 300)
		}
	}
	return clipText(strings.TrimSpace(string(data)), 300)
}

func clipText(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut] + "…"
}
