package recipe_test

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"doodlequest/internal/gameir"
	"doodlequest/internal/recipe"
	"doodlequest/internal/validator"
)

func actsRecipe() *recipe.Recipe {
	return &recipe.Recipe{Recipe: "1", Title: "Kite Weather", Hero: recipe.Actor{Name: "kite"},
		Goodies: []recipe.Actor{{Name: "cloud puff", Points: 1}, {Name: "sunbeam", Points: 2}}, Hazards: []recipe.Actor{{Name: "crow"}}, Lives: 3, Goal: 12,
		Story: []string{"The wind picks up.", "Crows!", "The top of the sky."},
		Acts: []recipe.Act{
			{Speed: "gentle", Rows: []string{"..o..", ".o...", "o..x.", "...o.", "x..o."}},
			{Speed: "steady", Rows: []string{".x.O.", "o....", ".o.x.", "..x.o", "o...x", "....."}},
			{Speed: "quick", Rows: []string{"x.o.x", "..O..", "ox...", ".o.x.", "..o.x"}},
		}}
}

func TestActsAreCheckedAsDrawn(t *testing.T) {
	if p := actsRecipe().Check(); len(p) > 0 {
		t.Fatalf("a fair drawing has problems: %v", p)
	}
	for name, c := range map[string]struct {
		change func(r *recipe.Recipe)
		want   string
	}{
		"one act":          {func(r *recipe.Recipe) { r.Acts = r.Acts[:1] }, "2 to 4 acts"},
		"a narrow row":     {func(r *recipe.Recipe) { r.Acts[1].Rows[0] = ".x.O" }, "must be 5 characters"},
		"a strange letter": {func(r *recipe.Recipe) { r.Acts[1].Rows[0] = ".x.G." }, "must be 5 characters"},
		"trouble at once":  {func(r *recipe.Recipe) { r.Acts[0].Rows[1] = ".o.x." }, "find the controls"},
		"a full row":       {func(r *recipe.Recipe) { r.Acts[2].Rows[0] = "xxx.o" }, "too full"},
		"nothing to get":   {func(r *recipe.Recipe) { r.Acts[1].Rows = []string{"x....", ".x...", "..x..", "...x.", "....x"} }, "at least 3 things"},
		"dead air":         {func(r *recipe.Recipe) { r.Acts[1].Rows[1], r.Acts[1].Rows[2] = ".....", "....." }, "empty rows"},
		"never faster":     {func(r *recipe.Recipe) { r.Acts[2].Speed = "gentle" }, "faster than the first"},
		"unknown speed":    {func(r *recipe.Recipe) { r.Acts[2].Speed = "warp" }, "speed must be one of"},
		"no hazards":       {func(r *recipe.Recipe) { r.Hazards = nil }, "no hazards"},
		"a genre without":  {func(r *recipe.Recipe) { r.Genre, r.Style = "grow", "" }, "has no acts"},
		"too much to count": {func(r *recipe.Recipe) {
			for i := range r.Acts {
				r.Acts[i].Rows = []string{"oo...", ".oo..", "..oo.", "...oo", "oo...", ".oo..", "..oo.", "...oo"}
			}
		}, "at most 44"},
	} {
		r := actsRecipe()
		c.change(r)
		if got := strings.Join(r.Check(), "; "); !strings.Contains(got, c.want) {
			t.Errorf("%s: %q does not say %q", name, got, c.want)
		}
	}
	// A wall the runner cannot get round in one step.
	r := actsRecipe()
	r.Genre = "runner"
	r.Acts = []recipe.Act{
		{Speed: "steady", Rows: []string{"o..", ".o.", "..o", ".o.", "o.."}},
		{Speed: "quick", Rows: []string{"xxo", "o..", "oxx", "xxo", "o.."}},
	}
	if got := strings.Join(r.Check(), "; "); !strings.Contains(got, "no safe way") {
		t.Fatalf("a wall was not seen: %q", got)
	}
}

// Every drawing that passes the checks compiles to a game that passes the
// platform's own, in every genre that has acts.
func TestAnyFairDrawingCompiles(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	made := 0
	for try := 0; made < 300 && try < 60000; try++ {
		genre := []string{"falling", "tap", "runner"}[try%3]
		r := actsRecipe()
		r.Genre, r.Style, r.Goal = genre, "", 5+rng.Intn(50)
		r.Pace = recipe.Paces[rng.Intn(3)]
		r.Bonus = []string{"", "golden", "heart"}[rng.Intn(3)]
		switch rng.Intn(4) {
		case 0:
			if genre == "falling" {
				r.Goodies, r.Bonus = nil, "" // survive
				r.Goal = 15 + rng.Intn(60)
			}
		case 1:
			r.Hazards, r.Lives = nil, 0
		}
		r.Acts = randomActs(rng, recipe.ActColumns(genre), len(r.Goodies) > 0, len(r.Hazards) > 0)
		if len(r.Check()) > 0 {
			continue
		}
		made++
		res, err := recipe.Compile(r, recipe.Options{GameID: "drawn"})
		if err != nil {
			t.Fatal(err)
		}
		if err := gameir.Validate(res.IR); err != nil {
			t.Fatalf("%+v: %v", r.Acts, err)
		}
		if p := validator.ExperienceProblems(res.IR); len(p) > 0 {
			t.Fatalf("%s %+v: %v", r.Mechanic(), r.Acts, p)
		}
		for _, rule := range res.IR.Rules {
			if len(rule.Actions) > 16 {
				t.Fatalf("rule %s has %d actions", rule.ID, len(rule.Actions))
			}
		}
	}
	if made < 300 {
		t.Fatalf("only %d drawings were fair", made)
	}
}

func randomActs(rng *rand.Rand, cols int, goodies, hazards bool) []recipe.Act {
	acts := make([]recipe.Act, 2+rng.Intn(3))
	for i := range acts {
		acts[i].Speed = recipe.ActSpeeds[min(i, 3)]
		for j := 0; j < 5+rng.Intn(4); j++ {
			row := []byte(strings.Repeat(".", cols))
			if goodies && rng.Float64() < 0.8 {
				row[rng.Intn(cols)] = "ooO"[rng.Intn(3)]
			}
			if hazards && rng.Float64() < 0.5 && (i > 0 || j > 1) {
				row[rng.Intn(cols)] = 'x'
			}
			acts[i].Rows = append(acts[i].Rows, string(row))
		}
	}
	return acts
}

func TestActsTakeTurnsAndKeepTheirShape(t *testing.T) {
	res, err := recipe.Compile(actsRecipe(), recipe.Options{GameID: "kite"})
	if err != nil {
		t.Fatal(err)
	}
	again, _ := recipe.Compile(actsRecipe(), recipe.Options{GameID: "kite"})
	if fmt.Sprint(res.IR.Rules) != fmt.Sprint(again.IR.Rules) {
		t.Fatal("the same recipe compiled to two games")
	}
	ramp := res.IR.Experience.Pacing.Ramp
	if len(ramp) != 3 || ramp[0].SpeedMul != 0.8 || ramp[2].SpeedMul != 1.2 {
		t.Fatalf("the declared ramp is not the acts': %+v", ramp)
	}
	begins := map[string]int{}
	for _, rule := range res.IR.Rules {
		if strings.HasPrefix(rule.ID, "act-") {
			begins[rule.ID[:5]]++
		}
	}
	if len(begins) != 2 {
		t.Fatalf("want act 2 and act 3 to begin, got %v", begins)
	}
	c := actsRecipe().Clone()
	c.Acts[0].Rows[0] = "....."
	if actsRecipe().Acts[0].Rows[0] == "....." || res.IR == nil {
		t.Fatal("a clone shares its rows")
	}
}

// A drawing with the slips a model makes becomes one that passes, and a good
// one is left exactly as it is.
func TestMendActs(t *testing.T) {
	base := func(genre string, acts ...recipe.Act) *recipe.Recipe {
		return &recipe.Recipe{Recipe: "1", Title: "t", Hero: recipe.Actor{Name: "cat"}, Goodies: []recipe.Actor{{Name: "fish"}}, Hazards: []recipe.Actor{{Name: "crab"}}, Genre: genre, Goal: 20, Acts: acts}
	}
	good := base("", recipe.Act{Speed: "gentle", Rows: []string{"..o..", ".o...", "o..x.", ".x.o.", "...o.", "x.O.."}}, recipe.Act{Speed: "quick", Rows: []string{"o.x..", "..o.x", "x..o.", ".x..O", "...o.", "x.o.."}})
	was := good.Clone()
	good.MendActs()
	if problems := good.Check(); len(problems) > 0 || !reflect.DeepEqual(good.Acts, was.Acts) {
		t.Errorf("a good drawing was changed: %v %v", good.Acts, problems)
	}
	full := []string{"o.o.x", "x.o.o", "o.x.O", "xo.ox", "x.oo.", "oo.xx", "O..ox", "x.o.o", "oox.x", "x.o.O"}
	for name, r := range map[string]*recipe.Recipe{
		"trouble at once":         base("", recipe.Act{Speed: "gentle", Rows: []string{"x.o..", ".x.o.", "o..x.", ".x.o.", "...o."}}, recipe.Act{Speed: "quick", Rows: was.Acts[1].Rows}),
		"too many things":         base("", recipe.Act{"gentle", full}, recipe.Act{"steady", full}, recipe.Act{"quick", full}),
		"rows too full":           base("", recipe.Act{Speed: "gentle", Rows: []string{"ooooo", "o.o.o", "o.xxx", ".x.o.", "...o."}}, recipe.Act{Speed: "quick", Rows: was.Acts[1].Rows}),
		"a hole":                  base("", recipe.Act{Speed: "gentle", Rows: []string{"..o..", ".....", ".....", ".....", "..o..", "x..o.", "...o.", "o..x."}}, recipe.Act{Speed: "quick", Rows: was.Acts[1].Rows}),
		"not faster":              base("", recipe.Act{Speed: "quick", Rows: was.Acts[0].Rows}, recipe.Act{Speed: "steady", Rows: was.Acts[1].Rows}),
		"rush all along":          base("", recipe.Act{Speed: "rush", Rows: was.Acts[0].Rows}, recipe.Act{Speed: "Rush ", Rows: was.Acts[1].Rows}),
		"a place short":           base("", recipe.Act{Speed: "slow", Rows: []string{"..o.", ".o..", "o..x.", ".x.O.", "...0."}}, recipe.Act{Speed: "quick", Rows: was.Acts[1].Rows}),
		"other signs for nothing": base("", recipe.Act{Speed: "gentle", Rows: []string{"--o--", "_o___", "o..X.", ".x.o.", "...o."}}, recipe.Act{Speed: "quick", Rows: was.Acts[1].Rows}),
		"no way through":          base(recipe.GenreRunner, recipe.Act{Speed: "gentle", Rows: []string{"o..", "..o", "xx.", ".xx", "o..", "xx.", ".xx"}}, recipe.Act{Speed: "quick", Rows: []string{"xo.", ".xx", "xx.", "o.x", "..o"}}),
	} {
		r.MendActs()
		if problems := r.Check(); len(problems) > 0 {
			t.Errorf("%s: %v\n%v", name, problems, r.Acts)
		}
	}
	wide := base("", recipe.Act{Speed: "gentle", Rows: []string{"........", "...o....", ".o......", "......o.", "o......."}}, was.Acts[1])
	if wide.MendActs(); len(wide.Check()) == 0 {
		t.Error("a level of another width was accepted")
	}
}
