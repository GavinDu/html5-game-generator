package pipeline

import (
	"strings"
	"sync"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/store"
)

// Every new game compiles from a game recipe. A design without one is
// sent back to the specifier like any other oracle problem.
func TestDesignWithoutRecipeIsRevisedThenFails(t *testing.T) {
	st := store.NewMemoryStore()
	noRecipe := &model.DesignDoc{Title: "Just a title", MusicMood: "calm"}
	spec := &scriptedSpecifier{designs: []*model.DesignDoc{noRecipe}}
	_, game, job := newRecipeGame(t, st, spec)
	failed := waitPipelineStatus(t, st, job.ID, model.JobFailed)
	if len(spec.calls) != MaxSpecRevisions+1 || !strings.Contains(failed.Error, "design has no game recipe") {
		t.Fatalf("calls=%d error=%q", len(spec.calls), failed.Error)
	}
	if g, _ := st.GetGame(game.ID); g.GameIR != nil {
		t.Fatal("a design without a recipe must never publish")
	}
}

// A confirmation edit that carries no recipe cannot turn a recipe design
// into an uncompilable one: the display fields restate the recipe anyway.
func TestConfirmEditWithoutRecipeKeepsTheRecipeDesign(t *testing.T) {
	st := store.NewMemoryStore()
	r, game, job := newRecipeGame(t, st, &scriptedSpecifier{designs: []*model.DesignDoc{goodDodger()}})
	waitPipelineStatus(t, st, job.ID, model.JobAwaitingConfirm)
	if _, err := r.Confirm(game.ID, &model.DesignDoc{Title: "Renamed"}); err != nil {
		t.Fatal(err)
	}
	done := waitPipelineStatus(t, st, job.ID, model.JobDone)
	if done.Status != model.JobDone || done.DesignDoc.Recipe == nil {
		t.Fatalf("job %s %q", done.Status, done.Error)
	}
	if g, _ := st.GetGame(game.ID); g.Title != "Bear Beats the Rain" {
		t.Fatalf("title %q", g.Title)
	}
}

// A remix copies exactly the assets its parent's IR declares and nothing
// else (no placeholder sprites from a template).
func TestRemixCopiesOnlyParentAssets(t *testing.T) {
	st := &recordingStore{Store: store.NewMemoryStore(), writes: map[string][]string{}}
	r, parent, job := newRecipeGame(t, st, &scriptedSpecifier{designs: []*model.DesignDoc{goodDodger()}})
	waitPipelineStatus(t, st, job.ID, model.JobAwaitingConfirm)
	if _, err := r.Confirm(parent.ID, nil); err != nil {
		t.Fatal(err)
	}
	if done := waitPipelineStatus(t, st, job.ID, model.JobDone); done.Status != model.JobDone {
		t.Fatalf("parent job %s %q", done.Status, done.Error)
	}
	published, _ := st.GetGame(parent.ID)

	child := &model.Game{ID: "remixchild1", OwnerID: "creator", ParentGameID: parent.ID, Status: model.GameGenerating, Elements: drawnElements()}
	st.CreateGame(child)
	childJob := r.CreateAndStart(child, child.Elements, "", nil)
	waitPipelineStatus(t, st, childJob.ID, model.JobAwaitingConfirm)
	if _, err := r.Confirm(child.ID, nil); err != nil {
		t.Fatal(err)
	}
	if done := waitPipelineStatus(t, st, childJob.ID, model.JobDone); done.Status != model.JobDone {
		t.Fatalf("remix job %s %q", done.Status, done.Error)
	}
	want := map[string]bool{"game-ir.json": true}
	for _, a := range published.GameIR.Assets {
		want[a.URI] = true
	}
	for _, uri := range st.written(child.ID) {
		if !want[uri] {
			t.Errorf("remix wrote %q, which its parent's IR does not declare", uri)
		}
	}
	for uri := range want {
		if uri == "game-ir.json" {
			continue
		}
		if _, _, ok := st.GetArtifact(child.ID, uri); !ok {
			t.Errorf("remix is missing parent asset %q", uri)
		}
	}
}

// recordingStore records artifact writes per game.
type recordingStore struct {
	store.Store
	mu     sync.Mutex
	writes map[string][]string
}

func (s *recordingStore) PutArtifact(gameID, name string, data []byte, contentType string) {
	s.mu.Lock()
	s.writes[gameID] = append(s.writes[gameID], name)
	s.mu.Unlock()
	s.Store.PutArtifact(gameID, name, data, contentType)
}

func (s *recordingStore) written(gameID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.writes[gameID]...)
}
