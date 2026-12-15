package api

import (
	"strings"
	"testing"
)

// The catalog lists every genre with the styles that suit it, so a client
// can build its picker from one call.
func TestGenresCatalog(t *testing.T) {
	srv := newTestServer()
	rec := do(t, srv, "GET", "/v1/genres", nil, "parent-1")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Genres []struct {
			ID        string   `json:"id"`
			Controls  []string `json:"controls"`
			Styles    []string `json:"styles"`
			Mechanics []struct {
				ID string `json:"id"`
			} `json:"mechanics"`
		} `json:"genres"`
		Styles []struct {
			ID string `json:"id"`
		} `json:"styles"`
		DefaultGenre string `json:"default_genre"`
	}
	decode(t, rec, &body)
	if body.DefaultGenre != "falling" || len(body.Styles) < 4 {
		t.Fatalf("default=%q styles=%d", body.DefaultGenre, len(body.Styles))
	}
	seen := map[string]bool{}
	for _, g := range body.Genres {
		seen[g.ID] = true
		if len(g.Controls) == 0 || len(g.Styles) == 0 || len(g.Mechanics) == 0 {
			t.Fatalf("genre %s is incomplete: %+v", g.ID, g)
		}
	}
	if !seen["falling"] || !seen["tap"] {
		t.Fatalf("genres = %v", seen)
	}
}

// A bad pick is refused before any work starts, with a message a client
// can show as is.
func TestCreateGameRejectsUnknownOrUnsuitedPicks(t *testing.T) {
	srv := newTestServer()
	for _, tc := range []struct{ genre, style, want string }{
		{"racing", "", "genre must be one of"},
		{"tap", "watercolor", "style must be one of"},
		{"tap", "pixel", "does not suit the tap genre"},
	} {
		rec := do(t, srv, "POST", "/v1/games", map[string]any{"genre": tc.genre, "style": tc.style, "intent": "cat game"}, "parent-1")
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), "invalid_genre_or_style") || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("%s/%s: %d %s", tc.genre, tc.style, rec.Code, rec.Body.String())
		}
	}
}

func TestGenreStyleProblemAcceptsEmptyAndSuitedPicks(t *testing.T) {
	for _, tc := range [][2]string{{"", ""}, {"tap", ""}, {"tap", "neon"}, {"falling", "pixel"}, {"", "sticker"}} {
		if msg := genreStyleProblem(tc[0], tc[1]); msg != "" {
			t.Fatalf("%v: %s", tc, msg)
		}
	}
}
