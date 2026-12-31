package recipe_test

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"doodlequest/internal/gameir"
	"doodlequest/internal/recipe"
)

// walk plays a compiled adventure by its rules alone: the hero reaches
// anything that lies inside the place they are in, the rules answer, and
// nothing else is possible. pick chooses between two ways on.
type walk struct {
	t       *testing.T
	doc     *gameir.Document
	at      map[string][]float64
	shown   map[string]bool
	kind    map[string]string
	place   gameir.Place
	count   int            // of what the goal is counted on
	vars    map[string]int // everything else the rules keep
	depth   int
	visited []string
	told    []string
	done    bool
}

func newWalk(t *testing.T, doc *gameir.Document) *walk {
	w := &walk{t: t, doc: doc, at: map[string][]float64{}, shown: map[string]bool{}, vars: map[string]int{}, kind: map[string]string{}, place: doc.Scenes[0].Places[0]}
	for _, e := range doc.Scenes[0].Entities {
		w.at[e.ID], w.kind[e.ID] = e.Position, e.Kind
		w.shown[e.ID] = e.Render == nil || e.Render.Visible == nil || *e.Render.Visible
	}
	w.visited = []string{w.place.ID}
	w.run("game_start", "")
	return w
}

// within reports whether the hero can touch a thing from inside the
// place's area.
func (w *walk) within(id string, half float64) bool {
	p, a := w.at[id], w.place.Area
	return p != nil && p[0] >= a[0]-half && p[0] <= a[0]+a[2]+half && p[1] >= a[1]-half && p[1] <= a[1]+a[3]+half
}

// holds reports whether a rule's conditions are met.
func (w *walk) holds(rule gameir.Rule) bool {
	ok := true
	for _, p := range rule.Conditions {
		is, v := w.count, int(num(p.Value))
		if p.Variable != w.doc.Experience.Objective.ProgressVariable {
			is = w.vars[p.Variable]
		}
		ok = ok && (p.Operator == "eq" && is == v || p.Operator == "gte" && is >= v || p.Operator == "gt" && is > v || p.Operator == "lt" && is < v)
	}
	return ok
}

func (w *walk) run(event, target string) {
	if w.depth++; w.depth > 9 {
		w.t.Fatalf("%s sets off itself in %s at %d", event, w.place.ID, w.count)
	}
	defer func() { w.depth-- }()
	for _, rule := range w.doc.Rules {
		if rule.When.Event != event || rule.When.Target != "" && rule.When.Target != target {
			continue
		}
		if w.done || !w.holds(rule) {
			continue
		}
		for _, a := range rule.Actions {
			switch a.Type {
			case "add_variable":
				if a.Variable == w.doc.Experience.Objective.ProgressVariable {
					w.count++
				} else {
					w.vars[a.Variable]++
				}
				w.run("variable_changed", "")
			case "set_variable":
				w.vars[a.Variable] = int(num(a.Value))
				w.run("variable_changed", "")
			case "teleport_entity":
				xy := a.Value.([]any)
				w.at[a.Target] = []float64{num(xy[0]), num(xy[1])}
			case "destroy_entity":
				delete(w.at, a.Target)
			case "set_visible":
				w.shown[a.Target] = a.Value.(bool)
			case "show_text":
				w.told = append(w.told, a.Value.(string))
			case "enter_place":
				for _, p := range w.doc.Scenes[0].Places {
					if p.ID == a.Value {
						w.place = p
						w.visited = append(w.visited, p.ID)
					}
				}
			case "end_game":
				w.done = true
			}
		}
	}
}

func num(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case float64:
		return x
	}
	return math.NaN()
}

// finish plays to the end, always taking way number pick when there are two.
func (w *walk) finish(pick int) {
	for steps := 0; !w.done; steps++ {
		if steps > 400 {
			w.t.Fatalf("stuck in %s at %d after %v", w.place.ID, w.count, w.visited)
		}
		w.run("timer_elapsed", "")
		if w.done {
			return
		}
		var next string
		event := "region_entered"
		ways := []string{}
		for _, rule := range w.doc.Rules {
			id := rule.When.Target
			if rule.When.Source != "hero" || rule.When.Event != "region_entered" && rule.When.Event != "collected" || !strings.HasPrefix(id, w.place.ID+"-") || !w.within(id, 20) || !w.holds(rule) {
				continue
			}
			if strings.Contains(id, "-way-") {
				ways = append(ways, id)
				continue
			}
			if strings.HasSuffix(id, "-hello") || strings.Contains(id, "-decoy-") || strings.Contains(id, "-suspect-") || w.kind[id] == "obstacle" {
				continue
			}
			next, event = id, rule.When.Event
			break
		}
		if next == "" {
			if len(ways) == 0 {
				w.t.Fatalf("nothing to do in %s at %d after %v", w.place.ID, w.count, w.visited)
			}
			next = ways[min(pick, len(ways)-1)]
		}
		w.run(event, next)
	}
}

// Every trail of every length can be finished whichever way the player
// goes, and both ways reach the same end with the same count.
func TestAnAdventureCanBeFinishedEveryWay(t *testing.T) {
	for i, first := range recipe.PlaceKinds() {
		for goal := 1; goal <= 20; goal += 3 {
			for _, trail := range [][]recipe.Place{nil, {{Scene: first.ID}, {Scene: recipe.PlaceIDs[(i+3)%len(recipe.PlaceIDs)], Or: &recipe.Place{Scene: recipe.PlaceIDs[(i+4)%len(recipe.PlaceIDs)]}}, {Scene: "castle"}}} {
				r := &recipe.Recipe{Recipe: "1", Title: "Way", Genre: "adventure", Hero: recipe.Actor{Name: "fox"},
					Goodies: []recipe.Actor{{Name: "shell"}, {Name: "berry"}}, Hazards: []recipe.Actor{{Name: "crab"}}, Goal: goal, Trail: trail}
				if len(r.Check()) > 0 {
					continue // a choice between a wheel and things to find
				}
				if trail == nil {
					r.Trail = recipe.DefaultTrail(first.ID, goal)
				}
				_, res := compileChecked(t, r, recipe.Options{GameID: "way"})
				var ends [2]int
				for pick := range ends {
					w := newWalk(t, res.IR)
					w.finish(pick)
					ends[pick] = w.count
					if len(w.visited) != len(r.Trail) {
						t.Errorf("%s goal %d way %d went through %v, trail has %d places", first.ID, goal, pick, w.visited, len(r.Trail))
					}
					if w.count != res.IR.Experience.Objective.Target {
						t.Errorf("%s: finished at %d, objective is %d", first.ID, w.count, res.IR.Experience.Objective.Target)
					}
				}
				if ends[0] != ends[1] {
					t.Errorf("%s: the two ways are worth %v", first.ID, ends)
				}
			}
		}
	}
}

// The camera only ever moves straight: places touch, never overlap, and
// everything of a place stands inside it.
func TestPlacesTouchAndHoldTheirThings(t *testing.T) {
	_, res := compileChecked(t, loadExample(t, "shells"), recipe.Options{GameID: "g"})
	scene := res.IR.Scenes[0]
	if len(scene.Places) != 5 || scene.WorldSize[0] != 780 || scene.WorldSize[1] != 3*844 {
		t.Fatalf("places %d in a world of %v", len(scene.Places), scene.WorldSize)
	}
	seen := map[string]bool{}
	for _, p := range scene.Places {
		key := fmt.Sprint(p.Bounds[:2])
		if seen[key] {
			t.Errorf("%s lies on another place", p.ID)
		}
		seen[key] = true
	}
	kelp, grotto, reef, castle := scene.Places[2], scene.Places[3], scene.Places[1], scene.Places[4]
	if kelp.Bounds[0] != reef.Bounds[0] || grotto.Bounds[1] != reef.Bounds[1] || kelp.Bounds[1] != castle.Bounds[1] || grotto.Bounds[0] != castle.Bounds[0] {
		t.Errorf("the choice is not a square: %v %v %v %v", reef.Bounds, kelp.Bounds, grotto.Bounds, castle.Bounds)
	}
	places := map[string]gameir.Place{}
	for _, p := range scene.Places {
		places[p.ID] = p
	}
	for _, e := range scene.Entities {
		id, _, ok := strings.Cut(e.ID, "-")
		p, known := places[id]
		if !ok || !known || e.Position[1] < 0 {
			continue
		}
		b := p.Bounds
		if e.Position[0]-e.Size[0]/2 < b[0]-1 || e.Position[0]+e.Size[0]/2 > b[0]+b[2]+1 || e.Position[1] < b[1] || e.Position[1] > b[1]+b[3] {
			t.Errorf("%s at %v (%v) sticks out of %v", e.ID, e.Position, e.Size, b)
		}
	}
}

// A creator's own story is told in order, whatever way is taken, in place
// of what the places say.
func TestAnAdventureTellsTheCreatorsStory(t *testing.T) {
	for lines := 1; lines <= recipe.MaxStory; lines++ {
		r := loadExample(t, "shells")
		for i := 0; i < lines; i++ {
			r.Story = append(r.Story, fmt.Sprintf("Line %d.", i+1))
		}
		_, res := compileChecked(t, r, recipe.Options{GameID: "g"})
		for pick := 0; pick < 2; pick++ {
			w := newWalk(t, res.IR)
			w.finish(pick)
			var told []string
			for _, line := range w.told {
				if strings.HasPrefix(line, "Line ") {
					told = append(told, line)
				}
			}
			if !reflect.DeepEqual(told, r.Story) {
				t.Errorf("%d lines, way %d: told %v", lines, pick, told)
			}
		}
	}
}

func TestCheckReportsTrailProblems(t *testing.T) {
	or := func(a, b string) recipe.Place { return recipe.Place{Scene: a, Or: &recipe.Place{Scene: b}} }
	for want, trail := range map[string][]recipe.Place{
		"goes through 2 to 6": {{Scene: "reef"}},
		"must be one of":      {{Scene: "reef"}, {Scene: "volcano"}},
		"starts and ends":     {or("reef", "kelp"), {Scene: "castle"}},
		"right after another": {{Scene: "ship"}, or("reef", "kelp"), or("grotto", "moon"), {Scene: "castle"}},
		"same place twice":    {{Scene: "ship"}, or("reef", "reef"), {Scene: "castle"}},
		"not worth the same":  {{Scene: "moon"}, or("ship", "reef"), {Scene: "castle"}},
		"something to find":   {{Scene: "ship"}, {Scene: "ship"}},
		"offer two places":    {{Scene: "ship"}, {Scene: "reef", Or: &recipe.Place{Scene: "kelp", Or: &recipe.Place{Scene: "moon"}}}, {Scene: "castle"}},
	} {
		r := loadExample(t, "shells")
		r.Trail = trail
		if got := strings.Join(r.Check(), "; "); !strings.Contains(got, want) {
			t.Errorf("trail %+v: problems %q, want %q", trail, got, want)
		}
	}
	r := loadExample(t, "rocket")
	r.Trail = recipe.DefaultTrail("ship", 9)
	if got := strings.Join(r.Check(), "; "); !strings.Contains(got, "only for the adventure genre") {
		t.Errorf("problems %q", got)
	}
}
