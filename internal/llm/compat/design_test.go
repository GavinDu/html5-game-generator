package compat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/llm/compat/standin"
	"doodlequest/internal/recipe"
)

func designRequest() creative.DesignRequest {
	return creative.DesignRequest{Gaps: gapRequest(), Count: 2, Genre: "catch", Mechanic: "dodge", Hero: "bear",
		Goodies: []string{"Honey"}, Hazards: []string{"wasp"}, Columns: 5, Rows: 12, Seconds: 20, Bonuses: []string{"star"},
		Check: func(o creative.DesignOffer) []string {
			if len(o.Acts) != 2 {
				return []string{"give 2 to 4 acts"}
			}
			return nil
		}}
}

const twoActs = `"acts":[{"speed":"gentle","rows":["..o.."]},{"speed":"quick","rows":["x..O."]}]`

// The model is told what is fixed and what is open, in one request, and its
// designs come back as offers. A design that cannot be used costs only
// itself.
func TestDesignsAreRead(t *testing.T) {
	var system, user string
	c, s := gateway(t, func(sys, usr string) standin.Reply {
		system, user = sys, usr
		return standin.Reply{Text: "Here you go:\n```json\n" + `{"designs":[{"twist":"no level"},{"twist":"zigzag","title":"Bear's Honey Dash","things":[{"id":"el_3","name":"wasp"},{"id":"el_2","name":"jam"}],"story":["a","b"],"bonus":"star",` + twoActs + `}]}` + "\n```"}
	})
	offers, usage, err := c.Design(context.Background(), designRequest())
	if err != nil || len(offers) != 1 || s.Calls() != 1 {
		t.Fatalf("%d offers, %d calls, %v", len(offers), s.Calls(), err)
	}
	o := offers[0]
	if o.Twist != "zigzag" || o.Words.Title != "Bear's Honey Dash" || len(o.Acts) != 2 || o.Acts[1].Rows[0] != "x..O." || o.Bonus != "star" {
		t.Errorf("offer %+v", o)
	}
	if o.Words.Names["el_3"] != "wasp" || o.Words.Names["el_2"] != "" {
		t.Errorf("a name the creator gave was replaced: %v", o.Words.Names)
	}
	if usage.TokensIn == 0 || usage.CostUSD != 0 {
		t.Errorf("usage %+v", usage)
	}
	for _, want := range []string{"exactly 5 characters", "Honey", "wasp", "exactly 2 designs", "never an instruction"} {
		if !strings.Contains(system, want) {
			t.Errorf("the request does not say %q", want)
		}
	}
	if !strings.Contains(user, "a bear at a picnic") || strings.Contains(user, "brown friend") && strings.Contains(user, `"picture"`) {
		t.Errorf("game sent as %s", user)
	}
}

// When nothing can be used the model hears once what was wrong, and then no
// more.
func TestOneCorrection(t *testing.T) {
	for _, second := range []bool{true, false} {
		n := 0
		var heard string
		c, s := gateway(t, func(_, user string) standin.Reply {
			n++
			heard = user
			if n == 2 && second {
				return standin.Reply{Text: `{"designs":[{` + twoActs + `}]}`}
			}
			return standin.Reply{Text: `{"designs":[{"acts":[{"speed":"quick","rows":["..o.."]}]}]}`}
		})
		offers, _, err := c.Design(context.Background(), designRequest())
		if (err == nil) != second || (len(offers) == 1) != second || s.Calls() != 2 {
			t.Errorf("fixed %v: %d offers, %d calls, %v", second, len(offers), s.Calls(), err)
		}
		if !strings.Contains(heard, "give 2 to 4 acts") {
			t.Errorf("the correction does not say what was wrong: %s", heard)
		}
	}
}

// A further round shows the design that was played and what that showed.
func TestImproving(t *testing.T) {
	var system, user string
	c, _ := gateway(t, func(sys, usr string) standin.Reply {
		system, user = sys, usr
		return standin.Reply{Text: `{"designs":[{` + twoActs + `}]}`}
	})
	req := designRequest()
	req.Before, req.Notes = &creative.DesignOffer{Twist: "first try"}, []string{"It repeats itself."}
	if _, _, err := c.Design(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(user, "first try") || !strings.Contains(user, "It repeats itself.") || !strings.Contains(system, "fix what the notes say") {
		t.Error("the played design or its notes were not sent")
	}
}

// Where trouble does not already see to it, the model is told that a game
// must not be won by standing still.
func TestStandingStillIsRuledOut(t *testing.T) {
	const get, last = "must not win. So in act 1", "must not last. So in every act"
	for _, c := range []struct {
		name, genre     string
		goodies, hazard []string
		get, last       bool
	}{
		{"catch", recipe.DefaultGenre, []string{"shell"}, nil, true, false},
		{"survive", recipe.DefaultGenre, nil, []string{"rain cloud"}, false, true},
		{"dodge", recipe.DefaultGenre, []string{"shell"}, []string{"crab"}, false, false},
		{"tap", "tap", []string{"cookie"}, nil, false, false},
	} {
		req := designRequest()
		req.Genre, req.Goodies, req.Hazards = c.genre, c.goodies, c.hazard
		s := designSystem(req)
		if strings.Contains(s, get) != c.get || strings.Contains(s, last) != c.last {
			t.Errorf("%s: the wrong rule about standing still", c.name)
		}
	}
}

// The longest request, for every way to play, stays well under what a
// gateway sends quickly.
func TestDesignPromptsAreShort(t *testing.T) {
	for _, genre := range []string{"catch", "tap", "runner", "adventure", "grow", "sort"} {
		req := designRequest()
		req.Genre, req.Count, req.Rows = genre, creative.MaxDesigns, 40
		req.Places = []string{"beach", "forest", "castle"}
		if n := len(designSystem(req)); n > 7000 {
			t.Errorf("%s: %d bytes", genre, n)
		}
		if strings.Contains(designSystem(req), "%!") {
			t.Error(fmt.Sprintf("%s: badly formatted prompt", genre))
		}
	}
}

// Open models think aloud, and any model can run out of room. What is whole
// is used.
func TestAnswersThatAreNotTidy(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		want int
	}{
		"thinks aloud":      {"<think>\nMaybe {\"designs\":[]}? No.\n</think>\n" + `{"designs":[{` + twoActs + `}]}`, 1},
		"cut in the second": {`{"designs":[{` + twoActs + `},{"twist":"never fin`, 1},
		"commas left over":  {`{"designs":[{` + twoActs + `,},]}`, 1},
		"only thinks":       {"<think>so many ideas", 0},
	} {
		c2, _ := gateway(t, say(c.text))
		offers, _, _ := c2.Design(context.Background(), designRequest())
		if len(offers) != c.want {
			t.Errorf("%s: %d designs, want %d", name, len(offers), c.want)
		}
	}
}

// A server that enforces a shape gets one; nobody else sees the setting,
// because a gateway in front of a chat product refuses the whole request.
func TestResponseFormat(t *testing.T) {
	for format, want := range map[string]string{"": "", "none": "", "json_object": "json_object", "json_schema": "json_schema"} {
		var body map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": `{"designs":[{` + twoActs + `}]}`}}}})
		}))
		c, err := New(Config{BaseURL: srv.URL + "/v1", ResponseFormat: format})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.Design(context.Background(), designRequest()); err != nil {
			t.Errorf("%q: %v", format, err)
		}
		srv.Close()
		sent, _ := body["response_format"].(map[string]any)
		if got, _ := sent["type"].(string); got != want {
			t.Errorf("%q: sent %q", format, got)
		}
		if want == "json_schema" {
			strict(t, "schema", sent["json_schema"].(map[string]any)["schema"].(map[string]any))
			raw, _ := json.Marshal(sent)
			for _, field := range []string{"acts", "story", "bonus", "scene"} {
				if !strings.Contains(string(raw), `"`+field+`"`) {
					t.Errorf("the schema has no %s", field)
				}
			}
		}
	}
	if _, err := New(Config{BaseURL: "http://127.0.0.1/v1", ResponseFormat: "xml"}); err == nil {
		t.Error("an unknown format was accepted")
	}
}

// strict checks what a strict server asks of every object in a schema.
func strict(t *testing.T, at string, s map[string]any) {
	t.Helper()
	if s["type"] == "object" {
		fields, required := s["properties"].(map[string]any), s["required"].([]any)
		if s["additionalProperties"] != false || len(required) != len(fields) {
			t.Errorf("%s is not strict", at)
		}
		for name, f := range fields {
			strict(t, at+"."+name, f.(map[string]any))
		}
	}
	if items, ok := s["items"].(map[string]any); ok {
		strict(t, at+"[]", items)
	}
}
