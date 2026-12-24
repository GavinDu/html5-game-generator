package recipe_test

import (
	"reflect"
	"strings"
	"testing"

	"doodlequest/internal/gameir"
	"doodlequest/internal/recipe"
)

// A painted place is a picture behind play and nothing more: the rules,
// the pieces and the controls are the ones of the plain game.
func TestAPaintedPlaceNeverChangesPlay(t *testing.T) {
	for _, name := range []string{"rocket", "reef"} {
		_, plain := compileChecked(t, loadExample(t, name), recipe.Options{GameID: "g"})
		for _, scene := range recipe.Scenes {
			r := loadExample(t, name)
			r.Scene = scene
			_, res := compileChecked(t, r, recipe.Options{GameID: "g"})
			got, want := res.IR.Scenes[0], plain.IR.Scenes[0]
			if got.BackgroundAssetID != "backdrop" || want.BackgroundAssetID != "" {
				t.Errorf("%s in %s: background %q, plain %q", name, scene, got.BackgroundAssetID, want.BackgroundAssetID)
			}
			if !reflect.DeepEqual(got.Entities, want.Entities) || !reflect.DeepEqual(res.IR.Rules, plain.IR.Rules) {
				t.Errorf("%s in %s: play changed", name, scene)
			}
		}
	}
	r := loadExample(t, "rocket")
	r.Scene, r.Bonus = "castle", "cash"
	if problems := strings.Join(r.Check(), " "); !strings.Contains(problems, "scene must be") || !strings.Contains(problems, "bonus must be") {
		t.Errorf("problems %q", problems)
	}
}

// The surprise waits out of sight, drops on a timer, pays once per drop
// and goes back to waiting.
func TestTheSurpriseDropsAndPays(t *testing.T) {
	for _, name := range []string{"rocket", "reef"} {
		for _, kind := range recipe.Bonuses {
			r := loadExample(t, name)
			r.Bonus = kind
			if kind == "heart" && len(r.Hazards) == 0 || kind == "golden" && len(r.Goodies) == 0 {
				continue
			}
			_, res := compileChecked(t, r, recipe.Options{GameID: "g"})
			var piece *gameir.Entity
			for i, e := range res.IR.Scenes[0].Entities {
				if e.ID == "bonus" {
					piece = &res.IR.Scenes[0].Entities[i]
				}
			}
			if piece == nil || piece.Position[1] >= 0 {
				t.Fatalf("%s/%s: %+v does not wait above the screen", name, kind, piece)
			}
			rules := map[string][]gameir.Action{}
			for _, rule := range res.IR.Rules {
				rules[rule.ID] = rule.Actions
			}
			if len(rules["bonus-drop"]) == 0 {
				t.Fatalf("%s/%s never drops", name, kind)
			}
			parked, paid := false, false
			for _, a := range rules["bonus-take"] {
				parked = parked || a.Type == "teleport_entity" && a.Target == "bonus"
				paid = paid || a.Type == map[string]string{"golden": "add_score", "heart": "change_health"}[kind]
			}
			if !parked || !paid {
				t.Errorf("%s/%s: taking it does %+v", name, kind, rules["bonus-take"])
			}
		}
	}
}
