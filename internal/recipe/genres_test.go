package recipe_test

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"doodlequest/internal/gameir"
	"doodlequest/internal/recipe"
)

func loadExample(t *testing.T, name string) *recipe.Recipe {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".recipe.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := recipe.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The catalogs must agree with each other: every genre suits only real
// styles and defaults to keeping the creator's art as drawn, every style
// is suited by some genre, and every genre's controls are real controls.
func TestGenreAndStyleCatalogsAgree(t *testing.T) {
	suited := map[string]bool{}
	for _, g := range recipe.Genres() {
		if len(g.Styles) == 0 || len(g.Controls) == 0 || len(g.Mechanics) == 0 {
			t.Fatalf("genre %s needs styles, controls and mechanics: %+v", g.ID, g)
		}
		if g.Styles[0] != "drawn" {
			t.Errorf("genre %s must default to the drawn style so a creator's art is kept unless restyling is chosen", g.ID)
		}
		for _, s := range g.Styles {
			if _, ok := recipe.LookupStyle(s); !ok {
				t.Errorf("genre %s lists unknown style %q", g.ID, s)
			}
			suited[s] = true
		}
		for _, c := range g.Controls {
			if !strings.Contains(strings.Join(recipe.Controls, ","), c) {
				t.Errorf("genre %s lists unknown controls %q", g.ID, c)
			}
		}
	}
	for _, s := range recipe.Styles() {
		if !suited[s.ID] {
			t.Errorf("style %s suits no genre", s.ID)
		}
	}
	if g, ok := recipe.LookupGenre(""); !ok || g.ID != "falling" {
		t.Fatal("a recipe without a genre must stay a falling-objects game")
	}
}

// A style is only a look: compiling one recipe in every style its genre
// suits changes the background, feedback level and style tag, and nothing
// that affects play (entities, rules, bindings, objective, pacing, lives).
func TestStyleNeverChangesPlay(t *testing.T) {
	for _, name := range []string{"rocket", "reef"} {
		base := loadExample(t, name)
		g, _ := recipe.LookupGenre(base.Genre)
		var first *gameir.Document
		for _, style := range g.Styles {
			r := *base
			r.Style, r.Sky = style, ""
			_, res := compileChecked(t, &r, recipe.Options{GameID: "g"})
			if res.Style != style || res.Genre != g.ID {
				t.Fatalf("result genre/style = %s/%s", res.Genre, res.Style)
			}
			doc := res.IR
			if first == nil {
				first = doc
				continue
			}
			if !reflect.DeepEqual(first.Scenes[0].Entities, doc.Scenes[0].Entities) ||
				!reflect.DeepEqual(first.Rules, doc.Rules) || !reflect.DeepEqual(first.InputBindings, doc.InputBindings) {
				t.Fatalf("%s: style %s changed entities, rules or bindings", name, style)
			}
			a, b := *first.Experience, *doc.Experience
			a.Feedback, b.Feedback = gameir.ExpFeedback{}, gameir.ExpFeedback{}
			if !reflect.DeepEqual(a, b) {
				t.Fatalf("%s: style %s changed the experience beyond feedback", name, style)
			}
		}
	}
	// An explicit sky wins over the style's background.
	r := loadExample(t, "reef")
	r.Sky = "#123456"
	_, res := compileChecked(t, r, recipe.Options{GameID: "g"})
	if res.IR.Scenes[0].BackgroundColor != "#123456" {
		t.Fatalf("sky = %q", res.IR.Scenes[0].BackgroundColor)
	}
}

// The tap genre: targets are tapped directly. Every tap rule names its
// own entity as source and target and a bound input action, so a tap on
// empty canvas (reported as the hero's input to no entity) fires nothing;
// the hero collides with nothing, so only taps score.
func TestTapGenreRulesAnswerOnlyTapsOnTheirTarget(t *testing.T) {
	r := loadExample(t, "reef")
	_, res := compileChecked(t, r, recipe.Options{GameID: "g"})
	doc := res.IR
	exp := doc.Experience
	if exp.Archetype != "tapper" || exp.Controls.Scheme != "tap_target" || exp.Objective.Kind != "collect" || exp.Failure.Mode != "health" {
		t.Fatalf("experience = %+v", exp)
	}
	if len(doc.InputBindings) != 1 || doc.InputBindings[0].Input != "tap" {
		t.Fatalf("bindings = %+v", doc.InputBindings)
	}
	action := doc.InputBindings[0].Action
	byID := map[string]gameir.Entity{}
	for _, e := range doc.Scenes[0].Entities {
		byID[e.ID] = e
	}
	hero := byID["hero"]
	if hero.Kind != "player" || hero.Physics == nil || len(hero.Physics.CollisionGroups.Filter) != 0 {
		t.Fatalf("hero must be a player that collides with nothing: %+v", hero)
	}
	taps := map[string]bool{}
	for _, rule := range doc.Rules {
		switch rule.When.Event {
		case "input":
			w := rule.When
			if w.Source == "" || w.Source != w.Target || w.InputAction != action {
				t.Fatalf("tap rule %s must name its entity as source and target: %+v", rule.ID, w)
			}
			e, ok := byID[w.Target]
			if !ok || (e.Kind != "pickup" && e.Kind != "obstacle") {
				t.Fatalf("tap rule %s targets %q", rule.ID, w.Target)
			}
			taps[w.Target] = true
		case "collision", "collected":
			t.Fatalf("tap genre must not score by contact: rule %s", rule.ID)
		}
	}
	for id, e := range byID {
		if (e.Kind == "pickup" || e.Kind == "obstacle") && !taps[id] {
			t.Fatalf("%s has no tap rule", id)
		}
	}
	if r.Mechanic() != "whack" || loadExample(t, "bubbles").Mechanic() != "pop" {
		t.Fatal("tap mechanics: goodies only is pop, goodies and hazards is whack")
	}
}

func TestCheckReportsGenreAndStyleProblems(t *testing.T) {
	cases := map[string]recipe.Recipe{
		"genre must be one of":                   {Genre: "racing", Goodies: []recipe.Actor{{Name: "g"}}},
		"style must be one of":                   {Style: "oil", Goodies: []recipe.Actor{{Name: "g"}}},
		`style "neon" does not suit the falling`: {Style: "neon", Goodies: []recipe.Actor{{Name: "g"}}},
		`style "pixel" does not suit the tap`:    {Genre: "tap", Style: "pixel", Goodies: []recipe.Actor{{Name: "g"}}},
		"tap genre needs at least one goodie":    {Genre: "tap", Hazards: []recipe.Actor{{Name: "h"}}},
		"controls for the tap genre must be tap": {Genre: "tap", Controls: "drag", Goodies: []recipe.Actor{{Name: "g"}}},
	}
	for want, r := range cases {
		r.Recipe, r.Title, r.Hero = "1", "t", recipe.Actor{Name: "h"}
		got := strings.Join(r.Check(), "\n")
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
}

// Recipes written before genres decode and compile unchanged, and the
// genre and style fields round-trip through strict decoding.
func TestGenreAndStyleDecode(t *testing.T) {
	r, err := recipe.Decode([]byte(`{"recipe":"1","title":"t","genre":"tap","style":"neon","hero":{"name":"h"},"goodies":[{"name":"g"}]}`))
	if err != nil || r.Genre != "tap" || r.Style != "neon" {
		t.Fatalf("decode: %v %+v", err, r)
	}
	out, _ := json.Marshal(&recipe.Recipe{Recipe: "1", Title: "t", Hero: recipe.Actor{Name: "h"}})
	if strings.Contains(string(out), "genre") || strings.Contains(string(out), "style") {
		t.Fatalf("empty genre and style must be omitted: %s", out)
	}
}
