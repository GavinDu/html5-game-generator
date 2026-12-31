package templates

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// four things to collect and three to avoid, the most a game takes.
var (
	fourToCatch  = []string{"more/fish", "more/bone", "more/yarn", "more/apple"}
	threeToDodge = []string{"more/crab", "more/bee", "more/sock"}
)

// met lists the pictures a player comes across as pickups and obstacles, by
// asset, on a way through an adventure (0 or 1) or in any other game.
func met(doc *gameir.Document, way int) map[string]bool {
	out := map[string]bool{}
	skip := map[string]bool{}
	steps := map[int][]string{}
	for _, p := range doc.Scenes[0].Places {
		steps[p.Step] = append(steps[p.Step], p.ID)
	}
	for _, ids := range steps {
		if len(ids) > 1 {
			skip[ids[1-way]] = true
		}
	}
	at := func(entity string) string {
		for _, p := range doc.Scenes[0].Places {
			if len(entity) > len(p.ID) && entity[:len(p.ID)+1] == p.ID+"-" {
				return p.ID
			}
		}
		return ""
	}
	for _, e := range doc.Scenes[0].Entities {
		if !skip[at(e.ID)] {
			out[e.AssetID] = true
		}
	}
	for _, r := range doc.Rules {
		for _, a := range r.Actions {
			if a.Type == "set_asset" && !skip[at(a.Target)] {
				out[a.AssetID] = true
			}
		}
	}
	return out
}

// The promise of several picks: every one of them is met, in every way to
// play that asks for it, at every level and length, whichever way an
// adventure is walked.
func TestEveryPickIsInTheGame(t *testing.T) {
	for _, play := range Plays {
		_, m, _ := recipe.LookupMechanic(play)
		for _, level := range creative.Levels {
			for _, length := range creative.Lengths {
				for _, trail := range [][]string{nil, {"castle"}, {"meadow", "sweets"}, {"ship", "reef", "kelp", "grotto", "castle"}} {
					if trail != nil && m.ID != "quest" && m.ID != "wander" {
						continue
					}
					for n := 1; n <= 4; n++ {
						p := Pick{Play: play, Pack: "garden", Level: level.ID, Length: length.ID, Trail: trail}
						if m.Goodies {
							p.Catch = fourToCatch[:n]
						}
						if m.Hazards {
							p.Dodge = threeToDodge[:min(n, 3)]
						}
						r := made(t, p, "")
						creative.OwnLevel(&model.DesignDoc{Recipe: r}, creative.SpecRequest{Play: play, Feel: Feel(p)}, int64(n))
						res, err := recipe.Compile(r, recipe.Options{GameID: "g"})
						if err != nil {
							t.Fatal(err)
						}
						if err := gameir.Validate(res.IR); err != nil {
							t.Fatalf("%+v: %v", p, err)
						}
						for way := 0; way < 2; way++ {
							seen := met(res.IR, way)
							for _, ref := range slices.Concat(p.Catch, p.Dodge) {
								if id := byRef[ref].Element("").ID; !seen[id] {
									t.Errorf("%s %s %s %v, %d picks, way %d: %s is not in it", play, level.ID, length.ID, trail, n, way, ref)
								}
							}
						}
					}
				}
			}
		}
	}
}

// An app from before several troubles could be picked sends one as a plain
// string, and gets one back.
func TestOneThingToAvoidIsStillAString(t *testing.T) {
	for in, want := range map[string]string{
		`{"dodge":"more/crab"}`:              `{"dodge":"more/crab"}`,
		`{"dodge":["more/crab"]}`:            `{"dodge":"more/crab"}`,
		`{"dodge":["more/crab","more/bee"]}`: `{"dodge":["more/crab","more/bee"]}`,
		`{"dodge":""}`:                       `{}`,
		`{"dodge":null}`:                     `{}`,
		`{}`:                                 `{}`,
	} {
		var p Pick
		if err := json.Unmarshal([]byte(in), &p); err != nil {
			t.Errorf("%s: %v", in, err)
		}
		if out, _ := json.Marshal(p); string(out) != want {
			t.Errorf("%s became %s, want %s", in, out, want)
		}
	}
	if err := json.Unmarshal([]byte(`{"dodge":7}`), new(Pick)); err == nil {
		t.Error("a number is nothing to avoid")
	}
}

// What a creator picked joins their own pictures, once and as far as there
// is room, and their pictures come first.
func TestPicksJoinTheirPictures(t *testing.T) {
	doc := func(goodies, hazards int) *model.DesignDoc {
		r := &recipe.Recipe{Recipe: "1", Title: "Ours", Genre: "adventure", Hero: recipe.Actor{Name: "Mochi", Sprite: "el_1"}}
		d := &model.DesignDoc{Recipe: r, Gist: &model.Gist{}}
		add := func(role string, list *[]recipe.Actor, points int) {
			id := fmt.Sprintf("el_%d", len(d.Elements)+2)
			d.Elements = append(d.Elements, model.Element{ID: id, Label: id, Kind: "prop"})
			d.Gist.Subjects = append(d.Gist.Subjects, model.GistSubject{Name: id, ElementID: id, Picture: true, Role: role, RoleFrom: "creator"})
			*list = append(*list, recipe.Actor{Name: id, Sprite: id, Points: points})
		}
		for i := 0; i < goodies; i++ {
			add("goodie", &r.Goodies, 1)
		}
		for i := 0; i < hazards; i++ {
			add("hazard", &r.Hazards, 0)
		}
		return d
	}
	for _, c := range []struct{ goodies, hazards, wantGoodies, wantHazards int }{{0, 0, 4, 3}, {1, 1, 4, 3}, {3, 2, 4, 3}, {4, 3, 4, 3}} {
		d := doc(c.goodies, c.hazards)
		spare := Spare(Pick{Play: "quest", Pack: "home", Catch: fourToCatch, Dodge: threeToDodge})
		for pass := 0; pass < 2; pass++ {
			creative.PinPlay(d, "quest", spare)
			if len(d.Recipe.Goodies) != c.wantGoodies || len(d.Recipe.Hazards) != c.wantHazards {
				t.Errorf("%+v, pass %d: %d to collect and %d to avoid", c, pass, len(d.Recipe.Goodies), len(d.Recipe.Hazards))
			}
		}
		for i := 0; i < c.goodies; i++ {
			if d.Recipe.Goodies[i].Sprite != fmt.Sprintf("el_%d", i+2) {
				t.Errorf("%+v: their picture made room for %+v", c, d.Recipe.Goodies[i])
			}
		}
		for _, a := range slices.Concat(d.Recipe.Goodies, d.Recipe.Hazards) {
			if !slices.ContainsFunc(d.Elements, func(e model.Element) bool { return e.ID == a.Sprite }) {
				t.Errorf("%s has no picture", a.Name)
			}
		}
	}
	// Nothing picked adds nothing.
	d := doc(1, 1)
	creative.PinPlay(d, "quest", Spare(Pick{Play: "quest", Pack: "home"}))
	if len(d.Recipe.Goodies) != 1 || len(d.Recipe.Hazards) != 1 {
		t.Errorf("their world joined their pictures: %+v", d.Recipe)
	}
}

// A new game is an adventure, and every other way to play is kept apart.
func TestAnAdventureIsTheDefault(t *testing.T) {
	p, _, _ := Resolve(Pick{Pack: "ocean"}, "")
	if p.Play != "quest" || Advanced("quest") || Advanced("wander") || !Advanced("catch") || !Advanced("sort") {
		t.Errorf("made %q", p.Play)
	}
	if p, _, _ := Resolve(Pick{Pack: "ocean"}, "tap"); p.Play != "pop" {
		t.Errorf("a tapping game plays %q", p.Play)
	}
}
