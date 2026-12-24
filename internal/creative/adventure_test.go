package creative

import (
	"context"
	"strings"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// An idea about an adventure is an adventure, and words that only name a
// way through a falling game still are not.
func TestWordsAskForAnAdventure(t *testing.T) {
	for idea, want := range map[string]string{
		"a small adventure with a mermaid who finds pearls": recipe.GenreAdventure,
		"a girl explores the sea and collects shells":       recipe.GenreAdventure,
		"a cat who catches fish":                            "",
		"a dog runs home":                                   "",
	} {
		r := &recipe.Recipe{Goodies: []recipe.Actor{{Name: "shell"}}}
		FitToWords(r, idea)
		if r.Genre != want {
			t.Errorf("%q makes %q, want %q", idea, r.Genre, want)
		}
	}
	r := &recipe.Recipe{Genre: "tap", Goodies: []recipe.Actor{{Name: "shell"}}}
	if FitToWords(r, "an adventure"); r.Genre != "tap" {
		t.Error("words overruled the creator's genre")
	}
}

// Everyone a creator drew who has no other part is met on the way, once,
// and a second pass changes nothing.
func TestDrawnCharactersAreMetOnTheWay(t *testing.T) {
	box := &[4]float64{0, 0, 1, 1}
	els := []model.Element{{ID: "el_1", Label: "Mia", Kind: "character", Box: box}, {ID: "el_2", Label: "shell", Kind: "prop", Box: box},
		{ID: "el_3", Label: "crab", Kind: "character", Box: box}, {ID: "el_4", Label: "Whaley", Kind: "character", Box: box}, {ID: "el_5", Label: "rock", Kind: "prop", Box: box}}
	doc, _, err := Heuristic{}.Specify(context.Background(), SpecRequest{Elements: els, Intent: "an adventure in the ocean", Genre: recipe.GenreAdventure})
	if err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		PinJourney(doc, Journey{Trail: []string{"ship", "grotto", "reef", "castle"}}, "regular")
		var met []string
		for _, k := range doc.Recipe.Keepers() {
			met = append(met, k.Name)
		}
		if strings.Join(met, ",") != "Whaley" {
			t.Fatalf("pass %d met %v", pass, met)
		}
	}
	if role, _ := roleOf(doc, "el_4"); role != "friend" {
		t.Errorf("Whaley is the %q", role)
	}
	if doc.Recipe.Progress != "" || len(doc.Recipe.Story) != 0 || doc.Recipe.Goal != 6 {
		t.Errorf("recipe %+v", doc.Recipe)
	}
	if problems := ValidateDesign(doc); len(problems) > 0 {
		t.Error(problems)
	}
}

// A model's words are kept, but without them every place keeps its own.
func TestGapsLeaveThePlacesTheirWords(t *testing.T) {
	doc, _, err := Heuristic{}.Specify(context.Background(), SpecRequest{Elements: IdeaElements("a fox finds berries"), Intent: "a fox on an adventure finds berries"})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Recipe.Genre != recipe.GenreAdventure {
		t.Fatalf("genre %q", doc.Recipe.Genre)
	}
	gaps, _ := FindGaps(doc, SpecRequest{Intent: "a fox on an adventure finds berries"}, func(string) []byte { return nil })
	if gaps.SceneOpen {
		t.Error("a model may move where the adventure starts")
	}
	if got := ApplyGapFill(doc, gaps, &GapFill{Title: "Fox Trot"}); len(got.Recipe.Story) != 0 || got.Recipe.Title != "Fox Trot" {
		t.Errorf("story %q, title %q", got.Recipe.Story, got.Recipe.Title)
	}
	if got := ApplyGapFill(doc, gaps, &GapFill{Opening: "The forest is waking up."}); strings.Join(got.Recipe.Story, "|") != "The forest is waking up." {
		t.Errorf("story %q", got.Recipe.Story)
	}
}

// Where an adventure goes is not who is in it.
func TestAnAdventureIsNotItsOwnHero(t *testing.T) {
	for idea, want := range map[string]string{
		"a dragon on a snowy adventure finds stars but never bats": "dragon stars bats",
		"a girl explores the sea and collects shells":              "girl shells",
		"a small adventure with a mermaid who finds pearls":        "mermaid pearls",
		"my dragon adventure":                                      "dragon",
		"an explorer who finds gems":                               "explorer gems",
	} {
		var got []string
		for _, e := range IdeaElements(idea) {
			got = append(got, e.Label)
		}
		if g := strings.Join(got, " "); !strings.Contains("|"+want+"|", "|"+g+"|") {
			t.Errorf("%q casts %q, want %q", idea, g, want)
		}
	}
}
