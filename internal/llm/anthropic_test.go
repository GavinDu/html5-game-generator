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

	"doodlequest/internal/creative"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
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
	return New(DefaultModel, option.WithBaseURL(url), option.WithAPIKey("test-key"), option.WithMaxRetries(0))
}

func TestAnalyzeSendsImageAndNormalizesElements(t *testing.T) {
	var req map[string]any
	var beta string
	srv := fakeAPI(t, `{"intent":"Help the bear catch hearts","elements":[
		{"label":"Bear With Crown","kind":"character","description":"a brown bear","box":[0.1,0.2,0.5,0.9],"confidence":1.4},
		{"label":"heart","kind":"prop","description":"pink heart","box":[0.6,0.1,0.6,0.1],"confidence":0.8},
		{"label":"  ","kind":"prop","description":"","box":[],"confidence":0.1}]}`, "end_turn", &req, &beta)
	defer srv.Close()

	a, usage, err := client(srv.URL).Analyze(context.Background(), []byte{0xFF, 0xD8, 0xFF}, []string{"bear"})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Elements) != 2 || a.Elements[0].ID != "el_1" || a.Elements[0].Label != "bear with crown" {
		t.Fatalf("elements: %+v", a.Elements)
	}
	if a.Elements[0].Box == nil || *a.Elements[0].Confidence != 1 {
		t.Fatalf("box/confidence not normalized: %+v", a.Elements[0])
	}
	if a.Elements[1].Box != nil {
		t.Fatal("degenerate box must be dropped")
	}
	if usage.Provider != "anthropic" || usage.TokensIn != 1500 || usage.TokensOut != 500 {
		t.Fatalf("usage: %+v", usage)
	}
	if want := (1500*4.0 + 500*20.0) / 1e6; usage.CostUSD != want {
		t.Fatalf("cost %v, want %v", usage.CostUSD, want)
	}
	// Request shape: model, structured output schema, image block, fallbacks.
	if req["model"] != DefaultModel || req["fallbacks"] != "default" {
		t.Fatalf("model/fallbacks: %v %v", req["model"], req["fallbacks"])
	}
	if !strings.Contains(beta, "server-side-fallback-2026-07-01") {
		t.Fatalf("missing fallback beta header: %q", beta)
	}
	oc, _ := req["output_config"].(map[string]any)
	if f, _ := oc["format"].(map[string]any); f["type"] != "json_schema" || oc["effort"] != "medium" {
		t.Fatalf("output_config: %v", oc)
	}
	msgs, _ := req["messages"].([]any)
	content := msgs[0].(map[string]any)["content"].([]any)
	if content[0].(map[string]any)["type"] != "image" {
		t.Fatalf("first block should be the image: %v", content[0])
	}
}

const dodgeRecipeJSON = `{"recipe":{"recipe":"1","title":"Bobo Saves the Rainbow","pitch":"Bobo catches hearts to fix the rainbow.",
	"hero":{"name":"bear","sprite":"el_1"},"goodies":[{"name":"heart","sprite":"el_2","points":1}],
	"hazards":[{"name":"rain cloud","sprite":""}],"goal":12,"lives":3,"pace":"normal","controls":"drag",
	"sky":"","hint":"","winText":"","loseText":""},"music_mood":"playful"}`

func TestSpecifyBuildsRecipeDesignAndConstrainsIDs(t *testing.T) {
	var req map[string]any
	srv := fakeAPI(t, dodgeRecipeJSON, "end_turn", &req, nil)
	defer srv.Close()
	els := []model.Element{{ID: "el_1", Label: "bear"}, {ID: "el_2", Label: "heart"}}
	doc, _, err := client(srv.URL).Specify(context.Background(), creative.SpecRequest{Elements: els, Intent: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if problems := creative.ValidateDesign(doc); len(problems) > 0 {
		t.Fatalf("model design should validate: %v", problems)
	}
	if doc.Recipe.Mechanic() != "dodge" || doc.Recipe.Goal != 12 || doc.MusicMood != "playful" ||
		doc.Title != "Bobo Saves the Rainbow" || !strings.Contains(doc.Mechanics, "rain cloud") {
		t.Fatalf("doc: %+v", doc)
	}
	schema := req["output_config"].(map[string]any)["format"].(map[string]any)["schema"].(map[string]any)
	rs := schema["properties"].(map[string]any)["recipe"].(map[string]any)
	hero := rs["properties"].(map[string]any)["hero"].(map[string]any)
	sprites := hero["properties"].(map[string]any)["sprite"].(map[string]any)["enum"].([]any)
	if len(sprites) != 3 || sprites[0] != "el_1" || sprites[2] != "" {
		t.Fatalf("sprites must be constrained to element ids (plus procedural): %v", sprites)
	}
}

func TestSpecifyRevisionIncludesProblems(t *testing.T) {
	var req map[string]any
	srv := fakeAPI(t, dodgeRecipeJSON, "end_turn", &req, nil)
	defer srv.Close()
	prev := &model.DesignDoc{Recipe: &recipe.Recipe{Recipe: "1", Title: "T", Pace: "warp"}}
	_, _, err := client(srv.URL).Specify(context.Background(), creative.SpecRequest{
		Elements: []model.Element{{ID: "el_1", Label: "cat"}}, Previous: prev, Problems: []string{"pace must be one of calm, normal, fast"},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(req["messages"])
	if !strings.Contains(string(raw), "pace must be one of calm, normal, fast") || !strings.Contains(string(raw), "warp") {
		t.Fatal("revision prompt must carry the previous recipe and the validation problems")
	}
}

func TestRefusalAndBadJSONAreErrors(t *testing.T) {
	for name, tc := range map[string][2]string{
		"refusal":   {"", "refusal"},
		"truncated": {`{"intent":`, "max_tokens"},
		"bad json":  {`not json`, "end_turn"},
	} {
		srv := fakeAPI(t, tc[0], tc[1], nil, nil)
		_, usage, err := client(srv.URL).Analyze(context.Background(), []byte{1}, nil)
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

// The SPEC prompt describes the genre and style catalogs in prose; it must
// name every genre and style, and each style's genres must match the
// catalog, so the model is never told about a combination Check rejects.
func TestSpecPromptCoversGenreAndStyleCatalogs(t *testing.T) {
	for _, g := range recipe.Genres() {
		if !strings.Contains(specSystem, "- "+g.ID+":") && !strings.Contains(specSystem, "- "+g.ID+" (default):") {
			t.Errorf("SPEC prompt does not describe genre %q", g.ID)
		}
	}
	for _, st := range recipe.Styles() {
		var suits []string
		for _, g := range recipe.Genres() {
			if g.Suits(st.ID) {
				suits = append(suits, g.ID)
			}
		}
		want := "(" + strings.Join(suits, ", ")
		line := ""
		for _, l := range strings.Split(specSystem, "\n") {
			if strings.HasPrefix(l, "- "+st.ID+":") {
				line = l
			}
		}
		if line == "" || !strings.Contains(line, want) {
			t.Errorf("SPEC prompt style line for %q = %q, want genres %s", st.ID, line, want)
		}
	}
}
