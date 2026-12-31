package recipe

import (
	"fmt"
	"math"

	"doodlequest/internal/gameir"
)

// Grow genre layout. The hero starts smaller than what gets in the way and
// ends bigger than it.
const (
	growHeroSize   = 54.0
	growGoodieSize = 34.0
	growHazardSize = 92.0
	growGoodiePool = 6
	growHazardPool = 2
	growRate       = 0.75
	// growRespawnY is where something eaten comes back: high above the
	// screen, so waiting at the top is no better than swimming about.
	growRespawnY = -420.0
	// growShrink is what the hazards become once the hero has outgrown
	// them: the same thing, plainly smaller than the hero.
	growShrink = 0.72
	// growBigPoints is what eating one of them is worth.
	growBigPoints = 3
)

// growLanes is where food comes down: left and right in turns, never where
// the hero begins, so somebody has to go and get it.
var growLanes = [...]float64{118, 338, 48, 272, 96, 312}

// growHazards is where trouble comes down: one straight at where the hero
// begins, one down the side.
var growHazards = [growHazardPool]float64{worldW / 2, 290}

// growSizes is the hero's size after a third and two thirds of the goal.
var growSizes = [2]float64{1.45, 1.95}

// growAt is how many have been eaten when the hero reaches each size.
func growAt(goal int) [2]int {
	return [2]int{(goal + 2) / 3, (2*goal + 2) / 3}
}

// compileGrow is the eat-and-grow genre: the hero follows the finger
// anywhere on the screen, eats what is smaller and stays clear of what is
// bigger, until it has grown enough to eat that too.
func compileGrow(c *compiler) genrePlay {
	n := c.n
	hero := c.sprite(n.Hero, "hero-art", "hero")
	filter := []int{groupGoodie}
	if len(n.Hazards) > 0 {
		filter = append(filter, groupHazard)
	}
	c.entities = append(c.entities, gameir.Entity{
		ID: "hero", Kind: "player", AssetID: hero, Position: []float64{worldW / 2, 560}, Size: []float64{growHeroSize, growHeroSize}, ZIndex: 2,
		Components: []string{"movement", "collider", "score", "physics_body"},
		Physics: &gameir.Physics{
			// Velocity-driven, so the hero swims to the finger and cannot
			// skip over anything on the way.
			Body: "kinematic_velocity", Shape: "ball", ActiveEvents: boolp(true),
			CollisionGroups: &gameir.CollisionGroups{Memberships: []int{groupHero}, Filter: filter},
		},
		Tweens: breathe(),
	})

	goodieArt := make([]string, len(n.Goodies))
	for k, g := range n.Goodies {
		goodieArt[k] = c.sprite(g, fmt.Sprintf("goodie%d-art", k+1), "goodie")
	}
	v := n.speeds[0]
	for i := 0; i < growGoodiePool; i++ {
		k := i % len(n.Goodies)
		id := fmt.Sprintf("goodie-%d", i+1)
		x := growLanes[i%len(growLanes)]
		c.entities = append(c.entities, gameir.Entity{
			ID: id, Kind: "pickup", AssetID: goodieArt[k],
			Position: []float64{x, 380 - float64(i)*150},
			Size:     []float64{growGoodieSize, growGoodieSize}, Components: []string{"collider", "collectible", "physics_body"},
			Physics: sensorBody(v, groupGoodie), Properties: map[string]any{"recycle": true, "sway": 34}, Tweens: bob(i),
		})
		c.rules = append(c.rules, gameir.Rule{
			ID: "eat-" + id, When: gameir.Condition{Event: "collected", Source: "hero", Target: id},
			Actions: append(c.catchFX(id),
				gameir.Action{Type: "add_score", Target: "hero", Value: n.Goodies[k].Points},
				gameir.Action{Type: "add_variable", Variable: progressVar, Value: 1},
				gameir.Action{Type: "teleport_entity", Target: id, Value: []any{x, growRespawnY}},
				gameir.Action{Type: "set_velocity", Target: id, Value: []any{0, v}},
			),
		})
	}

	at := growAt(n.Goal)
	first := []gameir.Action{
		{Type: "scale_entity", Target: "hero", Value: growSizes[0]},
		{Type: "emit_particles", Target: "hero", Value: 18},
		{Type: "play_sound", AssetID: c.sound(sfxChime)},
	}
	bigger := []gameir.Action{
		{Type: "scale_entity", Target: "hero", Value: growSizes[1]},
		{Type: "emit_particles", Target: "hero", Value: 26},
		{Type: "camera_shake", Value: 5},
		{Type: "play_sound", AssetID: c.sound(sfxChime)},
	}
	if len(n.Hazards) > 0 {
		hv, top := n.speeds[1], -160.0
		if n.Risk == "low" {
			hv, top = hv*lowRiskSpeed, -420
		}
		hazardArt := make([]string, len(n.Hazards))
		for k, h := range n.Hazards {
			hazardArt[k] = c.sprite(h, fmt.Sprintf("hazard%d-art", k+1), "hazard")
		}
		for i := 0; i < growHazardPool; i++ {
			id, x := fmt.Sprintf("hazard-%d", i+1), growHazards[i]
			c.entities = append(c.entities, gameir.Entity{
				ID: id, Kind: "obstacle", AssetID: hazardArt[i%len(n.Hazards)], Position: []float64{x, top - float64(i)*430},
				Size: []float64{growHazardSize, growHazardSize}, ZIndex: 1, Components: []string{"collider", "physics_body"},
				Physics: sensorBody(hv, groupHazard), Properties: map[string]any{"recycle": true, "sway": 24}, Tweens: bob(i + 1),
			})
			met := gameir.Condition{Event: "collision", Source: "hero", Target: id}
			c.rules = append(c.rules,
				// The bite comes after the bump, so the one that makes the
				// hero big enough is never both.
				gameir.Rule{ID: "hit-" + id, When: met,
					Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "lt", Value: at[1]}},
					Actions: append(c.hitFX(id),
						gameir.Action{Type: "change_health", Value: -1},
						gameir.Action{Type: "teleport_entity", Target: id, Value: []any{x, growRespawnY}},
						gameir.Action{Type: "set_velocity", Target: id, Value: []any{0, hv}},
					)},
				gameir.Rule{ID: "eat-" + id, When: met,
					Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "gte", Value: at[1]}},
					Actions: append(c.catchFX(id),
						gameir.Action{Type: "add_score", Target: "hero", Value: growBigPoints},
						gameir.Action{Type: "add_variable", Variable: progressVar, Value: 1},
						gameir.Action{Type: "teleport_entity", Target: id, Value: []any{x, growRespawnY}},
						gameir.Action{Type: "set_velocity", Target: id, Value: []any{0, hv}},
					)},
			)
			bigger = append(bigger, gameir.Action{Type: "scale_entity", Target: id, Value: growShrink})
		}
		// Two at a time are enough to mind; a third kind comes with the first
		// growth.
		for k := growHazardPool; k < len(n.Hazards); k++ {
			first = append(first, gameir.Action{Type: "set_asset", Target: fmt.Sprintf("hazard-%d", k-growHazardPool+1), AssetID: hazardArt[k]})
		}
		bigger = append(bigger, gameir.Action{Type: "show_text",
			Value: clip(fmt.Sprintf("Big enough to eat the %s now!", plural(n.Hazards[0].Name)), MaxStoryLine)})
	}
	c.bonus(bonusSize, groupGoodie, func(id string) gameir.Condition {
		return gameir.Condition{Event: "collected", Source: "hero", Target: id}
	})

	exp := c.baseExperience("catcher", "drag_free", growRate)
	exp.Controls.MovementAxes = "xy"
	c.collectGoal(exp, fmt.Sprintf("Eat %d %s", n.Goal, goodieNames(n.Goodies)))
	exp.Pacing.TargetSessionSec = catchSession(n.Goal, v, growRate, growGoodiePool)
	grown := func(i int, actions []gameir.Action) {
		c.rules = append(c.rules, gameir.Rule{
			ID: fmt.Sprintf("grow-%d", i+1), When: gameir.Condition{Event: "variable_changed"},
			Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "eq", Value: at[i]}}, Actions: actions,
		})
	}
	grown(0, first)
	grown(1, bigger)

	exp.HUD = gameir.ExpHUD{Left: "objective_progress", Right: "score"}
	hint := fmt.Sprintf("Drag anywhere to eat %s and grow", plural(n.Goodies[0].Name))
	if n.Lives > 0 {
		exp.HUD.Right = "health"
		hint = fmt.Sprintf("Eat %s to grow. Keep clear of each %s until you're bigger", plural(n.Goodies[0].Name), n.Hazards[0].Name)
	}
	c.failure(exp)
	c.hint(exp, hint)
	c.exp = exp
	return genrePlay{hero: hero, goodieArt: goodieArt, bindings: []bindingSpec{{"move", "drag"}, {"move", "tap"}}}
}

// GrownSize is how big the hero of a grow game ends up, in pixels.
func GrownSize() float64 { return math.Round(growHeroSize * growSizes[1]) }
