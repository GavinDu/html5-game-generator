// Package creative is the provider-neutral contract for the creative
// stages of generation: ANALYZE (image → elements) and SPEC (elements →
// a design built around a game recipe). The pipeline depends only on these interfaces;
// model providers live in their own packages. The Stub implementation
// keeps the pipeline runnable with no provider configured.
package creative

import (
	"context"
	"fmt"
	"strings"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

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
	// Genre and Style are the creator's picks; empty lets the specifier
	// choose. The pipeline pins them on the returned recipe either way.
	Genre    string
	Style    string
	Previous *model.DesignDoc
	Problems []string
}

// Analyzer reads an uploaded image. jpeg is a downscaled JPEG copy.
type Analyzer interface {
	Analyze(ctx context.Context, jpeg []byte, keywords []string) (*Analysis, *model.LLMUsage, error)
}

// Specifier turns analysed elements into a design document whose Recipe
// is set.
type Specifier interface {
	Specify(ctx context.Context, req SpecRequest) (*model.DesignDoc, *model.LLMUsage, error)
}

// Stub is the no-provider implementation: keywords become elements and
// the design is a catch recipe built from the first element.
type Stub struct{}

func (Stub) Analyze(_ context.Context, _ []byte, keywords []string) (*Analysis, *model.LLMUsage, error) {
	els, intent := StubElements(keywords)
	return &Analysis{Elements: els, Intent: intent}, &model.LLMUsage{Provider: "stub"}, nil
}

// Specify returns the template story as a catch recipe: the first element
// is the hero (procedural art when there is none) and a procedural star is
// the goodie, so even the no-provider path produces a game whose pickups
// actually collide.
func (Stub) Specify(_ context.Context, req SpecRequest) (*model.DesignDoc, *model.LLMUsage, error) {
	doc := StubDesignDoc(req.Elements, req.Keywords)
	hero := recipe.Actor{Name: "dragon"}
	if len(req.Elements) > 0 {
		hero = recipe.Actor{Name: req.Elements[0].Label, Sprite: req.Elements[0].ID}
		if !recipe.ValidSpriteID(hero.Sprite) {
			hero.Sprite = ""
		}
	}
	doc.Recipe = &recipe.Recipe{
		Recipe: recipe.Version, Title: doc.Title, Pitch: clipText(doc.Plot, 200),
		Hero:    hero,
		Goodies: []recipe.Actor{{Name: "star", Points: 1}},
		Goal:    10,
		Genre:   req.Genre,
		Style:   req.Style,
	}
	Describe(doc)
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

// StubDesignDoc is the template story the Stub turns into a recipe; a
// remix also starts from it before its parent's fields are applied.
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

// ValidateDesign reports every problem that would stop a design's recipe
// from compiling, phrased so a model (or a creator) can fix it: the
// recipe's own checks, then how it uses the drawing. A design without a
// recipe (only a remix has one) is not checked here.
func ValidateDesign(doc *model.DesignDoc) []string {
	if doc == nil {
		return []string{"design document is missing"}
	}
	r := doc.Recipe
	if r == nil {
		return nil
	}
	p := r.Check()
	if doc.MusicMood != "" && !contains(MusicMoods, doc.MusicMood) {
		p = append(p, fmt.Sprintf("music_mood %q is not one of %s", doc.MusicMood, strings.Join(MusicMoods, ", ")))
	}
	ids := map[string]bool{}
	for _, e := range doc.Elements {
		ids[e.ID] = true
	}
	// Each drawn element plays at most one role, and only elements of the
	// drawing can be cut out.
	role := map[string]string{}
	use := func(path, sprite string) {
		if sprite == "" {
			return
		}
		if !ids[sprite] {
			p = append(p, fmt.Sprintf("%s.sprite %q does not match any element id", path, sprite))
			return
		}
		if prev, ok := role[sprite]; ok {
			p = append(p, fmt.Sprintf("%s.sprite %q is already used by %s; give each drawn element one role", path, sprite, prev))
			return
		}
		role[sprite] = path
	}
	use("hero", r.Hero.Sprite)
	for i, g := range r.Goodies {
		use(fmt.Sprintf("goodies[%d]", i), g.Sprite)
	}
	for i, h := range r.Hazards {
		use(fmt.Sprintf("hazards[%d]", i), h.Sprite)
	}
	return p
}

// Describe fills a design's display fields (title, plot, mechanics,
// controls, win and lose conditions) from its recipe, so what the creator
// confirms always matches the game the recipe compiles to. The wording of
// goal and lives comes from a dry compile, so clamped numbers read as
// they will play. Designs without a recipe are left as they are.
func Describe(doc *model.DesignDoc) {
	if doc == nil || doc.Recipe == nil {
		return
	}
	r := doc.Recipe
	doc.Title, doc.Plot = r.Title, r.Pitch
	doc.Controls = []string{"drag", "tap"}
	if r.Controls == "tap" || r.Genre == "tap" {
		doc.Controls = []string{"tap"}
	}
	res, err := recipe.Compile(r, recipe.Options{GameID: "design-preview"})
	if err != nil {
		return
	}
	exp := res.IR.Experience
	verb := "Drag"
	if r.Controls == "tap" {
		verb = "Tap"
	}
	switch r.Mechanic() {
	case "pop":
		doc.Mechanics = fmt.Sprintf("Tap the drifting %s; %s dashes to each tap.", nameList(r.Goodies), r.Hero.Name)
	case "whack":
		doc.Mechanics = fmt.Sprintf("Tap the drifting %s but never the %s; %s dashes to each tap.", nameList(r.Goodies), nameList(r.Hazards), r.Hero.Name)
	case "catch":
		doc.Mechanics = fmt.Sprintf("%s to move %s and catch falling %s.", verb, r.Hero.Name, nameList(r.Goodies))
	case "dodge":
		doc.Mechanics = fmt.Sprintf("%s to move %s, catch falling %s and dodge falling %s.", verb, r.Hero.Name, nameList(r.Goodies), nameList(r.Hazards))
	default:
		doc.Mechanics = fmt.Sprintf("%s to move %s and dodge falling %s.", verb, r.Hero.Name, nameList(r.Hazards))
	}
	doc.WinCondition = exp.Objective.Label
	if exp.Failure.Mode == "health" {
		doc.LoseCondition = fmt.Sprintf("Getting hit %d times ends the run.", exp.Failure.Health)
		if r.Genre == "tap" {
			doc.LoseCondition = fmt.Sprintf("Tapping a %s %d times ends the run.", strings.TrimSpace(r.Hazards[0].Name), exp.Failure.Health)
		}
	} else {
		doc.LoseCondition = "None — gentle play, no way to lose."
	}
}

func nameList(actors []recipe.Actor) string {
	names := make([]string, 0, len(actors))
	for _, a := range actors {
		names = append(names, strings.TrimSpace(a.Name))
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	default:
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
}

// clipText shortens s to at most n bytes on a word boundary.
func clipText(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	if i := strings.LastIndex(s[:n], " "); i > 0 {
		return strings.TrimSpace(s[:i])
	}
	return s[:n]
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
