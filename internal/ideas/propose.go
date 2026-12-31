package ideas

import (
	"context"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"doodlequest/internal/recipe"
	"doodlequest/internal/templates"
)

// How ideas are scored. Every number that decides something is here.
const (
	// HalfLifeDays is how long a claim takes to count half as much.
	HalfLifeDays = 90
	// An idea's trend is the way to play first, then the theme, then the
	// look: how a game plays is what people come back for.
	playShare, themeShare, styleShare = 0.5, 0.3, 0.2
	// A round of proposals holds at most this many ideas, and no more than
	// this many for one way to play or one theme.
	maxProposals, maxPerPlay, maxPerTheme = 12, 3, 3
	// minScore is the least a way to play or a theme needs to be proposed.
	minScore = 0.1
)

func fade(from Date, now time.Time) float64 {
	days := now.Sub(from.Time).Hours() / 24
	return math.Pow(0.5, math.Max(0, days)/HalfLifeDays)
}

// TrendAt is an idea's trend at a moment: it fades from the day it was
// scored.
func (d Idea) TrendAt(now time.Time) float64 { return d.Trend * fade(d.Scored, now) }

// Score is how popular a trait looks at a moment, 0 to 1. Each source
// (or the study it quotes) counts once, with its best claim: strength × trust in the source ×
// freshness. Independent sources that agree add up, and never to more
// than 1.
func (l *Library) Score(trait string, now time.Time) float64 {
	best := map[string]float64{}
	for _, o := range l.Observations {
		if s, ok := l.source(o.Source); ok && o.Trait == trait && s.Access != AccessNo {
			from := o.Origin
			if from == "" {
				from = o.Source
			}
			best[from] = math.Max(best[from], float64(o.Strength)/3*s.Weight*fade(o.Published, now))
		}
	}
	missing := 1.0
	for _, v := range best {
		missing *= 1 - v
	}
	return round(1 - missing)
}

func round(v float64) float64 { return math.Round(v*1000) / 1000 }

// ScoredTrait is a trait with its score.
type ScoredTrait struct {
	Trait
	Score float64
}

// Scored returns the traits of a kind anyone has said something about,
// highest score first.
func (l *Library) Scored(kind string, now time.Time) []ScoredTrait {
	var out []ScoredTrait
	for _, t := range l.Traits {
		if s := l.Score(t.ID, now); t.Kind == kind && s > 0 {
			out = append(out, ScoredTrait{t, s})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// Wanted lists popular traits the generator cannot make yet, highest
// score first: what to build next.
func (l *Library) Wanted(now time.Time) []ScoredTrait {
	var out []ScoredTrait
	for _, kind := range []string{KindPlay, KindTheme, KindStyle} {
		for _, t := range l.Scored(kind, now) {
			if t.Needs != "" {
				out = append(out, t)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// cites are the newest claims about the traits, at most one per source.
func (l *Library) cites(traits ...string) []Cite {
	obs := slices.Clone(l.Observations)
	sort.SliceStable(obs, func(i, j int) bool { return obs[i].Published.After(obs[j].Published.Time) })
	var out []Cite
	seen := map[string]bool{}
	for _, id := range traits {
		for _, o := range obs {
			if s, ok := l.source(o.Source); ok && o.Trait == id && !seen[o.URL] && len(out) < 4 {
				seen[o.URL] = true
				out = append(out, Cite{Name: s.Name, URL: o.URL, Published: o.Published, Read: o.Read})
			}
		}
	}
	return out
}

// Propose turns the observations into ideas and merges them into the
// library. A new idea waits as proposed. One that was reviewed before keeps
// its answer; its score and sources are brought up to date. A proposal
// nobody reviewed and that no longer makes the list is dropped.
func (l *Library) Propose(ctx context.Context, now time.Time) ([]Idea, error) {
	now = Day(now).Time // the same day gives the same answer
	plays, themes, styles := l.Scored(KindPlay, now), l.Scored(KindTheme, now), l.Scored(KindStyle, now)
	type candidate struct {
		play          string
		trait, theme  ScoredTrait
		score         float64
		position, fit int
	}
	var all []candidate
	taken := map[string]bool{}
	for i, t := range plays {
		for _, play := range t.Plays {
			for _, th := range themes {
				fit := slices.Index(th.Plays, play)
				if t.Needs != "" || th.Needs != "" || fit < 0 || t.Score < minScore || th.Score < minScore || taken[play+th.ID] {
					continue
				}
				taken[play+th.ID] = true
				all = append(all, candidate{play: play, trait: t, theme: th, position: i, fit: fit,
					score: playShare*t.Score + themeShare*th.Score})
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.score != b.score {
			return a.score > b.score
		}
		return a.position*10+a.fit < b.position*10+b.fit
	})
	perPlay, perTheme := map[string]int{}, map[string]int{}
	var fresh []Idea
	for _, c := range all {
		if len(fresh) == maxProposals {
			break
		}
		if perPlay[c.play] == maxPerPlay || perTheme[c.theme.ID] == maxPerTheme {
			continue
		}
		style, look := pickStyle(c.play, perPlay[c.play], styles)
		perPlay[c.play]++
		perTheme[c.theme.ID]++
		pick := templates.Pick{Play: c.play, Pack: c.theme.Pack, Hero: c.theme.Hero, Catch: c.theme.Catch, Title: c.theme.Titles[c.play]}
		if _, m, _ := recipe.LookupMechanic(c.play); m.Hazards && c.theme.Dodge != "" {
			pick.Dodge = []string{c.theme.Dodge}
		}
		r, _, err := Build(ctx, pick, style)
		if err != nil {
			return nil, err
		}
		traits := []string{c.trait.ID, c.theme.ID}
		if look.ID != "" {
			traits = append(traits, look.ID)
		}
		fresh = append(fresh, Idea{
			ID:    strings.Join([]string{c.play, strings.TrimPrefix(c.theme.ID, KindTheme+":"), style}, "-"),
			Title: r.Title, Pitch: r.Pitch, Theme: c.theme.ID, Style: style, Template: pick,
			Why: c.trait.Reason, Sources: l.cites(traits...),
			Trend: round(c.score + styleShare*look.Score), Scored: Day(now), Status: Proposed,
		})
	}
	l.merge(fresh, now)
	return fresh, nil
}

// pickStyle gives the first idea of a way to play the most popular look
// it comes in, and later ones the next, so a list does not look the same
// all the way down. Past the popular looks come the genre's own, in turn.
func pickStyle(play string, nth int, styles []ScoredTrait) (string, ScoredTrait) {
	g, _, _ := recipe.LookupMechanic(play)
	var fits []ScoredTrait
	for _, s := range styles {
		if s.Needs == "" && len(s.Styles) > 0 && g.Suits(s.Styles[0]) {
			fits = append(fits, s)
		}
	}
	if nth < len(fits) {
		return fits[nth].Styles[0], fits[nth]
	}
	own := slices.DeleteFunc(slices.Clone(g.Styles), func(id string) bool {
		return slices.ContainsFunc(fits, func(s ScoredTrait) bool { return s.Styles[0] == id })
	})
	return own[(nth-len(fits))%len(own)], ScoredTrait{}
}

func (l *Library) merge(fresh []Idea, now time.Time) {
	var out []Idea
	was := map[string]Idea{}
	for _, d := range l.Ideas {
		was[d.ID] = d
	}
	listed := map[string]bool{}
	for _, d := range fresh {
		listed[d.ID] = true
		if old, ok := was[d.ID]; ok {
			d.Status, d.Reviewed = old.Status, old.Reviewed
		}
		out = append(out, d)
	}
	for _, d := range l.Ideas {
		if !listed[d.ID] && d.Status != Proposed {
			out = append(out, d)
		}
	}
	l.Ideas = out
}
