package recipe_test

import (
	"strings"
	"testing"

	"doodlequest/internal/recipe"
)

// Every kind of adventure can be finished from every place, at every length,
// with and without trouble, whichever way the player goes; both ways are
// worth the same, and nothing sets itself off.
func TestEveryKindOfAdventureCanBeFinished(t *testing.T) {
	for _, a := range recipe.Adventures() {
		t.Run(a.ID, func(t *testing.T) {
			t.Parallel()
			for i, first := range recipe.PlaceKinds() {
				for goal := 2; goal <= 20; goal += 6 {
					for trouble := 0; trouble <= 3; trouble++ {
						if !a.Suits(trouble > 0) || (i+trouble+goal/6)%2 != 0 { // half of them, evenly
							continue
						}
						r := &recipe.Recipe{Recipe: "1", Title: "Way", Genre: "adventure", Adventure: a.ID, Hero: recipe.Actor{Name: "fox"}, Scene: "garden",
							Goodies: []recipe.Actor{{Name: "shell"}, {Name: "berry"}, {Name: "leaf"}}[:1+i%3], Hazards: []recipe.Actor{{Name: "crab"}, {Name: "bee"}, {Name: "spider"}}[:trouble],
							Goal: goal, Trail: recipe.DefaultTrail(first.ID, goal), Risk: recipe.Risks[i%2]}
						if goal == 8 {
							r.Trail = []recipe.Place{{Scene: first.ID}, {Scene: recipe.PlaceIDs[(i+3)%len(recipe.PlaceIDs)]}}
						}
						if len(r.Check()) > 0 {
							continue
						}
						_, res := compileChecked(t, r, recipe.Options{GameID: "way"})
						for pick := 0; pick < 2; pick++ {
							w := newWalk(t, res.IR)
							w.finish(pick)
							if len(w.visited) != len(r.Trail) || w.count != res.IR.Experience.Objective.Target {
								t.Errorf("%s goal %d, %d hazards, way %d: %d of %d after %v", first.ID, goal, trouble, pick, w.count, res.IR.Experience.Objective.Target, w.visited)
							}
							for _, line := range w.told {
								if strings.ContainsAny(line, "{}") {
									t.Errorf("says %q", line)
								}
							}
						}
					}
				}
			}
		})
	}
}

// What a creator needs to know about each kind is there, and what is wrong
// is said.
func TestAdventuresAreToldAndChecked(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range recipe.Adventures() {
		r := &recipe.Recipe{Genre: "adventure", Adventure: a.ID, Hero: recipe.Actor{Name: "little brave explorer"},
			Goodies: []recipe.Actor{{Name: "strawberry"}}, Hazards: []recipe.Actor{{Name: "vacuum cleaner"}}}
		if a.Name == "" || len(a.Blurb) > 80 || len(a.Words) < 5 || seen[a.Name] {
			t.Errorf("%s: name %q, blurb %q, words %v", a.ID, a.Name, a.Blurb, a.Words)
		}
		seen[a.Name] = true
		if a.ID == recipe.Friends {
			continue
		}
		win, lose := r.AdventureEnds()
		for _, line := range []string{r.AdventureTitle(), r.AdventurePitch(), win, lose, a.Label, a.Hint} {
			if line == "" || line != a.Label && strings.ContainsAny(line, "{}") {
				t.Errorf("%s says %q", a.ID, line)
			}
		}
	}
	bad := &recipe.Recipe{Recipe: "1", Title: "T", Genre: "adventure", Adventure: "sudoku", Hero: recipe.Actor{Name: "fox"}, Goodies: []recipe.Actor{{Name: "leaf"}}, Goal: 9}
	for _, want := range []string{"adventure must be one of", "needs at least one hazard", "only for the adventure genre"} {
		if got := strings.Join(bad.Check(), "; "); !strings.Contains(got, want) {
			t.Errorf("problems %q lack %q", got, want)
		}
		if bad.Adventure == "sudoku" {
			bad.Adventure = recipe.Escape
		} else {
			bad.Genre, bad.Adventure = "falling", recipe.Rescue
		}
	}
}
