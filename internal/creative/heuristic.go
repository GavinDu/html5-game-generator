package creative

import (
	"context"
	"fmt"
	"strings"

	"doodlequest/internal/media"
	"doodlequest/internal/model"
)

// Heuristic is a deterministic, model-free provider. ANALYZE finds drawn
// regions with media.FindBlobs (so sprites are still cut from the
// creator's drawing); SPEC assigns roles by size and picks a kit by how many
// things were drawn. It is the offline/benchmark baseline and a cheap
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
	doc := &model.DesignDoc{
		Kit: "catcher", HeroID: hero.ID, Target: 12, MusicMood: base.MusicMood,
		Controls: []string{"drag", "tap"}, Elements: els,
	}
	name := upperFirst(hero.Label)
	collectible := "stars"
	if len(rest) > 0 {
		doc.CollectibleID, collectible = rest[0].ID, rest[0].Label
	} else {
		doc.CollectibleLabel = "star"
	}
	if len(rest) > 1 {
		doc.Kit, doc.HazardID = "dodger", rest[1].ID
		doc.Title = capWords(fmt.Sprintf("%s Dodges the %s", name, rest[1].Label), 60)
		doc.Plot = fmt.Sprintf("%s catches %s while dodging the %s.", name, collectible, rest[1].Label)
		doc.LoseCondition = "Touching the " + rest[1].Label + " three times ends the run."
	} else {
		doc.Title = capWords(fmt.Sprintf("%s's Big Catch", name), 60)
		doc.Plot = fmt.Sprintf("%s catches falling %s.", name, collectible)
		doc.LoseCondition = "None — gentle play, no way to lose."
	}
	doc.WinCondition = capWords(fmt.Sprintf("Catch %d %s", doc.Target, collectible), 60)
	doc.Mechanics = "Drag left and right to catch what falls."
	return doc, &model.LLMUsage{Provider: "heuristic"}, nil
}

func capWords(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.TrimSpace(s[:strings.LastIndex(s[:n], " ")])
}
