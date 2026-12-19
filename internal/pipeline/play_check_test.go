package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
	"doodlequest/internal/store"
)

func playCheckRunner(t *testing.T, check PlayChecker) (store.Store, *Runner, *model.Game) {
	t.Helper()
	st := store.NewMemoryStore()
	game := &model.Game{ID: "pcgame1", OwnerID: "creator", Status: model.GameGenerating, Elements: drawnElements()}
	st.CreateGame(game)
	st.PutArtifact(game.ID, SourceArtifact, paperDrawing(), "image/png")
	r := NewRunner(st)
	r.ConfigureCreative("fake", nil, &scriptedSpecifier{designs: []*model.DesignDoc{goodDodger()}})
	r.ConfigurePlayCheck(check)
	return st, r, game
}

func TestPlayCheckPassRecordsResultAndPublishes(t *testing.T) {
	ms := 1800
	var sawStatus model.GameStatus
	var st store.Store
	st, r, game := playCheckRunner(t, func(_ context.Context, gameID string, ir *gameir.Document) (*model.PlayCheck, error) {
		g, _ := st.GetGame(gameID)
		sawStatus = g.Status
		if ir == nil || ir.Game.ID != gameID {
			t.Errorf("play check got IR for %v", ir)
		}
		return &model.PlayCheck{Status: model.PlayCheckPassed, Browser: "chromium", FirstRewardMs: &ms, CheckedAt: time.Now()}, nil
	})
	job := r.CreateAndStartWith(game, game.Elements, "bear game", nil, StartOptions{AutoConfirm: true})
	waitPipelineStatus(t, st, job.ID, model.JobDone)
	g, _ := st.GetGame(game.ID)
	if sawStatus != model.GameGenerating {
		t.Fatalf("the play check ran on a %q game; it must run before publish", sawStatus)
	}
	if g.Status != model.GameReady || g.PlayCheck == nil || g.PlayCheck.Status != model.PlayCheckPassed || *g.PlayCheck.FirstRewardMs != 1800 {
		t.Fatalf("game %s play check %+v", g.Status, g.PlayCheck)
	}
}

func TestPlayCheckFailureStopsPublish(t *testing.T) {
	st, r, game := playCheckRunner(t, func(context.Context, string, *gameir.Document) (*model.PlayCheck, error) {
		return &model.PlayCheck{Status: model.PlayCheckFailed, Browser: "chromium", Problems: []string{"the game showed a blank screen"}}, nil
	})
	job := waitPipelineStatus(t, st, r.CreateAndStartWith(game, game.Elements, "bear game", nil, StartOptions{AutoConfirm: true}).ID, model.JobFailed)
	if !strings.Contains(job.Error, "failed its play check: the game showed a blank screen") {
		t.Fatalf("job error = %q", job.Error)
	}
	g, _ := st.GetGame(game.ID)
	if g.Status == model.GameReady || g.Manifest != nil {
		t.Fatalf("a game that failed its play check was published: %s", g.Status)
	}
	if g.PlayCheck == nil || g.PlayCheck.Status != model.PlayCheckFailed {
		t.Fatalf("failed play check not recorded: %+v", g.PlayCheck)
	}
}

func TestPlayCheckThatCannotRunStopsPublish(t *testing.T) {
	st, r, game := playCheckRunner(t, func(context.Context, string, *gameir.Document) (*model.PlayCheck, error) {
		return nil, errors.New("browser missing")
	})
	job := waitPipelineStatus(t, st, r.CreateAndStartWith(game, game.Elements, "bear game", nil, StartOptions{AutoConfirm: true}).ID, model.JobFailed)
	if !strings.Contains(job.Error, "play check could not run: browser missing") {
		t.Fatalf("job error = %q", job.Error)
	}
	if g, _ := st.GetGame(game.ID); g.Status == model.GameReady {
		t.Fatal("published without a play check")
	}
}

// Recipe remixes are played before they publish too.
func TestPlayCheckRunsOnRemixes(t *testing.T) {
	var checked []string
	st, r, _ := playCheckRunner(t, func(_ context.Context, gameID string, _ *gameir.Document) (*model.PlayCheck, error) {
		checked = append(checked, gameID)
		return &model.PlayCheck{Status: model.PlayCheckPassed, Browser: "chromium"}, nil
	})
	parent := publishRecipeParent(t, st, r)
	waitPipelineStatus(t, st, startRemix(st, r, parent, "pcremix1", StartOptions{Genre: "tap"}).ID, model.JobDone)
	if len(checked) != 2 || checked[1] != "pcremix1" {
		t.Fatalf("play-checked games = %v", checked)
	}
	if g, _ := st.GetGame("pcremix1"); g.PlayCheck == nil || g.PlayCheck.Status != model.PlayCheckPassed {
		t.Fatalf("remix play check = %+v", g.PlayCheck)
	}
}
