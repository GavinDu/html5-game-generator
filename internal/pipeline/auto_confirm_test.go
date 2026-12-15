package pipeline

import (
	"strings"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/store"
)

// With AutoConfirm one request runs SPEC through PUBLISH: the job never
// waits for a confirmation, and a late Confirm cannot start a second run.
func TestAutoConfirmPublishesWithoutConfirm(t *testing.T) {
	st := store.NewMemoryStore()
	game := &model.Game{ID: "autogame1", OwnerID: "creator", Status: model.GameGenerating, Elements: drawnElements()}
	st.CreateGame(game)
	st.PutArtifact(game.ID, SourceArtifact, paperDrawing(), "image/png")
	r := NewRunner(st)
	r.ConfigureCreative("fake", nil, &scriptedSpecifier{designs: []*model.DesignDoc{goodDodger()}})

	job := r.CreateAndStartWith(game, game.Elements, "bear game", nil, StartOptions{AutoConfirm: true})
	done := waitPipelineStatus(t, st, job.ID, model.JobDone)
	if !done.AutoConfirmed || done.DesignDoc == nil || done.DesignDoc.Recipe == nil {
		t.Fatalf("auto_confirmed=%v design=%+v", done.AutoConfirmed, done.DesignDoc)
	}
	if g, _ := st.GetGame(game.ID); g.Status != model.GameReady || g.GameIR == nil {
		t.Fatalf("game %s, ir=%v", g.Status, g.GameIR != nil)
	}
	if _, err := r.Confirm(game.ID, nil); err == nil || !strings.Contains(err.Error(), "not awaiting confirmation") {
		t.Fatalf("late confirm err = %v", err)
	}
}

// AutoConfirm never skips the design oracle: a design that fails it still
// fails SPEC and nothing publishes.
func TestAutoConfirmStillFailsBadDesigns(t *testing.T) {
	st := store.NewMemoryStore()
	game := &model.Game{ID: "autogame2", OwnerID: "creator", Status: model.GameGenerating, Elements: drawnElements()}
	st.CreateGame(game)
	st.PutArtifact(game.ID, SourceArtifact, paperDrawing(), "image/png")
	r := NewRunner(st)
	r.ConfigureCreative("fake", nil, &scriptedSpecifier{designs: []*model.DesignDoc{{Title: "No recipe"}}})

	job := r.CreateAndStartWith(game, game.Elements, "bear game", nil, StartOptions{AutoConfirm: true})
	failed := waitPipelineStatus(t, st, job.ID, model.JobFailed)
	if failed.AutoConfirmed || !strings.Contains(failed.Error, "design has no game recipe") {
		t.Fatalf("auto_confirmed=%v error=%q", failed.AutoConfirmed, failed.Error)
	}
	if g, _ := st.GetGame(game.ID); g.GameIR != nil {
		t.Fatal("a failed design must never publish")
	}
}
