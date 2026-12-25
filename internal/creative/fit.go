package creative

import (
	"strings"

	"doodlequest/internal/recipe"
)

// Words in a creator's idea that say what kind of game they mean. Model-free
// SPEC reads them so the idea, not a fixed default, picks the way to play,
// the progress picture, how hard hazards press and how fast things fall.
var (
	// Tapping things where they float: the tap genre.
	fitTapWords = words("tap", "taps", "tapping", "pop", "pops", "popping", "whack", "whacks",
		"bonk", "squish", "squishes", "burst", "bursts", "bubble", "bubbles", "balloon", "balloons",
		"firefly", "fireflies", "mole", "moles", "click", "poke", "pokes")
	// Getting away or getting somewhere: the hero runs a path to an exit.
	fitPathWords = words("escape", "escapes", "escaping", "flee", "flees", "fleeing", "chase",
		"chased", "chasing", "race", "races", "racing", "run", "runs", "running", "journey",
		"home", "exit", "door", "rescue", "rescues", "trip", "adventure", "quest", "away", "getaway")
	// Going places: the adventure genre.
	fitAdventureWords = words("adventure", "adventures", "explore", "explores", "exploring", "explorer",
		"quest", "journey", "expedition", "voyage")
	// Putting things where they belong, getting bigger, and running in lanes:
	// the ways to play named only by words that mean nothing else here.
	fitSortWords = words("sort", "sorts", "sorting", "tidy", "tidies", "tidying")
	fitGrowWords = words("grow", "grows", "growing", "bigger")
	fitLaneWords = words("runner", "lane", "lanes")
	// Asking for a challenge keeps hazards at full strength.
	fitHardWords = words("hard", "harder", "challenge", "challenging", "tough", "danger",
		"dangerous", "scary", "battle", "fight", "boss", "extreme", "impossible")
	fitFastWords = words("fast", "faster", "speed", "speedy", "quick", "quickly", "rush",
		"zoom", "zooming", "storm", "frantic", "crazy")
	fitCalmWords = words("calm", "gentle", "slow", "slowly", "sleepy", "bedtime", "relax",
		"relaxing", "cozy", "peaceful", "baby", "toddler", "easy")
)

func words(ws ...string) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

// FitToWords sets the recipe fields a creator's words decide, leaving any
// field the creator (or a pinned pick) already set alone:
//
//   - genre: tap when the idea is about tapping or popping things, and an
//     adventure when it is about one or about exploring; sorting, growing
//     and lanes name theirs;
//   - progress: a path to an exit for escapes, chases, races and journeys;
//   - risk: low unless the idea asks for a challenge, because hazards are
//     a side risk to catching for the young players most games are made
//     for (the iPhone playtests scored low-risk games higher);
//   - pace: calm or fast when the idea says so.
func FitToWords(r *recipe.Recipe, text ...string) {
	if r == nil {
		return
	}
	seen := map[string]bool{}
	for _, t := range text {
		for _, w := range ideaWords(t) {
			seen[w] = true
		}
	}
	any := func(set map[string]bool) bool {
		for w := range set {
			if seen[w] {
				return true
			}
		}
		return false
	}
	if r.Genre == "" && any(fitTapWords) {
		r.Genre = "tap"
	}
	if r.Genre == "" && any(fitAdventureWords) && len(r.Goodies) > 0 {
		r.Genre = recipe.GenreAdventure
	}
	for _, w := range []struct {
		genre string
		words map[string]bool
	}{{recipe.GenreSort, fitSortWords}, {recipe.GenreGrow, fitGrowWords}, {recipe.GenreRunner, fitLaneWords}} {
		if r.Genre == "" && any(w.words) && len(r.Goodies) > 0 {
			r.Genre = w.genre
		}
	}
	if r.Progress == "" && (r.Genre == "" || r.Genre == recipe.DefaultGenre) && any(fitPathWords) && len(r.Hazards) > 0 {
		r.Progress = "path"
	}
	if r.Risk == "" {
		r.Risk = "low"
		if any(fitHardWords) {
			r.Risk = "normal"
		}
	}
	if r.Pace == "" {
		switch {
		case any(fitCalmWords):
			r.Pace = "calm"
		case any(fitFastWords):
			r.Pace = "fast"
		}
	}
}

// isShapeLabel reports whether an element's label was made up by the
// model-free analyzer from a colour ("gray friend") rather than read from
// the creator's words or a vision model.
func isShapeLabel(desc string) bool {
	return strings.HasPrefix(desc, "a ") && strings.Contains(desc, "drawn shape")
}
