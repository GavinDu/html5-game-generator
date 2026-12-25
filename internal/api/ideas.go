package api

import (
	"cmp"
	"context"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"doodlequest/internal/ideas"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/templates"
)

// Game ideas for one person (docs/IDEAS.md): approved ideas from the
// learner, ordered by what the caller played, finished, liked, saved and
// made. The taste is worked out for each request from what the server
// already keeps, and is not stored.

const (
	defaultIdeas, maxIdeas = 6, 20
	// popularWindow and popularLeast bound what other people's play may say:
	// recent, and never fewer than five different people.
	popularWindow = 30 * 24 * time.Hour
	popularLeast  = 5
)

type ideaView struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Pitch string `json:"pitch"`
	// Reason says in a line why the caller sees this one.
	Reason string `json:"reason"`
	// Template and Style are what POST /v1/games takes to make it.
	Template templates.Pick `json:"template"`
	Style    string         `json:"style"`
	Play     namedView      `json:"play"`
	World    namedView      `json:"world"`
	Look     namedView      `json:"look"`
	Backdrop string         `json:"backdrop"`
	Hero     string         `json:"hero"`
	Sources  []ideas.Cite   `json:"sources"`
}

type namedView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ideasView struct {
	Ideas []ideaView `json:"ideas"`
	// Personal is whether the caller's own history shaped the order.
	Personal bool `json:"personal"`
	// Likes are what the caller's history favors, best first, for a client
	// that wants a default with nothing better to go by.
	Likes likesView `json:"likes"`
}

type likesView struct {
	Plays  []string `json:"plays"`
	Packs  []string `json:"packs"`
	Styles []string `json:"styles"`
}

// servedIdeas is what may be suggested: approved ideas, then starters. A
// library with problems is not served.
func servedIdeas() []ideas.Idea {
	l, err := ideas.Embedded()
	if err != nil {
		log.Printf("game ideas unavailable, using starters: %v", err)
		return ideas.Starters()
	}
	var out []ideas.Idea
	for _, d := range l.Ideas {
		if d.Status == ideas.Approved {
			out = append(out, d)
		}
	}
	return append(out, ideas.Starters()...)
}

// GET /v1/ideas?limit=
func (s *Server) handleIdeas(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	limit := defaultIdeas
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxIdeas {
			writeErr(w, http.StatusBadRequest, "limit must be an integer from 1 to 20")
			return
		}
		limit = n
	}
	now := time.Now().UTC()
	taste, popular := s.taste(r.Context(), userID(r), now)
	v := ideasView{Ideas: []ideaView{}, Personal: taste.Known(), Likes: likesOf(taste)}
	for _, d := range ideas.Rank(s.ideaPool, taste, popular, now, limit) {
		v.Ideas = append(v.Ideas, viewIdea(d))
	}
	writeJSON(w, http.StatusOK, v)
}

func viewIdea(d ideas.Suggestion) ideaView {
	_, m, _ := recipe.LookupMechanic(d.Template.Play)
	p, _ := templates.LookupPack(d.Template.Pack)
	st, _ := recipe.LookupStyle(d.Style)
	hero := d.Template.Hero
	if hero == "" {
		hero = p.ID + "/" + p.Hero.ID
	}
	dir, item, _ := strings.Cut(hero, "/")
	inLook := func(path string) string { return strings.ReplaceAll(path, "{style}", d.Style) }
	return ideaView{ID: d.ID, Title: d.Title, Pitch: d.Pitch, Reason: d.Reason, Template: d.Template, Style: d.Style,
		Play: namedView{m.ID, m.Name}, World: namedView{p.ID, p.Name}, Look: namedView{st.ID, st.Name},
		Backdrop: inLook(artPath(p.ID, backdropItem)), Hero: inLook(artPath(dir, item)), Sources: d.Sources}
}

func likesOf(t ideas.Taste) likesView {
	var packs, styles []string
	for _, p := range templates.Packs() {
		packs = append(packs, p.ID)
	}
	for _, st := range recipe.Styles() {
		styles = append(styles, st.ID)
	}
	some := func(ids []string) []string { return append([]string{}, ids...) }
	return likesView{Plays: some(ideas.Prefer(t.Plays, templates.Plays)), Packs: some(ideas.Prefer(t.Packs, packs)), Styles: some(ideas.Prefer(t.Styles, styles))}
}

// taste works out what a person likes from what the server keeps about
// their play, and how popular each way to play is with everyone. A
// signed-out caller has no taste. Anything that cannot be read is left out,
// because an idea list is never worth an error.
func (s *Server) taste(ctx context.Context, viewer string, now time.Time) (ideas.Taste, ideas.Popular) {
	type act struct {
		game, kind string
		at         time.Time
	}
	var acts []act
	var muted []string
	finished := map[string]map[string]bool{} // game → people
	s.socialMu.RLock()
	reset := s.tasteResetAt[viewer]
	for _, ev := range s.events {
		if ev.Kind == "completion" && ev.UserID != "" && now.Sub(ev.CreatedAt) < popularWindow {
			if finished[ev.GameID] == nil {
				finished[ev.GameID] = map[string]bool{}
			}
			finished[ev.GameID][ev.UserID] = true
		}
		if viewer != "" && ev.UserID == viewer && ev.CreatedAt.After(reset) {
			acts = append(acts, act{ev.GameID, ev.Kind, ev.CreatedAt})
		}
	}
	if viewer != "" {
		// Saves carry no time, nor do old reactions. After a fresh start
		// they count again only as events.
		for id, by := range s.reactions {
			if at := s.reactedAt[id][viewer]; by[viewer] != "" && (reset.IsZero() || at.After(reset)) {
				acts = append(acts, act{id, "reaction", at})
			}
		}
		if s.socialGraph == nil {
			for id := range s.notInterested[viewer] {
				acts = append(acts, act{game: id, kind: "not_interested"})
			}
			for topic := range s.mutedTopics[viewer] {
				muted = append(muted, topic)
			}
			for id := range s.saves[viewer] {
				if reset.IsZero() {
					acts = append(acts, act{game: id, kind: "save"})
				}
			}
		}
	}
	s.socialMu.RUnlock()
	if viewer != "" && s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		all, err := s.loadAllIDs(ctx, viewer)
		cancel()
		if err == nil {
			for _, id := range all.NotInterested {
				acts = append(acts, act{game: id, kind: "not_interested"})
			}
			muted = append(muted, all.MutedTopics...)
			if reset.IsZero() {
				for _, id := range all.SavedGames {
					acts = append(acts, act{game: id, kind: "save"})
				}
			}
		}
	}

	traits := map[string]ideas.GameTraits{}
	var signals []ideas.Signal
	s.store.EachGame(func(g *model.Game) {
		traits[g.ID] = gameTraits(g)
		if viewer != "" && g.OwnerID == viewer && g.Status == model.GameReady && g.CreatedAt.After(reset) {
			signals = append(signals, ideas.Signal{Game: g.ID, Traits: traits[g.ID], Kind: "made", At: g.CreatedAt})
		}
	})
	for _, a := range acts {
		signals = append(signals, ideas.Signal{Game: a.game, Traits: traits[a.game], Kind: a.kind, At: a.at})
	}
	t := ideas.Learn(signals, now)
	t.Muted = muted

	people := map[string]map[string]bool{} // way to play → people
	for id, by := range finished {
		play := traits[id].Play
		if play == "" {
			continue
		}
		if people[play] == nil {
			people[play] = map[string]bool{}
		}
		for who := range by {
			people[play][who] = true
		}
	}
	most := 0
	for _, by := range people {
		most = max(most, len(by))
	}
	popular := ideas.Popular{}
	for play, by := range people {
		if len(by) >= popularLeast {
			popular[play] = float64(len(by)) / float64(most)
		}
	}
	return t, popular
}

// gameTraits is how a game plays, where and in what look. A game from
// before recipes says only how it plays.
func gameTraits(g *model.Game) ideas.GameTraits {
	if g.Recipe != nil {
		return ideas.TraitsOf(g.Recipe)
	}
	if g.GameIR != nil && g.GameIR.Experience != nil {
		return ideas.GameTraits{Play: map[string]string{"catcher": "dodge", "dodger": "survive"}[g.GameIR.Experience.Archetype]}
	}
	return ideas.GameTraits{}
}

// Leanings from the learner stay light: a favorite nudges at most this
// much, and something popular less. One thing seen in one picture weighs 2.
const (
	likedLeaning, popularLeaning = 0.8, 0.3
	// leastLeaning is the least worth sending.
	leastLeaning = 0.05
)

type ideaLeanings struct{ s *Server }

// IdeaLeanings lets what a person liked, and what is popular now, settle
// what the guided flow recommends when their own pictures leave it open.
// Plug it in with SetLeaningSource.
func (s *Server) IdeaLeanings() LeaningSource { return ideaLeanings{s} }

func (l ideaLeanings) Leanings(ctx context.Context, user string) []Leaning {
	now := time.Now().UTC()
	taste, _ := l.s.taste(ctx, user, now)
	var out []Leaning
	for _, q := range []struct {
		id      string
		liking  map[string]float64
		answer  func(ideas.Idea) string
		because string
	}{
		{"play", taste.Plays, func(d ideas.Idea) string { return d.Template.Play }, "You like this way to play"},
		{"pack", taste.Packs, func(d ideas.Idea) string { return d.Template.Pack }, "You like this world"},
		{"style", taste.Styles, func(d ideas.Idea) string { return d.Style }, "You like this look"},
	} {
		trend := map[string]float64{}
		for _, d := range l.s.ideaPool {
			trend[q.answer(d)] = max(trend[q.answer(d)], d.TrendAt(now))
		}
		var some []Leaning
		for answer := range q.liking {
			trend[answer] += 0
		}
		for answer, t := range trend {
			lean := Leaning{Question: q.id, Answer: answer, Weight: popularLeaning * t, Because: "Popular now"}
			switch liked := q.liking[answer]; {
			case liked < 0:
				continue
			case liked > 0:
				lean.Weight, lean.Because = lean.Weight+likedLeaning*liked, q.because
			}
			if answer != "" && lean.Weight >= leastLeaning {
				some = append(some, lean)
			}
		}
		slices.SortFunc(some, func(a, b Leaning) int {
			return cmp.Or(cmp.Compare(b.Weight, a.Weight), strings.Compare(a.Answer, b.Answer))
		})
		out = append(out, some[:min(len(some), maxLeanings/3)]...)
	}
	return out
}
