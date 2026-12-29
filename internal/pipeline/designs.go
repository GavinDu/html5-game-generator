package pipeline

import (
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"log"
	"slices"
	"strings"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
	"doodlequest/internal/playlab"
)

// DefaultDesignTimeout bounds everything a designer does for one game,
// playing its designs included. After it the rules' own game is made.
const DefaultDesignTimeout = 8 * time.Minute

// DesignOptions says how much a designer does for one game.
type DesignOptions struct {
	// Count is how many designs one request asks for.
	Count int
	// Rounds is how many requests a game may make: the first asks for
	// designs, each further one shows the best so far, with what playing it
	// showed, and asks for better.
	Rounds int
	// Drawn is how many levels the rules draw themselves (creative.DrawLevel),
	// besides the designer's. They cost no request.
	Drawn   int
	Timeout time.Duration
	// Play has test players play the designs and reports on each. Without it
	// designs are only checked and compared on paper.
	Play func(ctx context.Context, games []*gameir.Document) ([]playlab.Report, error)
	// Again is Play with other players. The first few by Play are played
	// again and judged by both: the best of many is often only the luckiest.
	Again func(ctx context.Context, games []*gameir.Document) ([]playlab.Report, error)
}

// finalists is how many designs are played again.
const finalists = 3

// ConfigureDesigner installs the model that designs games inside what their
// creator decided. The game the rules made is always one of the candidates,
// so a game never depends on the model. Call before serving; a nil designer
// restores the gap filler.
func (r *Runner) ConfigureDesigner(name string, d creative.Designer, o DesignOptions) {
	o.Count = min(max(o.Count, 1), creative.MaxDesigns)
	o.Rounds = min(max(o.Rounds, 1), 3)
	o.Drawn = min(max(o.Drawn, 0), 8)
	if o.Timeout <= 0 {
		o.Timeout = DefaultDesignTimeout
	}
	r.designer, r.designs = d, o
	if name != "" && d != nil {
		r.providerName = "heuristic + " + name + " (designs)"
	}
}

// OwnGame is the twist of the game the rules made by themselves.
const OwnGame = creative.OwnGame

// Candidate is one way a game could be: a design that passed every check,
// and what playing it showed.
type Candidate struct {
	Offer  creative.DesignOffer
	Doc    *model.DesignDoc
	Report playlab.Report
	Score  float64
	// Rules says the rules made it: their own game, or a level they drew.
	Rules bool
}

// Explore designs one game and returns every candidate, for the design lab
// (cmd/design-lab). Nothing is stored.
func (r *Runner) Explore(ctx context.Context, gameID string, elements []model.Element, intent string, opts StartOptions) ([]Candidate, *model.LLMUsage, error) {
	total := &model.LLMUsage{}
	record := func(u *model.LLMUsage) {
		if u != nil {
			total.Provider, total.Model = u.Provider, u.Model
			total.TokensIn += u.TokensIn
			total.TokensOut += u.TokensOut
			total.LatencyMs += u.LatencyMs
			total.CostUSD += u.CostUSD
		}
	}
	req := specRequest(elements, intent, nil, opts)
	doc, err := r.rulesDesign(gameID, r.specifierFor(opts), req, func(*model.LLMUsage) {})
	if err != nil {
		return nil, total, err
	}
	return r.Designs(ctx, gameID, doc, req, record), total, nil
}

// designBest has the designer offer designs, plays them and the rules' own
// game, and returns the best. Nil means none could be used, not even the
// rules' own with the designer's words on it.
func (r *Runner) designBest(gameID string, doc *model.DesignDoc, req creative.SpecRequest, record func(*model.LLMUsage)) *model.DesignDoc {
	ctx, cancel := context.WithTimeout(context.Background(), r.designs.Timeout)
	defer cancel()
	all := r.Designs(ctx, gameID, doc, req, record)
	if len(all) == 0 {
		return nil
	}
	best := all[0]
	log.Printf("spec: %s: kept %q (%.0f) of %d designs", gameID, best.Offer.Twist, best.Score, len(all))
	return best.Doc
}

// Designs returns every candidate for a game, the one to keep first.
func (r *Runner) Designs(ctx context.Context, gameID string, doc *model.DesignDoc, req creative.SpecRequest, record func(*model.LLMUsage)) []Candidate {
	gaps, _ := r.findGaps(gameID, doc, req)
	ask := creative.FindDesign(doc, req, gaps, r.designs.Count)
	build := func(o creative.DesignOffer) (*model.DesignDoc, []string) {
		d := creative.ApplyDesign(doc, req, ask, o)
		dressCast(d)
		creative.Describe(d)
		problems := append(DesignProblems(d, gameID), creative.GistProblems(d)...)
		return d, append(problems, creative.LevelProblems(d.Recipe, ask.Seconds)...)
	}
	ask.Check = func(o creative.DesignOffer) []string { _, p := build(o); return p }

	var all []Candidate
	if d, p := build(creative.DesignOffer{Twist: OwnGame}); len(p) == 0 {
		all = append(all, Candidate{Offer: creative.DesignOffer{Twist: OwnGame}, Doc: d, Rules: true})
	}
	if ask.Columns > 0 && r.designs.Play != nil {
		seen := fnv.New64a()
		seen.Write([]byte(gameID))
		for i := 0; i < r.designs.Drawn; i++ {
			// A drawing that is not fair is left out; the next may be.
			for try := 0; try < 6; try++ {
				o := creative.DrawLevel(ask, int64(seen.Sum64()>>1)+int64(i*100+try))
				if d, p := build(o); len(p) == 0 {
					all = append(all, Candidate{Offer: o, Doc: d, Rules: true})
					break
				}
			}
		}
	}
	own := len(all)
	r.play(ctx, gameID, all)
	for round := 0; r.designer != nil && round < r.designs.Rounds; round++ {
		offers, usage, err := r.designer.Design(ctx, ask)
		record(usage)
		if err != nil {
			log.Printf("spec: %s: design round %d not used: %v", gameID, round+1, err)
			break
		}
		var fresh []Candidate
		if round == 0 && len(offers) > 0 {
			// The rules' own levels under the designer's better words.
			for i := range all[:own] {
				o := offers[0].WordsOnly()
				o.Acts = all[i].Offer.Acts
				if d, p := build(o); len(p) == 0 {
					all[i].Doc = d
				}
			}
		}
		for _, o := range offers {
			if d, p := build(o); len(p) == 0 {
				fresh = append(fresh, Candidate{Offer: o, Doc: d})
			}
		}
		if len(fresh) == 0 {
			break
		}
		r.play(ctx, gameID, fresh)
		all = append(all, fresh...)
		best := -1
		for i, c := range all {
			if !c.Rules && (best < 0 || c.Score > all[best].Score) {
				best = i
			}
		}
		if len(all[best].Report.Notes) == 0 {
			break // nothing left to say about it
		}
		ask.Before, ask.Notes = &all[best].Offer, all[best].Report.Notes
	}
	r.rank(ctx, gameID, all)
	return all
}

// rank puts the candidate to keep first. Equal ones stay in order, so the
// rules' own game is only given up for something better.
func (r *Runner) rank(ctx context.Context, gameID string, all []Candidate) {
	byScore := func(a, b Candidate) int { return cmp.Compare(b.Score, a.Score) }
	slices.SortStableFunc(all, byScore)
	if r.designs.Again == nil || len(all) < 2 {
		return
	}
	top := all[:min(finalists, len(all))]
	games := make([]*gameir.Document, len(top))
	for i, c := range top {
		res, err := compileDesign(c.Doc, gameID, nil)
		if err != nil {
			return
		}
		games[i] = res.IR
	}
	reports, err := r.designs.Again(ctx, games)
	if err != nil {
		log.Printf("spec: %s: designs were not played again: %v", gameID, err)
		return
	}
	for i, rep := range reports {
		if rep.Error != "" {
			rep.Score = -1
		}
		top[i].Score = (top[i].Score + rep.Score) / 2
	}
	slices.SortStableFunc(all, byScore)
}

// play scores candidates by having them played, or on paper when nobody
// can.
func (r *Runner) play(ctx context.Context, gameID string, list []Candidate) {
	for i := range list {
		list[i].Score = creative.StaticScore(list[i].Doc.Recipe)
	}
	if r.designs.Play == nil {
		return
	}
	games := make([]*gameir.Document, len(list))
	for i, c := range list {
		res, err := compileDesign(c.Doc, gameID, nil)
		if err != nil {
			return
		}
		games[i] = res.IR
	}
	reports, err := r.designs.Play(ctx, games)
	if err != nil {
		log.Printf("spec: %s: designs were not played: %v", gameID, err)
		return
	}
	for i, rep := range reports {
		list[i].Report, list[i].Score = rep, rep.Score
		if rep.Error != "" {
			// A game the test players could not play is never kept over one
			// that they could.
			list[i].Score = -1
			list[i].Report.Notes = []string{"the game could not be played: " + strings.TrimSpace(fmt.Sprintf("%.200s", rep.Error))}
		}
	}
}
