package ideas

import (
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"doodlequest/internal/recipe"
	"doodlequest/internal/templates"
)

// What someone did with a game says how they feel about games like it.
// These are the weights, for one game and one person.
var signalWeights = map[string]float64{
	"play_start": 0.5, "completion": 2, "replay": 2,
	"reaction": 2, "save": 3, "share": 3, "made": 3,
	"quick_exit": -1.5, "not_interested": -4,
}

const (
	// One game counts at most this much, so playing one over and over does
	// not drown the rest.
	maxLiked, maxDisliked = 5.0, -4.0
	// tasteHalfLifeDays is how long a taste takes to count half as much.
	tasteHalfLifeDays = 60
	// settled is how much liking it takes to be halfway sure of a taste.
	settled = 4.0
)

// GameTraits is what a taste is made of: how a game plays, where it
// happens and how it looks. An empty field is not known.
type GameTraits struct{ Play, Pack, Style string }

// TraitsOf reads a game's traits from its recipe.
func TraitsOf(r *recipe.Recipe) GameTraits {
	if r == nil {
		return GameTraits{}
	}
	return GameTraits{Play: r.Mechanic(), Pack: r.Scene, Style: recipe.StyleOf(r)}
}

// Signal is one thing a person did with one game.
type Signal struct {
	Game   string
	Traits GameTraits
	Kind   string
	At     time.Time
}

// Taste is what a person's history says they like. Values run from -1
// (keep away) through 0 (not known) to 1 (a favorite). The zero Taste is
// someone we know nothing about.
type Taste struct {
	Plays, Packs, Styles map[string]float64
	// Muted are topics the person asked not to see, in lower case.
	Muted []string
}

// Known reports whether the history says anything at all.
func (t Taste) Known() bool { return len(t.Plays)+len(t.Packs)+len(t.Styles) > 0 }

// Learn builds a taste from what a person did. It keeps nothing: a server
// calls it for each request, so taking an action back takes it out of the
// taste too.
func Learn(signals []Signal, now time.Time) Taste {
	type game struct {
		GameTraits
		sum float64
	}
	games := map[string]*game{}
	seen := map[string]int{}
	for _, s := range signals {
		w, ok := signalWeights[s.Kind]
		if !ok || s.Traits == (GameTraits{}) {
			continue
		}
		// Doing the same thing again says less each time.
		n := seen[s.Game+"\x00"+s.Kind]
		seen[s.Game+"\x00"+s.Kind]++
		if n > 3 {
			continue
		}
		if !s.At.IsZero() {
			w *= math.Pow(0.5, math.Max(0, now.Sub(s.At).Hours()/24)/tasteHalfLifeDays)
		}
		if games[s.Game] == nil {
			games[s.Game] = &game{GameTraits: s.Traits}
		}
		games[s.Game].sum += w / float64(n+1)
	}
	t := Taste{Plays: map[string]float64{}, Packs: map[string]float64{}, Styles: map[string]float64{}}
	for _, g := range games {
		v := math.Min(maxLiked, math.Max(maxDisliked, g.sum))
		for _, x := range []struct {
			m  map[string]float64
			id string
		}{{t.Plays, g.Play}, {t.Packs, g.Pack}, {t.Styles, g.Style}} {
			if x.id != "" {
				x.m[x.id] += v
			}
		}
	}
	for _, m := range []map[string]float64{t.Plays, t.Packs, t.Styles} {
		for id, v := range m {
			m[id] = round(v / (math.Abs(v) + settled))
		}
	}
	return t
}

// Prefer returns the options a person likes, best first, leaving out what
// they have no history with and what they stay away from. A caller with its
// own reasons to choose (the pictures someone brought, say) can use it to
// break a tie.
func Prefer(liking map[string]float64, options []string) []string {
	var out []string
	for _, o := range options {
		if liking[o] > 0 {
			out = append(out, o)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return liking[out[i]] > liking[out[j]] })
	return out
}

// Suggestion is an idea chosen for someone, with the reason in words.
type Suggestion struct {
	Idea
	Reason string  `json:"reason"`
	Score  float64 `json:"score"`
}

// How suggestions are ranked.
const (
	trendShare   = 0.4
	popularShare = 0.2 // how often people here finish this way to play
	playTaste    = 0.6
	packTaste    = 0.25
	styleTaste   = 0.15
	likes        = 0.2 // the least liking worth mentioning
	maxSamePlay  = 2
	explorePlace = 2 // the third suggestion is something new to them
)

// Popular is how much people on this server finish each way to play, 0 to
// 1, from counts of different people (never fewer than five).
type Popular map[string]float64

// Rank orders ideas for one person. With an unknown taste it is what is
// popular now, which is also what a signed-out person sees. A way to play
// is listed at most twice, themes are varied, and once there is a taste the
// third place goes to a way to play they have not tried.
func Rank(pool []Idea, t Taste, popular Popular, now time.Time, limit int) []Suggestion {
	var all []Suggestion
	for _, d := range pool {
		if d.Status != Approved || t.mutes(d) {
			continue
		}
		p := d.Template
		trend := d.Trend * fade(d.Scored, now)
		liking := playTaste*t.Plays[p.Play] + packTaste*t.Packs[p.Pack] + styleTaste*t.Styles[d.Style]
		all = append(all, Suggestion{Idea: d, Reason: t.reason(d, trend),
			Score: round(trendShare*trend + popularShare*popular[p.Play] + liking)})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Score > all[j].Score })
	var out []Suggestion
	plays, packs, used := map[string]int{}, map[string]int{}, map[string]bool{}
	take := func(ok func(Suggestion) bool) bool {
		for _, s := range all {
			if !used[s.ID] && ok(s) {
				used[s.ID] = true
				plays[s.Template.Play]++
				packs[s.Template.Pack]++
				out = append(out, s)
				return true
			}
		}
		return false
	}
	varied := func(s Suggestion) bool {
		return plays[s.Template.Play] < maxSamePlay && packs[s.Template.Pack] < maxSamePlay
	}
	for len(out) < limit {
		if len(out) == explorePlace && t.Known() && take(func(s Suggestion) bool {
			_, tried := t.Plays[s.Template.Play]
			return !tried && varied(s)
		}) {
			out[len(out)-1].Reason = "Something new for you: " + lowerFirst(playName(out[len(out)-1].Template.Play))
			continue
		}
		if !take(varied) && !take(func(s Suggestion) bool { return plays[s.Template.Play] < maxSamePlay }) {
			break
		}
	}
	return out
}

func (t Taste) mutes(d Idea) bool {
	for _, m := range t.Muted {
		if m = strings.ToLower(strings.TrimSpace(m)); m == "" {
			continue
		}
		for _, w := range []string{d.Template.Play, playName(d.Template.Play), d.Template.Pack, packName(d.Template.Pack), d.Style, strings.TrimPrefix(d.Theme, KindTheme+":")} {
			if strings.EqualFold(m, w) || slices.Contains(strings.Fields(strings.ToLower(w)), m) {
				return true
			}
		}
	}
	return false
}

// reason is the strongest thing to say to this person about an idea.
func (t Taste) reason(d Idea, trend float64) string {
	p := d.Template
	switch {
	case t.Plays[p.Play] >= likes:
		return "You like this way to play: " + lowerFirst(playName(p.Play))
	case t.Packs[p.Pack] >= likes:
		return "You like games set in this world: " + lowerFirst(packName(p.Pack))
	case d.Style != "" && t.Styles[d.Style] >= likes:
		return "You like this look: " + lowerFirst(styleName(d.Style))
	case len(d.Sources) > 0 && trend >= minScore:
		return "Popular now: " + d.Why
	}
	return d.Why
}

func playName(id string) string { _, m, _ := recipe.LookupMechanic(id); return m.Name }
func packName(id string) string { p, _ := templates.LookupPack(id); return p.Name }
func styleName(id string) string {
	s, _ := recipe.LookupStyle(id)
	return s.Name
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// Starters are suggestions that need no learner: one for each way to play
// that shipped with the guided flow, spread over the worlds. They stand in
// until ideas are approved and keep a list from running short, below
// anything popular.
func Starters() []Idea {
	var out []Idea
	for i, play := range []string{"dodge", "pop", "quest", "catch", "survive", "whack", "wander"} {
		packs := templates.Packs()
		p := packs[i%len(packs)]
		g, m, _ := recipe.LookupMechanic(play)
		out = append(out, Idea{ID: "starter-" + play, Title: p.Titles[play], Pitch: m.Blurb, Theme: KindTheme + ":" + p.ID, Style: g.Styles[0],
			Template: templates.Pick{Play: play, Pack: p.ID}, Why: "A good first game to make", Status: Approved, Sources: []Cite{}})
	}
	return out
}
