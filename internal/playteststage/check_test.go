package playteststage

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
	"doodlequest/internal/playtest"
	"doodlequest/internal/validator"
)

func withMechanic(doc *gameir.Document, mechanic string) *gameir.Document {
	out := *doc
	out.Metadata.Tags = append(append([]string(nil), doc.Metadata.Tags...), "mechanic:"+mechanic)
	return &out
}

func report(gameID, verdict string, checks ...validator.PlaytestCheck) *playtest.Report {
	return &playtest.Report{Base: "http://127.0.0.1:1", Browser: "chromium", Games: []playtest.GameResult{{GameID: gameID, Verdict: verdict, Checks: checks}}}
}

func TestJudge(t *testing.T) {
	_, doc := sourceFixture(t)
	id := doc.Game.ID
	reward := validator.PlaytestCheck{CheckID: "hook.first_reward", Status: validator.StatusPass, Actual: map[string]any{"firstRewardMs": 1200.0}}
	noReward := validator.PlaytestCheck{CheckID: "hook.first_reward", Status: validator.StatusSkip}
	blank := validator.PlaytestCheck{CheckID: "playtest.render_nonblank", Status: validator.StatusFail, Evidence: "blank"}
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)

	got := Judge(report(id, "PASS", reward), id, withMechanic(doc, "catch"), now)
	if got.Status != model.PlayCheckPassed || got.FirstRewardMs == nil || *got.FirstRewardMs != 1200 || got.Browser != "chromium" {
		t.Fatalf("scoring pass = %+v", got)
	}
	if got := Judge(report(id, "PASS", noReward), id, withMechanic(doc, "pop"), now); got.Status != model.PlayCheckFailed ||
		!strings.Contains(strings.Join(got.Problems, ";"), "score never changed") {
		t.Fatalf("no reward on a tap game = %+v", got)
	}
	if got := Judge(report(id, "PASS", noReward), id, withMechanic(doc, "survive"), now); got.Status != model.PlayCheckPassed {
		t.Fatalf("a survive game scores by time; got %+v", got)
	}
	if got := Judge(report(id, "FAIL", blank), id, withMechanic(doc, "catch"), now); got.Status != model.PlayCheckFailed ||
		got.Problems[0] != "the game showed a blank screen" {
		t.Fatalf("blank = %+v", got)
	}
	if got := Judge(report("other", "PASS", reward), id, doc, now); got.Status != model.PlayCheckFailed {
		t.Fatalf("a report for another game passed: %+v", got)
	}
}

func TestConfigFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if _, on := ConfigFromEnv(env(nil)); on {
		t.Fatal("the play check must be off by default")
	}
	cfg, on := ConfigFromEnv(env(map[string]string{"DQ_PLAY_CHECK": "on", "DQ_PLAY_CHECK_WORKER": "node /srv/probe.mjs --play-seconds 8"}))
	if !on || cfg.Browser != "chromium" || strings.Join(cfg.WorkerCmd, " ") != "node /srv/probe.mjs --play-seconds 8" {
		t.Fatalf("cfg = %+v on=%v", cfg, on)
	}
}

// Checker stages the unpublished game, runs the worker against the stage
// and judges its report. The fake worker fetches the staged package, so a
// pass also proves the stage served the game.
func TestCheckerRunsTheWorkerOnTheStagedGame(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	worker, _ := filepath.Abs("testdata/fake-worker.mjs")
	for mode, want := range map[string]string{"pass": model.PlayCheckPassed, "noreward": model.PlayCheckFailed, "blank": model.PlayCheckFailed} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("FAKE_WORKER_MODE", mode)
			st, doc := sourceFixture(t)
			doc = withMechanic(doc, "catch")
			got, err := Checker(st, CheckConfig{WorkerCmd: []string{"node", worker}})(context.Background(), doc.Game.ID, doc)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != want {
				t.Fatalf("status %s, want %s: %+v", got.Status, want, got)
			}
			if g, _ := st.GetGame(doc.Game.ID); g.Status != model.GameGenerating {
				t.Fatalf("the play check changed the game's status to %s", g.Status)
			}
			want, _ := canonicalIRSHA256(doc)
			if got.IRSHA256 != want || len(got.Checks) < 3 {
				t.Fatalf("the result must name the played IR and its checks: %+v", got)
			}
			if mode == "pass" && (len(got.InputTrace) != 2 || got.InputTrace[1].Type != "synthetic_pointer_tap" || got.InputTrace[1].X == nil) {
				t.Fatalf("the bot's input trace was not kept: %+v", got.InputTrace)
			}
		})
	}
}

// A report for another version of the game, or a pass with no recorded
// browser action, is not evidence for this version: the check cannot run
// rather than pass.
func TestCheckerRejectsStaleOrTracelessReports(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	worker, _ := filepath.Abs("testdata/fake-worker.mjs")
	for mode, want := range map[string]string{"stale": "IR SHA256", "notrace": "without actual browser input trace"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("FAKE_WORKER_MODE", mode)
			st, doc := sourceFixture(t)
			_, err := Checker(st, CheckConfig{WorkerCmd: []string{"node", worker}})(context.Background(), doc.Game.ID, withMechanic(doc, "catch"))
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("want error containing %q, got %v", want, err)
			}
		})
	}
}

func TestCheckerReportsAWorkerThatCannotRun(t *testing.T) {
	st, doc := sourceFixture(t)
	_, err := Checker(st, CheckConfig{WorkerCmd: []string{"/nonexistent/worker"}})(context.Background(), doc.Game.ID, doc)
	if err == nil {
		t.Fatal("a missing worker must be an error, never a pass")
	}
}
