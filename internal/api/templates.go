package api

import (
	"net/http"
	"strings"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/templates"
)

// templateArtMaxAge lets clients keep ready-made art for a day; a drawing
// changes only with a deploy.
const templateArtMaxAge = "public, max-age=86400"

type questionView struct {
	ID      string   `json:"id"`
	Prompt  string   `json:"prompt"`
	Options []string `json:"options"`
	Default string   `json:"default"`
}

type playView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Genre   string `json:"genre"`
	// Styles suit this way to play, best first.
	Styles []string `json:"styles"`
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
}

type templatesView struct {
	Questions []questionView `json:"questions"`
	Plays     []playView     `json:"plays"`
	Packs     []packView     `json:"packs"`
	Styles    []packStyle    `json:"styles"`
}

// packStyle is a style with the background its games have ("" keeps the
// pack's own).
type packStyle struct {
	styleView
	Sky string `json:"sky"`
}

// handleTemplates serves the short questions a new creator answers and
// everything behind them: ways to play, ready-made worlds and looks. Every
// question has a default, so any subset of answers makes a game.
func (s *Server) handleTemplates(w http.ResponseWriter, _ *http.Request) {
	var v templatesView
	for _, id := range templates.Plays {
		g, m, _ := recipe.LookupMechanic(id)
		v.Plays = append(v.Plays, playView{ID: m.ID, Name: m.Name, Summary: m.Blurb, Genre: g.ID, Styles: g.Styles})
	}
	var packIDs []string
	for _, p := range templates.Packs() {
		item := func(it templates.Item) packItemView {
			return packItemView{Name: it.Name, Art: "/v1/templates/art/{style}/" + p.ID + "/" + it.ID + ".png"}
		}
		pv := packView{ID: p.ID, Name: p.Name, Hero: item(p.Hero), Hazards: []packItemView{item(p.Hazard)},
			Scenery: []packItemView{item(p.Scenery)}, Sky: p.Sky, Titles: p.Titles}
		for _, g := range p.Goodies {
			pv.Goodies = append(pv.Goodies, item(g))
		}
		v.Packs = append(v.Packs, pv)
		packIDs = append(packIDs, p.ID)
	}
	for _, st := range recipe.Styles() {
		v.Styles = append(v.Styles, packStyle{styleView{ID: st.ID, Name: st.Name, Summary: st.Summary}, st.Sky})
	}
	v.Questions = []questionView{
		{ID: "play", Prompt: "How do you play?", Options: templates.Plays, Default: templates.Plays[0]},
		{ID: "pack", Prompt: "Where does it happen?", Options: packIDs, Default: packIDs[0]},
		{ID: "style", Prompt: "How does it look?", Options: recipe.StyleIDs, Default: recipe.StyleIDs[0]},
	}
	writeJSON(w, http.StatusOK, v)
}

// handleTemplateArt serves one ready-made picture in one look, the same
// bytes a game made from it shows.
func (s *Server) handleTemplateArt(w http.ResponseWriter, r *http.Request) {
	item, isPNG := strings.CutSuffix(r.PathValue("item"), ".png")
	data, ok := templates.Sprite(r.PathValue("pack"), item, r.PathValue("style"))
	if !isPNG || !ok {
		writeErr(w, http.StatusNotFound, "no such picture")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", templateArtMaxAge)
	_, _ = w.Write(data)
}

type requestProblem struct{ code, message string }

// resolveTemplate checks the creator's picks on the short questions and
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
