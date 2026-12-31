package creative

import (
	"context"
	"strings"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

func ideaDesign(t *testing.T, idea string, req SpecRequest) *model.DesignDoc {
	t.Helper()
	req.Elements, req.Intent = IdeaElements(idea), idea
	doc, _, err := Heuristic{}.Specify(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func noPictures(string) []byte { return nil }

// What a filler may touch is what the creator left open, and nothing else.
func TestGapFillStaysInTheGaps(t *testing.T) {
	doc := ideaDesign(t, "my grandma bakes cookies and burglars sneak in", SpecRequest{})
	before := *doc.Recipe
	gaps, open := FindGaps(doc, SpecRequest{Intent: "my grandma bakes cookies"}, noPictures)
	if !open || !gaps.TitleOpen || !gaps.StoryOpen || len(gaps.Things) < 2 || !gaps.Things[0].Open {
		t.Fatalf("gaps: %+v", gaps)
	}
	hero := gaps.Things[0].ID
	out := ApplyGapFill(doc, gaps, &GapFill{
		Names: map[string]string{hero: "Grandma\n<b>", "el_99": "stranger"}, Title: "Cookie Rescue", Opening: "Grandma smells trouble!",
		Boxes: map[string][4]float64{hero: {0, 0, 1, 1}}, Scene: "snack", Mood: "warp",
	})
	r := out.Recipe
	if r.Hero.Name != "Grandma b" || r.Title != "Cookie Rescue" || r.Story[0] != "Grandma smells trouble!" || len(r.Story) != 2 || r.Scene != "snack" {
		t.Fatalf("filled: %+v", r)
	}
	if out.MusicMood != doc.MusicMood {
		t.Error("an unknown mood was used")
	}
	if out.Elements[0].Box != nil {
		t.Error("a thing with no picture cannot be cut out of one")
	}
	if r.Pace != before.Pace || r.Goal != before.Goal || r.Lives != before.Lives || len(r.Goodies) != len(before.Goodies) || len(r.Hazards) != len(before.Hazards) || r.Hero.Sprite != before.Hero.Sprite {
		t.Error("a filler changed how the game plays")
	}
	if doc.Recipe.Hero.Name != before.Hero.Name || doc.Recipe.Title != before.Title || doc.Recipe.Story[0] != before.Story[0] {
		t.Error("the rules' own design was changed, so there is nothing to fall back to")
	}

	// The creator's own title and place stay.
	gaps, _ = FindGaps(doc, SpecRequest{Title: "Mine", Scene: "space"}, noPictures)
	doc.Recipe.Title, doc.Recipe.Scene = "Mine", "space"
	if r := ApplyGapFill(doc, gaps, &GapFill{Title: "Theirs", Scene: "snow"}).Recipe; r.Title != "Mine" || r.Scene != "space" {
		t.Errorf("creator's title and place replaced: %q %q", r.Title, r.Scene)
	}
	// An empty reply keeps a whole game.
	if p := ValidateDesign(ApplyGapFill(doc, gaps, &GapFill{})); len(p) > 0 {
		t.Errorf("empty reply: %v", p)
	}
}

// A kit with everything named has no gap, so nothing is asked.
func TestNothingOpenAsksNothing(t *testing.T) {
	assets, story := mochiKit()
	assets[1].Role = "goodie"
	doc, _ := contentDesign(t, assets, story, "Mochi's Breakfast", "")
	jpeg := func(string) []byte { return []byte{1} }
	if gaps, open := FindGaps(doc, SpecRequest{Gist: doc.Gist}, jpeg); open {
		// "vacuum cleaner" was read from a note: that name is a guess.
		for _, th := range gaps.Things {
			if th.Open && th.Name != "vacuum cleaner" {
				t.Errorf("%+v is named by the creator", th)
			}
		}
		if len(gaps.Pictures) > 0 || gaps.TitleOpen || gaps.StoryOpen {
			t.Errorf("gaps: %+v", gaps)
		}
	}
	// Beats stay word for word around a new opening line.
	gaps, _ := FindGaps(doc, SpecRequest{Gist: doc.Gist}, jpeg)
	out := ApplyGapFill(doc, gaps, &GapFill{Opening: "It is six in the morning.", Title: "No"})
	if !keepsBeats(out.Recipe.Story, story) || out.Recipe.Story[0] != "It is six in the morning." || out.Recipe.Title != "Mochi's Breakfast" {
		t.Errorf("story %q title %q", out.Recipe.Story, out.Recipe.Title)
	}
}

// The app reads the pictures on the phone and plans the game there. A plot
// of its own is kept word for word, is not said to be the creator's, and
// leaves nothing to ask a model, not even about a picture nobody named.
func TestAPlotFromThePhoneAsksNoModel(t *testing.T) {
	assets, story := mochiKit()
	assets[0].Caption = ""
	assets[1].Role = "goodie"
	doc, gist := contentDesign(t, assets, story, "", recipe.GenreAdventure)
	jpeg := func(string) []byte { return []byte{1} }
	if _, open := FindGaps(doc, SpecRequest{Gist: doc.Gist}, jpeg); !open {
		t.Fatal("without a plot from the phone there is a gap: no title, and a picture nobody named")
	}
	gist.StoryFrom = StorySuggested
	doc.Gist = gist
	if gaps, open := FindGaps(doc, SpecRequest{Gist: gist}, jpeg); open || len(gaps.Pictures) > 0 {
		t.Errorf("a planned game asks: %+v", gaps)
	}
	if !keepsBeats(doc.Recipe.Story, story) {
		t.Errorf("story %q lost %q", doc.Recipe.Story, story)
	}
	for _, line := range StoryLines(doc) {
		if line.From != "ai" {
			t.Errorf("%q is said to be the creator's", line.Text)
		}
	}
}

// Pictures nobody named are sent, each once, and may get a better cut.
func TestUnnamedPicturesAreTheGap(t *testing.T) {
	shape := func(id, label, ref string) model.Element {
		b := [4]float64{0, 0, 1, 1}
		return model.Element{ID: id, Label: label, Kind: "character", Box: &b, SourceRef: ref, Description: "a gray drawn shape (90% of the picture)"}
	}
	doc := &model.DesignDoc{Elements: []model.Element{shape("el_1", "gray friend", "asset_1"), shape("el_2", "red treasure", "asset_1")},
		Recipe: &recipe.Recipe{Recipe: "1", Title: "T", Hero: recipe.Actor{Name: "gray friend", Sprite: "el_1"},
			Goodies: []recipe.Actor{{Name: "red treasure", Sprite: "el_2"}}, Story: []string{"a", "b"}}}
	gaps, open := FindGaps(doc, SpecRequest{Title: "T"}, func(ref string) []byte { return []byte(ref) })
	if !open || len(gaps.Pictures) != 1 || string(gaps.Pictures[0].JPEG) != "asset_1" || gaps.Things[1].Picture != 1 {
		t.Fatalf("gaps: %+v", gaps)
	}
	out := ApplyGapFill(doc, gaps, &GapFill{Names: map[string]string{"el_1": "wolf"},
		Boxes: map[string][4]float64{"el_1": {0.1, 0.1, 0.5, 0.9}, "el_2": {0.5, 0.5, 0.5, 0.5}}})
	if out.Elements[0].Label != "wolf" || out.Elements[0].Box[2] != 0.5 || out.Elements[1].Box[2] != 1 || doc.Elements[0].Box[2] != 1 {
		t.Errorf("elements: %+v / %+v", out.Elements[0], out.Elements[1])
	}
}

// Every answer about how a game feels changes the recipe, and one that
// means nothing for the way to play is left out.
func TestEveryFeelAnswerChangesTheGame(t *testing.T) {
	for _, play := range []string{"dodge", "catch", "survive", "pop", "whack"} {
		genre, _, _ := recipe.LookupMechanic(play)
		make := func(f Feel) recipe.Recipe {
			doc := ideaDesign(t, "a cat who catches fish and dodges crabs", SpecRequest{Play: play, Genre: genre.ID})
			PinFeel(doc, f)
			if got := doc.Recipe.Mechanic(); got != play {
				t.Fatalf("%s plays %s after %+v", play, got, f)
			}
			if p := ValidateDesign(doc); len(p) > 0 {
				t.Fatalf("%s %+v: %v", play, f, p)
			}
			return *doc.Recipe
		}
		pace, goal := map[string]bool{}, map[int]bool{}
		for _, l := range Levels {
			r := make(Feel{Level: l.ID})
			pace[r.Pace] = true
			if (r.Lives > 0) != (len(r.Hazards) > 0) {
				t.Errorf("%s/%s: %d lives with %d hazards", play, l.ID, r.Lives, len(r.Hazards))
			}
		}
		for _, l := range Lengths {
			goal[make(Feel{Length: l.ID}).Goal] = true
		}
		if len(pace) != 3 || len(goal) != 3 {
			t.Errorf("%s: %d paces, %d goals", play, len(pace), len(goal))
		}
		for _, b := range BonusChoices {
			if r := make(Feel{Bonus: b.ID}); (r.Bonus == b.ID) != (Suits(play, b.ID) && b.ID != NoBonus) {
				t.Errorf("%s: surprise %s gave %q", play, b.ID, r.Bonus)
			}
		}
		if r := make(Feel{Progress: "path"}); (r.Progress == "path") != Suits(play, "path") {
			t.Errorf("%s: path gave %q", play, r.Progress)
		}
	}
}

func TestSceneForReadsThePlace(t *testing.T) {
	for text, want := range map[string]string{
		"a cat who catches fish and dodges crabs": "ocean", "a brave robot dodges meteors": "space", "penguin collects snowflakes": "snow",
		"a ghost in a haunted castle": "spooky", "my dog": "garden", "Zog": "sky", "a birthday cake": "snack",
	} {
		if got := SceneFor("playful", text); got != want {
			t.Errorf("%q happens in %s, want %s", text, got, want)
		}
	}
	if SceneFor("spooky", "Zog") != "spooky" || strings.TrimSpace(SceneFor("")) != "sky" {
		t.Error("mood and nothing at all")
	}
}

// Words never call a hero nobody named by its color, and a title reads as
// one whatever the name.
func TestRulesNameGamesWell(t *testing.T) {
	for _, c := range []struct{ idea, title, opening string }{
		{"a cat who catches fish and dodges crabs", "Cat Dodges the Crabs", "Help the cat catch the fish, and watch out for the crabs!"},
		{"\u00e9lan the elk", "\u00c9lan", ""},
	} {
		r := ideaDesign(t, c.idea, SpecRequest{}).Recipe
		if !strings.HasPrefix(r.Title, c.title) || !strings.HasPrefix(r.Story[0], c.opening) {
			t.Errorf("%q: %q, %q", c.idea, r.Title, r.Story[0])
		}
	}
	els := []model.Element{{ID: "el_1", Label: "gray friend", Kind: "character", Description: "a gray drawn shape", SourceRef: "source_image"},
		{ID: "el_2", Label: "red treasure", Kind: "object", Description: "a red drawn shape", SourceRef: "source_image"}}
	doc, _, err := Heuristic{}.Specify(context.Background(), SpecRequest{Elements: els})
	if err != nil || doc.Recipe.Title != "The Big Catch" || doc.Recipe.Story[0] != "Help our hero catch the red treasures!" || doc.Recipe.WinText != "Hooray for our hero!" {
		t.Errorf("%v %+v", err, doc.Recipe)
	}
}

// A game designed before games told a story gets the lines the rules would
// open it with, and says that nobody chose them.
func TestStoryOfAnOlderGame(t *testing.T) {
	r := ideaDesign(t, "a bunny catches carrots and dodges rocks", SpecRequest{}).Recipe
	own := r.Story
	if got, byRule := StoryOf(r); byRule || len(got) != len(own) {
		t.Fatalf("a game's own story must stay: %q %v", got, byRule)
	}
	r.Story = nil
	got, byRule := StoryOf(r)
	if !byRule || len(got) != 2 || !strings.Contains(got[0], "the bunny") || got[1] != "Almost there, bunny!" {
		t.Fatalf("got %q %v", got, byRule)
	}
	r.Goodies, r.Hazards = nil, nil
	if got, _ := StoryOf(r); len(got) != 0 {
		t.Fatalf("a line with nothing to name must not be made: %q", got)
	}
	if got, _ := StoryOf(nil); got != nil {
		t.Fatal(got)
	}
}
