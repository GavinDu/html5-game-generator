// Package playtest runs the browser playtest worker (tools/playtest/
// probe.mjs) against a live server and returns its measurements in the
// validator's vocabulary, ready for validator.MergePlaytest.
//
// The worker is the Phase-1 harness of the fused detect-and-fix flow: it
// boots each game in a real browser, reads the player's ?probe=1 verdict,
// and plays the game with bot input. Nothing in here fakes a result — a
// worker that cannot run is an error, and checks the bot could not measure
// arrive as skip with their reason.
package playtest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"doodlequest/internal/validator"
)

// Config controls one worker run.
type Config struct {
	// WorkerCmd is the command that runs the worker; the runner appends
	// --base/--games/--browser flags. Default: node tools/playtest/probe.mjs.
	WorkerCmd []string
	BaseURL   string
	Browser   string // chromium (default) | webkit
	ShotsDir  string // when set, the worker writes screenshots + its report there
	Timeout   time.Duration
	// ExpectedIRSHA256 binds a requested batch to the exact canonical Game IR.
	// When nonempty it must contain one 64-hex hash per requested game;
	// a successful report for a different version is not publish evidence.
	ExpectedIRSHA256 map[string]string
	// RequireInputTrace rejects a PASS with no real browser-dispatched
	// action evidence. Worker actions are not deterministic replay inputs.
	RequireInputTrace bool
}

// WorkerInput is an actual browser action attempted by the playtest bot.
// It is NOT the server's fixed-tick input replay trace.
type WorkerInput struct {
	AtMS int      `json:"atMs"`
	Type string   `json:"type"`
	Key  string   `json:"key,omitempty"`
	X    *float64 `json:"x,omitempty"`
	Y    *float64 `json:"y,omitempty"`
}

// GameResult is the worker's per-game report.
type GameResult struct {
	GameID             string                    `json:"gameId"`
	Verdict            string                    `json:"verdict"` // PASS | FAIL (gate checks only)
	Checks             []validator.PlaytestCheck `json:"checks"`
	Probe              json.RawMessage           `json:"probe,omitempty"`
	IRSHA256           string                    `json:"irSha256,omitempty"`
	InputTrace         []WorkerInput             `json:"inputTrace,omitempty"`
	InputTraceSource   string                    `json:"inputTraceSource,omitempty"`
	InputTraceIsReplay bool                      `json:"inputTraceIsReplay,omitempty"`
}

// Report is one full worker run.
type Report struct {
	Base    string       `json:"base"`
	Browser string       `json:"browser"`
	Games   []GameResult `json:"games"`
}

// Failed reports whether any game failed the gate checks.
func (r *Report) Failed() bool {
	for _, g := range r.Games {
		if g.Verdict == "FAIL" {
			return true
		}
	}
	return false
}

// OutcomeFor maps one game's result onto the validator merge input.
func (r *Report) OutcomeFor(gameID string) (validator.PlaytestOutcome, bool) {
	for _, g := range r.Games {
		if g.GameID == gameID {
			return validator.PlaytestOutcome{GameID: g.GameID, Checks: g.Checks}, true
		}
	}
	return validator.PlaytestOutcome{}, false
}

// validateReport rejects syntactically valid but incomplete worker output.
// An empty or ambiguous report must never be interpreted as a successful gate.
func validateReport(report *Report) error {
	if strings.TrimSpace(report.Base) == "" {
		return fmt.Errorf("missing base URL")
	}
	if strings.TrimSpace(report.Browser) == "" {
		return fmt.Errorf("missing browser")
	}
	if len(report.Games) == 0 {
		return fmt.Errorf("report contains no games")
	}
	seen := make(map[string]struct{}, len(report.Games))
	for i, game := range report.Games {
		id := strings.TrimSpace(game.GameID)
		if id == "" {
			return fmt.Errorf("game %d has no gameId", i)
		}
		if _, exists := seen[id]; exists {
			return fmt.Errorf("duplicate gameId %q", id)
		}
		seen[id] = struct{}{}
		if len(game.InputTrace) > 1024 {
			return fmt.Errorf("game %q has oversized browser input trace", id)
		}
		if len(game.InputTrace) > 0 {
			if game.InputTraceSource != "actual-browser-worker-dispatch" || game.InputTraceIsReplay {
				return fmt.Errorf("game %q input trace source is missing or falsely labeled as replay", id)
			}
			lastAt := -1
			for i, event := range game.InputTrace {
				if event.AtMS < 0 || event.AtMS < lastAt {
					return fmt.Errorf("game %q input trace event %d has inconsistent time", id, i)
				}
				lastAt = event.AtMS
				switch event.Type {
				case "key", "touch_tap", "mouse_click", "mouse_drag", "synthetic_pointer_tap", "synthetic_pointer_hold":
				default:
					return fmt.Errorf("game %q input trace event %d has invalid type %q", id, i, event.Type)
				}
			}
		}
		if game.IRSHA256 != "" && !isCanonicalIRSHA256(game.IRSHA256) {
			return fmt.Errorf("game %q has invalid irSha256 %q", id, game.IRSHA256)
		}
		if game.Verdict != "PASS" && game.Verdict != "FAIL" {
			return fmt.Errorf("game %q has invalid verdict %q", id, game.Verdict)
		}
		if len(game.Checks) == 0 {
			return fmt.Errorf("game %q has no measured checks", id)
		}
		seenChecks := make(map[string]struct{}, len(game.Checks))
		for checkIndex, check := range game.Checks {
			checkID := strings.TrimSpace(check.CheckID)
			if checkID == "" {
				return fmt.Errorf("game %q check %d has no checkId", id, checkIndex)
			}
			if _, exists := seenChecks[checkID]; exists {
				return fmt.Errorf("game %q has duplicate checkId %q", id, checkID)
			}
			seenChecks[checkID] = struct{}{}
			switch check.Status {
			case validator.StatusPass, validator.StatusFail, validator.StatusSkip:
			default:
				return fmt.Errorf("game %q check %q has invalid status %q", id, check.CheckID, check.Status)
			}
		}
		// A PASS verdict is publishable only when every hard delivery gate
		// was measured and passed. Missing or skipped gates are inconclusive,
		// not evidence of success. FAIL reports may be incomplete because a
		// boot failure can prevent later checks from running.
		if game.Verdict == "PASS" {
			gateStatuses := map[string]string{}
			for _, check := range game.Checks {
				// A worker verdict is only an aggregate convenience. Never let
				// PASS mask a failed measured check, including checks added after
				// the original hard-gate set was defined.
				if check.Status == validator.StatusFail {
					return fmt.Errorf("game %q has PASS verdict but check %q failed", id, check.CheckID)
				}
				switch check.CheckID {
				case "playtest.boot_clean", "playtest.render_nonblank", "simulation.no_softlock":
					gateStatuses[check.CheckID] = check.Status
				case "shell.start_card", "shell.restart_in_place":
					if check.Status == validator.StatusFail {
						return fmt.Errorf("game %q has PASS verdict but exit-gate %q failed", id, check.CheckID)
					}
				}
			}
			for _, gate := range []string{"playtest.boot_clean", "playtest.render_nonblank", "simulation.no_softlock"} {
				status, measured := gateStatuses[gate]
				if !measured || status != validator.StatusPass {
					return fmt.Errorf("game %q has PASS verdict but hard gate %q is missing or not passed", id, gate)
				}
			}
		}
	}
	return nil
}

// isCanonicalIRSHA256 checks the 64-hex full SHA-256 digest exposed by /package.
func isCanonicalIRSHA256(hash string) bool {
	if len(hash) != 64 {
		return false
	}
	for _, c := range hash {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Run executes the worker and parses its JSON report. The worker exits 1
// when a game fails the gate — that is still a successful run with a real
// report. Exit code 2 (worker failure) or unparseable output is an error.
func Run(ctx context.Context, cfg Config, gameIDs []string) (*Report, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, fmt.Errorf("playtest: BaseURL is required")
	}
	// The worker accepts a comma-separated game list. Normalize identifiers
	// before building that argument so whitespace cannot cause false missing
	// results, and reject ambiguous identifiers before starting a subprocess.
	if len(gameIDs) > 0 {
		normalized := make([]string, 0, len(gameIDs))
		seen := make(map[string]struct{}, len(gameIDs))
		for i, rawID := range gameIDs {
			id := strings.TrimSpace(rawID)
			if id == "" {
				return nil, fmt.Errorf("playtest: requested game %d has an empty ID", i)
			}
			if strings.Contains(id, ",") {
				return nil, fmt.Errorf("playtest: requested game ID %q contains reserved separator \",\"", id)
			}
			if _, exists := seen[id]; exists {
				return nil, fmt.Errorf("playtest: duplicate requested game ID %q", id)
			}
			seen[id] = struct{}{}
			normalized = append(normalized, id)
		}
		gameIDs = normalized
	}
	if len(cfg.ExpectedIRSHA256) > 0 {
		if len(gameIDs) == 0 || len(cfg.ExpectedIRSHA256) != len(gameIDs) {
			return nil, fmt.Errorf("playtest: version-bound report requires one expected IR SHA256 per explicitly requested game")
		}
		for _, gameID := range gameIDs {
			hash, ok := cfg.ExpectedIRSHA256[gameID]
			if !ok || !isCanonicalIRSHA256(hash) {
				return nil, fmt.Errorf("playtest: missing or invalid expected IR SHA256 for game %q", gameID)
			}
		}
	}
	cmd := cfg.WorkerCmd
	if len(cmd) == 0 {
		cmd = []string{"node", "tools/playtest/probe.mjs"}
	}
	if strings.TrimSpace(cmd[0]) == "" {
		return nil, fmt.Errorf("playtest: worker command is empty")
	}
	args := append([]string{}, cmd[1:]...)
	args = append(args, "--base", cfg.BaseURL)
	if cfg.Browser != "" {
		args = append(args, "--browser", cfg.Browser)
	}
	if cfg.ShotsDir != "" {
		args = append(args, "--shots", cfg.ShotsDir)
	}
	if len(gameIDs) > 0 {
		joined := gameIDs[0]
		for _, id := range gameIDs[1:] {
			joined += "," + id
		}
		args = append(args, "--games", joined)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := exec.CommandContext(runCtx, cmd[0], args...)
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	err := c.Run()
	// Exit 1 is reserved for an actual, measured FAIL report. Never
	// silently accept a worker that emits stale PASS JSON before crashing.
	workerExitedWithGateFailure := false
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 && stdout.Len() > 0 {
			workerExitedWithGateFailure = true
		} else {
			return nil, fmt.Errorf("playtest: worker failed: %v: %s", err, stderr.String())
		}
	}
	var report Report
	if jerr := json.Unmarshal(stdout.Bytes(), &report); jerr != nil {
		// Keep the gate failing, but surface the actual worker failure. A
		// partial/empty stdout report alone hides WebKit crashes and makes
		// the next CI run impossible to diagnose.
		constMax := 4096
		stderrTail := stderr.String()
		if len(stderrTail) > constMax {
			stderrTail = stderrTail[len(stderrTail)-constMax:]
		}
		stdoutTail := stdout.String()
		if len(stdoutTail) > constMax {
			stdoutTail = stdoutTail[len(stdoutTail)-constMax:]
		}
		return nil, fmt.Errorf("playtest: worker output is not a report: %v (exit=%v, stdout_bytes=%d, stderr_bytes=%d, stdout_tail=%q, stderr_tail=%q)", jerr, err, stdout.Len(), stderr.Len(), stdoutTail, stderrTail)
	}
	if err := validateReport(&report); err != nil {
		return nil, fmt.Errorf("playtest: invalid worker report: %w", err)
	}
	// The worker exit status and structured verdict must agree. Otherwise a
	// crash printing stale/success-shaped JSON (or a false zero exit after a
	// measured FAIL) can be accidentally treated as an authoritative gate.
	if workerExitedWithGateFailure && !report.Failed() {
		return nil, fmt.Errorf("playtest: worker exited 1 but all reported verdicts were PASS")
	}
	if !workerExitedWithGateFailure && report.Failed() {
		return nil, fmt.Errorf("playtest: worker exited 0 despite a FAIL verdict")
	}
	if len(cfg.ExpectedIRSHA256) > 0 {
		for _, game := range report.Games {
			want, ok := cfg.ExpectedIRSHA256[game.GameID]
			if !ok {
				return nil, fmt.Errorf("playtest: report for unexpected game %q has no expected IR SHA256", game.GameID)
			}
			if game.IRSHA256 != want {
				return nil, fmt.Errorf("playtest: game %q reported IR SHA256 %q, want %q", game.GameID, game.IRSHA256, want)
			}
		}
	}
	if cfg.RequireInputTrace {
		for _, game := range report.Games {
			if game.Verdict == "PASS" && len(game.InputTrace) == 0 {
				return nil, fmt.Errorf("playtest: game %q reported PASS without actual browser input trace", game.GameID)
			}
		}
	}
	if cfg.Browser != "" && report.Browser != cfg.Browser {
		return nil, fmt.Errorf("playtest: worker reported browser %q, want %q", report.Browser, cfg.Browser)
	}
	// The worker removes exactly one trailing slash from --base before
	// emitting its report. A syntactically valid PASS from a different
	// deployment must never certify this generation's requested server.
	// Keep comparison literal beyond that one worker-defined normalization:
	// a changed host, port, scheme, or path identifies a different target.
	expectedBase := strings.TrimSuffix(cfg.BaseURL, "/")
	if report.Base != expectedBase {
		return nil, fmt.Errorf("playtest: worker reported base %q, want %q", report.Base, expectedBase)
	}
	// A report is not a publish gate for the requested batch unless every
	// requested game has an explicit result. Otherwise a worker that silently
	// drops a game could make an incomplete batch look successful.
	if len(gameIDs) > 0 {
		requested := make(map[string]struct{}, len(gameIDs))
		for _, gameID := range gameIDs {
			requested[gameID] = struct{}{}
		}
		reported := make(map[string]struct{}, len(report.Games))
		for _, game := range report.Games {
			if _, ok := requested[game.GameID]; !ok {
				return nil, fmt.Errorf("playtest: report contains unrequested game %q", game.GameID)
			}
			reported[game.GameID] = struct{}{}
		}
		for _, gameID := range gameIDs {
			if _, ok := reported[gameID]; !ok {
				return nil, fmt.Errorf("playtest: report is missing requested game %q", gameID)
			}
		}
	}
	return &report, nil
}
