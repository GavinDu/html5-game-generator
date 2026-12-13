package pipeline

import (
	"strings"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
	"doodlequest/internal/validator"
)

func kitDoc(kit string, target int) *model.DesignDoc {
	doc := &model.DesignDoc{
		Title: "Bobo Saves the Rainbow", Plot: "Bobo catches hearts.", Kit: kit, Target: target,
		Elements: []model.Element{
			{ID: "el_1", Label: "bear", Kind: "character"},
			{ID: "el_2", Label: "heart", Kind: "prop"},
			{ID: "el_3", Label: "kitten", Kind: "character"},
			{ID: "el_4", Label: "rain cloud", Kind: "prop"},
			{ID: "el_5", Label: "hills", Kind: "background"},
		},
		HeroID: "el_1", CollectibleID: "el_2", MusicMood: "playful",
	}
	if kit == "dodger" {
		doc.HazardID = "el_4"
	}
	return doc
}

// Every valid kit design, at every allowed target, compiles to IR that
// passes structural validation AND every static experience check.
func TestKitsCompileToFullyValidIR(t *testing.T) {
	for _, kit := range creative.Kits {
		for target := 5; target <= 30; target++ {
			doc := kitDoc(kit, target)
			if p := creative.ValidateDesign(doc); len(p) > 0 {
				t.Fatalf("%s/%d design invalid: %v", kit, target, p)
			}
			ir, err := compileKit(doc, "g1", map[string]bool{"el_1": true})
			if err != nil {
				t.Fatalf("%s/%d: %v", kit, target, err)
			}
			if err := gameir.Validate(ir); err != nil {
				t.Fatalf("%s/%d structural: %v", kit, target, err)
			}
			if p := validator.ExperienceProblems(ir); len(p) > 0 {
				t.Fatalf("%s/%d experience: %v", kit, target, p)
			}
		}
	}
}

func TestDodgerHasHazardsHealthAndCreatorArt(t *testing.T) {
	ir, err := compileKit(kitDoc("dodger", 12), "g1", map[string]bool{"el_1": true, "el_4": true})
	if err != nil {
		t.Fatal(err)
	}
	if ir.Experience.Archetype != "dodger" || ir.Experience.Failure.Mode != "health" || ir.Experience.Failure.Health != 3 {
		t.Fatalf("experience: %+v", ir.Experience)
	}
	hazards, hits := 0, 0
	for _, e := range ir.Scenes[0].Entities {
		if e.Kind == "obstacle" && e.AssetID == "el_4" {
			hazards++
		}
	}
	for _, r := range ir.Rules {
		if r.When.Event == "collision" && r.Actions[0].Type == "change_health" {
			hits++
		}
	}
	if hazards != 3 || hits != 3 {
		t.Fatalf("hazards=%d hit rules=%d", hazards, hits)
	}
	src := map[string]string{}
	for _, a := range ir.Assets {
		src[a.ID] = a.Source
	}
	if src["el_1"] != "user_drawing" || src["el_4"] != "user_drawing" || src["el_2"] != "generated" {
		t.Fatalf("asset provenance must reflect what was cut out: %v", src)
	}
	// Remaining non-background element becomes a decoration; background is skipped.
	if src["el_3"] == "" || src["el_5"] != "" {
		t.Fatalf("decorations: %v", src)
	}
}

func TestCatcherWithProceduralCollectible(t *testing.T) {
	doc := kitDoc("catcher", 10)
	doc.CollectibleID, doc.CollectibleLabel = "", "golden acorn"
	ir, err := compileKit(doc, "g1", nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range ir.Assets {
		if a.ID == "collectible" && a.AltText == "golden acorn" && a.URI == "sprites/collectible.png" {
			found = true
		}
	}
	if !found || !strings.Contains(ir.Experience.Objective.Label, "golden acorn") {
		t.Fatalf("procedural collectible not wired: %+v %q", ir.Assets, ir.Experience.Objective.Label)
	}
}

func TestValidateDesignReportsFixableProblems(t *testing.T) {
	doc := kitDoc("dodger", 99)
	doc.Kit, doc.HeroID, doc.HazardID = "platformer", "el_9", ""
	p := strings.Join(creative.ValidateDesign(doc), "\n")
	for _, want := range []string{`kit "platformer"`, "target 99", `hero_id "el_9"`} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %q in:\n%s", want, p)
		}
	}
}

// The legacy stub catcher fails the balance oracle (10 stars in ~9s vs a
// declared 90s session). Recorded here so the defect is visible; kit
// designs are the fix.
func TestLegacyCatcherBalanceDefectIsKnown(t *testing.T) {
	ir := buildGameIR(creative.StubDesignDoc([]model.Element{{ID: "el_1", Label: "dragon"}}, nil), "g1")
	if p := validator.ExperienceProblems(ir); len(p) == 0 {
		t.Skip("legacy catcher now passes the experience checks; delete this test")
	}
}
