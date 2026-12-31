package api

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
	"doodlequest/internal/templates"
)

// An adventure is made from picks alone: no model, every place painted in
// the chosen look, and all its art recorded as what it is.
func TestPicksMakeAnAdventure(t *testing.T) {
	st := store.NewMemoryStore()
	newGenServer(fakeCreative{}) // sets the development identity
	srv := New(st, pipeline.NewRunner(st))
	game, job := makeFrom(t, srv, st, map[string]any{"style": "sticker", "template": map[string]any{
		"play": "quest", "pack": "ocean", "hero": "more/explorer", "catch": []string{"more/pearl"}, "dodge": "more/crab", "level": "easy",
		"trail": []string{"ship", "reef", "kelp", "grotto", "castle"}, "meet": []string{"more/octopus"}, "title": "The Way to Shell Castle", "adventure": "friends"}})
	if game.Title != "The Way to Shell Castle" || game.Recipe.Mechanic() != "quest" || len(game.Recipe.Trail) != 4 {
		t.Fatalf("%q plays %s through %+v", game.Title, game.Recipe.Mechanic(), game.Recipe.Trail)
	}
	for _, stage := range job.Stages {
		if stage.CostUSD != 0 || stage.TokensIn != 0 {
			t.Errorf("stage %s called a model", stage.Name)
		}
	}
	sources := map[string]string{}
	for _, s := range game.Manifest.Assets.Sprites {
		sources[s.ID] = s.Source
		if data, _, ok := st.GetArtifact(game.ID, s.Src); !ok || len(data) == 0 {
			t.Errorf("%s has no picture", s.ID)
		}
	}
	for id, want := range map[string]string{"art_more_explorer": "library", "art_more_octopus": "library", "art-ship-s-wheel": "library",
		"art-open-clam": "library", "art-way-on": "library", "backdrop-reef": "procedural", "backdrop-castle": "procedural"} {
		if sources[id] != want {
			t.Errorf("%s comes from %q, want %q", id, sources[id], want)
		}
	}
	reef, _, _ := st.GetArtifact(game.ID, "sprites/backdrop-reef.png")
	castle, _, _ := st.GetArtifact(game.ID, "sprites/backdrop-castle.png")
	if bytes.Equal(reef, castle) {
		t.Error("two places look the same")
	}
	clam, _ := templates.Sprite("more", "clam", "sticker")
	if inGame, _, _ := st.GetArtifact(game.ID, "sprites/art-clam.png"); !bytes.Equal(clam, inGame) {
		t.Error("the clam is not in the game's look")
	}

	// Another kind of adventure is another game, with a name of its own.
	hunt, _ := makeFrom(t, srv, st, map[string]any{"template": map[string]any{"play": "wander", "pack": "ocean", "adventure": "treasure"}})
	if hunt.Recipe.Adventure != "treasure" || !strings.Contains(hunt.Title, "Treasure") || len(hunt.Recipe.Hazards) != 0 {
		t.Errorf("a treasure hunt became %q (%s)", hunt.Title, hunt.Recipe.Adventure)
	}
	if rec := do(t, srv, "POST", "/v1/games", map[string]any{"template": map[string]any{"play": "quest", "pack": "ocean", "adventure": "sudoku"}}, ""); rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown kind of adventure: %d", rec.Code)
	}

	// A remix into another genre leaves the journey behind, and one into
	// an adventure gets one of its own.
	remix, _ := makeFrom(t, srv, st, map[string]any{"parent_game_id": game.ID, "genre": "tap"})
	if len(remix.Recipe.Trail) != 0 || remix.Recipe.Mechanic() != "whack" {
		t.Errorf("remix plays %s through %+v", remix.Recipe.Mechanic(), remix.Recipe.Trail)
	}
	back, _ := makeFrom(t, srv, st, map[string]any{"parent_game_id": remix.ID, "genre": "adventure"})
	if back.Recipe.Mechanic() != "quest" || len(back.Recipe.Trail) == 0 || back.Recipe.Trail[0].Scene != "ship" {
		t.Errorf("remix plays %s through %+v", back.Recipe.Mechanic(), back.Recipe.Trail)
	}
}

func TestThePlayerServesJourneys(t *testing.T) {
	srv := newGenServer(fakeCreative{})
	rec := do(t, srv, "GET", "/web/runtime-places.mjs", nil, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") || !strings.Contains(rec.Body.String(), "explore.places.v1") {
		t.Fatalf("places module: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestThePlayerServesPictureRules(t *testing.T) {
	srv := newGenServer(fakeCreative{})
	rec := do(t, srv, "GET", "/web/runtime-picture.mjs", nil, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") || !strings.Contains(rec.Body.String(), "renderResolution") {
		t.Fatalf("picture module: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}
