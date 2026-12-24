package recipe_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"doodlequest/internal/gameir"
	"doodlequest/internal/recipe"
	"doodlequest/internal/validator"
)

var update = flag.Bool("update", false, "rewrite golden IR files and the checked-in recipe schema")

// compileChecked compiles a recipe and asserts the published form of its
// IR (the JSON bytes, not the in-memory struct) passes strict structural
// validation and every platform experience check.
func compileChecked(t *testing.T, r *recipe.Recipe, opts recipe.Options) ([]byte, *recipe.Result) {
	t.Helper()
	res, err := recipe.Compile(r, opts)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	raw, err := json.MarshalIndent(res.IR, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	doc, err := gameir.DecodeAndValidate(raw)
	if err != nil {
		t.Fatalf("compiled IR fails gameir validation: %v", err)
	}
	if problems := validator.ExperienceProblems(doc); len(problems) > 0 {
		t.Fatalf("compiled IR fails experience checks:\n%s", strings.Join(problems, "\n"))
	}
	return raw, res
}

func TestExamplesCompileToValidGoldenIR(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.recipe.json")
	if len(files) < 5 {
		t.Fatalf("want an example per mechanic, found %d", len(files))
	}
	mechanics := map[string]bool{}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".recipe.json")
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			r, err := recipe.Decode(data)
			if err != nil {
				t.Fatal(err)
			}
			if p := r.Check(); len(p) > 0 {
				t.Fatalf("example has problems: %v", p)
			}
			mechanics[r.Mechanic()] = true
			raw, _ := compileChecked(t, r, recipe.Options{GameID: name, Drawn: map[string]bool{"el_1": true}})
			golden := filepath.Join("testdata", name+".ir.json")
			if *update {
				if err := os.WriteFile(golden, append(raw, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("missing golden %s (run go test ./internal/recipe -update): %v", golden, err)
			}
			if !bytes.Equal(bytes.TrimSpace(want), bytes.TrimSpace(raw)) {
				t.Fatalf("%s changed; review the diff and run with -update if intended", golden)
			}
			t.Logf("recipe %d bytes -> IR %d bytes (compact JSON %d)", len(bytes.TrimSpace(data)), len(raw), compactLen(t, raw))
		})
	}
	for _, g := range recipe.Genres() {
		for _, m := range g.Mechanics {
			if !mechanics[m.ID] {
				t.Errorf("no example covers the %s genre's %q mechanic", g.ID, m.ID)
			}
		}
	}
}

// Every combination of roles, pace, controls and (including out-of-range)
// numbers must compile to IR that passes validation and the experience
// checks. This is the "valid by construction" claim, tested exhaustively.
func TestEveryRecipeShapeCompiles(t *testing.T) {
	count := 0
	for _, genre := range recipe.Genres() {
		for goodies := 0; goodies <= recipe.MaxGoodies; goodies++ {
			for hazards := 0; hazards <= recipe.MaxHazards; hazards++ {
				if goodies == 0 && (hazards == 0 || genre.ID != "falling") {
					continue
				}
				for _, pace := range append([]string{""}, recipe.Paces...) {
					for _, controls := range append([]string{""}, genre.Controls...) {
						for _, goal := range []int{0, 1, 5, 12, 30, 45, 90, 500} {
							for _, lives := range []int{0, 1, 3, 99} {
								r := &recipe.Recipe{Recipe: "1", Title: "Shape test", Genre: genre.ID, Hero: recipe.Actor{Name: "hero"}, Pace: pace, Controls: controls, Goal: goal, Lives: lives}
								for i := 0; i < goodies; i++ {
									r.Goodies = append(r.Goodies, recipe.Actor{Name: fmt.Sprintf("goodie %d", i), Points: i*3 - 1})
								}
								for i := 0; i < hazards; i++ {
									r.Hazards = append(r.Hazards, recipe.Actor{Name: fmt.Sprintf("hazard %d", i)})
								}
								name := fmt.Sprintf("%s-g%d-h%d-%s-%s-goal%d-lives%d", genre.ID, goodies, hazards, pace, controls, goal, lives)
								t.Run(name, func(t *testing.T) { compileChecked(t, r, recipe.Options{GameID: "shape"}) })
								count++
							}
						}
					}
				}
			}
		}
	}
	t.Logf("%d recipe shapes compiled and validated", count)
}

func TestCompileIsDeterministic(t *testing.T) {
	data, _ := os.ReadFile("testdata/rocket.recipe.json")
	r, _ := recipe.Decode(data)
	a, _ := compileChecked(t, r, recipe.Options{GameID: "g1"})
	b, _ := compileChecked(t, r, recipe.Options{GameID: "g1"})
	if !bytes.Equal(a, b) {
		t.Fatal("same recipe compiled to different IR")
	}
}

func TestCompileDoesNotMutateRecipe(t *testing.T) {
	r := &recipe.Recipe{Recipe: "1", Title: "  Spaces  ", Hero: recipe.Actor{Name: "cat"}, Goodies: []recipe.Actor{{Name: "fish"}}}
	before, _ := json.Marshal(r)
	compileChecked(t, r, recipe.Options{GameID: "g"})
	after, _ := json.Marshal(r)
	if !bytes.Equal(before, after) {
		t.Fatalf("compile changed its input:\n%s\n%s", before, after)
	}
}

func TestCheckReportsEveryProblemAtOnce(t *testing.T) {
	r := &recipe.Recipe{
		Recipe: "2", Hero: recipe.Actor{Sprite: "bad sprite!"}, Pace: "turbo", Controls: "tilt", Sky: "blue",
		Hazards: []recipe.Actor{{Name: "a"}, {Name: "b"}, {Name: "c", Points: 2}},
	}
	got := strings.Join(r.Check(), "\n")
	for _, want := range []string{
		`recipe must be "1"`, "title is required", "hero.name is required", `hero.sprite "bad sprite!"`,
		"at most 2 hazards", "hazards[2].points is only for goodies", "pace must be one of",
		"controls must be one of", "sky must be a hex color",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("problems missing %q:\n%s", want, got)
		}
	}
	if _, err := recipe.Compile(r, recipe.Options{GameID: "g"}); err == nil {
		t.Fatal("compile accepted a recipe with problems")
	}
	empty := &recipe.Recipe{Recipe: "1", Title: "t", Hero: recipe.Actor{Name: "h"}}
	if !strings.Contains(strings.Join(empty.Check(), " "), "at least one goodie") {
		t.Fatal("a recipe with nothing to catch or dodge must be reported")
	}
}

func TestDecodeRejectsUnknownFieldsAndTrailingData(t *testing.T) {
	if _, err := recipe.Decode([]byte(`{"recipe":"1","title":"t","hero":{"name":"h"},"goodies":[{"name":"g"}],"physics":{}}`)); err == nil {
		t.Fatal("unknown field accepted")
	}
	if _, err := recipe.Decode([]byte(`{"recipe":"1","title":"t","hero":{"name":"h"}} {}`)); err == nil {
		t.Fatal("trailing value accepted")
	}
}

func TestDrawnSpritesAreRecordedAsTheCreatorsArt(t *testing.T) {
	data, _ := os.ReadFile("testdata/aurora.recipe.json")
	r, _ := recipe.Decode(data)
	_, res := compileChecked(t, r, recipe.Options{GameID: "g", Drawn: map[string]bool{"el_1": true, "el_2": true}})
	sources := map[string]string{}
	for _, a := range res.IR.Assets {
		sources[a.ID] = a.Source
	}
	if sources["el_1"] != "user_drawing" || sources["el_2"] != "user_drawing" || sources["goodie2-art"] != "generated" {
		t.Fatalf("asset sources = %v", sources)
	}
	var fromDrawing []string
	for _, s := range res.Sprites {
		if s.FromDrawing {
			fromDrawing = append(fromDrawing, s.AssetID)
		}
	}
	if strings.Join(fromDrawing, ",") != "el_1,el_2" {
		t.Fatalf("sprites from drawing = %v", fromDrawing)
	}
}

// Scenery shows drawn elements without a role as still decorations: no
// physics, no rules, so play and balance are unchanged. A sprite that
// already plays a role is not repeated, and bad scenery is an error.
func TestSceneryIsStillAndNeverChangesPlay(t *testing.T) {
	data, _ := os.ReadFile("testdata/rocket.recipe.json")
	r, _ := recipe.Decode(data)
	_, plain := compileChecked(t, r, recipe.Options{GameID: "g"})
	scenery := []recipe.Actor{{Name: "moon", Sprite: "el_7"}, {Name: "rocket again", Sprite: r.Hero.Sprite}}
	_, res := compileChecked(t, r, recipe.Options{GameID: "g", Scenery: scenery, Drawn: map[string]bool{"el_7": true}})
	if !reflect.DeepEqual(plain.IR.Rules, res.IR.Rules) || !reflect.DeepEqual(plain.IR.Experience, res.IR.Experience) {
		t.Fatal("scenery must not change rules or experience")
	}
	var decorations []string
	for _, e := range res.IR.Scenes[0].Entities {
		if e.Kind == "decoration" {
			if e.Physics != nil || len(e.Components) != 0 {
				t.Fatalf("decoration must be still: %+v", e)
			}
			if !strings.HasPrefix(e.ID, "progress-") {
				decorations = append(decorations, e.AssetID)
			}
		}
	}
	if strings.Join(decorations, ",") != "el_7" {
		t.Fatalf("decorations = %v", decorations)
	}
	last := res.Sprites[len(res.Sprites)-1]
	if last.AssetID != "el_7" || last.Role != "scenery" || !last.FromDrawing {
		t.Fatalf("scenery sprite = %+v", last)
	}
	for _, bad := range [][]recipe.Actor{
		{{Name: "a", Sprite: "x"}, {Name: "b", Sprite: "y"}, {Name: "c", Sprite: "z"}},
		{{Name: "", Sprite: "x"}},
		{{Name: "a", Sprite: "bad id"}},
	} {
		if _, err := recipe.Compile(r, recipe.Options{GameID: "g", Scenery: bad}); err == nil {
			t.Fatalf("scenery %v should be rejected", bad)
		}
	}
}

// The point of the recipe: what a generator must write is a small
// fraction of the IR the runtime needs.
func TestRecipeIsAFractionOfTheIR(t *testing.T) {
	for _, name := range []string{"aurora", "rocket", "rain", "bubbles", "reef"} {
		data, _ := os.ReadFile(filepath.Join("testdata", name+".recipe.json"))
		r, _ := recipe.Decode(data)
		raw, _ := compileChecked(t, r, recipe.Options{GameID: name})
		recipeLen := compactLen(t, data)
		irLen := compactLen(t, raw)
		if irLen < 5*recipeLen {
			t.Errorf("%s: IR %d bytes is less than 5x the recipe %d bytes", name, irLen, recipeLen)
		}
	}
}

func TestSchemaMatchesRecipeFieldsAndIsCheckedIn(t *testing.T) {
	schema := recipe.Schema(nil)
	props := keys(schema["properties"].(map[string]any))
	fields := jsonFields(reflect.TypeOf(recipe.Recipe{}))
	if strings.Join(props, ",") != strings.Join(fields, ",") {
		t.Fatalf("schema properties %v != recipe fields %v", props, fields)
	}
	actorProps := keys(schema["properties"].(map[string]any)["goodies"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any))
	if strings.Join(actorProps, ",") != strings.Join(jsonFields(reflect.TypeOf(recipe.Actor{})), ",") {
		t.Fatalf("goodie schema %v != actor fields", actorProps)
	}
	withSprites := recipe.Schema([]string{"el_1"})
	enum := withSprites["properties"].(map[string]any)["hero"].(map[string]any)["properties"].(map[string]any)["sprite"].(map[string]any)["enum"]
	if !reflect.DeepEqual(enum, []string{"el_1", ""}) {
		t.Fatalf("sprite enum = %v", enum)
	}
	raw, _ := json.MarshalIndent(schema, "", "  ")
	raw = append(raw, '\n')
	path := filepath.Join("..", "..", "schemas", "game-recipe-v1.schema.json")
	if *update {
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("%s is out of date; run go test ./internal/recipe -update", path)
	}
}

func compactLen(t *testing.T, data []byte) int {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, data); err != nil {
		t.Fatal(err)
	}
	return buf.Len()
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func jsonFields(t reflect.Type) []string {
	var out []string
	for i := 0; i < t.NumField(); i++ {
		name := strings.Split(t.Field(i).Tag.Get("json"), ",")[0]
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Every collect game shows its progress: a faint rainbow band per step of
// the goal lights up as the goal fills, every catch sparkles and pops, a
// hazard bonks, and the win plays a jingle. All the sounds are declared
// assets, and the last band lights before the win ends the game.
func TestCollectGamesShowProgressAndPlayFeedback(t *testing.T) {
	for _, name := range []string{"rocket", "bubbles", "aurora"} {
		data, _ := os.ReadFile("testdata/" + name + ".recipe.json")
		r, _ := recipe.Decode(data)
		_, res := compileChecked(t, r, recipe.Options{GameID: "g"})
		doc := res.IR
		if doc.Experience.Objective.Kind != "collect" {
			continue
		}
		goal := doc.Experience.Objective.Target
		audio := map[string]bool{}
		for _, a := range doc.Assets {
			if a.Kind == "audio" {
				audio[a.ID] = true
			}
		}
		var bands []int
		winAt, lastBandAt := -1, -1
		pops := 0
		for i, rule := range doc.Rules {
			for _, a := range rule.Actions {
				if a.Type == "play_sound" && !audio[a.AssetID] {
					t.Fatalf("%s: rule %s plays undeclared sound %q", name, rule.ID, a.AssetID)
				}
				if a.Type == "play_sound" && a.AssetID == "sfx-pop" {
					pops++
				}
			}
			if rule.ID == "win" {
				winAt = i
			}
			if strings.HasPrefix(rule.ID, "progress-") {
				bands = append(bands, int(rule.Conditions[0].Value.(int)))
				lastBandAt = i
			}
		}
		if len(bands) == 0 || bands[len(bands)-1] != goal || lastBandAt > winAt {
			t.Fatalf("%s: band thresholds %v (goal %d), last band rule %d, win rule %d", name, bands, goal, lastBandAt, winAt)
		}
		for i := 1; i < len(bands); i++ {
			if bands[i] < bands[i-1] {
				t.Fatalf("%s: band thresholds decrease: %v", name, bands)
			}
		}
		if pops == 0 {
			t.Fatalf("%s: no catch plays a pop", name)
		}
		var progress int
		for _, s := range res.Sprites {
			if s.Role == "progress" || s.Role == "progress-arch" {
				progress++
			}
		}
		if progress != len(bands)+1 || len(res.Sounds) == 0 {
			t.Fatalf("%s: %d progress sprites for %d bands, sounds %v", name, progress, len(bands), res.Sounds)
		}
	}
}

func TestLowRiskHazardsAreFewerSlowerAndLater(t *testing.T) {
	data, _ := os.ReadFile("testdata/rocket.recipe.json")
	base, _ := recipe.Decode(data)
	low := *base
	low.Risk = "low"
	hazards := func(r *recipe.Recipe) []gameir.Entity {
		_, res := compileChecked(t, r, recipe.Options{GameID: "g"})
		var out []gameir.Entity
		for _, e := range res.IR.Scenes[0].Entities {
			if e.Kind == "obstacle" {
				out = append(out, e)
			}
		}
		return out
	}
	n, l := hazards(base), hazards(&low)
	if len(l) >= len(n) {
		t.Fatalf("low risk has %d hazards, normal %d", len(l), len(n))
	}
	if l[0].Physics.InitialVelocity[1] >= n[0].Physics.InitialVelocity[1] {
		t.Errorf("low risk hazard speed %v is not below %v", l[0].Physics.InitialVelocity[1], n[0].Physics.InitialVelocity[1])
	}
	if l[0].Position[1] >= n[0].Position[1] {
		t.Errorf("low risk first hazard starts at y %v, not above %v", l[0].Position[1], n[0].Position[1])
	}
	if problems := (&recipe.Recipe{Recipe: "1", Title: "t", Hero: recipe.Actor{Name: "h"}, Risk: "wild", Progress: "maze"}).Check(); len(problems) < 2 {
		t.Errorf("bad risk and progress were not both rejected: %v", problems)
	}
}

func TestPathProgressMovesTheRunnerToTheExit(t *testing.T) {
	data, _ := os.ReadFile("testdata/rocket.recipe.json")
	r, _ := recipe.Decode(data)
	r.Progress = "path"
	_, res := compileChecked(t, r, recipe.Options{GameID: "g"})
	doc := res.IR
	ents := map[string]gameir.Entity{}
	for _, e := range doc.Scenes[0].Entities {
		ents[e.ID] = e
		if strings.HasPrefix(e.ID, "progress-band") || e.ID == "progress-arch" {
			t.Errorf("path progress still draws the rainbow: %s", e.ID)
		}
	}
	runner, ok := ents["progress-runner"]
	if !ok || runner.AssetID != ents["hero"].AssetID {
		t.Fatalf("runner missing or not drawn with the hero's art: %+v", runner)
	}
	if p, ok := ents["progress-pursuer"]; !ok || p.Position[0] >= runner.Position[0] {
		t.Errorf("pursuer missing or not behind the runner: %+v", p)
	}
	if _, ok := ents["progress-path"]; !ok {
		t.Error("track decoration missing")
	}
	steps, last, lastX, win := 0, 0, runner.Position[0], -1
	for i, rule := range doc.Rules {
		if rule.ID == "win" {
			win = i
		}
		if !strings.HasPrefix(rule.ID, "progress-step-") {
			continue
		}
		if win >= 0 {
			t.Errorf("%s comes after the win rule", rule.ID)
		}
		steps++
		at := int(rule.Conditions[0].Value.(int))
		if at < last {
			t.Errorf("step thresholds go down at %s", rule.ID)
		}
		last = at
		x := rule.Actions[0].Value.([]any)[0].(float64)
		if x <= lastX {
			t.Errorf("%s does not move the runner forward", rule.ID)
		}
		lastX = x
	}
	if steps != 6 || last != doc.Experience.Objective.Target {
		t.Errorf("got %d steps ending at %d, want 6 ending at the goal %d", steps, last, doc.Experience.Objective.Target)
	}
	roles := map[string]bool{}
	for _, s := range res.Sprites {
		roles[s.Role] = true
	}
	if !roles["progress-path"] || roles["progress"] || roles["progress-arch"] {
		t.Errorf("sprite roles %v: want only the path progress art", roles)
	}
}
