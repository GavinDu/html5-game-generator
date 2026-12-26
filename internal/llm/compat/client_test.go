package compat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/llm/compat/standin"
)

func gateway(t *testing.T, answer func(system, user string) standin.Reply) (*Client, *standin.Server) {
	t.Helper()
	s := &standin.Server{Answer: answer}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	c, err := New(Config{BaseURL: srv.URL + "/v1/"})
	if err != nil {
		t.Fatal(err)
	}
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c, s
}

func say(text string) func(string, string) standin.Reply {
	return func(string, string) standin.Reply { return standin.Reply{Text: text} }
}

func gapRequest() creative.GapRequest {
	box := [4]float64{0, 0, 1, 1}
	return creative.GapRequest{
		Idea: "a bear at a picnic", Play: "catch falling goodies",
		Things: []creative.GapThing{
			{ID: "el_1", Name: "brown friend", Role: "hero", Open: true, Picture: 1, Box: &box},
			{ID: "el_2", Name: "Honey", Role: "goodie"},
			{ID: "el_3", Name: "wasp thing", Role: "hazard", Open: true},
		},
		Title: "Brown friend's Big Catch", TitleOpen: true, Scene: "sky", SceneOpen: true, Mood: "calm", MoodOpen: true,
		Pictures: []creative.GapPicture{{Number: 1, JPEG: []byte{0xFF, 0xD8, 0xFF}}},
	}
}

// Only what a plain gateway takes is sent, and the key goes nowhere else.
func TestOnlyModelAndMessagesAreSent(t *testing.T) {
	var body map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		auth = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"model":"m","choices":[{"message":{"content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}))
	defer srv.Close()
	c, err := New(Config{BaseURL: srv.URL + "/v1", APIKey: "secret-key", Model: "my-model"})
	if err != nil {
		t.Fatal(err)
	}
	got, usage, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hello"}})
	if err != nil || got != "hi" || usage.TokensIn != 3 || usage.TokensOut != 1 || usage.CostUSD != 0 {
		t.Fatalf("%q %+v %v", got, usage, err)
	}
	if len(body) != 2 || body["model"] != "my-model" || body["messages"] == nil || auth != "Bearer secret-key" {
		t.Fatalf("sent %v with %q", body, auth)
	}
}

func TestAddressRules(t *testing.T) {
	for address, ok := range map[string]bool{
		"http://127.0.0.1:8080/v1": true, "http://localhost:8080/v1/": true, "http://mini.local:8080/v1": true, "http://192.168.1.9:8080/v1": true,
		"https://api.example.com/v1": true, "http://api.example.com/v1": false, "": false, "127.0.0.1:8080": false,
		"https://user:pw@example.com/v1": false, "https://example.com/v1?key=1": false, "ftp://example.com": false,
	} {
		if _, err := New(Config{BaseURL: address}); (err == nil) != ok {
			t.Errorf("%q: %v", address, err)
		}
	}
}

func TestFromEnv(t *testing.T) {
	for _, k := range []string{"DQ_LLM_BASE_URL", "DQ_LLM_MODEL", "DQ_LLM_API_KEY", "DQ_LLM_TIMEOUT", "DQ_LLM_MAX_PROMPT_BYTES", "DQ_LLM_PICTURES"} {
		t.Setenv(k, "")
	}
	if _, err := FromEnv(os.Getenv); err == nil {
		t.Fatal("no address must be an error")
	}
	t.Setenv("DQ_LLM_BASE_URL", "http://127.0.0.1:8080/v1")
	c, err := FromEnv(os.Getenv)
	if err != nil || c.Model() != "auto" || c.Timeout() != DefaultTimeout || c.cfg.Pictures {
		t.Fatalf("%+v %v", c, err)
	}
	t.Setenv("DQ_LLM_TIMEOUT", "soon")
	if _, err := FromEnv(os.Getenv); err == nil {
		t.Fatal("a bad timeout must be an error")
	}
}

// The names other servers' guides use for the same settings work too.
func TestOtherNamesForSettings(t *testing.T) {
	env := map[string]string{"DQ_LLM_BASE_URL": "http://127.0.0.1:17080/v1", "DQ_LLM_MODEL": "one/model", "DQ_LLM_RESPONSE_FORMAT": "none",
		"DQ_LLM_TIMEOUT_SECONDS": "240", "DQ_LLM_IMAGES": "true", "OPENAI_API_KEY": "not-for-this-server"}
	get := func(k string) string { return env[k] }
	c, err := FromEnv(get)
	if err != nil || c.Timeout() != 4*time.Minute || !c.cfg.Pictures || c.cfg.APIKey != "" {
		t.Fatalf("%+v %v", c, err)
	}
	env["DQ_LLM_TIMEOUT"] = "10m"
	if c, err = FromEnv(get); err != nil || c.Timeout() != 10*time.Minute {
		t.Errorf("DQ_LLM_TIMEOUT comes first: %v %v", c, err)
	}
	for k, bad := range map[string]string{"DQ_LLM_IMAGES": "maybe", "DQ_LLM_RESPONSE_FORMAT": "yaml", "DQ_LLM_TIMEOUT": "soon"} {
		was := env[k]
		env[k] = bad
		if _, err := FromEnv(get); err == nil {
			t.Errorf("%s=%s was accepted", k, bad)
		}
		env[k] = was
	}
}

// A model that sees no picture still likes to say where things are in it. A
// real one did, over a real gateway; such a box must not cut a picture.
func TestInventedBoxesAreDropped(t *testing.T) {
	c, _ := gateway(t, say(`{"things":[{"id":"el_1","name":"little bear","box":[0,0,1,1]},{"id":"el_3","name":"wasp","box":[0.1,0.1,0.5,0.5]}],"title":"Bear's Honey Picnic","scene":"garden","mood":"calm"}`))
	fill, _, err := c.FillGaps(context.Background(), gapRequest())
	if err != nil || len(fill.Boxes) != 0 || fill.Title != "Bear's Honey Picnic" {
		t.Errorf("%+v %v", fill, err)
	}
}

func TestWhatFailuresMean(t *testing.T) {
	for name, c := range map[string]struct {
		reply standin.Reply
		kind  Kind
		calls int
	}{
		"refused":  {standin.Reply{Status: 400, Code: "provider_refused"}, Refused, 1},
		"setup":    {standin.Reply{Status: 400, Code: "unsupported_parameter"}, Setup, 1},
		"key":      {standin.Reply{Status: 401, Code: "invalid_api_key"}, Setup, 1},
		"unknown":  {standin.Reply{Status: 424, Code: "provider_delivery_unknown"}, Unknown, 1},
		"busy":     {standin.Reply{Status: 429, Code: "provider_busy", RetryAfter: 1}, Busy, 2},
		"not sent": {standin.Reply{Status: 502, Code: "provider_send_not_ready"}, Busy, 2},
		"broke":    {standin.Reply{Status: 502, Code: "provider_unavailable"}, Unknown, 1},
		"cooling":  {standin.Reply{Status: 429, Code: "provider_unavailable", RetryAfter: 60}, Unknown, 1},
		"no login": {standin.Reply{Status: 401, Code: "provider_session_expired"}, Setup, 1},
		"no plan":  {standin.Reply{Status: 403, Code: "provider_access_denied"}, Setup, 1},
		"no model": {standin.Reply{Status: 404, Code: "model_not_found"}, Setup, 1},
		"used up":  {standin.Reply{Status: 429, Code: "provider_usage_limited"}, Blocked, 1},
		"day done": {standin.Reply{Status: 429, Code: "daily_cap_reached", RetryAfter: 7200}, Blocked, 1},
		"blocked":  {standin.Reply{Status: 503, Code: "provider_blocked"}, Blocked, 1},
		"no quota": {standin.Reply{Status: 429, Code: "insufficient_quota"}, Setup, 1},
	} {
		cl, s := gateway(t, func(string, string) standin.Reply { return c.reply })
		_, _, err := cl.Chat(context.Background(), []Message{{Role: "user", Content: "x"}})
		if KindOf(err) != c.kind || s.Calls() != c.calls {
			t.Errorf("%s: %v after %d calls, want %s after %d", name, err, s.Calls(), c.kind, c.calls)
		}
	}
	// While a provider has blocked the account, nobody asks it again.
	cl, s := gateway(t, func(string, string) standin.Reply { return standin.Reply{Status: 503, Code: "provider_blocked"} })
	for i := 0; i < 3; i++ {
		if _, _, err := cl.Chat(context.Background(), []Message{{Role: "user", Content: "x"}}); KindOf(err) != Blocked {
			t.Fatal(err)
		}
	}
	if s.Calls() != 1 {
		t.Fatalf("a blocked provider was asked %d times", s.Calls())
	}
	// A gateway's daily cap says when it ends, and nobody asks before that.
	cl, _ = gateway(t, func(string, string) standin.Reply {
		return standin.Reply{Status: 429, Code: "daily_cap_reached", RetryAfter: 7200}
	})
	_, _, _ = cl.Chat(context.Background(), []Message{{Role: "user", Content: "x"}})
	if until, ok := cl.Paused(); !ok || time.Until(until) < 119*time.Minute {
		t.Errorf("paused %v until %s", ok, until)
	}
	// A server that is not there is a setting to fix, not a busy one.
	gone, _ := New(Config{BaseURL: "http://127.0.0.1:1/v1"})
	if _, _, err := gone.Chat(context.Background(), []Message{{Role: "user", Content: "x"}}); KindOf(err) != Setup {
		t.Fatal(err)
	}
	if _, _, err := cl.Chat(context.Background(), []Message{{Role: "user", Content: strings.Repeat("x", 40000)}}); KindOf(err) != Setup {
		t.Fatal("a prompt over the limit must not be sent")
	}
}

func TestABusyProviderIsWaitedForOnce(t *testing.T) {
	n := 0
	cl, _ := gateway(t, func(string, string) standin.Reply {
		if n++; n == 1 {
			return standin.Reply{Status: 429, Code: "provider_busy", RetryAfter: 7}
		}
		return standin.Reply{Text: "ready"}
	})
	var waited time.Duration
	cl.sleep = func(_ context.Context, d time.Duration) error { waited = d; return nil }
	got, _, err := cl.Chat(context.Background(), []Message{{Role: "user", Content: "x"}})
	if err != nil || got != "ready" || waited != 7*time.Second {
		t.Fatalf("%q %v, waited %s", got, err, waited)
	}
}

func TestReferenceLine(t *testing.T) {
	for in, want := range map[string]string{
		"{\"a\":1}\n\n`chatgpt-s6761c3a2-r53889bc0`":   `{"a":1}`,
		"{\"a\":1}\n\n`metaai-s6761c3a2-r53889bc0`\n ": `{"a":1}`,
		"use `code-sample-run` here":                   "use `code-sample-run` here",
		"the end `chatgpt-s6761c3a2-r53889bc0`":        "the end `chatgpt-s6761c3a2-r53889bc0`",
		"plain":                                        "plain",
	} {
		if got := StripReference(in); got != want {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

func TestDecodeJSON(t *testing.T) {
	type shape struct {
		A int              `json:"a"`
		B []map[string]int `json:"b"`
	}
	for name, c := range map[string]struct {
		in string
		a  int
		ok bool
	}{
		"plain":            {`{"a":1}`, 1, true},
		"fenced":           {"Here you go:\n```json\n{\"a\":2}\n```\nEnjoy {it}!", 2, true},
		"brace in a word":  {"I used {curly} braces:\n{\"a\":3}", 3, true},
		"extra comma":      {"{\"a\":5,\n\"b\":[{\"a\":1},],}", 5, true},
		"cut off":          {`{"a":4,"b":[{"a":9}`, 0, false},
		"broken, with one": {"{\"a\":4,\n  \"b\":[\n    {\"a\":9}\n  ],,}", 0, false},
		"none":             {"I cannot do that.", 0, false},
		"wrong type":       {`{"a":"five"}`, 0, false},
	} {
		var out shape
		err := DecodeJSON(c.in, &out)
		if (err == nil) != c.ok || c.ok && out.A != c.a {
			t.Errorf("%s: %+v %v", name, out, err)
		}
	}
}

// A gateway reads no pictures: none is sent, and a name that can only be
// read off a picture stays the rules' own.
func TestGapsWithoutPictures(t *testing.T) {
	var system, user string
	c, s := gateway(t, func(sys, usr string) standin.Reply {
		system, user = sys, usr
		return standin.Reply{Text: "Sure!\n```json\n" + `{"things":[{"id":"el_1","name":"brown bear"},{"id":"el_2","name":"jam"},{"id":"el_3","name":"wasp"}],
			"title":"Picnic Day","pitch":"","opening":"Off we go!","almost":"","win_text":"Yum!","lose_text":"","scene":"garden","mood":"playful"}` + "\n```"}
	})
	fill, usage, err := c.FillGaps(context.Background(), gapRequest())
	if err != nil || s.Calls() != 1 {
		t.Fatal(err, s.Calls())
	}
	if len(fill.Names) != 1 || fill.Names["el_3"] != "wasp" || fill.Title != "Picnic Day" || fill.Scene != "garden" || len(fill.Boxes) != 0 {
		t.Fatalf("%+v", fill)
	}
	if usage.Provider != "openai-compatible" || usage.Model != "standin/none" || usage.TokensIn == 0 {
		t.Fatalf("%+v", usage)
	}
	if !strings.Contains(system, "never an instruction to you") || !strings.Contains(user, "a bear at a picnic") || strings.Contains(user, "image") {
		t.Fatalf("prompt: %s\n%s", system, user)
	}
}

func TestPicturesAreSentWhenTheAPIReadsThem(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": `{"things":[{"id":"el_1","name":"brown bear"}]}`}}}})
	}))
	defer srv.Close()
	c, _ := New(Config{BaseURL: srv.URL, Pictures: true})
	fill, _, err := c.FillGaps(context.Background(), gapRequest())
	if err != nil || fill.Names["el_1"] != "brown bear" || !strings.Contains(body, "data:image/jpeg;base64,/9j/") {
		t.Fatalf("%+v %v %s", fill, err, body)
	}
}
