package creative

import (
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

func TestFitToWords(t *testing.T) {
	hazard := []recipe.Actor{{Name: "crab"}}
	cases := []struct {
		idea                        string
		hazards                     []recipe.Actor
		pinned                      recipe.Recipe
		genre, progress, risk, pace string
	}{
		{idea: "a cat who catches fish", risk: "low"},
		{idea: "a blob escapes the syringes", hazards: hazard, progress: "path", risk: "low"},
		{idea: "a blob escapes", progress: "", risk: "low"}, // no hazard to leave behind
		{idea: "pop the bubbles", hazards: hazard, genre: "tap", risk: "low"},
		{idea: "pop the bubbles and escape", hazards: hazard, genre: "tap", risk: "low"}, // no path in tap games
		{idea: "a hard fast meteor storm", hazards: hazard, risk: "normal", pace: "fast"},
		{idea: "a calm bedtime catch", risk: "low", pace: "calm"},
		// A creator's pick (pinned by the pipeline) is never overridden.
		{idea: "pop the bubbles", pinned: recipe.Recipe{Genre: "falling", Risk: "normal", Pace: "fast"}, genre: "falling", risk: "normal", pace: "fast"},
	}
	for _, c := range cases {
		r := c.pinned
		r.Hazards = c.hazards
		FitToWords(&r, c.idea)
		if r.Genre != c.genre || r.Progress != c.progress || r.Risk != c.risk || r.Pace != c.pace {
			t.Errorf("%q: got genre=%q progress=%q risk=%q pace=%q, want %q %q %q %q",
				c.idea, r.Genre, r.Progress, r.Risk, r.Pace, c.genre, c.progress, c.risk, c.pace)
		}
	}
}

func TestHeuristicNamesShapesFromTheIdea(t *testing.T) {
	box := [4]float64{0.1, 0.1, 0.3, 0.3}
	shape := func(id, label string) model.Element {
		return model.Element{ID: id, Label: label, Kind: "prop", Box: &box, Description: "a gray drawn shape (12% of the picture)"}
	}
	els := []model.Element{shape("el_1", "gray friend"), shape("el_2", "orange treasure"), shape("el_3", "gray trouble")}
	els[0].Kind = "character"
	doc, _, err := Heuristic{}.Specify(t.Context(), SpecRequest{Elements: els, Intent: "a cat who catches fish and escapes the crabs"})
	if err != nil {
		t.Fatal(err)
	}
	r := doc.Recipe
	if r.Hero.Name != "cat" || r.Goodies[0].Name != "fish" || r.Hazards[0].Name != "crabs" {
		t.Fatalf("names not taken from the idea: hero=%q goodie=%q hazard=%q", r.Hero.Name, r.Goodies[0].Name, r.Hazards[0].Name)
	}
	if r.Hero.Sprite != "el_1" || r.Goodies[0].Sprite != "el_2" || r.Hazards[0].Sprite != "el_3" {
		t.Fatalf("drawn sprites lost: %+v", r)
	}
	if r.Progress != "path" || r.Title != "Cat Gets Away" {
		t.Fatalf("escape idea should run a path: progress=%q title=%q", r.Progress, r.Title)
	}
	if els[0].Label != "gray friend" {
		t.Fatal("the caller's elements were changed")
	}
	// A name the creator typed as a keyword is kept.
	els[1].Description = "the starfish the creator named"
	els[1].Label = "starfish"
	doc, _, _ = Heuristic{}.Specify(t.Context(), SpecRequest{Elements: els, Intent: "a cat who catches fish"})
	if got := doc.Recipe.Goodies[0].Name; got != "starfish" {
		t.Fatalf("keyword name replaced: %q", got)
	}
}
