package creative

import (
	"math/rand"
	"strings"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// DrawLevel draws a level by rule, without any model: the good things lead
// from side to side, trouble lands where the player just was or beside what
// is worth getting, and every act is fuller than the one before. The same
// seed always draws the same level. It is what a designer has to beat, and
// what a game without one can still be given; whether it is fair and any good
// is for the checks and the test players to say.
func DrawLevel(req DesignRequest, seed int64) DesignOffer {
	if req.Columns == 0 {
		return DesignOffer{}
	}
	rng := rand.New(rand.NewSource(seed))
	speeds := []string{"gentle", "steady", "quick"}
	if req.Rows >= 22 {
		speeds = []string{"gentle", "steady", "steady", "quick"}
	}
	rows := min(max((req.Rows+len(speeds)-1)/len(speeds), recipe.MinActRows), recipe.MaxActRows)
	reach := 2
	if req.Genre == recipe.GenreRunner {
		reach = 1
	}
	at, left, side := req.Columns/2, recipe.MaxActThings, 1-2*rng.Intn(2)
	last := ""
	offer := DesignOffer{Twist: "a level drawn by rule"}
	for k, speed := range speeds {
		act := recipe.Act{Speed: speed}
		full := float64(k) / float64(len(speeds)-1) // 0 in the first act, 1 in the last
		room := left / (len(speeds) - k)            // what this act may hold
		for j := 0; j < rows; j++ {
			row := []byte(strings.Repeat(".", req.Columns))
			before, empty := at, strings.Trim(last, ".") == ""
			// On from side to side, turning at the edges and sometimes early.
			if rng.Float64() < 0.25 {
				side = -side
			}
			if at+side < 0 || at+side >= req.Columns {
				side = -side
			}
			at = min(max(at+side*(1+rng.Intn(reach)), 0), req.Columns-1)
			if len(req.Hazards) == 0 && k == 1 && req.Columns%2 == 1 && at == req.Columns/2 {
				// Where nothing can go wrong one act keeps clear of the
				// middle, so the game is not won by standing still.
				at += side
			}
			if len(req.Goodies) > 0 && room > 0 && (empty || rng.Float64() < 0.7+0.25*full && room > (rows-j)/2) {
				row[at] = 'o'
				if j > 1 && rng.Float64() < 0.12+0.12*full {
					row[at] = 'O'
				}
				room--
				left--
			}
			if len(req.Hazards) > 0 && room > (rows-j)/2 && (k > 0 || j > 1 || j > 0 && len(req.Goodies) == 0) && (rng.Float64() < 0.25+0.45*full || len(req.Goodies) == 0 && empty) {
				x := before
				if x == at || rng.Float64() < 0.4 {
					x = at + 1 - 2*rng.Intn(2)
				}
				if x >= 0 && x < req.Columns && row[x] == '.' {
					row[x] = 'x'
					room--
					left--
				}
				// Where trouble is all there is, two at a time leave a gap to
				// find.
				if y := rng.Intn(req.Columns); len(req.Goodies) == 0 && room > 0 && row[y] == '.' && rng.Float64() < 0.2+0.6*full {
					row[y] = 'x'
					room--
					left--
				}
			}
			last = string(row)
			act.Rows = append(act.Rows, last)
		}
		offer.Acts = append(offer.Acts, act)
	}
	return offer
}

// ownLevels is how many levels are drawn for a game that nobody designs, of
// which the best is kept: more hardly get better, and these take a fraction
// of a second.
const ownLevels = 32

// OwnLevel gives a game the best of the levels the rules draw for it, judged
// by a trial on paper (recipe.TryLevel). Without a level of its own a game
// sends the same few things down over and over, and many such games are won
// by somebody who never touches the screen. The same design and seed always
// get the same level. A way to play that has no level to draw, or a design
// that already has one, stays as it is.
func OwnLevel(doc *model.DesignDoc, spec SpecRequest, seed int64) {
	if doc == nil || doc.Recipe == nil || len(doc.Recipe.Acts) > 0 {
		return
	}
	ask := FindDesign(doc, spec, GapRequest{}, 1)
	if ask.Columns == 0 {
		return
	}
	var best *recipe.Recipe
	most := 0.0
	for i := int64(0); i < ownLevels; i++ {
		r := doc.Recipe.Clone()
		r.Acts = DrawLevel(ask, seed+i).Acts
		r.MendActs()
		r.Goal = max(recipe.GoalFor(r, ask.Seconds), len(r.Story))
		if len(r.Check()) > len(doc.Recipe.Check()) || len(LevelProblems(r, ask.Seconds)) > 0 {
			continue
		}
		if t := recipe.TryLevel(r); t.Winnable && !t.IdleWins && t.Score > most {
			best, most = r, t.Score
		}
	}
	if best != nil {
		doc.Recipe.Acts, doc.Recipe.Goal = best.Acts, best.Goal
	}
}
