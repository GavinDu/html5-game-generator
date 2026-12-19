package playteststage

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

// TestPublishPlayCheckEndToEnd makes games from typed ideas with the real
// pipeline, plays each in a real browser with the real worker before it
// publishes, and requires every one to pass and publish. It needs Node,
// tools/playtest's npm install and a Playwright browser, so it runs only
// with DQ_PLAY_CHECK_E2E=1 (CI's recipe-playtest job sets it).
func TestPublishPlayCheckEndToEnd(t *testing.T) {
	if os.Getenv("DQ_PLAY_CHECK_E2E") != "1" {
		t.Skip("set DQ_PLAY_CHECK_E2E=1 to play generated games in a real browser")
	}
	browser := os.Getenv("DQ_PLAY_CHECK_BROWSER")
	if browser == "" {
		browser = "chromium"
	}
	probe, _ := filepath.Abs("../../tools/playtest/probe.mjs")
	cfg := CheckConfig{
		WorkerCmd: []string{"node", probe, "--play-seconds", DefaultPlaySeconds, "--win-seconds", DefaultPlaySeconds},
		Browser:   browser,
	}
	st := store.NewMemoryStore()
	runner := pipeline.NewRunner(st)
	runner.ConfigurePlayCheck(Checker(st, cfg))

	for _, tc := range []struct{ id, idea, genre string }{
		{"e2ecatch1", "a bear who catches honey", ""},
		{"e2edodge1", "a dragon who catches gems and dodges knights", ""},
		{"e2etap001", "a frog who eats flies but never bees", "tap"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			els := creative.IdeaElements(tc.idea)
			game := &model.Game{ID: tc.id, OwnerID: "creator", Status: model.GameGenerating, Intent: tc.idea, Elements: els}
			st.CreateGame(game)
			job := runner.CreateAndStartWith(game, els, tc.idea, nil, pipeline.StartOptions{AutoConfirm: true, Genre: tc.genre})
			deadline := time.Now().Add(4 * time.Minute)
			for {
				j, _ := st.GetJob(job.ID)
				if j.Status == model.JobDone {
					break
				}
				if j.Status == model.JobFailed {
					t.Fatalf("job failed: %s", j.Error)
				}
				if time.Now().After(deadline) {
					t.Fatalf("job still %s", j.Status)
				}
				time.Sleep(200 * time.Millisecond)
			}
			g, _ := st.GetGame(tc.id)
			if g.Status != model.GameReady || g.PlayCheck == nil || g.PlayCheck.Status != model.PlayCheckPassed || g.PlayCheck.Browser != browser {
				t.Fatalf("game %s play check %+v", g.Status, g.PlayCheck)
			}
			if g.PlayCheck.FirstRewardMs == nil {
				t.Fatalf("a scoring game passed with no score change: %+v", g.PlayCheck)
			}
			t.Logf("%s (%s): passed in %s, first score after %dms", tc.id, tc.idea, browser, *g.PlayCheck.FirstRewardMs)
		})
	}
}
