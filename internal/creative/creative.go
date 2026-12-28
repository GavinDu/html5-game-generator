// Package creative designs a game from what a creator gave: ANALYZE
// (picture → elements) and SPEC (elements and answers → a design built
// around a game recipe) are rules (Heuristic) and always produce a playable
// game. A model, when one is configured, only fills the gaps in a finished
// design (GapFiller, gaps.go); providers live in their own packages.
package creative

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// Analysis is the ANALYZE stage output.
type Analysis struct {
	Elements []model.Element
	Intent   string
}

// SpecRequest is the SPEC stage input.
type SpecRequest struct {
	Elements []model.Element
	Intent   string
	Keywords []string
	// Genre and Style are the creator's picks; empty lets the specifier
	// choose. The pipeline pins them on the returned recipe either way.
	Genre string
	Style string
	// Play is the creator's pick of how the game plays: a mechanic ID of
	// Genre (recipe.LookupMechanic). Empty lets the roles decide.
	Play string
	// Title is the creator's own name for the game, kept as written.
	Title string
	// Spare is ready-made art for a role Play needs and the creator's
	// content leaves empty.
	Spare Spare
	// Feel is the creator's answers on level, length, surprise and progress
	// picture, and Scene the place they picked; empty fields are open.
	Feel  Feel
	Scene string
	// Voice is what the place they picked says when they wrote no story.
	Voice Voice
	// Journey is where an adventure goes and who is met there.
	Journey Journey
	// Gist is set when the game is made from the creator's own content
	// (a ContentKit): the specifier must keep it and fill only what it
	// leaves open. Elements then hold the content's pictures and named
	// subjects (see ContentElements).
	Gist *model.Gist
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

// KeywordElements turns keywords into elements in role order (the hero
// first) when there is no picture to analyse, and guesses an intent.
func KeywordElements(keywords []string) ([]model.Element, string) {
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
			Description: fmt.Sprintf("the %s the creator named", l),
		})
	}
	labelsOut := make([]string, len(elements))
	for i, e := range elements {
		labelsOut[i] = e.Label
	}
	return elements, fmt.Sprintf("A game starring %s", strings.Join(labelsOut, ", "))
}

// RemixDesignDoc is the starting design for a remix, before its parent's
// title, story and rules are applied (see pipeline.applyRemixDesignDoc).
func RemixDesignDoc(elements []model.Element, keywords []string) *model.DesignDoc {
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
	first, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(first)) + s[n:]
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
	for i, k := range r.Keepers() {
		use(fmt.Sprintf("keeper %d", i+1), k.Sprite)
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
	doc.Story = StoryLines(doc)
	doc.Controls = []string{"drag", "tap"}
	if g, _ := recipe.LookupGenre(r.Genre); r.Controls == "tap" || len(g.Controls) == 1 && g.Controls[0] == "tap" {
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
	case "quest", "wander":
		doc.Mechanics = fmt.Sprintf("Touch where %s should go. Find %s for whoever is there, and the way to the next place opens.", r.Hero.Name, nameList(r.Goodies))
	case "run":
		doc.Mechanics = fmt.Sprintf("Tap left or right to move %s between three lanes, grab %s and miss the trouble.", r.Hero.Name, nameList(r.Goodies))
	case "grow":
		doc.Mechanics = fmt.Sprintf("Drag %s anywhere to eat %s and grow, until nothing is too big.", r.Hero.Name, nameList(r.Goodies))
	case "sort":
		doc.Mechanics = "Tap the basket each thing belongs in before it crosses the line."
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
		if r.Genre == recipe.GenreSort {
			doc.LoseCondition = fmt.Sprintf("Using the wrong basket %d times ends the run.", exp.Failure.Health)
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
