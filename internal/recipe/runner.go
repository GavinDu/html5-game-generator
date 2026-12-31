package recipe

import (
	"fmt"

	"doodlequest/internal/gameir"
)

// Runner genre layout. Everything comes down one of three lanes, the ones
// the lane_tap controls move the hero between.
const (
	runHeroY      = 690.0
	runGoodieSize = 48.0
	runHazardSize = 60.0
	runGoodiePool = 3
	// runHazardPool is two, so one lane is always free of trouble. A third
	// kind takes the place of the first half way.
	runHazardPool = 2
	runRate       = 0.5
	runStreaks    = 4
)

var runLanes = [3]float64{worldW / 4, worldW / 2, worldW * 3 / 4}

// compileRunner is the runner genre: the hero runs ahead in one of three
// lanes and a tap on the left or right half of the screen changes lane.
// What was caught, hit or missed comes back in a lane picked by the run's
// own seed, never one that something else is already in.
func compileRunner(c *compiler) genrePlay {
	n := c.n
	hero := c.sprite(n.Hero, "hero-art", "hero")
	filter := []int{groupGoodie}
	if len(n.Hazards) > 0 {
		filter = append(filter, groupHazard)
	}
	line := func(id string, x, w, h, a float64, z int) gameir.Entity {
		alpha := a
		return gameir.Entity{
			ID: id, Kind: "decoration", Position: []float64{x, worldH / 2}, Size: []float64{w, h}, ZIndex: z, Components: []string{},
			Render: &gameir.Render{Alpha: &alpha, Shape: &gameir.Shape{Type: "rounded_rect", Fill: "#ffffff", CornerRadius: f64(w / 2)}},
		}
	}
	// The lanes, and streaks rushing past, so running reads as running.
	c.entities = append(c.entities,
		line("lane-line-1", (runLanes[0]+runLanes[1])/2, 4, worldH, 0.28, -3),
		line("lane-line-2", (runLanes[1]+runLanes[2])/2, 4, worldH, 0.28, -3))
	for i := 0; i < runStreaks; i++ {
		s := line(fmt.Sprintf("streak-%d", i+1), 60+float64(i)*90, 5, 64, 0.22, -3)
		s.Position[1] = float64(90 + i*210)
		s.Behavior = &gameir.Behavior{Type: "fall", Speed: f64(n.speeds[1] * 2.2)}
		c.entities = append(c.entities, s)
	}
	c.entities = append(c.entities, gameir.Entity{
		ID: "hero", Kind: "player", AssetID: hero, Position: []float64{runLanes[1], runHeroY}, Size: []float64{heroSize, heroSize}, Render: look(heroLook),
		Components: []string{"movement", "collider", "score", "physics_body"},
		Physics: &gameir.Physics{
			Body: "kinematic_position", Shape: "ball", ActiveEvents: boolp(true),
			CollisionGroups: &gameir.CollisionGroups{Memberships: []int{groupHero}, Filter: filter},
		},
		Tweens: []gameir.Tween{wobble("offset_y", 0, -9, 170, 0), wobble("rotation", -5, 5, 340, 0)},
	})

	lane := map[string]any{"recycle": true, "laneHazard": true}
	goodieArt := make([]string, len(n.Goodies))
	for k, g := range n.Goodies {
		goodieArt[k] = c.sprite(g, fmt.Sprintf("goodie%d-art", k+1), "goodie")
	}
	v, session := n.speeds[0], 0
	if len(n.Acts) > 0 {
		goodieArt, session = c.acts(belt{
			xs: runLanes[:], v: v, goodieSize: runGoodieSize, hazardSize: runHazardSize,
			goodieComponents: []string{"collider", "collectible", "physics_body"}, got: touched("collected"), hurt: touched("collision"),
		})
	}
	pool := max(runGoodiePool, len(n.Goodies)) // one of every kind at least
	for i := 0; i < pool && len(n.Acts) == 0; i++ {
		k := i % len(n.Goodies)
		id := fmt.Sprintf("goodie-%d", i+1)
		c.entities = append(c.entities, gameir.Entity{
			ID: id, Kind: "pickup", AssetID: goodieArt[k], Position: []float64{runLanes[(i+1)%3], 200 - float64(i)*260},
			Size: []float64{runGoodieSize, runGoodieSize}, Render: look(thingLook), Components: []string{"collider", "collectible", "physics_body"},
			Physics: sensorBody(v, groupGoodie), Properties: lane, Tweens: bob(i),
		})
		c.rules = append(c.rules, gameir.Rule{
			ID: "catch-" + id, When: gameir.Condition{Event: "collected", Source: "hero", Target: id},
			Actions: append(c.catchFX(id),
				gameir.Action{Type: "add_score", Target: "hero", Value: n.Goodies[k].Points},
				gameir.Action{Type: "add_variable", Variable: progressVar, Value: 1},
				gameir.Action{Type: "destroy_entity", Target: id},
			),
		})
	}
	if len(n.Hazards) > 0 && len(n.Acts) == 0 {
		hv, first := n.speeds[1], -300.0
		if n.Risk == "low" {
			hv, first = hv*lowRiskSpeed, -640
		}
		hazardArt := make([]string, len(n.Hazards))
		for k, h := range n.Hazards {
			hazardArt[k] = c.sprite(h, fmt.Sprintf("hazard%d-art", k+1), "hazard")
		}
		for i := 0; i < runHazardPool; i++ {
			id := fmt.Sprintf("hazard-%d", i+1)
			c.entities = append(c.entities, gameir.Entity{
				ID: id, Kind: "obstacle", AssetID: hazardArt[i%len(n.Hazards)], Position: []float64{runLanes[i*2], first - float64(i)*420},
				Size: []float64{runHazardSize, runHazardSize}, Render: look(thingLook), Components: []string{"collider", "physics_body"},
				Physics: sensorBody(hv, groupHazard), Properties: lane, Tweens: bob(i + 1),
			})
			c.rules = append(c.rules, gameir.Rule{
				ID: "hit-" + id, When: gameir.Condition{Event: "collision", Source: "hero", Target: id},
				Actions: append(c.hitFX(id),
					gameir.Action{Type: "change_health", Value: -1},
					gameir.Action{Type: "destroy_entity", Target: id},
				),
			})
		}
		for k := runHazardPool; k < len(n.Hazards); k++ {
			c.at("new-hazard", n.Goal/2, []gameir.Action{{Type: "set_asset", Target: fmt.Sprintf("hazard-%d", k-runHazardPool+1), AssetID: hazardArt[k]}})
		}
	}
	c.bonus(bonusSize, groupGoodie, func(id string) gameir.Condition {
		return gameir.Condition{Event: "collected", Source: "hero", Target: id}
	})

	exp := c.baseExperience("runner", "lane_tap", runRate)
	c.collectGoal(exp, fmt.Sprintf("Grab %d %s", n.Goal, goodieNames(n.Goodies)))
	exp.Pacing.TargetSessionSec = catchSession(n.Goal, v, runRate, pool)
	if session > 0 {
		exp.Pacing.TargetSessionSec = session
	}
	exp.HUD = gameir.ExpHUD{Left: "objective_progress", Right: "score"}
	hint := fmt.Sprintf("Tap left or right to change lanes and grab %s", plural(n.Goodies[0].Name))
	if n.Lives > 0 {
		exp.HUD.Right = "health"
		hint = fmt.Sprintf("Tap left or right to change lanes. Mind the %s!", plural(n.Hazards[0].Name))
	}
	c.failure(exp)
	c.hint(exp, hint)
	c.exp = exp
	return genrePlay{hero: hero, goodieArt: goodieArt, bindings: []bindingSpec{{"move", "tap"}}}
}
