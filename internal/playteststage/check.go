package playteststage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/playtest"
	"doodlequest/internal/store"
	"doodlequest/internal/validator"
)

// CheckConfig configures the publish-time play check.
type CheckConfig struct {
	// WorkerCmd runs the browser worker; playtest.Run appends --base,
	// --browser and --games. Default: node tools/playtest/probe.mjs with a
	// short play budget (DefaultPlaySeconds).
	WorkerCmd []string
	// Browser is chromium (default) or webkit.
	Browser string
	// Timeout bounds one check, browser start included. Default 2 minutes.
	Timeout time.Duration
}

// DefaultPlaySeconds is how long the publish-time bot plays a game. It is
// shorter than CI's playtest so a creator waits seconds, not a minute.
const DefaultPlaySeconds = "10"

// DefaultWorkerCmd is the worker command the play check runs by default.
func DefaultWorkerCmd() []string {
	return []string{"node", "tools/playtest/probe.mjs", "--play-seconds", DefaultPlaySeconds, "--win-seconds", DefaultPlaySeconds}
}

// Checker returns the publish-time play check: it stages the unpublished
// game on a private loopback server (Open), has the browser worker boot
// and play it, and turns the worker's report into a model.PlayCheck. A
// game passes when the worker's gate checks pass and, for every game
// that scores by catching or tapping, the score changed while the bot
// played (the same rule CI's recipe-playtest job applies).
func Checker(source store.Store, cfg CheckConfig) pipeline.PlayChecker {
	return func(ctx context.Context, gameID string, ir *gameir.Document) (*model.PlayCheck, error) {
		stage, err := Open(source, gameID, ir)
		if err != nil {
			return nil, err
		}
		defer stage.Close()
		workerCmd := cfg.WorkerCmd
		if len(workerCmd) == 0 {
			workerCmd = DefaultWorkerCmd()
		}
		browser := cfg.Browser
		if browser == "" {
			browser = "chromium"
		}
		timeout := cfg.Timeout
		if timeout <= 0 {
			timeout = 2 * time.Minute
		}
		irSHA256, err := canonicalIRSHA256(ir)
		if err != nil {
			return nil, err
		}
		// The report must name the exact IR that was staged, and a pass
		// must carry the bot's real browser actions, so the stored result
		// belongs to this game version only.
		report, err := playtest.Run(ctx, playtest.Config{
			WorkerCmd: workerCmd, BaseURL: stage.BaseURL, Browser: browser, Timeout: timeout,
			ExpectedIRSHA256:  map[string]string{gameID: irSHA256},
			RequireInputTrace: true,
		}, []string{gameID})
		if err != nil {
			return nil, err
		}
		res := Judge(report, gameID, ir, time.Now())
		if res.Status != model.PlayCheckPassed {
			// The creator sees worded problems; operators get the
			// worker's evidence in the server log.
			for _, g := range report.Games {
				for _, c := range g.Checks {
					if c.Status == validator.StatusFail || c.CheckID == "hook.first_reward" {
						log.Printf("play check %s (%s): %s %s: %s", gameID, browser, c.CheckID, c.Status, c.Evidence)
					}
				}
			}
		}
		return res, nil
	}
}

// Judge turns one worker report into the play check result for gameID.
func Judge(report *playtest.Report, gameID string, ir *gameir.Document, now time.Time) *model.PlayCheck {
	res := &model.PlayCheck{Status: model.PlayCheckPassed, Browser: report.Browser, CheckedAt: now.UTC()}
	fail := func(format string, args ...any) {
		res.Status = model.PlayCheckFailed
		res.Problems = append(res.Problems, fmt.Sprintf(format, args...))
	}
	var played *playtest.GameResult
	for i := range report.Games {
		if report.Games[i].GameID == gameID {
			played = &report.Games[i]
		}
	}
	if played == nil {
		fail("the browser did not play the game")
		return res
	}
	if ms, ok := firstRewardMs(played.Checks); ok {
		res.FirstRewardMs = &ms
	}
	res.IRSHA256 = played.IRSHA256
	for _, c := range played.Checks {
		res.Checks = append(res.Checks, model.PlayCheckResult{ID: c.CheckID, Status: c.Status})
	}
	for _, in := range played.InputTrace {
		res.InputTrace = append(res.InputTrace, model.PlayCheckInput{AtMS: in.AtMS, Type: in.Type, Key: in.Key, X: in.X, Y: in.Y})
	}
	if played.Verdict != "PASS" {
		for _, c := range played.Checks {
			if c.Status == validator.StatusFail {
				fail("%s", checkProblem(c))
			}
		}
		if len(res.Problems) == 0 {
			fail("the browser check did not pass")
		}
		return res
	}
	if scores(ir) && res.FirstRewardMs == nil {
		fail("the score never changed while the bot played")
	}
	return res
}

// scores reports whether a game must show a score change while played:
// every recipe mechanic but survive, which scores by time alone.
func scores(ir *gameir.Document) bool {
	if ir == nil {
		return false
	}
	for _, tag := range ir.Metadata.Tags {
		if m, ok := strings.CutPrefix(tag, "mechanic:"); ok {
			return m != "survive"
		}
	}
	return false
}

func firstRewardMs(checks []validator.PlaytestCheck) (int, bool) {
	for _, c := range checks {
		if c.CheckID != "hook.first_reward" {
			continue
		}
		actual, ok := c.Actual.(map[string]any)
		if !ok {
			return 0, false
		}
		ms, ok := actual["firstRewardMs"].(float64)
		if !ok || ms < 0 {
			return 0, false
		}
		return int(ms), true
	}
	return 0, false
}

// checkProblem words one failed worker check for the creator.
func checkProblem(c validator.PlaytestCheck) string {
	switch c.CheckID {
	case "playtest.boot_clean":
		return "the game did not start cleanly in the browser"
	case "playtest.render_nonblank":
		return "the game showed a blank screen"
	case "simulation.no_softlock":
		return "the game stopped responding while the bot played"
	}
	if strings.TrimSpace(c.Evidence) != "" {
		return c.CheckID + ": " + c.Evidence
	}
	return c.CheckID + " failed"
}

// ConfigFromEnv reads the publish-time play check settings:
//
//	DQ_PLAY_CHECK=on              play every game before it publishes
//	DQ_PLAY_CHECK_BROWSER=webkit  engine (default chromium)
//	DQ_PLAY_CHECK_WORKER="node /srv/tools/playtest/probe.mjs --play-seconds 8"
//	                              worker command (default DefaultWorkerCmd)
//
// It reports false when the check is off (the default): turning it on
// needs Node and a Playwright browser on the server.
func ConfigFromEnv(getenv func(string) string) (CheckConfig, bool) {
	switch strings.ToLower(strings.TrimSpace(getenv("DQ_PLAY_CHECK"))) {
	case "on", "true", "1", "required":
	default:
		return CheckConfig{}, false
	}
	cfg := CheckConfig{Browser: strings.ToLower(strings.TrimSpace(getenv("DQ_PLAY_CHECK_BROWSER")))}
	if cfg.Browser == "" {
		cfg.Browser = "chromium"
	}
	if w := strings.Fields(getenv("DQ_PLAY_CHECK_WORKER")); len(w) > 0 {
		cfg.WorkerCmd = w
	}
	return cfg, true
}

// canonicalIRSHA256 is the full SHA-256 the package route reports for a
// Game IR (the digest of its JSON encoding).
func canonicalIRSHA256(ir *gameir.Document) (string, error) {
	raw, err := json.Marshal(ir)
	if err != nil {
		return "", fmt.Errorf("play check: encode game IR: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
