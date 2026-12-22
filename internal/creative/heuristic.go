package creative

import (
	"context"
	"fmt"
	"strings"

	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// Heuristic is a deterministic, model-free provider. ANALYZE finds drawn
// regions with media.FindBlobs (so sprites are still cut from the
// creator's drawing); SPEC assigns recipe roles by size: the first other
// thing drawn is caught, the second is dodged. It is the offline/benchmark baseline and a cheap
// fallback, not a substitute for real understanding: labels are colours.
type Heuristic struct{}

var _ Analyzer = Heuristic{}
var _ Specifier = Heuristic{}

func (Heuristic) Analyze(_ context.Context, jpeg []byte, keywords []string) (*Analysis, *model.LLMUsage, error) {
	img, err := media.DecodeBounded(jpeg)
	if err != nil {
		return nil, nil, err
	}
	blobs := media.FindBlobs(img, 4)
	a := &Analysis{}
	nouns := []string{"friend", "treasure", "trouble", "buddy"}
	for i, b := range blobs {
		box := b.Box
		kind := "prop"
		if i == 0 {
			kind = "character"
		}
		label := media.ColorName(b.Color) + " " + nouns[i%len(nouns)]
		if i < len(keywords) && strings.TrimSpace(keywords[i]) != "" {
			label = strings.ToLower(strings.TrimSpace(keywords[i]))
		}
		conf := 0.5
		a.Elements = append(a.Elements, model.Element{
			ID: fmt.Sprintf("el_%d", i+1), Label: label, Kind: kind, Box: &box, Confidence: &conf,
			Description: fmt.Sprintf("a %s drawn shape (%.0f%% of the picture)", media.ColorName(b.Color), b.Area*100),
		})
	}
	if len(a.Elements) == 0 {
		// Nothing to cut out (a blank or busy photo): the creator's words
		// still make a game, with procedural art.
		els, intent := KeywordElements(keywords)
		return &Analysis{Elements: els, Intent: intent}, &model.LLMUsage{Provider: "heuristic"}, nil
	}
	a.Intent = fmt.Sprintf("A game starring the %s", a.Elements[0].Label)
	return a, &model.LLMUsage{Provider: "heuristic"}, nil
}

func (Heuristic) Specify(_ context.Context, req SpecRequest) (*model.DesignDoc, *model.LLMUsage, error) {
	if req.Gist != nil && len(req.Elements) > 0 {
		doc := specifyContent(req)
		PinGist(doc)
		Describe(doc)
		return doc, &model.LLMUsage{Provider: "heuristic"}, nil
	}
	els := req.Elements
	// Nothing analysed (an empty questionnaire): the keywords, or a default
	// hero, still make a game, drawn procedurally since no element exists
	// to cut out.
	stand := len(els) == 0
	if stand {
		els, _ = KeywordElements(req.Keywords)
	}
	sprite := func(e model.Element) string {
		if stand {
			return ""
		}
		return e.ID
	}
	els = nameShapesFromIdea(els, req.Intent)
	hero := els[0]
	for _, e := range els {
		if e.Kind == "character" {
			hero = e
			break
		}
	}
	var rest []model.Element
	for _, e := range els {
		if e.ID != hero.ID && e.Kind != "background" {
			rest = append(rest, e)
		}
	}
	name := upperFirst(hero.Label)
	r := &recipe.Recipe{
		Recipe: recipe.Version, Hero: recipe.Actor{Name: hero.Label, Sprite: sprite(hero)}, Goal: 12,
		Genre: req.Genre, Style: req.Style,
	}
	collectible := "stars"
	if len(rest) > 0 {
		r.Goodies = []recipe.Actor{{Name: rest[0].Label, Sprite: sprite(rest[0]), Points: 1}}
		collectible = rest[0].Label
	} else {
		r.Goodies = []recipe.Actor{{Name: "star", Points: 1}}
	}
	if len(rest) > 1 {
		r.Hazards = []recipe.Actor{{Name: rest[1].Label, Sprite: sprite(rest[1])}}
		r.Lives = 3
	}
	// The creator's own words choose the way to play, the progress
	// picture, the hazard risk and the pace.
	labels := make([]string, 0, len(els))
	for _, e := range els {
		labels = append(labels, e.Label)
	}
	FitToWords(r, append([]string{req.Intent, strings.Join(labels, " ")}, req.Keywords...)...)
	tap := r.Genre == "tap"
	switch {
	case len(rest) > 1 && tap:
		r.Title = capWords(fmt.Sprintf("%s Taps the %s", name, collectible), 60)
		r.Pitch = fmt.Sprintf("Tap the %s for %s, but never the %s.", collectible, name, rest[1].Label)
	case len(rest) > 1 && r.Progress == "path":
		r.Title = capWords(fmt.Sprintf("%s Gets Away", name), 60)
		r.Pitch = fmt.Sprintf("Grab %s and dodge the %s to make it to the exit.", collectible, rest[1].Label)
	case len(rest) > 1:
		r.Title = capWords(fmt.Sprintf("%s Dodges the %s", name, rest[1].Label), 60)
		r.Pitch = fmt.Sprintf("%s catches %s while dodging the %s.", name, collectible, rest[1].Label)
	case tap:
		r.Title = capWords(fmt.Sprintf("%s's Tap Party", name), 60)
		r.Pitch = fmt.Sprintf("Tap the drifting %s with %s.", collectible, name)
	default:
		r.Title = capWords(fmt.Sprintf("%s's Big Catch", name), 60)
		r.Pitch = fmt.Sprintf("%s catches falling %s.", name, collectible)
	}
	r.Pitch = clipText(r.Pitch, 200)
	doc := &model.DesignDoc{Elements: els, MusicMood: musicMood(r, req.Intent, req.Keywords), Recipe: r}
	Describe(doc)
	return doc, &model.LLMUsage{Provider: "heuristic"}, nil
}

// nameShapesFromIdea renames shapes the analyzer could only describe by
// colour ("gray friend") with the creator's typed idea, in role order: the
// hero, what it catches, what it dodges. Elements named by keywords or a
// vision model keep their names; the slice passed in is not changed.
func nameShapesFromIdea(els []model.Element, intent string) []model.Element {
	intent = strings.TrimSpace(intent)
	if intent == "" || strings.HasPrefix(intent, "A game starring ") {
		return els
	}
	named := IdeaElements(intent)
	out := append([]model.Element(nil), els...)
	j := 0
	for i := range out {
		if out[i].Kind == "background" {
			continue
		}
		if j >= len(named) {
			break
		}
		if isShapeLabel(out[i].Description) {
			out[i].Label = named[j].Label
		}
		j++
	}
	return out
}

// musicMood picks the theme's mood from the creator's words and the pace.
func musicMood(r *recipe.Recipe, intent string, keywords []string) string {
	seen := map[string]bool{}
	for _, t := range append([]string{intent}, keywords...) {
		for _, w := range ideaWords(t) {
			seen[w] = true
		}
	}
	switch {
	case seen["spooky"] || seen["scary"] || seen["ghost"] || seen["ghosts"] || seen["haunted"]:
		return "spooky"
	case r.Pace == "calm" || seen["sleepy"] || seen["bedtime"]:
		return "calm"
	case r.Genre == "tap":
		return "playful"
	}
	return "adventurous"
}

func capWords(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.TrimSpace(s[:strings.LastIndex(s[:n], " ")])
}
