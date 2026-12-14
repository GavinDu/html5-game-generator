package pipeline

import (
	"strings"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/validator"
)

func designElements() []model.Element {
	return []model.Element{
		{ID: "el_1", Label: "bear", Kind: "character"},
		{ID: "el_2", Label: "heart", Kind: "prop"},
		{ID: "el_3", Label: "kitten", Kind: "character"},
		{ID: "el_4", Label: "rain cloud", Kind: "prop"},
		{ID: "el_5", Label: "hills", Kind: "background"},
	}
}

func recipeDoc(mechanic string, goal int) *model.DesignDoc {
	r := &recipe.Recipe{
		Recipe: recipe.Version, Title: "Bobo Saves the Rainbow", Pitch: "Bobo catches hearts.",
		Hero: recipe.Actor{Name: "bear", Sprite: "el_1"}, Goal: goal,
	}
	if mechanic != "survive" {
		r.Goodies = []recipe.Actor{{Name: "heart", Sprite: "el_2"}}
	}
	if mechanic != "catch" {
		r.Hazards = []recipe.Actor{{Name: "rain cloud", Sprite: "el_4"}}
	}
	doc := &model.DesignDoc{Elements: designElements(), MusicMood: "playful", Recipe: r}
	creative.Describe(doc)
	return doc
}

// The three recipe mechanics cover the retired catcher and dodger kits
// plus survive. Every goal in range compiles, through the design oracle,
// to IR that passes structural validation and every experience check.
func TestRecipeDesignsCompileToFullyValidIR(t *testing.T) {
	ranges := map[string][2]int{"catch": {5, 30}, "dodge": {5, 30}, "survive": {15, 90}}
	for mechanic, rg := range ranges {
		for goal := rg[0]; goal <= rg[1]; goal++ {
			doc := recipeDoc(mechanic, goal)
			if p := DesignProblems(doc, "g1"); len(p) > 0 {
				t.Fatalf("%s/%d design problems: %v", mechanic, goal, p)
			}
			res, err := compileDesign(doc, "g1", map[string]bool{"el_1": true})
			if err != nil {
				t.Fatalf("%s/%d: %v", mechanic, goal, err)
			}
			if err := gameir.Validate(res.IR); err != nil {
				t.Fatalf("%s/%d structural: %v", mechanic, goal, err)
			}
			if p := validator.ExperienceProblems(res.IR); len(p) > 0 {
				t.Fatalf("%s/%d experience: %v", mechanic, goal, p)
			}
		}
	}
}

func TestDodgeHasHazardsHealthCreatorArtAndScenery(t *testing.T) {
	res, err := compileDesign(recipeDoc("dodge", 12), "g1", map[string]bool{"el_1": true, "el_4": true, "el_3": true})
	if err != nil {
		t.Fatal(err)
	}
	ir := res.IR
	if ir.Experience.Archetype != "dodger" || ir.Experience.Failure.Mode != "health" || ir.Experience.Failure.Health != 3 {
		t.Fatalf("experience: %+v", ir.Experience)
	}
	hazards, hits, decorations := 0, 0, 0
	for _, e := range ir.Scenes[0].Entities {
		switch {
		case e.Kind == "obstacle" && e.AssetID == "el_4":
			hazards++
		case e.Kind == "decoration":
			decorations++
			if e.AssetID != "el_3" || e.Physics != nil {
				t.Fatalf("scenery must be the unused drawn element, without physics: %+v", e)
			}
		}
	}
	for _, r := range ir.Rules {
		if r.When.Event == "collision" && r.Actions[0].Type == "change_health" {
			hits++
		}
	}
	if hazards != 3 || hits != 3 || decorations != 1 {
		t.Fatalf("hazards=%d hit rules=%d decorations=%d", hazards, hits, decorations)
	}
	src := map[string]string{}
	for _, a := range ir.Assets {
		src[a.ID] = a.Source
	}
	// Drawn elements are cut out; the background element is never scenery.
	if src["el_1"] != "user_drawing" || src["el_4"] != "user_drawing" || src["el_2"] != "generated" ||
		src["el_3"] != "user_drawing" || src["el_5"] != "" {
		t.Fatalf("asset provenance must reflect what was cut out: %v", src)
	}
}

// The art plan names exactly the sprites the compiled IR references, so
// ART, CODEGEN and PUBLISH cannot disagree; procedural goodies are stars.
func TestArtPlanMatchesCompiledAssets(t *testing.T) {
	doc := recipeDoc("dodge", 12)
	doc.Recipe.Goodies[0].Sprite = ""
	doc.Recipe.Goodies[0].Name = "golden acorn"
	creative.Describe(doc)
	plan := planArt(doc, "g1")
	res, err := compileDesign(doc, "g1", nil)
	if err != nil {
		t.Fatal(err)
	}
	images := map[string]string{}
	for _, a := range res.IR.Assets {
		if a.Kind == "image" {
			images[a.ID] = a.URI
		}
	}
	if len(plan) != len(images) {
		t.Fatalf("plan %+v vs IR images %v", plan, images)
	}
	for _, ref := range plan {
		if images[ref.AssetID] != ref.URI {
			t.Fatalf("plan sprite %+v not in IR %v", ref, images)
		}
		if ref.AssetID == "goodie1-art" && (ref.Procedure != "star" || ref.ElementID != "") {
			t.Fatalf("procedural goodie should be drawn as a star: %+v", ref)
		}
		if ref.AssetID == "el_4" && ref.ElementID != "el_4" {
			t.Fatalf("drawn hazard should be cut from its element: %+v", ref)
		}
	}
	if !strings.Contains(doc.WinCondition, "golden acorn") {
		t.Fatalf("win condition %q", doc.WinCondition)
	}
}

func TestValidateDesignReportsFixableProblems(t *testing.T) {
	doc := recipeDoc("dodge", 12)
	doc.Recipe.Pace = "warp"
	doc.Recipe.Hero.Sprite = "el_9"
	doc.Recipe.Hazards[0].Sprite = "el_2"
	p := strings.Join(creative.ValidateDesign(doc), "\n")
	for _, want := range []string{"pace must be one of", `hero.sprite "el_9" does not match`, `hazards[0].sprite "el_2" is already used by goodies[0]`} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %q in:\n%s", want, p)
		}
	}
}

func TestStubAndHeuristicWriteRecipes(t *testing.T) {
	els := designElements()
	for name, spec := range map[string]creative.Specifier{"stub": creative.Stub{}, "heuristic": creative.Heuristic{}} {
		doc, _, err := spec.Specify(t.Context(), creative.SpecRequest{Elements: els})
		if err != nil {
			t.Fatal(err)
		}
		if doc.Recipe == nil || doc.Title == "" || doc.WinCondition == "" {
			t.Fatalf("%s: %+v", name, doc)
		}
		if p := DesignProblems(doc, "g1"); len(p) > 0 {
			t.Fatalf("%s design problems: %v", name, p)
		}
	}
}

// The legacy stub catcher fails the balance oracle (10 stars in ~9s vs a
// declared 90s session). Recorded here so the defect is visible; recipe
// designs are the fix.
func TestLegacyCatcherBalanceDefectIsKnown(t *testing.T) {
	ir := buildGameIR(creative.StubDesignDoc([]model.Element{{ID: "el_1", Label: "dragon"}}, nil), "g1")
	if p := validator.ExperienceProblems(ir); len(p) == 0 {
		t.Skip("legacy catcher now passes the experience checks; delete this test")
	}
}
