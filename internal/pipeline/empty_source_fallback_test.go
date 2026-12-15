package pipeline

import (
	"bytes"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/store"
)

// A zero-element confirmation used to publish a valid-looking canonical IR
// referencing a sprite without writing that PNG or listing it in the
// manifest. The game loaded with a missing hero on device. The game now
// compiles from the stub recipe with procedural art.
func TestEmptyConfirmedQuestionnairePublishesResolvableFallbackPlayer(t *testing.T) {
	st := store.NewMemoryStore()
	game := &model.Game{
		ID:     "empty-source-creator",
		Title:  "Before confirmation",
		Status: model.GameGenerating,
		Intent: "Make a gentle game from this story",
	}
	st.CreateGame(game)
	runner := NewRunner(st)
	job := runner.CreateAndStart(game, nil, game.Intent, nil)
	waitPipelineStatus(t, st, job.ID, model.JobAwaitingConfirm)
	pending, ok := st.GetJob(job.ID)
	if !ok || pending.DesignDoc == nil {
		t.Fatal("missing confirmation design document")
	}
	doc := *pending.DesignDoc
	doc.Title = "Friendly Fallback Quest"
	doc.Elements = nil // creator explicitly confirmed no extracted image anchors
	if _, err := runner.Confirm(game.ID, &doc); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	waitPipelineStatus(t, st, job.ID, model.JobDone)
	published, ok := st.GetGame(game.ID)
	if !ok || published.Status != model.GameReady || published.Manifest == nil || published.GameIR == nil {
		t.Fatalf("empty questionnaire failed to publish: %+v", published)
	}

	// With no drawn elements the stub recipe's hero is procedural art.
	// Every image the IR references must be listed in the manifest and
	// stored as real PNG bytes.
	inManifest := map[string]bool{}
	for _, sprite := range published.Manifest.Assets.Sprites {
		inManifest[sprite.Src] = true
	}
	images := 0
	for _, asset := range published.GameIR.Assets {
		if asset.Kind != "image" {
			continue
		}
		images++
		if !inManifest[asset.URI] {
			t.Fatalf("IR image %q missing from published asset manifest", asset.URI)
		}
		png, mime, ok := st.GetArtifact(game.ID, asset.URI)
		if !ok || mime != "image/png" || !bytes.HasPrefix(png, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
			t.Fatalf("published image %q missing, malformed or wrong MIME: exists=%v mime=%q bytes=%d", asset.URI, ok, mime, len(png))
		}
	}
	if images < 2 {
		t.Fatalf("expected a procedural hero and goodie, got %d images", images)
	}
}
