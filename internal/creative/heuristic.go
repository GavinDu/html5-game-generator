package creative

import (
	"context"
	"fmt"
	"strings"

	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// Heuristic designs games by rule, with no model. ANALYZE finds drawn
// regions with media.FindBlobs (so sprites are cut from the creator's
// drawing); SPEC assigns recipe roles by size: the first other thing drawn
// is caught, the second is dodged. What it cannot know is what a drawing
// shows: its labels are colours, which is a gap a GapFiller may fill.
type Heuristic struct{}

var _ Analyzer = Heuristic{}
var _ Specifier = Heuristic{}

// shapeNouns name a drawn shape nobody has named, by its likely role.
var shapeNouns = []string{"friend", "treasure", "trouble", "buddy"}

func (Heuristic) Analyze(_ context.Context, jpeg []byte, keywords []string) (*Analysis, *model.LLMUsage, error) {
	img, err := media.DecodeBounded(jpeg)
	if err != nil {
		return nil, nil, err
	}
	blobs := media.FindBlobs(img, 4)
	a := &Analysis{}
	if media.IsCutout(img) {
		// Whoever cut it out already said what the picture is of: all of it.
		blobs = []media.Blob{{Box: [4]float64{0, 0, 1, 1}, Area: 1, Color: media.AverageColor(img)}}
	}
	for i, b := range blobs {
		box := b.Box
		kind := "prop"
		if i == 0 {
			kind = "character"
		}
		label := media.ColorName(b.Color) + " " + shapeNouns[i%len(shapeNouns)]
		if i < len(keywords) && strings.TrimSpace(keywords[i]) != "" {
			label = strings.ToLower(strings.TrimSpace(keywords[i]))
		}
		conf := 0.5
		if b.Area == 1 {
			conf = 1
		}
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
	name := called(hero.Label)
	r := &recipe.Recipe{
		Recipe: recipe.Version, Hero: recipe.Actor{Name: hero.Label, Sprite: sprite(hero)}, Goal: 12,
		Genre: req.Genre, Style: req.Style,
	}
	if len(rest) > 0 {
		r.Goodies = []recipe.Actor{{Name: rest[0].Label, Sprite: sprite(rest[0]), Points: 1}}
	} else {
		r.Goodies = []recipe.Actor{{Name: "star", Points: 1}}
	}
	if len(rest) > 1 {
		r.Hazards = []recipe.Actor{{Name: rest[1].Label, Sprite: sprite(rest[1])}}
		r.Lives = 3
	}
	doc := &model.DesignDoc{Elements: els, Recipe: r}
	PinPlay(doc, req.Play, req.Spare)
	// The creator's own words choose what they did not pick: the way to
	// play, the progress picture, the hazard risk and the pace.
	labels := make([]string, 0, len(els))
	for _, e := range els {
		labels = append(labels, e.Label)
	}
	FitToWords(r, append([]string{req.Intent, strings.Join(labels, " ")}, req.Keywords...)...)
	r.Title = heuristicTitle(r, name)
	r.Pitch = clipText(heuristicPitch(r, name), 200)
	r.Story = storyFor(r, name, "", "", nil)
	r.WinText = winLine(name)
	doc.MusicMood = musicMood(r, req.Intent, req.Keywords)
	r.Scene = SceneFor(doc.MusicMood, append([]string{req.Intent, strings.Join(labels, " ")}, req.Keywords...)...)
	Describe(doc)
	return doc, &model.LLMUsage{Provider: "heuristic"}, nil
}

// shapeName reports a name the rules gave a shape nobody named.
func shapeName(name string) bool {
	for _, noun := range shapeNouns {
		if strings.HasSuffix(name, " "+noun) {
			return true
		}
	}
	return false
}

// unnamedHero stands in a sentence for a hero nobody has named: "gray
// friend" says what the rules saw, not who it is.
const unnamedHero = "our hero"

// called is a hero's name as sentences about the game use it.
func called(name string) string {
	if shapeName(name) {
		return unnamedHero
	}
	return upperFirst(name)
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
