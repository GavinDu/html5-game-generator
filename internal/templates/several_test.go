package templates

import (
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
		kinds := []string{""}
		if m.ID == "quest" || m.ID == "wander" {
			kinds = nil
			for _, a := range recipe.Adventures() {
				if a.Suits(m.Hazards) {
					kinds = append(kinds, a.ID)
				}
			}
		}
		for _, kind := range kinds {
			t.Run(play+"/"+kind, func(t *testing.T) {
				t.Parallel()
				everyPick(t, m, kind)
			})
		}
	}
}

func everyPick(t *testing.T, m recipe.GenreMechanic, kind string) {
	play := m.ID
	for i, level := range creative.Levels {
		for j, length := range creative.Lengths {
			if kind != "" && kind != recipe.Friends && (i+j)%2 != 0 {
				continue // every level and every length, not every pair of them
			}
			for _, trail := range [][]string{nil, {"castle"}, {"meadow", "sweets"}, {"ship", "reef", "kelp", "grotto", "castle"}} {
				if trail != nil && kind == "" {
					continue
				}
				for n := 1; n <= 4; n++ {
					p := Pick{Play: play, Pack: "garden", Level: level.ID, Length: length.ID, Trail: trail, Adventure: kind}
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
