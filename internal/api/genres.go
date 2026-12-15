package api

import (
	"fmt"
	"net/http"
	"strings"

	"doodlequest/internal/recipe"
)

// genreView and styleView are the public catalog a client shows when a
// creator picks how their game plays and how it looks.
type genreView struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Summary   string         `json:"summary"`
	Controls  []string       `json:"controls"`
	Styles    []string       `json:"styles"`
	Mechanics []mechanicView `json:"mechanics"`
}

type mechanicView struct {
	ID    string `json:"id"`
	Roles string `json:"roles"`
	Play  string `json:"play"`
}

type styleView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
}

// handleGenres serves the genre and style catalogs. Each genre lists the
// styles that suit it, best first; POST /v1/games accepts any genre and
// any style its genre lists.
func (s *Server) handleGenres(w http.ResponseWriter, _ *http.Request) {
	var genres []genreView
	for _, g := range recipe.Genres() {
		v := genreView{ID: g.ID, Name: g.Name, Summary: g.Summary, Controls: g.Controls, Styles: g.Styles}
		for _, m := range g.Mechanics {
			v.Mechanics = append(v.Mechanics, mechanicView{ID: m.ID, Roles: m.Roles, Play: m.Play})
		}
		genres = append(genres, v)
	}
	var styles []styleView
	for _, st := range recipe.Styles() {
		styles = append(styles, styleView{ID: st.ID, Name: st.Name, Summary: st.Summary})
	}
	writeJSON(w, http.StatusOK, map[string]any{"genres": genres, "styles": styles, "default_genre": recipe.DefaultGenre})
}

// genreStyleProblem reports why a creator's genre and style picks cannot
// be used, or "" when they can (both may be empty).
func genreStyleProblem(genre, style string) string {
	g, ok := recipe.LookupGenre(genre)
	if !ok {
		return fmt.Sprintf("genre must be one of %s", strings.Join(recipe.GenreIDs, ", "))
	}
	if style == "" {
		return ""
	}
	if _, ok := recipe.LookupStyle(style); !ok {
		return fmt.Sprintf("style must be one of %s", strings.Join(recipe.StyleIDs, ", "))
	}
	if !g.Suits(style) {
		return fmt.Sprintf("style %q does not suit the %s genre; pick one of %s", style, g.ID, strings.Join(g.Styles, ", "))
	}
	return ""
}
