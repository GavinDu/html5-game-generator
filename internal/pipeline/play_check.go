package pipeline

import (
	"context"
	"fmt"
	"strings"

	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
)

// PlayChecker plays one unpublished generated game in a real browser and
// reports what it saw. It returns an error only when the check could not
// run (no browser, a worker crash, a timeout); a game that ran and failed
// is a result with Status failed.
type PlayChecker func(ctx context.Context, gameID string, ir *gameir.Document) (*model.PlayCheck, error)

// ConfigurePlayCheck installs a publish-time play check as the browser
// gate: VALIDATE plays every generated game (new games and remixes)
// before PUBLISH, records the result on the game (Game.PlayCheck), and
// fails the job when the game failed or the check could not run, so no
// game reaches the feed without being played. A nil check removes the
// gate.
func (r *Runner) ConfigurePlayCheck(check PlayChecker) {
	if check == nil {
		r.ConfigureBrowserGate(nil, false)
		return
	}
	r.ConfigureBrowserGate(func(ctx context.Context, gameID string, ir *gameir.Document) error {
		res, err := check(ctx, gameID, ir)
		if err != nil {
			return fmt.Errorf("play check could not run: %w", err)
		}
		if res == nil {
			return fmt.Errorf("play check returned no result")
		}
		if ctx.Err() != nil {
			// The deadline passed while the check ran; VALIDATE has
			// already failed the job and the result is stale.
			return ctx.Err()
		}
		if game, ok := r.store.GetGame(gameID); ok {
			game.PlayCheck = res
			r.store.UpdateGame(game)
		}
		if res.Status != model.PlayCheckPassed {
			if len(res.Problems) == 0 {
				return fmt.Errorf("the game failed its play check")
			}
			return fmt.Errorf("the game failed its play check: %s", strings.Join(res.Problems, "; "))
		}
		return nil
	}, true)
}
