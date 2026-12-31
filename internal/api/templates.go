package api

import (
	"net/http"
	"strings"

	"doodlequest/internal/creative"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/templates"
)

// templateArtMaxAge lets clients keep ready-made art for a day; a drawing
// changes only with a deploy.
const templateArtMaxAge = "public, max-age=86400"

type questionView struct {
	ID     string `json:"id"`
	Prompt string `json:"prompt"`
	// Options and Default are the answers' IDs. Default is "" when leaving
	// the question open means the world's own cast.
	Options []string `json:"options"`
	Default string   `json:"default"`
	// Step names the page of the guided flow the question is on.
	Step string `json:"step"`
	// Plays are the ways to play the question is asked for; absent, all.
	Plays []string `json:"plays,omitempty"`
	// Max is how many answers can be picked. Most, when it is there, is the
	// same for clients that can show and send more than they once could.
	Max     int          `json:"max"`
	Most    int          `json:"most,omitempty"`
	Choices []choiceView `json:"choices"`
}

type choiceView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary,omitempty"`
	// Art is the picture that shows the answer, with {style} where the
	// look goes.
	Art string `json:"art,omitempty"`
	// Words are the things and places in a creator's pictures or idea that
	// the answer goes with.
	Words []string `json:"words,omitempty"`
	// Plays are the ways to play the answer suits; absent, all.
	Plays []string `json:"plays,omitempty"`
	// Many is what several of a character or thing are called.
	Many string `json:"many,omitempty"`
	// Own is the summary around the creator's own hero, {hero}.
	Own string `json:"own,omitempty"`
}

type playView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Genre   string `json:"genre"`
	// Styles suit this way to play, best first.
	Styles []string `json:"styles"`
	// Pitch and Titles put a game played this way in words around the
	// creator's own cast (templates.Line).
	Pitch  string   `json:"pitch"`
	Titles []string `json:"titles"`
	// Advanced says a client keeps it apart from the game it recommends.
	Advanced bool `json:"advanced,omitempty"`
}

type packItemView struct {
	Name string `json:"name"`
	// Art is the picture's path with {style} where the look goes.
	Art string `json:"art"`
}

type packView struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Hero    packItemView      `json:"hero"`
	Goodies []packItemView    `json:"goodies"`
	Hazards []packItemView    `json:"hazards"`
	Scenery []packItemView    `json:"scenery"`
	Sky     string            `json:"sky"`
	Titles  map[string]string `json:"titles"`
	// Backdrop is the painted scene its game plays in, with {style} where
	// the look goes.
	Backdrop string `json:"backdrop"`
	// Place finishes "It happens …". Told is what the world says in a game
	// whose creator wrote no story: its opening with something to collect
	// and with only something to dodge, a line half way and one near the end, with
	// {hero}, {goodies} and {hazards} in them.
	Place string   `json:"place"`
	Told  toldView `json:"told"`
}

type toldView struct {
	Open  string `json:"open,omitempty"`
	Dodge string `json:"dodge,omitempty"`
	Mid   string `json:"mid,omitempty"`
	Near  string `json:"near,omitempty"`
}

func told(v creative.Voice) toldView {
	return toldView{Open: v.Open, Dodge: v.Dodge, Mid: v.Mid, Near: v.Near}
}

// subjectView is one thing a picture can show, and the answers that go
// with it, by question (templates.Subject).
type subjectView struct {
	ID    string              `json:"id"`
	Words []string            `json:"words"`
	Alive bool                `json:"alive,omitempty"`
	Handy bool                `json:"handy,omitempty"`
	Broad bool                `json:"broad,omitempty"`
	Place string              `json:"place,omitempty"`
	Goes  map[string][]string `json:"goes"`
	// Told is what a game with this in it says, over its world's words: as
	// the hero, how it begins; as the place, how a game begins whose hero
	// is in no picture, and the lines on the way. A client can tell the
	// same story before the game is made (hero_kind and place_kind of the
	// template it sends).
	Told toldView `json:"told"`
}

type templatesView struct {
	Questions []questionView `json:"questions"`
	Plays     []playView     `json:"plays"`
	Packs     []packView     `json:"packs"`
	Styles    []packStyle    `json:"styles"`
	Limits    contentLimits  `json:"limits"`
	// Subjects say what goes with what a creator's pictures show. The
	// client matches them on the device and sends nothing back.
	Subjects []subjectView `json:"subjects"`
	// Leanings nudge what a client recommends (see LeaningSource); absent
	// when there are none.
	Leanings []Leaning `json:"leanings,omitempty"`
}

// contentLimits is how much of their own a creator can put in one game.
type contentLimits struct {
	Pictures int `json:"pictures"`
	Pieces   int `json:"pieces"` // pictures and notes together
	Goodies  int `json:"goodies"`
	Hazards  int `json:"hazards"`
	Friends  int `json:"friends"`
	Places   int `json:"places"`
	// Cutouts says a picture may arrive with its subject already cut out,
	// as a PNG with a see-through background.
	Cutouts bool `json:"cutouts"`
	// Figures says a picture of a person may say how much of them it shows
	// (figure), and the game draws the rest.
	Figures bool `json:"figures"`
	// Plots says a kit may bring a plot the client made (story_from) and say
	// who waits at the end (at).
	Plots bool `json:"plots"`
}

// packStyle is a style with the background its games have ("" keeps the
// pack's own).
type packStyle struct {
	styleView
	Sky string `json:"sky"`
}

// artPath is where a piece of ready-made art is served, for any look.
func artPath(dir, item string) string {
	return "/v1/templates/art/{style}/" + dir + "/" + item + ".png"
}

// handleTemplates serves the guided questions (docs/GUIDED_FLOW.md) and
// everything behind them: ways to play, ready-made worlds and looks. Every
// question has a default, so any subset of answers makes a game.
func (s *Server) handleTemplates(w http.ResponseWriter, r *http.Request) {
	v := templatesView{
		Limits: contentLimits{Pictures: creative.MaxContentImages, Pieces: creative.MaxContentAssets,
			Goodies: recipe.MaxGoodies, Hazards: recipe.MaxHazards, Friends: templates.MaxMeet, Places: recipe.MaxPhotos, Cutouts: true, Figures: true, Plots: true},
		Leanings: s.leaningsFor(r),
	}
	for _, id := range templates.Plays {
		g, m, _ := recipe.LookupMechanic(id)
		line := templates.LineFor(m.ID)
		v.Plays = append(v.Plays, playView{ID: m.ID, Name: m.Name, Summary: m.Blurb, Genre: g.ID, Styles: g.Styles, Pitch: line.Pitch, Titles: line.Titles,
			Advanced: templates.Advanced(m.ID)})
	}
	for _, p := range templates.Packs() {
		item := func(it templates.Item) packItemView {
			dir, id, _ := strings.Cut(p.Ref(it), "/")
			return packItemView{Name: it.Name, Art: artPath(dir, id)}
		}
		pv := packView{ID: p.ID, Name: p.Name, Hero: item(p.Hero), Hazards: []packItemView{item(p.Hazard)},
			Scenery: []packItemView{item(p.Scenery)}, Sky: p.Sky, Titles: p.Titles, Backdrop: artPath(p.ID, backdropItem),
			Place: templates.PlaceOf(p.ID), Told: told(creative.Voice(p.Words))}
		for _, g := range p.Goodies {
			pv.Goodies = append(pv.Goodies, item(g))
		}
		v.Packs = append(v.Packs, pv)
	}
	for _, st := range recipe.Styles() {
		v.Styles = append(v.Styles, packStyle{styleView{ID: st.ID, Name: st.Name, Summary: st.Summary}, st.Sky})
	}
	for _, sub := range templates.Subjects() {
		v.Subjects = append(v.Subjects, subjectView{ID: sub.ID, Words: sub.Words, Alive: sub.Alive, Handy: sub.Handy, Broad: sub.Broad, Place: sub.Place, Goes: sub.Goes, Told: told(sub.Told())})
	}
	for _, q := range templates.Questions() {
		qv := questionView{ID: q.ID, Prompt: q.Prompt, Default: q.Default, Step: q.Step, Plays: q.Plays, Max: q.Max, Most: q.Most}
		for _, a := range q.Choices {
			c := choiceView{ID: a.ID, Name: a.Name, Summary: a.Blurb, Plays: a.Plays, Words: a.Words, Own: templates.Own(q.ID, a.ID)}
			if q.Step == "cast" {
				c.Many = templates.Many(a.ID)
			}
			if a.Art != "" {
				dir, item, _ := strings.Cut(a.Art, "/")
				c.Art = artPath(dir, item)
			}
			qv.Options = append(qv.Options, a.ID)
			qv.Choices = append(qv.Choices, c)
		}
		v.Questions = append(v.Questions, qv)
	}
	writeJSON(w, http.StatusOK, v)
}

// backdropItem names a world's painted scene among its art.
const backdropItem = "backdrop"

// handleTemplateArt serves one ready-made picture in one look, the same
// bytes a game made from it shows.
func (s *Server) handleTemplateArt(w http.ResponseWriter, r *http.Request) {
	item, isPNG := strings.CutSuffix(r.PathValue("item"), ".png")
	pack, style := r.PathValue("pack"), r.PathValue("style")
	data, ok := templates.Sprite(pack, item, style)
	switch {
	case pack == templates.PlaceArt:
		data, ok = media.PlacePNG(item, style)
	case item == backdropItem:
		data, ok = media.BackdropPNG(pack, style)
	}
	if !isPNG || !ok {
		writeErr(w, http.StatusNotFound, "no such picture")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", templateArtMaxAge)
	_, _ = w.Write(data)
}

type requestProblem struct{ code, message string }

// resolveTemplate checks the creator's answers to the guided questions and
// returns them filled in, with the genre the way to play belongs to. A
// request without picks keeps the genre it named.
func resolveTemplate(req *model.CreateGameRequest) (templates.Pick, string, *requestProblem) {
	if req.Template == nil {
		return templates.Pick{}, req.Genre, nil
	}
	if req.ParentGameID != "" {
		return templates.Pick{}, "", &requestProblem{"invalid_template", "a remix keeps its parent's world; use genre, style and recipe_changes"}
	}
	pick, genre, msg := templates.Resolve(*req.Template, req.Genre)
	if msg != "" {
		return pick, genre, &requestProblem{"invalid_template", msg}
	}
	if blockedWords(pick.Title) {
		return pick, genre, &requestProblem{"invalid_title", "title contains words that cannot be shown in a game"}
	}
	return pick, genre, nil
}
