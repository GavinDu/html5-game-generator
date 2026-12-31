package templates

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/recipe"
)

// made is the game a pick makes, or a failure.
func made(t *testing.T, p Pick, style string) *recipe.Recipe {
	t.Helper()
	p, genre, problem := Resolve(p, "")
	if problem != "" {
		t.Fatalf("%+v: %s", p, problem)
	}
	pack, ok := LookupPack(p.Pack)
	if !ok {
		t.Fatalf("%+v has no world", p)
	}
	doc, _, err := Specifier{p}.Specify(context.Background(), creative.SpecRequest{Elements: pack.Elements(p), Genre: genre, Style: style})
	if err != nil {
		t.Fatal(err)
	}
	creative.PinFeel(doc, Feel(p))
	creative.PinAdventure(doc, creative.SpecRequest{Title: p.Title, Journey: Journey(p)})
	creative.PinJourney(doc, Journey(p), p.Length)
	if problems := creative.ValidateDesign(doc); len(problems) > 0 {
		t.Fatalf("%+v: %v", p, problems)
	}
	if _, err := recipe.Compile(doc.Recipe, recipe.Options{GameID: "g"}); err != nil {
		t.Fatalf("%+v: %v", p, err)
	}
	return doc.Recipe
}

func answer(p Pick, question, id string) (Pick, string) {
	style := ""
	switch question {
	case "play":
		p.Play = id
	case "pack":
		p.Pack = id
	case "hero":
		p.Hero = id
	case "catch":
		p.Catch = []string{id}
	case "dodge":
		p.Dodge = []string{id}
	case "adventure":
		p.Adventure = id
	case "trail":
		p.Trail = []string{id}
	case "meet":
		p.Meet = []string{id}
	case "level":
		p.Level = id
	case "length":
		p.Length = id
	case "surprise":
		p.Surprise = id
	case "progress":
		p.Progress = id
	case "style":
		style = id
	}
	return p, style
}

// The promise behind every question: each answer it offers for a way to
// play makes a game that plays that way, and no two answers make the same
// game.
func TestEveryAnswerChangesTheGame(t *testing.T) {
	for _, play := range Plays {
		for _, q := range Questions() {
			if q.ID == "play" || len(q.Plays) > 0 && !slices.Contains(q.Plays, play) {
				continue
			}
			games := map[string]string{}
			for _, a := range q.Choices {
				if len(a.Plays) > 0 && !slices.Contains(a.Plays, play) {
					continue
				}
				pick, style := answer(Pick{Play: play, Pack: "space"}, q.ID, a.ID)
				r := made(t, pick, style)
				if r.Mechanic() != play {
					t.Errorf("%s with %s=%s plays %s", play, q.ID, a.ID, r.Mechanic())
				}
				data, _ := json.Marshal(r)
				if same, dup := games[string(data)]; dup {
					t.Errorf("%s: %s=%s and %s make the same game", play, q.ID, a.ID, same)
				}
				games[string(data)] = a.ID
			}
			if len(games) < 2 {
				t.Errorf("%s: %s offers no choice", play, q.ID)
			}
		}
	}
}

// Leaving a question out is the same as giving its default answer.
func TestDefaultsAreWhatSkippingMeans(t *testing.T) {
	for _, play := range Plays {
		base, _ := json.Marshal(made(t, Pick{Play: play, Pack: "space"}, ""))
		for _, id := range []string{"level", "length", "surprise", "progress", "adventure"} {
			pick, _ := answer(Pick{Play: play, Pack: "space"}, id, Default(id, play))
			if got, _ := json.Marshal(made(t, pick, "")); string(got) != string(base) {
				t.Errorf("%s: %s=%s is not the default game", play, id, Default(id, play))
			}
		}
	}
	if Default("progress", "survive") != "" || Default("surprise", "survive") != "heart" || Default("surprise", "catch") != "golden" {
		t.Error("defaults do not follow the way to play")
	}
}

// A cast from anywhere keeps its art and gets words of its own.
func TestCreatorsCanMixACast(t *testing.T) {
	pick := Pick{Play: "dodge", Pack: "snow", Hero: "more/robot", Catch: []string{"ocean/shell", "more/coin"}, Dodge: []string{"more/crab"}}
	r := made(t, pick, "")
	if r.Title != "Robot and the Shells" {
		t.Errorf("title %q", r.Title)
	}
	if r.Hero.Sprite != "art_more_robot" || len(r.Goodies) != 2 || r.Hazards[0].Name != "crab" || r.Scene != "snow" {
		t.Errorf("cast %+v", r)
	}
	told := strings.Join(append(r.Story, r.WinText, r.LoseText), " ")
	if strings.ContainsAny(told, "{}") {
		t.Errorf("words left open: %q", told)
	}
	for _, bad := range []Pick{{Hero: "ocean/shell"}, {Hero: "more/car", Catch: []string{"more/robot"}}, {Dodge: []string{"nope/nope"}}, {Dodge: []string{"more/crab", "more/bee", "more/fire", "more/sock"}},
		{Catch: []string{"more/coin", "more/gem", "more/heart", "more/apple", "more/bone"}}, {Level: "brutal"}, {Length: "forever"}, {Surprise: "cash"}, {Progress: "bar"},
		{Trail: []string{"volcano"}}, {Trail: []string{"reef", "reef"}}, {Trail: []string{"ship", "reef", "kelp", "grotto", "castle", "moon"}},
		{Meet: []string{"ocean/shell"}}, {Meet: []string{"more/cat", "more/dog", "more/bear", "more/frog"}}} {
		if _, _, problem := Resolve(bad, ""); problem == "" {
			t.Errorf("%+v should be refused", bad)
		}
	}
	// An answer that means nothing for the way to play is dropped.
	if p, _, _ := Resolve(Pick{Play: "survive", Pack: "space", Surprise: "golden", Progress: "path"}, ""); p.Surprise != "" || p.Progress != "" {
		t.Errorf("kept %+v", p)
	}
}

func TestArtForMatchesWholeWords(t *testing.T) {
	for name, want := range map[string]string{"my brave Cat": "cat", "burning cars": "car", "Penguins": "penguin", "scary monster": "monster",
		"cattle": "", "Zog": "", "carpet": "", "": ""} {
		c, ok := ArtFor(name)
		if ok != (want != "") || ok && c.Name != want {
			t.Errorf("%q matched %q (%v), want %q", name, c.Name, ok, want)
		}
	}
}

// Places are gone through in the order they were picked, friends are met
// in the first that has room for them, and neither means anything for a
// game that goes nowhere.
func TestAJourneyGoesWhereItWasPicked(t *testing.T) {
	r := made(t, Pick{Play: "quest", Pack: "ocean", Hero: "more/explorer", Length: "quick",
		Trail: []string{"ship", "reef", "kelp", "grotto", "castle"}, Meet: []string{"more/explorer", "more/octopus", "more/dragon"}, Adventure: "friends"}, "")
	var got []string
	for _, p := range r.Trail {
		stop := p.Scene
		if p.Or != nil {
			stop += "|" + p.Or.Scene
		}
		if p.Keeper != nil {
			stop += " " + p.Keeper.Name
		}
		got = append(got, stop)
	}
	if want := "ship, reef octopus, kelp|grotto dragon, castle"; strings.Join(got, ", ") != want {
		t.Errorf("went through %q, want %q", strings.Join(got, ", "), want)
	}
	if r.Goal != 6 || r.Title != "Little Explorer's Big Adventure" {
		t.Errorf("goal %d, title %q", r.Goal, r.Title)
	}
	if p, _, _ := Resolve(Pick{Play: "catch", Pack: "ocean", Trail: []string{"reef"}, Meet: []string{"more/cat"}}, ""); p.Trail != nil || p.Meet != nil {
		t.Errorf("a catching game kept a journey: %+v", p)
	}
}
