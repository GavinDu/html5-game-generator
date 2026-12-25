package creative

// A Designer goes further than a GapFiller: besides names and words it
// designs the game inside what the creator decided. It draws the level row by
// row, sets how the game builds up, tells its story and picks the look, for
// every one of those the creator left open, and it does so several times over,
// so the best can be kept.
//
// The rules stay in charge. A design is written in the recipe's own checked
// format, an answer of the creator's always wins, and the game the rules made
// is one of the candidates, so a model that is wrong, late or missing costs
// nobody their game.

import (
	"context"
	"fmt"
	"math"
	"strings"
	"unicode"

	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// MaxDesigns is the most designs one request asks for: more would not fit
// the answer a small model or a gateway gives.
const MaxDesigns = 4

// OwnGame is the twist of the game the rules made by themselves.
const OwnGame = "the rules' own game"

// Designer offers whole designs for a game.
type Designer interface {
	Design(ctx context.Context, req DesignRequest) ([]DesignOffer, *model.LLMUsage, error)
}

// DesignRequest is a game the rules finished, with everything the creator
// left open marked.
type DesignRequest struct {
	Gaps GapRequest
	// Count is how many designs to offer.
	Count int
	// Genre and Mechanic are how the game plays. They are never open.
	Genre, Mechanic string
	// Hero, Goodies and Hazards are who is in it, by name.
	Hero             string
	Goodies, Hazards []string
	// Columns is how wide a row of the level is, 0 when this way to play
	// has no level to draw.
	Columns int
	// Styles, Bonuses, Progress and Levels are the answers that are open and
	// fit this way to play; an empty list is a question the creator answered
	// (or that does not apply).
	Styles, Bonuses, Progress, Levels []string
	// Places are where an adventure could go when its trail is open.
	Places []string
	// Seconds is about how long a round should take, and Rows how many rows
	// of a level that is.
	Seconds, Rows int
	// Check says what is wrong with an offer, for the one correction a
	// designer may ask its model for.
	Check func(DesignOffer) []string
	// Before is a design that was played, and Notes what playing it showed.
	// With them the designer is asked to do better.
	Before *DesignOffer
	Notes  []string
}

// DesignOffer is one design. Anything empty keeps the rules' own.
type DesignOffer struct {
	// Twist says in a line what makes this design its own. It is for the
	// log and the next request, never for the game.
	Twist string       `json:"twist,omitempty"`
	Words GapFill      `json:"-"`
	Story []string     `json:"story,omitempty"`
	Acts  []recipe.Act `json:"acts,omitempty"`
	Trail []string     `json:"trail,omitempty"`
	Level string       `json:"level,omitempty"`
	Style string       `json:"style,omitempty"`
	Bonus string       `json:"bonus,omitempty"`
	// Progress is the picture that fills as the goal does.
	Progress string `json:"progress,omitempty"`
}

// roundSeconds is how long a round is for each answer to "How long is a
// round?". "About a minute" is with the start and the result card.
var roundSeconds = map[string]int{"quick": 20, "regular": 38, "long": 60}

// FindDesign marks what a designer may decide in a design the rules made.
// gaps is what FindGaps found in it.
func FindDesign(doc *model.DesignDoc, req SpecRequest, gaps GapRequest, count int) DesignRequest {
	r := doc.Recipe
	genre, _ := recipe.LookupGenre(r.Genre)
	out := DesignRequest{Gaps: gaps, Count: min(max(count, 1), MaxDesigns), Genre: genre.ID, Mechanic: r.Mechanic(),
		Hero: r.Hero.Name, Columns: recipe.ActColumns(genre.ID), Seconds: roundSeconds["regular"]}
	for _, g := range r.Goodies {
		out.Goodies = append(out.Goodies, g.Name)
	}
	for _, h := range r.Hazards {
		out.Hazards = append(out.Hazards, h.Name)
	}
	if s, ok := roundSeconds[req.Feel.Length]; ok {
		out.Seconds = s
	}
	if req.Style == "" {
		out.Styles = genre.Styles
	}
	open := func(answer string, choices []Choice) (ids []string) {
		for _, c := range choices {
			if answer == "" && Suits(out.Mechanic, c.ID) {
				ids = append(ids, c.ID)
			}
		}
		return ids
	}
	out.Bonuses = open(req.Feel.Bonus, BonusChoices)
	out.Progress = open(req.Feel.Progress, ProgressChoices)
	if len(r.Hazards) > 0 {
		out.Levels = open(req.Feel.Level, Levels)
	}
	if genre.ID == recipe.GenreAdventure && len(req.Journey.Trail) == 0 {
		out.Places = recipe.PlaceIDs
	}
	if out.Mechanic == "survive" {
		// The goal is the seconds themselves.
		out.Seconds = max(r.Goal, recipe.MinSurvive)
	}
	out.Rows = recipe.ActRowsFor(genre.ID, r.Pace, out.Seconds)
	return out
}

// ApplyDesign returns the design with an offer put into its open places. The
// design passed in is not changed. It takes only what was open; whether the
// result is a fair, playable game is for the usual checks to say.
func ApplyDesign(doc *model.DesignDoc, spec SpecRequest, req DesignRequest, offer DesignOffer) *model.DesignDoc {
	if doc == nil || doc.Recipe == nil {
		return doc
	}
	words := offer.Words
	keepKindWords(&words)
	out := ApplyGapFill(doc, req.Gaps, &words)
	r := out.Recipe
	feel := spec.Feel
	if contains(req.Levels, offer.Level) {
		feel.Level = offer.Level
	}
	if contains(req.Bonuses, offer.Bonus) {
		feel.Bonus = offer.Bonus
	}
	if contains(req.Progress, offer.Progress) {
		feel.Progress = offer.Progress
	}
	PinFeel(out, feel)
	if contains(req.Styles, offer.Style) {
		r.Style = offer.Style
	}
	if len(req.Places) > 0 && len(offer.Trail) >= 2 {
		r.Trail = recipe.TrailThrough(offer.Trail, recipe.StartPlace(r.Scene))
		PinJourney(out, Journey{Friends: spec.Journey.Friends}, feel.Length)
	}
	if len(req.Gaps.Beats) == 0 {
		var story []string
		for _, line := range offer.Story {
			if line = clipRunes(cleanLine(line), recipe.MaxStoryLine); line != "" && kindWords(line) && len(story) < recipe.MaxStory {
				story = append(story, line)
			}
		}
		if len(story) >= 2 {
			r.Story = story
		}
	}
	if req.Columns > 0 && len(offer.Acts) > 0 {
		r.Acts = (&recipe.Recipe{Acts: offer.Acts}).Clone().Acts
		r.MendActs()
		r.Goal = max(recipe.GoalFor(r, req.Seconds), len(r.Story))
	}
	return out
}

// WordsOnly is what is left of an offer when only its words are used: the
// rules' own game, better named and told.
func (o DesignOffer) WordsOnly() DesignOffer {
	return DesignOffer{Twist: OwnGame, Words: o.Words}
}

// keepKindWords drops what no young child should read. The rules' own words
// stand in for it.
func keepKindWords(f *GapFill) {
	for _, s := range []*string{&f.Title, &f.Pitch, &f.Opening, &f.Almost, &f.WinText, &f.LoseText} {
		if !kindWords(*s) {
			*s = ""
		}
	}
	names := map[string]string{}
	for id, name := range f.Names {
		if kindWords(name) {
			names[id] = name
		}
	}
	f.Names = names
	if f.Scene != "" && !contains(media.Scenes, f.Scene) {
		f.Scene = ""
	}
}

var unkind = words("kill", "kills", "killed", "killer", "murder", "blood", "bloody", "dead", "die", "dies", "death", "gun", "guns",
	"shoot", "shooting", "knife", "stab", "corpse", "hate", "stupid", "idiot", "dumb", "loser", "ugly", "sexy", "sex", "nude", "naked", "drunk",
	"beer", "wine", "vodka", "drug", "drugs", "cigarette", "hell", "damn", "crap", "suicide", "bomb", "terrorist")

// kindWords reports whether a line a model wrote may be shown in a game for
// young children: none of the words above, and nothing that points outside
// the game, such as an address or a phone number.
func kindWords(line string) bool {
	lower := strings.ToLower(line)
	for _, s := range []string{"http", "www.", ".com", ".net", ".org", "@", "://"} {
		if strings.Contains(lower, s) {
			return false
		}
	}
	digits := 0
	for _, r := range lower {
		if unicode.IsDigit(r) {
			digits++
		}
	}
	if digits > 4 {
		return false
	}
	for _, w := range strings.FieldsFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if unkind[w] {
			return false
		}
	}
	return true
}

// LevelProblems says when a drawn level is much shorter or longer than the
// round the creator asked for. The recipe's own checks cannot know that.
func LevelProblems(r *recipe.Recipe, seconds int) []string {
	if r == nil || len(r.Acts) == 0 || seconds <= 0 || r.Mechanic() == "survive" {
		return nil
	}
	secs, want := recipe.ActSeconds(r.Genre, r.Pace, r.Acts), float64(seconds)
	if secs >= 0.6*want && secs <= 1.6*want {
		return nil
	}
	rows := 0
	for _, a := range r.Acts {
		rows += len(a.Rows)
	}
	return []string{fmt.Sprintf("the %d rows of the acts take %.0f seconds and a round should take about %d; draw about %d rows in all",
		rows, secs, seconds, recipe.ActRowsFor(r.Genre, r.Pace, seconds))}
}

// StaticScore ranks designs when nobody can play them: how much of what was
// asked for a design really holds. It never says that a game is good, only
// which of several to prefer until one has been played.
func StaticScore(r *recipe.Recipe) float64 {
	s := math.Min(float64(len(r.Story)), 4) / 4
	if len(r.Acts) == 0 {
		return s
	}
	rows, distinct, risky := 0, map[string]bool{}, 0
	for _, a := range r.Acts {
		for _, row := range a.Rows {
			rows++
			distinct[row] = true
			if strings.ContainsRune(row, 'x') && strings.ContainsAny(row, "oO") {
				risky++
			}
		}
	}
	return s + 1 + float64(len(distinct))/float64(rows) + math.Min(1, 3*float64(risky)/float64(rows))
}
