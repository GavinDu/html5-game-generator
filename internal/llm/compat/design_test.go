package compat

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/llm/compat/standin"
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
