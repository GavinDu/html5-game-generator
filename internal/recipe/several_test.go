package recipe_test

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"doodlequest/internal/gameir"
	"doodlequest/internal/recipe"
)

func actors(names ...string) []recipe.Actor {
	var out []recipe.Actor
	for _, n := range names {
		out = append(out, recipe.Actor{Name: n})
	}
	return out
}

// With more kinds of thing than places, a place asks for several: it says
// how many of each, its bubble fills in the one that was found, and the
// journey still ends on the same count either way.
func TestAPlaceCanAskForSeveralKinds(t *testing.T) {
	for _, trail := range [][]recipe.Place{
		{{Scene: "ship"}, {Scene: "castle"}},
		{{Scene: "meadow"}, {Scene: "sweets"}},
		{{Scene: "meadow"}, {Scene: "sweets", Or: &recipe.Place{Scene: "hollow"}}, {Scene: "moon"}},
	} {
		r := &recipe.Recipe{Recipe: "1", Title: "Way", Genre: "adventure", Hero: recipe.Actor{Name: "fox"},
			Goodies: actors("shell", "berry", "star", "apple"), Hazards: actors("crab", "bee", "sock"), Goal: 5, Trail: trail}
		_, res := compileChecked(t, r, recipe.Options{GameID: "way"})
		var said []string
		for _, rule := range res.IR.Rules {
			for _, a := range rule.Actions {
				if line, ok := a.Value.(string); ok && a.Type == "show_text" {
					said = append(said, line)
				}
			}
		}
		asks := strings.Join(said, " ")
		if !strings.Contains(asks, " and ") || strings.ContainsAny(asks, "{}") || strings.Contains(asks, "1 shells") || strings.Contains(asks, "1 berries") {
			t.Errorf("%v: asks %q", trail, said)
		}
		for pick := 0; pick < 2; pick++ {
			w := newWalk(t, res.IR)
			w.finish(pick)
			for id, on := range w.shown {
				if at, _, _ := strings.Cut(id, "-"); strings.Contains(id, "-got-") && slices.Contains(w.visited, at) && !on {
					t.Errorf("%v way %d: %s was found and its bubble does not show it", trail, pick, id)
				}
			}
		}
	}
}

// Every basket is on the screen, big enough for a finger, clear of the others
// and below the line, however many kinds there are to sort.
func TestBasketsHaveRoom(t *testing.T) {
	for goodies := 1; goodies <= recipe.MaxGoodies; goodies++ {
		for hazards := 0; hazards <= recipe.MaxHazards; hazards++ {
			r := &recipe.Recipe{Recipe: "1", Title: "Sort", Genre: "sort", Hero: recipe.Actor{Name: "cat"},
				Goodies: actors("a", "b", "c", "d")[:goodies], Hazards: actors("e", "f", "g")[:hazards]}
			_, res := compileChecked(t, r, recipe.Options{GameID: "g"})
			var bins []gameir.Entity
			line := 0.0
			for _, e := range res.IR.Scenes[0].Entities {
				var k int
				if n, _ := fmt.Sscanf(e.ID, "bin-%d", &k); n == 1 && e.ID == fmt.Sprintf("bin-%d", k) {
					bins = append(bins, e)
				}
				if e.ID == "line" {
					line = e.Position[1]
				}
			}
			if want := max(2, goodies+hazards); len(bins) != want {
				t.Fatalf("%d+%d kinds have %d baskets", goodies, hazards, len(bins))
			}
			for i, a := range bins {
				w, x, y := a.Size[0]/2, a.Position[0], a.Position[1]
				if a.Size[0] < 48 || x-w < 0 || x+w > 390 || y+w > 844-8 || y-w < line {
					t.Errorf("%d+%d kinds: basket %d at %v is %v", goodies, hazards, i+1, a.Position, a.Size)
				}
				for _, b := range bins[:i] {
					if math.Abs(b.Position[0]-x) < 2*w && math.Abs(b.Position[1]-y) < 2*w {
						t.Errorf("%d+%d kinds: baskets overlap at %v and %v", goodies, hazards, a.Position, b.Position)
					}
				}
			}
		}
	}
}
