package creative

import (
	"reflect"
	"strings"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// PinPlay holds whatever a model wrote to the way to play the creator
// picked, moves what they drew before adding anything, and settles in one
// go: running it again changes nothing.
func TestPinPlayFitsRolesToThePick(t *testing.T) {
	spare := Spare{Hazard: model.Element{ID: "art_cloud", Label: "rain cloud"}}
	heart, key := recipe.Actor{Name: "heart", Sprite: "el_2", Points: 1}, recipe.Actor{Name: "key", Sprite: "el_3", Points: 2}
	crab := recipe.Actor{Name: "crab", Sprite: "el_4"}
	for _, c := range []struct {
		name, play, genre string
		goodies, hazards  []recipe.Actor
		wantG, wantH      string
	}{
		{"nothing picked", "", "falling", []recipe.Actor{heart}, nil, "heart", ""},
		{"catch drops the hazard", "catch", "falling", []recipe.Actor{heart}, []recipe.Actor{crab}, "heart", ""},
		{"survive drops the goodie", "survive", "falling", []recipe.Actor{heart}, []recipe.Actor{crab}, "", "crab"},
		{"survive dodges what was drawn", "survive", "falling", []recipe.Actor{heart, key}, nil, "", "heart"},
		{"dodge turns the last goodie", "dodge", "falling", []recipe.Actor{heart, key}, nil, "heart", "key"},
		{"dodge fills from spare", "dodge", "falling", []recipe.Actor{heart}, nil, "heart", "rain cloud"},
		{"pop needs a goodie", "pop", "tap", nil, []recipe.Actor{crab}, "star", ""},
		{"whack keeps both", "whack", "tap", []recipe.Actor{heart}, []recipe.Actor{crab}, "heart", "crab"},
	} {
		doc := &model.DesignDoc{
			Elements: []model.Element{{ID: "el_1"}, {ID: "el_2"}, {ID: "el_3"}, {ID: "el_4"}},
			Recipe: &recipe.Recipe{Recipe: "1", Title: "T", Pitch: "p", Genre: c.genre, Goal: 10,
				Hero: recipe.Actor{Name: "bear", Sprite: "el_1"}, Goodies: c.goodies, Hazards: c.hazards},
		}
		PinPlay(doc, c.play, spare)
		names := func(list []recipe.Actor) string {
			var out []string
			for _, a := range list {
				out = append(out, a.Name)
			}
			return strings.Join(out, ",")
		}
		if g, h := names(doc.Recipe.Goodies), names(doc.Recipe.Hazards); g != c.wantG || h != c.wantH {
			t.Errorf("%s: goodies %q hazards %q", c.name, g, h)
		}
		if c.play != "" && doc.Recipe.Mechanic() != c.play {
			t.Errorf("%s: plays %s", c.name, doc.Recipe.Mechanic())
		}
		if p := ValidateDesign(doc); len(p) > 0 {
			t.Errorf("%s: %v", c.name, p)
		}
		before := *doc.Recipe
		PinPlay(doc, c.play, spare)
		if !reflect.DeepEqual(before, *doc.Recipe) {
			t.Errorf("%s: a second call changed %+v to %+v", c.name, before, *doc.Recipe)
		}
	}
}
