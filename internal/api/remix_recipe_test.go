package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"doodlequest/internal/inventory"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

func remixErrorCode(t *testing.T, body []byte) (string, string) {
	t.Helper()
	var out map[string]string
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode error response %s: %v", body, err)
	}
	return out["error"], out["message"]
}

// loadRibbonSky loads the shipped inventory and returns its ribbon game,
// optionally giving it a recipe.
func loadRibbonSky(t *testing.T, srv *Server, r *recipe.Recipe) *model.Game {
	t.Helper()
	if err := inventory.Load(srv.store, filepath.Join("..", "..", "inventory")); err != nil {
		t.Fatalf("load shipped inventory: %v", err)
	}
	parent, ok := srv.store.GetGame("sample-ribbon-sky")
	if !ok {
		t.Fatal("sample-ribbon-sky inventory game missing")
	}
	if r != nil {
		parent.Recipe = r
		srv.store.UpdateGame(parent)
	}
	return parent
}

func TestRecipeChangesNeedAParentRecipe(t *testing.T) {
	srv := newTestServer()
	parent := loadRibbonSky(t, srv, nil)
	rec := do(t, srv, http.MethodPost, "/v1/games", map[string]any{
		"parent_game_id": parent.ID,
		"recipe_changes": map[string]any{"pace": "fast"},
	}, "remix-user")
	if code, _ := remixErrorCode(t, rec.Body.Bytes()); rec.Code != http.StatusConflict || code != "remix_gameplay_unsupported" {
		t.Fatalf("status %d code %q: %s", rec.Code, code, rec.Body.String())
	}
}

func TestRecipeChangesAreOnlyForRemixes(t *testing.T) {
	srv := newTestServer()
	rec := do(t, srv, http.MethodPost, "/v1/games", map[string]any{
		"intent":         "a frog who eats flies",
		"recipe_changes": map[string]any{"goal": 20},
	}, "creator")
	if code, _ := remixErrorCode(t, rec.Body.Bytes()); rec.Code != http.StatusBadRequest || code != "invalid_recipe_changes" {
		t.Fatalf("status %d code %q: %s", rec.Code, code, rec.Body.String())
	}
}

func TestRecipeRemixChangesAreCheckedBeforeQueueing(t *testing.T) {
	srv := newTestServer()
	parent := loadRibbonSky(t, srv, &recipe.Recipe{
		Recipe: recipe.Version, Title: "Ribbon Sky",
		Hero:    recipe.Actor{Name: "ribbon"},
		Hazards: []recipe.Actor{{Name: "storm"}},
		Lives:   3,
	})
	before := len(srv.store.ListGames())

	for name, body := range map[string]map[string]any{
		"nothing to tap": {"genre": "tap"},
		"unknown pace":   {"recipe_changes": map[string]any{"pace": "warp"}},
	} {
		body["parent_game_id"] = parent.ID
		rec := do(t, srv, http.MethodPost, "/v1/games", body, "remix-user")
		code, msg := remixErrorCode(t, rec.Body.Bytes())
		if rec.Code != http.StatusBadRequest || code != "invalid_recipe_changes" || strings.TrimSpace(msg) == "" {
			t.Fatalf("%s: status %d code %q: %s", name, rec.Code, code, rec.Body.String())
		}
	}
	if after := len(srv.store.ListGames()); after != before {
		t.Fatalf("a refused remix created a game: %d -> %d", before, after)
	}

	rec := do(t, srv, http.MethodPost, "/v1/games", map[string]any{
		"parent_game_id": parent.ID,
		"recipe_changes": map[string]any{"pace": "fast", "lives": 5},
	}, "remix-user")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("valid recipe remix status = %d: %s", rec.Code, rec.Body.String())
	}
}
