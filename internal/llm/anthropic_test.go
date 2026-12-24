package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// fakeAPI answers POST /v1/messages with the given assistant text and
// stop reason, recording the decoded request body.
func fakeAPI(t *testing.T, text, stop string, got *map[string]any, beta *string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/messages") {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		if got != nil {
			_ = json.Unmarshal(raw, got)
		}
		if beta != nil {
			*beta = r.Header.Get("anthropic-beta")
		}
		resp := map[string]any{
			"id": "msg_test", "type": "message", "role": "assistant", "model": "claude-opus-5-5",
			"content":     []map[string]any{{"type": "text", "text": text}},
			"stop_reason": stop, "stop_sequence": nil,
			"usage": map[string]any{"input_tokens": 1500, "output_tokens": 500},
		}
		if stop == "refusal" {
			resp["stop_details"] = map[string]any{"type": "refusal", "category": "general_harms", "explanation": "x"}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

func client(url string) *Client {
	return New(DefaultModel, option.WithBaseURL(url), option.WithAPIKey("test-key"))
}

func TestRefusalAndBadJSONAreErrors(t *testing.T) {
	for name, tc := range map[string][2]string{
		"refusal":   {"", "refusal"},
		"truncated": {`{"title":`, "max_tokens"},
		"bad json":  {`not json`, "end_turn"},
	} {
		srv := fakeAPI(t, tc[0], tc[1], nil, nil)
		_, usage, err := client(srv.URL).FillGaps(context.Background(), gapRequest())
		srv.Close()
		if err == nil {
			t.Errorf("%s: expected error", name)
		}
		if usage == nil || usage.TokensIn == 0 {
			t.Errorf("%s: usage should still be recorded for a billed call", name)
		}
	}
}

func TestFromEnv(t *testing.T) {
	t.Setenv("DQ_LLM_PROVIDER", "")
	if c, err := FromEnv(); c != nil || err != nil {
		t.Fatalf("unset provider: %v %v", c, err)
	}
	t.Setenv("DQ_LLM_PROVIDER", "anthropic")
	t.Setenv("DQ_LLM_MODEL", "claude-sonnet-5-5")
	if c, err := FromEnv(); err != nil || c.Model() != "claude-sonnet-5-5" {
		t.Fatalf("anthropic: %v %v", c, err)
	}
	t.Setenv("DQ_LLM_PROVIDER", "other")
	if _, err := FromEnv(); err == nil {
		t.Fatal("unknown provider must fail closed")
	}
}
