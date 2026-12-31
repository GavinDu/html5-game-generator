package recipe

import (
	"fmt"
	"math"

	"doodlequest/internal/gameir"
)

// Sort genre layout: a thing comes down the middle toward a line, and along
// the bottom is a basket for each kind.
const (
	sortItemSize = 76.0
	// sortDropY is just in sight, so there is no wait for the next thing.
	sortDropY    = 10.0
	sortLineY    = 640.0
	sortHeroSize = 72.0
	sortBinY     = 744.0
	// sortRow is how many baskets stand side by side; more are in two rows.
	sortRow = 6
	// Where two rows are.
	sortBinsTop, sortBinsLow = 698.0, 790.0
	// sortParkY is where the kinds that are not next wait, far enough above
	// the screen that none drifts into it during a round.
	sortParkY = -50000.0
	servedVar = "served"
	nextVar   = "next"
	// sortTapSec is how long a player takes to choose a basket.
	sortTapSec = 1.6
)

// sortOrder is which kind comes n-th. It is fixed, so a replay is the same
// round, and mixed: every kind comes about as often, never three times in
// a row.
func sortOrder(goal, kinds int) []int {
	out := make([]int, goal)
	seed := uint32(17)
	left := make([]int, 0, 2*kinds)
	for i := range out {
		if len(left) == 0 {
			for k := 0; k < kinds; k++ {
				left = append(left, k, k)
			}
		}
		seed = seed*1103515245 + 12345
		at := int(seed>>16) % len(left)
		for try := 0; try < len(left); try++ {
			if k := left[at]; i < 2 || k != out[i-1] || k != out[i-2] {
				break
			}
			at = (at + 1) % len(left)
		}
		out[i] = left[at]
		left = append(left[:at], left[at+1:]...)
	}
	return out
}

// compileSort is the sort genre: tap the basket each thing belongs in
// before it crosses the line. Trouble has a basket of its own, and the hero
// dashes to every basket that is tapped. A wrong basket costs a life; so
// does being too slow when hazards press hard.
func compileSort(c *compiler) genrePlay {
	n := c.n
	hero := c.sprite(n.Hero, "hero-art", "hero")
	type kind struct {
		actor Actor
		art   string
	}
	var kinds []kind
	var goodieArt []string
	add := func(a Actor, fallback, role string) {
		art := c.sprite(a, fallback, role)
		if role == "goodie" {
			goodieArt = append(goodieArt, art)
		}
		kinds = append(kinds, kind{a, art})
	}
	for k, g := range n.Goodies {
		add(g, fmt.Sprintf("goodie%d-art", k+1), "goodie")
	}
	for k, h := range n.Hazards {
		add(h, fmt.Sprintf("hazard%d-art", k+1), "hazard")
	}
	if len(kinds) == 1 {
		// One kind is nothing to sort.
		add(Actor{Name: "heart", Points: 1}, "goodie2-art", "goodie")
	}

	line := 0.45
	c.entities = append(c.entities, gameir.Entity{
		ID: "hero", Kind: "player", AssetID: hero, Position: []float64{worldW / 2, sortLineY - sortHeroSize/2 - 6}, Size: []float64{sortHeroSize, sortHeroSize},
		Components: []string{"movement", "collider", "score", "physics_body"},
		Physics: &gameir.Physics{
			Body: "kinematic_velocity", Shape: "ball",
			CollisionGroups: &gameir.CollisionGroups{Memberships: []int{groupBonus}, Filter: []int{}},
		},
		Tweens: breathe(),
	}, gameir.Entity{
		ID: "line", Kind: "decoration", Position: []float64{worldW / 2, sortLineY}, Size: []float64{worldW - 24, 6}, Components: []string{"collider", "physics_body"},
		Physics: &gameir.Physics{
			Body: "fixed", Shape: "cuboid", Sensor: true, ActiveEvents: boolp(true),
			CollisionGroups: &gameir.CollisionGroups{Memberships: []int{groupHero}, Filter: []int{groupGoodie}},
		},
		Render: &gameir.Render{Alpha: &line, Shape: &gameir.Shape{Type: "rounded_rect", Fill: "#ffffff", CornerRadius: f64(3)}},
	})

	order := sortOrder(n.Goal, len(kinds))
	v := n.speeds[0]
	item := func(k int) string { return fmt.Sprintf("item-%d", k+1) }
	bin := func(k int) string { return fmt.Sprintf("bin-%d", k+1) }
	send := func(k int) []gameir.Action {
		return []gameir.Action{
			{Type: "teleport_entity", Target: item(k), Value: []any{worldW / 2, sortDropY}},
			{Type: "set_velocity", Target: item(k), Value: []any{0, v}},
		}
	}
	row := len(kinds)
	if row > sortRow {
		row = (row + 1) / 2
	}
	width := worldW / float64(row)
	size := math.Min(104, width-10)
	if row < len(kinds) {
		size = 84
	}
	for k, it := range kinds {
		drop, speed := sortParkY-float64(k)*400, 0.0
		if k == order[0] {
			drop, speed = sortDropY, v
		}
		c.entities = append(c.entities, gameir.Entity{
			ID: item(k), Kind: "obstacle", AssetID: it.art, Position: []float64{worldW / 2, drop},
			Size: []float64{sortItemSize, sortItemSize}, ZIndex: 1, Components: []string{"collider", "physics_body"},
			Physics: sensorBody(speed, groupGoodie), Tweens: bob(k),
		})
		x, y := math.Round(width*(float64(k%row)+0.5)), sortBinY
		if row < len(kinds) {
			// A lower row with fewer in it stands in the middle.
			y = []float64{sortBinsTop, sortBinsLow}[k/row]
			x += math.Round(width / 2 * float64((k/row)*(2*row-len(kinds))))
		}
		plate, picture, glass := 0.6, 1.0, 0.12
		c.entities = append(c.entities,
			// A plate behind it, so a basket stands out from any scene.
			gameir.Entity{
				ID: bin(k) + "-plate", Kind: "decoration", Position: []float64{x, y}, Size: []float64{size, size}, Components: []string{},
				Render: &gameir.Render{Alpha: &plate, Shape: &gameir.Shape{Type: "rounded_rect", Fill: "#ffffff", CornerRadius: f64(18)}},
			},
			gameir.Entity{
				ID: bin(k) + "-picture", Kind: "decoration", AssetID: it.art, Position: []float64{x, y},
				Size: []float64{size * 0.66, size * 0.66}, ZIndex: 1, Components: []string{}, Render: &gameir.Render{Alpha: &picture},
			},
			// The basket itself, over its picture, takes the tap.
			gameir.Entity{
				ID: bin(k), Kind: "decoration", Position: []float64{x, y}, Size: []float64{size, size}, ZIndex: 2, Components: []string{},
				Render: &gameir.Render{Alpha: &glass, Shape: &gameir.Shape{
					Type: "rounded_rect", Fill: "#ffffff", Stroke: "#ffffff", StrokeWidth: f64(6), CornerRadius: f64(18)}},
			})
		tap := gameir.Condition{Event: "input", Source: bin(k), Target: bin(k), InputAction: tapAction}
		wrong := []gameir.Action{
			{Type: "play_sound", AssetID: c.sound(sfxBonk)},
			{Type: "camera_shake", Value: 5},
		}
		if n.Lives > 0 {
			wrong = append(wrong, gameir.Action{Type: "change_health", Value: -1})
		}
		points := max(it.actor.Points, 1)
		c.rules = append(c.rules,
			// Wrong is asked first: a right answer changes what is next.
			gameir.Rule{ID: "wrong-" + bin(k), When: tap,
				Conditions: []gameir.Predicate{{Variable: nextVar, Operator: "neq", Value: k}}, Actions: wrong},
			gameir.Rule{ID: "right-" + bin(k), When: tap,
				Conditions: []gameir.Predicate{{Variable: nextVar, Operator: "eq", Value: k}},
				Actions: append(c.catchFX(bin(k)),
					gameir.Action{Type: "add_score", Target: "hero", Value: points},
					gameir.Action{Type: "add_variable", Variable: progressVar, Value: 1},
				)},
		)
		late := []gameir.Action{{Type: "play_sound", AssetID: c.sound(sfxBonk)}}
		if n.Lives > 0 && n.Risk != "low" {
			late = append(late, gameir.Action{Type: "change_health", Value: -1})
		}
		late = append(late, send(k)...)
		// Physics names the two that met in either order, and only once.
		c.rules = append(c.rules,
			gameir.Rule{ID: "late-" + item(k), When: gameir.Condition{Event: "contact_started", Source: "line", Target: item(k)}, Actions: late},
			gameir.Rule{ID: "late-" + item(k) + "-too", When: gameir.Condition{Event: "contact_started", Source: item(k), Target: "line"}, Actions: late},
		)
	}
	// What comes next, once for each one sorted. The first is there already.
	c.rules = append(c.rules, gameir.Rule{
		ID: "first", When: gameir.Condition{Event: "game_start"},
		Actions: []gameir.Action{
			{Type: "set_variable", Variable: servedVar, Value: 1},
			{Type: "set_variable", Variable: nextVar, Value: order[0]},
		},
	})
	for i := 1; i < n.Goal; i++ {
		actions := []gameir.Action{
			{Type: "set_variable", Variable: servedVar, Value: i + 1},
			{Type: "set_variable", Variable: nextVar, Value: order[i]},
		}
		for k := range kinds {
			if k != order[i] {
				actions = append(actions, gameir.Action{Type: "teleport_entity", Target: item(k), Value: []any{worldW / 2, sortParkY}})
			}
		}
		c.rules = append(c.rules, gameir.Rule{
			ID: fmt.Sprintf("next-%d", i+1), When: gameir.Condition{Event: "variable_changed"},
			Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "eq", Value: i}, {Variable: servedVar, Operator: "eq", Value: i}},
			Actions:    append(actions, send(order[i])...),
		})
	}
	c.bonus(tapTargetSize, groupBonus, func(id string) gameir.Condition {
		return gameir.Condition{Event: "input", Source: id, Target: id, InputAction: tapAction}
	})

	exp := c.baseExperience("puzzle", "tap_target", 0)
	c.collectGoal(exp, fmt.Sprintf("Sort %d things", n.Goal))
	exp.Pacing.TargetSessionSec = clampInt(int(math.Round(float64(n.Goal)*sortTapSec)), 10, 1200)
	exp.HUD = gameir.ExpHUD{Left: "objective_progress", Right: "score"}
	if n.Lives > 0 {
		exp.HUD.Right = "health"
	}
	c.failure(exp)
	c.hint(exp, "Tap the basket each thing belongs in")
	c.exp = exp
	return genrePlay{hero: hero, goodieArt: goodieArt, bindings: []bindingSpec{{tapAction, "tap"}}}
}
