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
		return nil, &model.LLMUsage{Provider: "heuristic"}, fmt.Errorf("no drawing found in the picture")
	}
	a.Intent = fmt.Sprintf("A game starring the %s", a.Elements[0].Label)
	return a, &model.LLMUsage{Provider: "heuristic"}, nil
}

func (Heuristic) Specify(_ context.Context, req SpecRequest) (*model.DesignDoc, *model.LLMUsage, error) {
	if len(req.Elements) == 0 {
		return nil, nil, fmt.Errorf("spec needs at least one element")
	}
	els := req.Elements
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
	base := StubDesignDoc(els, req.Keywords)
	name := upperFirst(hero.Label)
	r := &recipe.Recipe{
		Recipe: recipe.Version, Hero: recipe.Actor{Name: hero.Label, Sprite: hero.ID}, Goal: 12,
		Genre: req.Genre, Style: req.Style,
	}
	collectible := "stars"
	if len(rest) > 0 {
		r.Goodies = []recipe.Actor{{Name: rest[0].Label, Sprite: rest[0].ID, Points: 1}}
		collectible = rest[0].Label
	} else {
		r.Goodies = []recipe.Actor{{Name: "star", Points: 1}}
	}
	tap := req.Genre == "tap"
	switch {
	case len(rest) > 1 && tap:
		r.Hazards = []recipe.Actor{{Name: rest[1].Label, Sprite: rest[1].ID}}
		r.Lives = 3
		r.Title = capWords(fmt.Sprintf("%s Taps the %s", name, collectible), 60)
		r.Pitch = fmt.Sprintf("Tap the %s for %s, but never the %s.", collectible, name, rest[1].Label)
	case len(rest) > 1:
		r.Hazards = []recipe.Actor{{Name: rest[1].Label, Sprite: rest[1].ID}}
		r.Lives = 3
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
	doc := &model.DesignDoc{Elements: els, MusicMood: base.MusicMood, Recipe: r}
	Describe(doc)
	return doc, &model.LLMUsage{Provider: "heuristic"}, nil
}

func capWords(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.TrimSpace(s[:strings.LastIndex(s[:n], " ")])
}
