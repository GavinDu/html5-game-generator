package recipe

import (
	"fmt"

	"doodlequest/internal/gameir"
)

// compileFalling is the falling-objects genre: a kinematic hero slides
// along the bottom while recycling dynamic sensor bodies fall past it. It
// reproduces the physics pattern of the shipped inventory games and the
// Real Generation mechanic kits. Rapier reports no contacts between two
// kinematic bodies, which is why falling objects are dynamic sensors
// rather than behavior-driven sprites.
func compileFalling(c *compiler) genrePlay {
	n := c.n
	hero := c.sprite(n.Hero, "hero-art", "hero")
	heroFilter := []int{}
	if len(n.Goodies) > 0 || n.Bonus != "" {
		heroFilter = append(heroFilter, groupGoodie)
	}
	if len(n.Hazards) > 0 {
		heroFilter = append(heroFilter, groupHazard)
	}
	c.entities = append(c.entities, gameir.Entity{
		ID: "hero", Kind: "player", AssetID: hero, Position: []float64{worldW / 2, heroY}, Size: []float64{heroSize, heroSize},
		Components: []string{"movement", "collider", "score", "physics_body"},
		Physics: &gameir.Physics{
			Body: "kinematic_position", Shape: "ball", ActiveEvents: boolp(true),
			CollisionGroups: &gameir.CollisionGroups{Memberships: []int{groupHero}, Filter: heroFilter},
		},
		Tweens: breathe(),
	})

	session := 0
	goodieArt := make([]string, len(n.Goodies))
	if len(n.Acts) > 0 {
		goodieArt, session = c.acts(belt{
			xs: []float64{45, 120, 195, 270, 345}, v: n.speeds[0],
			goodieSize: goodieSize, hazardSize: hazardSize, goodieComponents: []string{"collider", "collectible", "physics_body"},
			got: touched("collected"), hurt: touched("collision"),
		})
	}
	for k, g := range n.Goodies {
		goodieArt[k] = c.sprite(g, fmt.Sprintf("goodie%d-art", k+1), "goodie")
	}
	// A fixed pool staggered up the screen: the first goodie reaches the
	// hero within a few seconds and density never grows.
	if len(n.Goodies) > 0 && len(n.Acts) == 0 {
		v := n.speeds[0]
		for i := 0; i < goodiePool; i++ {
			k := i % len(n.Goodies)
			id := fmt.Sprintf("goodie-%d", i+1)
			x := laneX(i, goodiePool, goodieSize)
			c.entities = append(c.entities, gameir.Entity{
				ID: id, Kind: "pickup", AssetID: goodieArt[k], Position: []float64{x, 260 - float64(i)*190},
				Size: []float64{goodieSize, goodieSize}, Render: look(thingLook), Components: []string{"collider", "collectible", "physics_body"},
				Physics: sensorBody(v, groupGoodie), Properties: map[string]any{"recycle": true}, Tweens: bob(i),
			})
			actions := append(c.catchFX(id), gameir.Action{Type: "add_score", Target: "hero", Value: n.Goodies[k].Points})
			if n.mechanic != "survive" {
				actions = append(actions, gameir.Action{Type: "add_variable", Variable: progressVar, Value: 1})
			}
			actions = append(actions,
				gameir.Action{Type: "teleport_entity", Target: id, Value: []any{x, respawnY}},
				gameir.Action{Type: "set_velocity", Target: id, Value: []any{0, v}},
			)
			c.rules = append(c.rules, gameir.Rule{
				ID: "catch-" + id, When: gameir.Condition{Event: "collected", Source: "hero", Target: id}, Actions: actions,
			})
		}
	}

	if len(n.Hazards) > 0 && len(n.Acts) == 0 {
		v := n.speeds[1]
		hazardArt := make([]string, len(n.Hazards))
		for k, h := range n.Hazards {
			hazardArt[k] = c.sprite(h, fmt.Sprintf("hazard%d-art", k+1), "hazard")
		}
		// The first hazard starts high enough that it cannot reach the
		// hero before the player has had a few seconds to learn the moves.
		// Low risk keeps two hazards, a fifth slower, starting higher, and
		// sends a hazard that hit the hero well above the screen, so a hit
		// is followed by a breather.
		starts := [][2]float64{{300, -420}, {90, -720}, {200, -1020}}
		pool, hitY := hazardPool, -80.0
		if n.Risk == "low" {
			v *= lowRiskSpeed
			starts = [][2]float64{{300, -760}, {90, -1180}}
			pool, hitY = len(starts), -420
			if len(n.Hazards) > pool {
				// One of every kind, the third well after the others.
				starts, pool = append(starts, [2]float64{200, -1600}), len(n.Hazards)
			}
		}
		for i := 0; i < pool; i++ {
			k := i % len(n.Hazards)
			id := fmt.Sprintf("hazard-%d", i+1)
			pos := starts[i]
			c.entities = append(c.entities, gameir.Entity{
				ID: id, Kind: "obstacle", AssetID: hazardArt[k], Position: []float64{pos[0], pos[1]},
				Size: []float64{hazardSize, hazardSize}, Render: look(thingLook), Components: []string{"collider", "physics_body"},
				Physics: sensorBody(v, groupHazard), Properties: map[string]any{"recycle": true}, Tweens: bob(i + 1),
			})
			c.rules = append(c.rules, gameir.Rule{
				ID: "hit-" + id, When: gameir.Condition{Event: "collision", Source: "hero", Target: id},
				Actions: append(c.hitFX(id),
					gameir.Action{Type: "change_health", Value: -1},
					gameir.Action{Type: "teleport_entity", Target: id, Value: []any{pos[0], hitY}},
					gameir.Action{Type: "set_velocity", Target: id, Value: []any{0, v}},
				),
			})
		}
	}

	c.bonus(bonusSize, groupGoodie, func(id string) gameir.Condition {
		return gameir.Condition{Event: "collected", Source: "hero", Target: id}
	})

	scheme, verb := "drag_x", "Drag"
	if n.Controls == "tap" {
		scheme, verb = "tap", "Tap"
	}
	exp := c.baseExperience("dodger", scheme, catchRate)
	switch n.mechanic {
	case "survive":
		exp.Objective = gameir.ExpObjective{Kind: "survive", Target: n.Goal, Label: clip(fmt.Sprintf("Survive %d seconds", n.Goal), maxTitle)}
		exp.HUD = gameir.ExpHUD{Left: "timer", Right: "health"}
		exp.Pacing.TargetSessionSec = n.Goal
		exp.Pacing.FirstRewardWithinSec = 0
		exp.Pacing.ExpectedCatchRate = 0
		goal := float64(n.Goal)
		c.rules = append(c.rules, gameir.Rule{
			ID: "win", When: gameir.Condition{Event: "timer_elapsed", Value: &goal},
			Actions: c.winActions(),
		})
		c.storyByTime()
	default:
		c.collectGoal(exp, fmt.Sprintf("Catch %d %s", n.Goal, goodieNames(n.Goodies)))
		exp.Pacing.TargetSessionSec = catchSession(n.Goal, n.speeds[0], catchRate, goodiePool)
		if session > 0 {
			exp.Pacing.TargetSessionSec = session
		}
		if n.mechanic == "catch" {
			exp.Archetype = "catcher"
			exp.HUD = gameir.ExpHUD{Left: "objective_progress", Right: "score"}
		} else {
			exp.HUD = gameir.ExpHUD{Left: "objective_progress", Right: "health"}
		}
	}
	c.failure(exp)
	var hint string
	switch n.mechanic {
	case "catch":
		hint = fmt.Sprintf("%s to move the %s and catch %s", verb, n.Hero.Name, plural(n.Goodies[0].Name))
	case "dodge":
		hint = fmt.Sprintf("%s to catch %s and dodge %s", verb, plural(n.Goodies[0].Name), plural(n.Hazards[0].Name))
	default:
		hint = fmt.Sprintf("%s to dodge %s", verb, plural(n.Hazards[0].Name))
	}
	c.hint(exp, hint)
	c.exp = exp
	return genrePlay{hero: hero, goodieArt: goodieArt, bindings: []bindingSpec{{"move", "drag"}, {"move", "tap"}}}
}

// touched is the event of the hero reaching a thing.
func touched(event string) func(id string) gameir.Condition {
	return func(id string) gameir.Condition {
		return gameir.Condition{Event: event, Source: "hero", Target: id}
	}
}
