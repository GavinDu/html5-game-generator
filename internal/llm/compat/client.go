// Package compat talks to any OpenAI-compatible chat API: a local gateway,
// a self-hosted model or a hosted one. It needs only the standard library.
//
// It is written for the least such an API can do, because a local gateway in
// front of a chat product does no more: text in, text out, one request at a
// time, no structured output and no sampling controls. So it sends only
// model and messages (other fields are refused by some gateways), asks for
// JSON in words, finds the JSON in the answer, and leaves it to package
// creative to check every value.
package compat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"doodlequest/internal/model"
)

// ProviderNames are the DQ_LLM_PROVIDER values that mean this package.
var ProviderNames = []string{"openai-compatible", "openai", "gateway"}

const (
	// DefaultModel lets a gateway pick; most hosted APIs need a real name.
	DefaultModel = "auto"
	// DefaultTimeout covers a gateway that first queues for a busy provider
	// and then waits for a slow answer.
	DefaultTimeout = 6 * time.Minute
	// DefaultMaxPromptBytes is where a browser-backed provider gets slow.
	DefaultMaxPromptBytes = 32000

	maxResponseBytes = 4 << 20
	defaultBusyWait  = 5 * time.Second
	maxBusyWait      = time.Minute
)

// Config says where the API is and what it can take.
type Config struct {
	// BaseURL ends before /chat/completions, for example
	// http://127.0.0.1:8080/v1.
	BaseURL string
	Model   string
	APIKey  string // optional; sent as a bearer token
	// Timeout is for one whole call, waiting for a busy provider included.
	Timeout        time.Duration
	MaxPromptBytes int
	// Pictures says the API reads image parts. Off, no picture is ever sent.
	Pictures bool
	// ResponseFormat is one of ResponseFormats: how the API itself holds an
	// answer to JSON. Empty is none, which every API and gateway takes.
	ResponseFormat string
}

// ResponseFormats are none (JSON is asked for in words only), json_object
// and json_schema (servers such as Ollama, LM Studio, vLLM and OpenAI
// enforce it; a gateway in front of a chat product refuses it).
var ResponseFormats = []string{"none", "json_object", "json_schema"}

// Client is one API. Calls are made one at a time: a gateway holds one slot
// for each provider, and a second call would only fail as busy.
type Client struct {
	cfg  Config
	http *http.Client
	one  chan struct{}
	// sleep waits between tries; tests replace it.
	sleep func(context.Context, time.Duration) error

	mu      sync.Mutex
	stopped time.Time // set while a provider has blocked the account
}

// New checks the configuration and builds a client.
func New(cfg Config) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("the model address must be a full URL such as http://127.0.0.1:8080/v1")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("the model address must not hold a user name, a query or a fragment")
	}
	if u.Scheme == "http" && !local(u.Hostname()) {
		return nil, fmt.Errorf("the model address %s is not on this computer or network, so it must use https", u.Host)
	}
	cfg.BaseURL = u.String()
	if cfg.Model = strings.TrimSpace(cfg.Model); cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.MaxPromptBytes <= 0 {
		cfg.MaxPromptBytes = DefaultMaxPromptBytes
	}
	if cfg.ResponseFormat = strings.ToLower(cfg.ResponseFormat); cfg.ResponseFormat == "" {
		cfg.ResponseFormat = ResponseFormats[0]
	}
	if !slices.Contains(ResponseFormats, cfg.ResponseFormat) {
		return nil, fmt.Errorf("DQ_LLM_RESPONSE_FORMAT %q must be one of %s", cfg.ResponseFormat, strings.Join(ResponseFormats, ", "))
	}
	return &Client{
		cfg: cfg, one: make(chan struct{}, 1), sleep: sleep,
		// A redirect could carry the creator's words, or the key, elsewhere.
		http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

// FromEnv reads DQ_LLM_BASE_URL, DQ_LLM_MODEL, DQ_LLM_API_KEY,
// DQ_LLM_TIMEOUT (a duration such as 5m, or DQ_LLM_TIMEOUT_SECONDS),
// DQ_LLM_MAX_PROMPT_BYTES, DQ_LLM_RESPONSE_FORMAT and DQ_LLM_PICTURES=on (or
// DQ_LLM_IMAGES=true). OPENAI_API_KEY is never read, so one company's key
// cannot reach another's server by accident.
func FromEnv(getenv func(string) string) (*Client, error) {
	env := func(k string) string { return strings.TrimSpace(getenv(k)) }
	cfg := Config{BaseURL: env("DQ_LLM_BASE_URL"), Model: env("DQ_LLM_MODEL"), APIKey: env("DQ_LLM_API_KEY"),
		ResponseFormat: env("DQ_LLM_RESPONSE_FORMAT")}
	for _, k := range []string{"DQ_LLM_PICTURES", "DQ_LLM_IMAGES"} {
		switch v := strings.ToLower(env(k)); v {
		case "", "off", "false", "no", "0":
		case "on", "true", "yes", "1":
			cfg.Pictures = true
		default:
			return nil, fmt.Errorf("%s %q must be on or off", k, v)
		}
	}
	if cfg.BaseURL == "" {
		return nil, errors.New("DQ_LLM_BASE_URL is needed, for example http://127.0.0.1:8080/v1")
	}
	if s := env("DQ_LLM_TIMEOUT"); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("DQ_LLM_TIMEOUT %q is not a duration such as 5m", s)
		}
		cfg.Timeout = d
	}
	if s := env("DQ_LLM_TIMEOUT_SECONDS"); s != "" && cfg.Timeout == 0 {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("DQ_LLM_TIMEOUT_SECONDS %q must be a number of seconds", s)
		}
		cfg.Timeout = time.Duration(n) * time.Second
	}
	if s := env("DQ_LLM_MAX_PROMPT_BYTES"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 4000 {
			return nil, fmt.Errorf("DQ_LLM_MAX_PROMPT_BYTES %q must be a number of at least 4000", s)
		}
		cfg.MaxPromptBytes = n
	}
	return New(cfg)
}

func local(host string) bool {
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// Name says which provider and model are in use, for logs.
func (c *Client) Name() string { return ProviderNames[0] + ":" + c.cfg.Model }

// Model is the configured model name.
func (c *Client) Model() string { return c.cfg.Model }

// Paused says until when the client asks nobody, because a provider stopped
// the account or its allowance is used up; ok is false when it may ask.
func (c *Client) Paused() (until time.Time, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopped, time.Now().Before(c.stopped)
}

// Timeout is how long one call may take.
func (c *Client) Timeout() time.Duration { return c.cfg.Timeout }

// Message is one turn of a chat.
type Message struct {
	Role    string `json:"role"`
	Content any    `json:"content"` // a string, or parts when a picture goes along
}

type part map[string]any

func text(s string) part { return part{"type": "text", "text": s} }

func picture(dataURL string) part {
	return part{"type": "image_url", "image_url": map[string]string{"url": dataURL}}
}

// Kind says what a failure means for the caller.
type Kind string

const (
	// Refused: the model declined this content. Asking again is no use.
	Refused Kind = "refused"
	// Busy: nobody was free. Nothing was sent, so it may be tried again.
	Busy Kind = "busy"
	// Blocked: the provider stopped the account for a while, or what its plan
	// or the gateway allows is used up.
	Blocked Kind = "blocked"
	// Unknown: the prompt may have been delivered. Never sent again by
	// itself, so one game is never asked for twice.
	Unknown Kind = "unknown delivery"
	// Setup: address, key, model name or request shape.
	Setup Kind = "setup"
	// Cut: the answer stopped for want of room. What there is of it is
	// returned beside the error.
	Cut Kind = "cut off"
	// Failed: anything else.
	Failed Kind = "failed"
)

// Error is a failed call.
type Error struct {
	Kind       Kind
	Status     int
	Code       string
	Message    string
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	s := "model request " + string(e.Kind)
	if e.Status != 0 {
		s += fmt.Sprintf(" (HTTP %d)", e.Status)
	}
	if e.Code != "" {
		s += " " + e.Code
	}
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// KindOf returns what kind of failure err is, Failed when it says nothing.
func KindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return Failed
}

// Chat sends one conversation and returns the answer's text, without the
// reference line a gateway puts under it. A busy provider is waited for and
// tried once more; nothing else is ever sent twice.
func (c *Client) Chat(ctx context.Context, messages []Message) (string, *model.LLMUsage, error) {
	return c.ask(ctx, messages, nil)
}

// ask is Chat for an answer in the shape of a JSON schema, which goes along
// when the API was set up to hold answers to one.
func (c *Client) ask(ctx context.Context, messages []Message, schema map[string]any) (string, *model.LLMUsage, error) {
	usage := &model.LLMUsage{Provider: ProviderNames[0], Model: c.cfg.Model}
	size := 0
	for _, m := range messages {
		switch v := m.Content.(type) {
		case string:
			size += len(v)
		case []part:
			for _, p := range v {
				if s, ok := p["text"].(string); ok {
					size += len(s)
				}
			}
		}
	}
	if size > c.cfg.MaxPromptBytes {
		return "", usage, &Error{Kind: Setup, Message: fmt.Sprintf("the prompt is %d bytes, over the limit of %d", size, c.cfg.MaxPromptBytes)}
	}
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	select {
	case c.one <- struct{}{}:
		defer func() { <-c.one }()
	case <-ctx.Done():
		return "", usage, &Error{Kind: Busy, Message: "another game was still being designed"}
	}
	if _, paused := c.Paused(); paused {
		return "", usage, &Error{Kind: Blocked, Message: "the provider asked for a pause, or its allowance is used up"}
	}
	request := map[string]any{"model": c.cfg.Model, "messages": messages}
	if schema != nil && c.cfg.ResponseFormat != ResponseFormats[0] {
		format := map[string]any{"type": c.cfg.ResponseFormat}
		if c.cfg.ResponseFormat == "json_schema" {
			format["json_schema"] = map[string]any{"name": "answer", "strict": true, "schema": schema}
		}
		request["response_format"] = format
	}
	body, err := json.Marshal(request)
	if err != nil {
		return "", usage, err
	}
	start := time.Now()
	defer func() { usage.LatencyMs = time.Since(start).Milliseconds() }()
	answer, err := c.send(ctx, body, usage)
	if e := (*Error)(nil); errors.As(err, &e) {
		switch e.Kind {
		case Blocked:
			// A gateway backs off for half an hour at least. Easing off
			// here too keeps every game made meanwhile from waiting.
			c.mu.Lock()
			c.stopped = time.Now().Add(max(e.RetryAfter, 30*time.Minute))
			c.mu.Unlock()
		case Busy:
			wait := e.RetryAfter
			if wait <= 0 {
				wait = defaultBusyWait
			}
			if c.sleep(ctx, min(wait, maxBusyWait)) == nil {
				answer, err = c.send(ctx, body, usage)
			}
		}
	}
	return answer, usage, err
}

func (c *Client) send(ctx context.Context, body []byte, usage *model.LLMUsage) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if op := (*net.OpError)(nil); errors.As(err, &op) && op.Op == "dial" {
			return "", &Error{Kind: Setup, Message: "nothing answers at " + c.cfg.BaseURL}
		}
		// It had been sent, so whether the model saw it is not known.
		return "", &Error{Kind: Unknown, Message: err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return "", &Error{Kind: Unknown, Status: resp.StatusCode, Message: err.Error()}
	}
	if len(raw) > maxResponseBytes {
		return "", &Error{Kind: Failed, Status: resp.StatusCode, Message: "the answer is too long"}
	}
	if resp.StatusCode != http.StatusOK {
		return "", failure(resp, raw)
	}
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content *string `json:"content"`
				Refusal string  `json:"refusal"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return "", &Error{Kind: Failed, Status: resp.StatusCode, Message: "the answer is not an OpenAI chat completion"}
	}
	if out.Model != "" {
		usage.Model = out.Model
	}
	if m := resp.Header.Get("X-Gateway-Model"); m != "" {
		usage.Model = m // "auto" says nothing; this is who answered
		if p := resp.Header.Get("X-Gateway-Provider"); p != "" && !strings.HasPrefix(m, p+"/") {
			usage.Model = p + "/" + m
		}
	}
	usage.TokensIn += out.Usage.PromptTokens
	usage.TokensOut += out.Usage.CompletionTokens
	choice := out.Choices[0]
	switch {
	case choice.Message.Refusal != "" || choice.FinishReason == "content_filter":
		return "", &Error{Kind: Refused, Message: choice.Message.Refusal}
	case choice.FinishReason == "length":
		text := ""
		if choice.Message.Content != nil {
			text = clean(*choice.Message.Content)
		}
		return text, &Error{Kind: Cut, Message: "the answer was cut off; the model may need a larger context"}
	case choice.Message.Content == nil || strings.TrimSpace(*choice.Message.Content) == "":
		return "", &Error{Kind: Failed, Message: "the answer is empty"}
	}
	return clean(*choice.Message.Content), nil
}

func failure(resp *http.Response, raw []byte) *Error {
	var body struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    any    `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &body)
	e := &Error{Kind: Failed, Status: resp.StatusCode, Message: clip(body.Error.Message, 300)}
	if code, ok := body.Error.Code.(string); ok {
		e.Code = code
	}
	if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
		e.RetryAfter = time.Duration(s) * time.Second
	}
	switch {
	case e.Code == "provider_refused" || e.Code == "content_filter" || e.Code == "content_policy_violation":
		e.Kind = Refused
	case slices.Contains([]string{"provider_blocked", "provider_usage_limited", "daily_cap_reached"}, e.Code):
		// The account's plan or the gateway's own daily cap is used up, or
		// the provider stopped the account: asking again soon only adds to it.
		e.Kind = Blocked
	case e.Status == http.StatusFailedDependency || e.Status == http.StatusRequestTimeout || e.Status == http.StatusGatewayTimeout:
		e.Kind = Unknown
	case e.Code == "insufficient_quota":
		e.Kind = Setup
	case e.Code == "provider_send_not_ready":
		e.Kind = Busy // the gateway is sure that nothing was sent
	case e.Status == http.StatusBadGateway || e.Code == "provider_unavailable":
		// It broke somewhere behind the gateway, maybe halfway through an
		// answer that somebody's plan has paid for.
		e.Kind = Unknown
	case e.Status == http.StatusTooManyRequests || e.Status == http.StatusServiceUnavailable:
		e.Kind = Busy
	case e.Status >= 300 && e.Status < 500:
		e.Kind = Setup
	}
	return e
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// reference is the line a gateway puts under every answer, such as
// `chatgpt-s6761c3a2-r53889bc0`: who answered, in which conversation, and
// the request in its own records.
var reference = regexp.MustCompile("(?:^|\\n)[ \\t]*`[a-z0-9_]+-s[a-z0-9]{1,8}-r[a-z0-9]{1,8}`\\s*$")

// StripReference removes that line from the end of an answer.
func StripReference(s string) string {
	if at := reference.FindStringIndex(s); at != nil {
		return strings.TrimRight(s[:at[0]], " \t\r\n")
	}
	return s
}

// thinking is what some open models write before they answer.
var thinking = regexp.MustCompile(`(?s)^\s*<think(?:ing)?>.*?(?:</think(?:ing)?>|$)`)

// clean leaves the answer alone in what a model wrote.
func clean(s string) string { return StripReference(thinking.ReplaceAllString(s, "")) }

// extraComma is a comma before a closing bracket, which smaller models like
// to leave.
var extraComma = regexp.MustCompile(`,(\s*[\]}])`)

// DecodeJSON finds the JSON object in an answer and decodes it. A model
// asked for JSON alone still likes to wrap it in a fence or put a sentence
// before it. An object inside a broken one is never taken for the answer.
func DecodeJSON(answer string, out any) error {
	err := decodeJSON(answer, out)
	if err != nil && extraComma.MatchString(answer) && decodeJSON(extraComma.ReplaceAllString(answer, "$1"), out) == nil {
		return nil
	}
	return err
}

func decodeJSON(answer string, out any) error {
	first := strings.IndexByte(answer, '{')
	if first < 0 {
		return errors.New("the answer holds no JSON object")
	}
	var broken error
	try := func(at int) (bool, error) {
		var raw json.RawMessage
		if err := json.NewDecoder(strings.NewReader(answer[at:])).Decode(&raw); err != nil {
			if broken == nil {
				broken = fmt.Errorf("the JSON is broken: %w", err)
			}
			return false, nil
		}
		if err := json.Unmarshal(raw, out); err != nil {
			return true, fmt.Errorf("the JSON does not have the asked-for shape: %w", err)
		}
		return true, nil
	}
	if ok, err := try(first); ok {
		return err
	}
	// A brace in the sentence before it: the object starts a line.
	for at := first; ; {
		next := strings.Index(answer[at:], "\n{")
		if next < 0 {
			return broken
		}
		at += next + 1
		if ok, err := try(at); ok {
			return err
		}
	}
}
