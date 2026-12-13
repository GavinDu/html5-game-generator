// Package creative is the provider-neutral contract for the creative
// stages of generation: ANALYZE (image → elements) and SPEC (elements →
// a kit-based design). The pipeline depends only on these interfaces;
// model providers live in their own packages. The Stub implementation
// keeps the pipeline runnable with no provider configured.
package creative

import (
	"context"
	"fmt"
	"strings"

	"doodlequest/internal/model"
)

// Kits are the mechanic kits the compiler supports. The SPEC stage must
// choose one; anything else fails validation.
var Kits = []string{"catcher", "dodger"}

// KitGuide describes each kit for model prompts and docs.
var KitGuide = map[string]string{
	"catcher": "The hero moves left/right along the bottom and catches collectibles falling from the sky. Gentle: no way to lose. Best for calm, cute or giving themes.",
	"dodger":  "The hero moves left/right, catches falling collectibles and must avoid falling hazards; touching a hazard costs one of three hearts. Best when the drawing has something to escape or avoid (monsters, storms, obstacles).",
}

// Analysis is the ANALYZE stage output.
type Analysis struct {
	Elements []model.Element
	Intent   string
}

// SpecRequest is the SPEC stage input. Previous and Problems are set when
// a design is being revised after failing validation.
type SpecRequest struct {
	Elements []model.Element
	Intent   string
	Keywords []string
	Previous *model.DesignDoc
	Problems []string
}

// Analyzer reads an uploaded image. jpeg is a downscaled JPEG copy.
type Analyzer interface {
	Analyze(ctx context.Context, jpeg []byte, keywords []string) (*Analysis, *model.LLMUsage, error)
}

// Specifier turns analysed elements into a kit-based design document.
type Specifier interface {
	Specify(ctx context.Context, req SpecRequest) (*model.DesignDoc, *model.LLMUsage, error)
}

// Stub is the no-provider implementation: keywords become elements and
// the design is the legacy catcher template.
type Stub struct{}

func (Stub) Analyze(_ context.Context, _ []byte, keywords []string) (*Analysis, *model.LLMUsage, error) {
	els, intent := StubElements(keywords)
	return &Analysis{Elements: els, Intent: intent}, &model.LLMUsage{Provider: "stub"}, nil
}

// Specify returns the template story as a catcher kit design (the first
// element is the hero, a procedural star is the collectible), so even the
// no-provider path produces a game whose pickups actually collide.
func (Stub) Specify(_ context.Context, req SpecRequest) (*model.DesignDoc, *model.LLMUsage, error) {
	doc := StubDesignDoc(req.Elements, req.Keywords)
	if len(req.Elements) > 0 {
		doc.Kit, doc.HeroID, doc.CollectibleLabel, doc.Target = "catcher", req.Elements[0].ID, "star", 10
		doc.Controls = []string{"drag", "tap"}
		doc.Mechanics = "Drag your character left and right to catch falling stars."
	}
	return doc, &model.LLMUsage{Provider: "stub"}, nil
}

// StubElements: keywords become elements, and an intent is guessed.
func StubElements(keywords []string) ([]model.Element, string) {
	kinds := []string{"character", "prop", "prop", "background"}
	labels := keywords
	if len(labels) == 0 {
		labels = []string{"dragon", "castle"}
	}
	elements := make([]model.Element, 0, len(labels))
	for i, l := range labels {
		l = strings.ToLower(strings.TrimSpace(l))
		if l == "" {
			continue
		}
		elements = append(elements, model.Element{
			ID:          fmt.Sprintf("el_%d", i+1),
			Label:       l,
			Kind:        kinds[i%len(kinds)],
			Description: fmt.Sprintf("a kid's drawing of a %s (vision stub)", l),
		})
	}
	labelsOut := make([]string, len(elements))
	for i, e := range elements {
		labelsOut[i] = e.Label
	}
	return elements, fmt.Sprintf("A tap-to-collect game starring %s", strings.Join(labelsOut, ", "))
}

// StubDesignDoc is the legacy template design (empty Kit = catcher).
func StubDesignDoc(elements []model.Element, keywords []string) *model.DesignDoc {
	star := "dragon"
	if len(elements) > 0 {
		star = elements[0].Label
	}
	titleStar := upperFirst(star)
	mood := "adventurous"
	for _, k := range keywords {
		switch strings.ToLower(k) {
		case "spooky", "scary", "ghost":
			mood = "spooky"
		case "calm", "sleepy", "bedtime":
			mood = "calm"
		}
	}
	return &model.DesignDoc{
		Title:         fmt.Sprintf("%s's Big Day", titleStar),
		Plot:          fmt.Sprintf("%s wakes up to find the sky raining stars. %s must catch 10 falling stars before bedtime!", titleStar, titleStar),
		Mechanics:     "Tap to move your character left/right. Catch falling stars. First to 10 wins.",
		Controls:      []string{"tap"},
		WinCondition:  "Catch 10 stars",
		LoseCondition: "None — endless until you win (kid-friendly)",
		Elements:      elements,
		MusicMood:     mood,
	}
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// MusicMoods are the moods media.MusicWAV understands.
var MusicMoods = []string{"adventurous", "calm", "spooky", "playful"}

// ValidateDesign reports every problem that would stop a kit design from
// compiling, phrased so a model (or a creator) can fix it. Legacy designs
// (empty Kit) are not checked here.
func ValidateDesign(doc *model.DesignDoc) []string {
	if doc == nil {
		return []string{"design document is missing"}
	}
	if doc.Kit == "" {
		return nil
	}
	var p []string
	if !contains(Kits, doc.Kit) {
		p = append(p, fmt.Sprintf("kit %q is not one of %s", doc.Kit, strings.Join(Kits, ", ")))
	}
	if t := strings.TrimSpace(doc.Title); t == "" || len(t) > 60 {
		p = append(p, "title is required and must be at most 60 characters")
	}
	if len(doc.Plot) > 300 {
		p = append(p, "plot must be at most 300 characters")
	}
	if doc.Target < 5 || doc.Target > 30 {
		p = append(p, fmt.Sprintf("target %d must be between 5 and 30", doc.Target))
	}
	if doc.MusicMood != "" && !contains(MusicMoods, doc.MusicMood) {
		p = append(p, fmt.Sprintf("music_mood %q is not one of %s", doc.MusicMood, strings.Join(MusicMoods, ", ")))
	}
	ids := map[string]bool{}
	for _, e := range doc.Elements {
		ids[e.ID] = true
	}
	ref := func(field, id string, required bool) {
		switch {
		case id == "" && required:
			p = append(p, field+" is required")
		case id != "" && !ids[id]:
			p = append(p, fmt.Sprintf("%s %q does not match any element id", field, id))
		}
	}
	ref("hero_id", doc.HeroID, true)
	ref("collectible_id", doc.CollectibleID, false)
	ref("hazard_id", doc.HazardID, false)
	if doc.HeroID != "" && (doc.HeroID == doc.CollectibleID || doc.HeroID == doc.HazardID) {
		p = append(p, "hero_id must differ from collectible_id and hazard_id")
	}
	if doc.CollectibleID != "" && doc.CollectibleID == doc.HazardID {
		p = append(p, "collectible_id and hazard_id must differ")
	}
	if doc.CollectibleID == "" && strings.TrimSpace(doc.CollectibleLabel) == "" {
		p = append(p, "collectible_label is required when collectible_id is empty")
	}
	if doc.Kit == "dodger" && doc.HazardID == "" && strings.TrimSpace(doc.HazardLabel) == "" {
		p = append(p, "dodger needs hazard_id or hazard_label")
	}
	if doc.Kit == "catcher" && (doc.HazardID != "" || doc.HazardLabel != "") {
		p = append(p, "catcher has no hazards; leave hazard_id and hazard_label empty")
	}
	return p
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
