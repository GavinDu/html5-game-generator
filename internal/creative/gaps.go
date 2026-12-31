package creative

// The one place a model takes part in making a game. The rules design the
// whole game first (Heuristic, or a ready-made template), so it is already
// playable; then, once at most, a GapFiller is shown what the creator left
// open and offers names and words for it. It never decides how the game
// plays, never touches an answer, and its reply can be late, wrong or
// missing without costing the creator their game.

import (
	"context"
	"math"
	"strings"

	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// GapFiller names and words what a creator left open.
type GapFiller interface {
	FillGaps(ctx context.Context, req GapRequest) (*GapFill, *model.LLMUsage, error)
}

// GapThing is one thing in the game.
type GapThing struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"` // hero, goodie, hazard, friend or scenery
	// Open says the name is a guess and may be replaced.
	Open bool `json:"open"`
	// Picture is the 1-based picture the thing was cut from, 0 for none.
	Picture int `json:"picture,omitempty"`
	// Box is where it was found in that picture (fractions of its size).
	Box *[4]float64 `json:"box,omitempty"`
	// CutOut says the picture arrived with its subject already cut out, so
	// there is no better cut to offer.
	CutOut bool `json:"-"`
}

// GapRequest is a finished design with its gaps marked.
type GapRequest struct {
	Idea   string
	Play   string // what the player does, in words
	Things []GapThing
	// Title, Scene and Mood are what the rules chose. The Open flags say
	// which of them, and whether the story, may be replaced.
	Title, Scene, Mood             string
	TitleOpen, SceneOpen, MoodOpen bool
	StoryOpen                      bool
	// Beats are the creator's own story lines, which stay as written.
	Beats []string
	// Pictures are the ones with something unnamed or unclear in them.
	Pictures []GapPicture
}

// GapPicture is one of the creator's pictures.
type GapPicture struct {
	Number int
	Ref    string // element SourceRef ("" is the single source drawing)
	JPEG   []byte
}

// GapFill is what a filler offers. Anything empty keeps the rules' own.
type GapFill struct {
	Names             map[string]string
	Boxes             map[string][4]float64
	Title, Pitch      string
	Opening, Almost   string
	WinText, LoseText string
	Scene, Mood       string
}

// FindGaps marks what a creator left open in a design made from their own
// words and pictures. ok is false when nothing worth asking about is open:
// they named the game and everything in it, or picked it all.
func FindGaps(doc *model.DesignDoc, req SpecRequest, pictures func(ref string) []byte) (GapRequest, bool) {
	if doc == nil || doc.Recipe == nil {
		return GapRequest{}, false
	}
	if doc.Gist != nil && doc.Gist.StoryFrom == StorySuggested {
		// The app read the pictures on the phone and planned the whole game
		// there, so nothing is left to ask a model.
		return GapRequest{}, false
	}
	r := doc.Recipe
	out := GapRequest{Idea: strings.TrimSpace(req.Intent), Title: r.Title, Scene: r.Scene, Mood: doc.MusicMood,
		TitleOpen: req.Title == "" && (doc.Gist == nil || doc.Gist.Title == ""),
		// An adventure's scene is where it starts, which is play.
		SceneOpen: req.Scene == "" && len(r.Photos) == 0 && r.Genre != recipe.GenreAdventure, MoodOpen: doc.Gist == nil || doc.Gist.MoodFrom != "creator",
	}
	if _, m, ok := recipe.LookupMechanic(r.Mechanic()); ok {
		out.Play = m.Play
	}
	if doc.Gist != nil {
		out.Beats = doc.Gist.Story
	}
	out.StoryOpen = len(out.Beats) == 0
	named := map[string]bool{}
	if doc.Gist != nil {
		for _, s := range doc.Gist.Subjects {
			named[s.ElementID] = s.NameFrom == "creator"
		}
	}
	byID := map[string]model.Element{}
	for _, e := range doc.Elements {
		byID[e.ID] = e
	}
	numbers := map[string]int{}
	add := func(a recipe.Actor, role string) {
		e, ok := byID[a.Sprite]
		if a.Sprite == "" || !ok || (e.Box == nil && e.SourceRef != "") {
			return // drawn for the creator, or ready-made: nothing to ask
		}
		t := GapThing{ID: a.Sprite, Name: a.Name, Role: role, Box: e.Box, CutOut: e.Confidence != nil && *e.Confidence == 1}
		t.Open = !named[a.Sprite] && guessed(e)
		if e.Box != nil && (t.Open || unclear(*e.Box) && !t.CutOut) {
			if numbers[e.SourceRef] == 0 {
				if jpeg := pictures(e.SourceRef); len(jpeg) > 0 {
					numbers[e.SourceRef] = len(out.Pictures) + 1
					out.Pictures = append(out.Pictures, GapPicture{len(out.Pictures) + 1, e.SourceRef, jpeg})
				}
			}
			t.Picture = numbers[e.SourceRef]
		}
		out.Things = append(out.Things, t)
	}
	add(r.Hero, "hero")
	for _, a := range r.Goodies {
		add(a, "goodie")
	}
	for _, a := range r.Hazards {
		add(a, "hazard")
	}
	for _, a := range r.Keepers() {
		add(*a, "friend")
	}
	for _, a := range SceneryFor(doc) {
		add(a, "scenery")
	}
	open := out.TitleOpen || out.StoryOpen || len(out.Pictures) > 0
	for _, t := range out.Things {
		open = open || t.Open
	}
	return out, open
}

// guessed reports a name the rules made up or read out of a sentence, as
// opposed to one the creator gave the thing.
func guessed(e model.Element) bool {
	if e.Box == nil {
		return strings.HasSuffix(e.Description, "from the creator's idea") || strings.HasSuffix(e.Description, "from the creator's words")
	}
	if strings.HasPrefix(e.Label, "picture ") {
		return true
	}
	return isShapeLabel(e.Description) && shapeName(e.Label)
}

// unclear reports a cut-out that is nearly the whole picture: the rules
// found no single thing to cut around.
func unclear(b [4]float64) bool { return (b[2]-b[0])*(b[3]-b[1]) > 0.8 }

// ApplyGapFill returns the design with a filler's offers put into its open
// places. The design passed in is not changed, so a caller can keep it
// when the filled one does not pass its checks.
func ApplyGapFill(doc *model.DesignDoc, req GapRequest, f *GapFill) *model.DesignDoc {
	if doc == nil || doc.Recipe == nil || f == nil {
		return doc
	}
	out := *doc
	out.Recipe = doc.Recipe.Clone()
	out.Recipe.Story = append([]string(nil), doc.Recipe.Story...)
	out.Elements = append([]model.Element(nil), doc.Elements...)
	r := out.Recipe

	renamed := false
	for _, t := range req.Things {
		if b, ok := f.Boxes[t.ID]; ok && t.Picture > 0 && !t.CutOut && validBox(b) {
			for i := range out.Elements {
				if out.Elements[i].ID == t.ID {
					box := b
					out.Elements[i].Box = &box
				}
			}
		}
		name := clipRunes(cleanLine(f.Names[t.ID]), 40)
		if !t.Open || name == "" || strings.EqualFold(name, t.Name) {
			continue
		}
		renamed = true
		for i := range out.Elements {
			if out.Elements[i].ID == t.ID {
				out.Elements[i].Label = name
			}
		}
		if _, actor := roleOf(&out, t.ID); actor != nil {
			actor.Name = name
		}
	}
	hero := spoken(r.Hero.Name)
	if renamed {
		// The rules' own words used the old names.
		r.Hint = ""
		r.Pitch = PitchFor(r)
		if req.TitleOpen {
			r.Title = heuristicTitle(r, hero)
		}
	}
	line := func(s string, n int) string { return clipRunes(cleanLine(s), n) }
	if s := line(f.Title, 60); s != "" && req.TitleOpen {
		r.Title = s
	}
	if s := line(f.Pitch, 200); s != "" {
		r.Pitch = s
	}
	r.Story = storyFor(r, hero, line(f.Opening, recipe.MaxStoryLine), line(f.Almost, recipe.MaxStoryLine), req.Beats)
	if s := line(f.WinText, 60); s != "" {
		r.WinText = s
	} else if win, _ := r.AdventureEnds(); renamed && win != "" && r.Genre == recipe.GenreAdventure {
		r.WinText = win
	} else if renamed {
		r.WinText = winLine(hero)
	}
	if s := line(f.LoseText, 60); s != "" {
		r.LoseText = s
	}
	if req.SceneOpen && contains(media.Scenes, f.Scene) {
		r.Scene = f.Scene
	}
	if req.MoodOpen && contains(MusicMoods, f.Mood) {
		out.MusicMood = f.Mood
	}
	return &out
}

func validBox(b [4]float64) bool {
	for _, v := range b {
		if math.IsNaN(v) || v < 0 || v > 1 {
			return false
		}
	}
	return b[2]-b[0] >= 0.02 && b[3]-b[1] >= 0.02
}

// StoryOf is the story a game tells: its own lines, or, for one designed
// before games had any, the lines the rules would open it with.
func StoryOf(r *recipe.Recipe) (lines []string, written bool) {
	if r == nil {
		return nil, false
	}
	if len(r.Story) > 0 || r.Genre == recipe.GenreAdventure || strings.TrimSpace(r.Hero.Name) == "" ||
		len(r.Goodies) == 0 && r.Mechanic() != "survive" {
		return r.Story, false
	}
	return storyFor(r, spoken(r.Hero.Name), "", "", nil), true
}

// storyFor is the story of a game: its opening, then the creator's beats,
// or without any the line near the end. A line left empty gets the rules'
// own words, except on an adventure, where every place has words of its own.
func storyFor(r *recipe.Recipe, hero, opening, almost string, beats []string) []string {
	if r.Genre != recipe.GenreAdventure {
		if opening == "" {
			opening = openingLine(r, hero)
		}
		if almost == "" {
			almost = almostLine(hero)
		}
	}
	var story []string
	if opening != "" {
		story = append(story, opening)
	}
	if len(beats) > 0 {
		return withBeats(append(story, beats...), beats)
	}
	if almost != "" && opening != "" {
		story = append(story, almost)
	}
	return story
}

func almostLine(hero string) string { return voiced("Almost there, "+hero+"!", hero) }

func winLine(hero string) string { return clipText("Hooray for "+hero+"!", 80) }
