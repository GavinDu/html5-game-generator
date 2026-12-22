package api

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"doodlequest/internal/inventory"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

// Every shipped sample game reaches the feed with a poster, even when its
// reviewed poster no longer matches its gameplay: the startup backfill
// draws one from the game's own Game IR, and the card serves it.
func TestBackfillGivesEveryShippedGameAPoster(t *testing.T) {
	newTestServer() // sets the local identity mode the feed calls use
	st := store.NewMemoryStore()
	if err := inventory.Load(st, filepath.Join("..", "..", "inventory")); err != nil {
		t.Fatal(err)
	}
	srv := New(st, pipeline.NewRunner(st))
	srv.BackfillPublishPosters(context.Background())

	var shipped []*model.Game
	for _, g := range st.ListGames() {
		if g.OwnerID == "doodlequest" && g.Visibility == model.VisibilityPublic {
			shipped = append(shipped, g)
		}
	}
	if len(shipped) < 4 {
		t.Fatalf("expected the shipped sample games, got %d", len(shipped))
	}
	cards, err := srv.buildFeedCards(context.Background(), shipped, "viewer", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cards {
		if c.Preview.PosterURL == "" || c.Preview.Status == "pending" {
			t.Fatalf("%s has no poster on its card: %+v", c.GameID, c.Preview)
		}
		rec := do(t, srv, http.MethodGet, c.Preview.PosterURL, nil, "viewer")
		ct := rec.Header().Get("Content-Type")
		if rec.Code != http.StatusOK || !strings.HasPrefix(ct, "image/") {
			t.Fatalf("%s poster %s: %d %s", c.GameID, c.Preview.PosterURL, rec.Code, ct)
		}
	}

	// A second run finds nothing left to draw.
	if n := srv.BackfillPublishPosters(context.Background()); n != 0 {
		t.Fatalf("second backfill drew %d posters", n)
	}
}

// A preview left over from an older version is replaced; a current one,
// such as a creator's own upload, is kept. Private, quarantined and
// rejected games get none.
func TestBackfillReplacesOnlyStaleOrMissingPosters(t *testing.T) {
	newTestServer()
	st := store.NewMemoryStore()
	if err := inventory.Load(st, filepath.Join("..", "..", "inventory")); err != nil {
		t.Fatal(err)
	}
	base, ok := st.GetGame("sample-rainbow-bear")
	if !ok {
		t.Fatal("sample game missing")
	}
	clone := func(id string, mutate func(g *model.Game)) *model.Game {
		g := *base
		g.ID = id
		g.OwnerID = "kid-1"
		g.Preview = nil
		for _, a := range base.GameIR.Assets {
			if data, ct, ok := st.GetArtifact(base.ID, a.URI); ok {
				st.PutArtifact(id, a.URI, data, ct)
			}
		}
		mutate(&g)
		st.CreateGame(&g)
		return &g
	}
	version := publishedGameVersion(base)
	stale := clone("stale", func(g *model.Game) {
		g.Preview = &model.PreviewMetadata{Version: version - 1, Status: "failed", PosterURL: "/old.png"}
	})
	current := clone("current", func(g *model.Game) {
		g.Preview = &model.PreviewMetadata{Version: version, Status: "failed", PosterURL: "/mine.png"}
	})
	private := clone("private", func(g *model.Game) { g.Visibility = model.VisibilityPrivate })
	quarantined := clone("quarantined", func(g *model.Game) { g.Quarantined = true })
	rejected := clone("rejected", func(g *model.Game) { g.ModerationStatus = "rejected" })

	srv := New(st, pipeline.NewRunner(st))
	srv.BackfillPublishPosters(context.Background())
	reload := func(g *model.Game) *model.Game {
		got, ok := st.GetGame(g.ID)
		if !ok {
			t.Fatalf("%s missing", g.ID)
		}
		return got
	}
	stale, current = reload(stale), reload(current)
	private, quarantined, rejected = reload(private), reload(quarantined), reload(rejected)

	if stale.Preview == nil || stale.Preview.Version != version || !strings.HasSuffix(stale.Preview.PosterURL, "/poster.jpg") {
		t.Fatalf("stale preview not replaced: %+v", stale.Preview)
	}
	if current.Preview.PosterURL != "/mine.png" {
		t.Fatalf("current preview replaced: %+v", current.Preview)
	}
	for _, g := range []*model.Game{private, quarantined, rejected} {
		if g.Preview != nil {
			t.Fatalf("%s got a poster: %+v", g.ID, g.Preview)
		}
	}
}
