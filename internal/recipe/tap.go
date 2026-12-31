package recipe

import (
	"fmt"

	"doodlequest/internal/gameir"
)

// Tap genre layout. Targets are larger than falling pickups because a
// finger, not a sliding hero, has to land on them.
const (
	tapTargetSize = 68.0
	tapGoodiePool = 4
	tapHazardPool = 2
	// tapRate is the share of goodies a player taps before they drift off
	// the bottom; tapping is more direct than steering a catcher.
	tapRate   = 0.6
	tapAction = "tap"
	// tapRespawnY is where a tapped goodie comes back: high above the
	// screen, so a fast tapper waits for new targets and a round lasts
	// long enough to plan which target to take next.
	tapRespawnY = -260.0
)

// compileTap is the tap genre: goodies and hazards drift down through the
// whole screen and the player taps them directly (controls scheme
// tap_target, archetype tapper). The hero dashes to each tap, so the
// creator's main character stays on screen and in the action, but it
// collides with nothing: only taps score.
//
// Every tap rule names its entity as both source and target. The runtime
// reports a tap on an entity as an input from that entity to itself, and
// a tap anywhere else as an input from the hero to no entity; naming both
// sides keeps a stray tap from firing every target's rule.
func compileTap(c *compiler) genrePlay {
	n := c.n
	hero := c.sprite(n.Hero, "hero-art", "hero")
	c.entities = append(c.entities, gameir.Entity{
		ID: "hero", Kind: "player", AssetID: hero, Position: []float64{worldW / 2, heroY}, Size: []float64{heroSize, heroSize}, Render: look(heroLook),
		Components: []string{"movement", "collider", "score", "physics_body"},
		Physics: &gameir.Physics{
			// Velocity-driven so the hero glides to a tap instead of
			// jumping; an empty filter means it touches nothing.
			Body: "kinematic_velocity", Shape: "ball",
			CollisionGroups: &gameir.CollisionGroups{Memberships: []int{groupHero}, Filter: []int{}},
		},
		Tweens: breathe(),
	})

	goodieArt := make([]string, len(n.Goodies))
	for k, g := range n.Goodies {
		goodieArt[k] = c.sprite(g, fmt.Sprintf("goodie%d-art", k+1), "goodie")
	}
	v, session := n.speeds[0], 0
	if len(n.Acts) > 0 {
		tapped := func(id string) gameir.Condition {
			return gameir.Condition{Event: "input", Source: id, Target: id, InputAction: tapAction}
		}
		xs := make([]float64, ActColumns("tap"))
		for i := range xs {
			xs[i] = laneX(i, len(xs), tapTargetSize)
		}
		goodieArt, session = c.acts(belt{
			xs: xs, v: v, goodieSize: tapTargetSize * 0.94, hazardSize: tapTargetSize,
			goodieComponents: []string{"collider", "physics_body"}, got: tapped, hurt: tapped,
		})
	}
	for i := 0; i < tapGoodiePool && len(n.Acts) == 0; i++ {
		k := i % len(n.Goodies)
		id := fmt.Sprintf("goodie-%d", i+1)
		x := laneX(i, tapGoodiePool, tapTargetSize)
		y := 200 - float64(i)*170
		c.entities = append(c.entities, gameir.Entity{
			ID: id, Kind: "pickup", AssetID: goodieArt[k], Position: []float64{x, y},
			Size: []float64{tapTargetSize, tapTargetSize}, Components: []string{"collider", "physics_body"},
			Physics: sensorBody(v, groupGoodie), Properties: map[string]any{"recycle": true}, Tweens: bob(i),
		})
		c.rules = append(c.rules, gameir.Rule{
			ID: "tap-" + id, When: gameir.Condition{Event: "input", Source: id, Target: id, InputAction: tapAction},
			Actions: append(c.catchFX(id),
				gameir.Action{Type: "add_score", Target: "hero", Value: n.Goodies[k].Points},
				gameir.Action{Type: "add_variable", Variable: progressVar, Value: 1},
				gameir.Action{Type: "teleport_entity", Target: id, Value: []any{x, tapRespawnY}},
				gameir.Action{Type: "set_velocity", Target: id, Value: []any{0, v}},
			),
		})
	}

	if len(n.Hazards) > 0 && len(n.Acts) == 0 {
		hv := n.speeds[1]
		hazardArt := make([]string, len(n.Hazards))
		for k, h := range n.Hazards {
			hazardArt[k] = c.sprite(h, fmt.Sprintf("hazard%d-art", k+1), "hazard")
		}
		starts := [][2]float64{{130, -260}, {265, -600}, {195, -940}}
		for i := 0; i < max(tapHazardPool, len(n.Hazards)); i++ {
			k := i % len(n.Hazards)
			id := fmt.Sprintf("hazard-%d", i+1)
			pos := starts[i]
			c.entities = append(c.entities, gameir.Entity{
				ID: id, Kind: "obstacle", AssetID: hazardArt[k], Position: []float64{pos[0], pos[1]},
				Size: []float64{tapTargetSize, tapTargetSize}, Components: []string{"collider", "physics_body"},
				Physics: sensorBody(hv, groupHazard), Properties: map[string]any{"recycle": true}, Tweens: bob(i + 1),
			})
			c.rules = append(c.rules, gameir.Rule{
				ID: "tap-" + id, When: gameir.Condition{Event: "input", Source: id, Target: id, InputAction: tapAction},
				Actions: append(c.hitFX(id),
					gameir.Action{Type: "change_health", Value: -1},
					gameir.Action{Type: "teleport_entity", Target: id, Value: []any{pos[0], respawnY - 40}},
					gameir.Action{Type: "set_velocity", Target: id, Value: []any{0, hv}},
				),
			})
		}
	}

	c.bonus(tapTargetSize, groupGoodie, func(id string) gameir.Condition {
		return gameir.Condition{Event: "input", Source: id, Target: id, InputAction: tapAction}
	})

	exp := c.baseExperience("tapper", "tap_target", tapRate)
	c.collectGoal(exp, fmt.Sprintf("Tap %d %s", n.Goal, goodieNames(n.Goodies)))
	exp.Pacing.TargetSessionSec = catchSession(n.Goal, v, tapRate, tapGoodiePool)
	if session > 0 {
		exp.Pacing.TargetSessionSec = session
	}
	if n.mechanic == "whack" {
		exp.HUD = gameir.ExpHUD{Left: "objective_progress", Right: "health"}
	} else {
		exp.HUD = gameir.ExpHUD{Left: "objective_progress", Right: "score"}
	}
	c.failure(exp)
	hint := fmt.Sprintf("Tap the %s before they drift away", plural(n.Goodies[0].Name))
	if n.mechanic == "whack" {
		hint = fmt.Sprintf("Tap the %s, never the %s", plural(n.Goodies[0].Name), plural(n.Hazards[0].Name))
	}
	c.hint(exp, hint)
	c.exp = exp
	return genrePlay{hero: hero, goodieArt: goodieArt, bindings: []bindingSpec{{tapAction, "tap"}}}
}
