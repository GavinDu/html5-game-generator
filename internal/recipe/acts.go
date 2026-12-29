package recipe

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"doodlequest/internal/gameir"
)

// Acts are a game's level design: what comes down, row by row, drawn the
// way it will look on the screen. Without them a genre sends the same few
// things down over and over; with them somebody (a model or a person) has
// decided where the safe way is, what is worth a risk and when it gets
// faster.
//
//	{"speed": "steady", "rows": ["..o..", ".o...", "o..x.", ".x..O", "...o."]}
//
// A row is as wide as the genre has columns. "o" is something to get, "O" a
// big one that counts three times, "x" trouble, "." nothing.
//
// The level is as long as it is drawn. Each act fills the goal by the share
// it holds of all there is to get, so a player who gets most of an act has
// seen it about once when the next begins; what they missed comes round
// again. GoalFor is the goal that fits.
//
// In the IR an act is a belt: every thing in it falls at one speed, and one
// that is caught or missed moves up by the length of the belt, so the
// drawing stays exactly as drawn however well it is played. It needs nothing
// of the runtime that a game without acts does not use.
type Act struct {
	// Speed is one of ActSpeeds; empty is steady.
	Speed string   `json:"speed,omitempty"`
	Rows  []string `json:"rows"`
}

// ActSpeeds are how fast an act runs, against the game's own pace.
var ActSpeeds = []string{"gentle", "steady", "quick", "rush"}

var actSpeed = map[string]float64{"gentle": 0.8, "": 1, "steady": 1, "quick": 1.2, "rush": 1.4}

// Limits of acts. MaxActThings keeps a game's rules well inside what Game
// IR allows.
const (
	MinActs      = 2
	MaxActs      = 4
	MinActRows   = 5
	MaxActRows   = 10
	MaxActThings = 44
	// MaxActGoal is the most a goal can be with acts, whose big ones count
	// three times.
	MaxActGoal = 70
	// BigCounts is how many catches a big one is.
	BigCounts = 3
	bigScale  = 1.5
	// actGoalShare is how much of what is drawn it takes to win.
	actGoalShare = 0.85
	// quietRows is how many rows at the start hold no trouble yet.
	quietRows = 2
	// actRate is the share of what comes down that the test players get: with
	// a drawn level nothing falls where nobody could be.
	actRate = 1.0

	// minActSecs is the shortest round acts may add up to.
	minActSecs = 12

	actVar     = "act"
	actParkY   = -50000.0
	actFloorY  = worldH + 110
	actFloorH  = 120.0
	actFloorID = "floor"
)

// ActColumns is how wide a row of the genre is, 0 when it has no acts.
func ActColumns(genre string) int {
	switch genre {
	case "", DefaultGenre:
		return 5
	case "tap":
		return 4
	case GenreRunner:
		return 3
	}
	return 0
}

// actSpacing is how far apart rows are: about a second and a quarter at the
// genre's normal pace, which is time to see a row and move for it.
// A finger is quicker than a hero, so in a tap game rows come closer
// together.
var actSpacing = map[string]float64{DefaultGenre: 190, "tap": 150, GenreRunner: 230}

// actStartY is where the first row is when play starts: low enough to have
// something to do at once. A finger takes whatever it sees, so a tap game
// begins with less.
var actStartY = map[string]float64{DefaultGenre: 340, "tap": 130, GenreRunner: 340}

// actCounts is how much each act adds to the goal when all of it is got.
func actCounts(acts []Act) (each []int, total int) {
	for _, a := range acts {
		n := 0
		for _, row := range a.Rows {
			n += strings.Count(row, "o") + BigCounts*strings.Count(row, "O")
		}
		each = append(each, n)
		total += n
	}
	return each, total
}

// ActSeconds is how long it takes for everything in the acts to come down
// once at a pace.
func ActSeconds(genreID, pace string, acts []Act) float64 {
	genre, ok := LookupGenre(genreID)
	if !ok {
		return 0
	}
	return genre.actSeconds(pace, acts)
}

func (genre Genre) actSeconds(pace string, acts []Act) float64 {
	if pace == "" {
		pace = "normal"
	}
	secs := 0.0
	for _, a := range acts {
		if v := math.Round(genre.speeds[pace][0] * actSpeed[a.Speed]); v > 0 {
			secs += float64(len(a.Rows)) * actSpacing[genre.ID] / v
		}
	}
	return secs
}

// ActRowsFor is about how many rows make a round of the given length.
func ActRowsFor(genreID, pace string, seconds int) int {
	one := ActSeconds(genreID, pace, []Act{{Speed: "steady", Rows: []string{""}}})
	if one <= 0 {
		return 0
	}
	return clampInt(int(math.Round(float64(seconds)/one)), MinActs*MinActRows, MaxActs*MaxActRows)
}

// GoalFor is the goal that fits the acts: most of what is drawn. A survive
// game's goal is the given time itself.
func GoalFor(r *Recipe, seconds int) int {
	if ActColumns(r.Genre) == 0 || len(r.Acts) == 0 {
		return r.Goal
	}
	if r.Mechanic() == "survive" {
		return clampInt(seconds, MinSurvive, MaxSurvive)
	}
	_, total := actCounts(r.Acts)
	return clampInt(int(math.Round(actGoalShare*float64(total))), MinCatchGoal, MaxActGoal)
}

// actReach is how many columns a player crosses from one row to the next.
func actReach(genre string) int {
	if genre == GenreRunner {
		return 1
	}
	return 2
}

// checkActs reports what is wrong with the drawing, worded for whoever drew
// it. Most of it is fairness: there is always a way through, nothing hurts
// before the player has moved, and the goal can be reached in every act.
func (r *Recipe) checkActs(genre Genre, add func(string, ...any)) {
	if len(r.Acts) == 0 {
		return
	}
	cols := ActColumns(genre.ID)
	if cols == 0 {
		add("the %s genre has no acts; leave acts out", genre.ID)
		return
	}
	if len(r.Acts) < MinActs || len(r.Acts) > MaxActs {
		add("give %d to %d acts", MinActs, MaxActs)
		return
	}
	// Where trouble is all there is, one row is quiet: two would be an empty
	// screen.
	quiet := quietRows
	if len(r.Goodies) == 0 {
		quiet = 1
	}
	things := 0
	shape := true
	for i, a := range r.Acts {
		if _, ok := actSpeed[a.Speed]; !ok {
			add("acts[%d].speed must be one of %s", i, strings.Join(ActSpeeds, ", "))
		}
		if len(a.Rows) < MinActRows || len(a.Rows) > MaxActRows {
			add("acts[%d] needs %d to %d rows", i, MinActRows, MaxActRows)
		}
		get, empty, longest := 0, 0, 0
		for j, row := range a.Rows {
			if len(row) != cols || strings.Trim(row, "oOx.") != "" {
				add("acts[%d].rows[%d] %q must be %d characters, each o, O, x or .", i, j, clip(row, 20), cols)
				shape = false
				continue
			}
			o, big, x := strings.Count(row, "o"), strings.Count(row, "O"), strings.Count(row, "x")
			things += o + big + x
			get += o + big*BigCounts
			if o+big+x == 0 {
				empty++
				longest = max(longest, empty)
			} else {
				empty = 0
			}
			if o+big > 0 && len(r.Goodies) == 0 {
				add("acts[%d].rows[%d] has something to get, but the game has no goodies", i, j)
			}
			if x > 0 && len(r.Hazards) == 0 {
				add("acts[%d].rows[%d] has trouble (x), but the game has no hazards", i, j)
			}
			if x > 2 || o+big > 2 {
				add("acts[%d].rows[%d] is too full: at most 2 to get and 2 x in a row", i, j)
			}
			if i == 0 && j < quiet && x > 0 {
				add("acts[0].rows[%d] must not have an x: the first %d row(s) let the player find the controls", j, quiet)
			}
		}
		if len(r.Goodies) > 0 && get < 3 {
			add("acts[%d] needs at least 3 things to get", i)
		}
		if longest > 1 {
			add("acts[%d] has %d empty rows in a row; leave at most one", i, longest)
		}
	}
	if things > MaxActThings {
		add("the acts hold %d things; draw at most %d in all", things, MaxActThings)
	}
	if actSpeed[r.Acts[len(r.Acts)-1].Speed] <= actSpeed[r.Acts[0].Speed] {
		add("the last act must be faster than the first")
	}
	if _, total := actCounts(r.Acts); shape && len(r.Goodies) > 0 && contains(append([]string{""}, Paces...), r.Pace) {
		goal := r.Goal
		if goal == 0 {
			goal = 10
		}
		secs := genre.actSeconds(r.Pace, r.Acts) * float64(max(clampInt(goal, MinCatchGoal, MaxActGoal), len(r.Story))) / float64(max(total, 1))
		if secs < minActSecs {
			add("the acts would be over in about %.0f seconds; draw more rows, or a goal that takes more of them, so a round lasts at least %d", secs, minActSecs)
		}
	}
	if !shape || genre.ID == "tap" {
		return // a tapping finger has no way to walk
	}
	for i, a := range r.Acts {
		if len(a.Rows) > 0 && !hasWay(a.Rows, cols, actReach(genre.ID)) {
			add("acts[%d] has no safe way through its x: the player can move %d column(s) from one row to the next", i, actReach(genre.ID))
		}
	}
}

// hasWay reports whether a player who moves at most reach columns between
// rows can pass the rows for ever without meeting trouble.
func hasWay(rows []string, cols, reach int) bool {
	free := func(row string, c int) bool { return row[c] != 'x' }
	at := make([]bool, cols)
	for c := range at {
		at[c] = free(rows[0], c)
	}
	// As many rounds as there are columns settle where one can still be.
	for round := 0; round <= cols; round++ {
		for j := 1; j <= len(rows); j++ {
			row, next := rows[j%len(rows)], make([]bool, cols)
			for c := range next {
				for from := max(0, c-reach); from <= min(cols-1, c+reach); from++ {
					next[c] = next[c] || at[from] && free(row, c)
				}
			}
			at = next
		}
	}
	return slices.Contains(at, true)
}

// actStart is how full the goal is when act k begins.
func (n normalized) actStart(k int) int {
	each, total := actCounts(n.Acts)
	if total == 0 {
		return n.Goal * k / len(n.Acts)
	}
	sum := 0
	for _, c := range each[:k] {
		sum += c
	}
	return n.Goal * sum / total
}

// belt is how a genre puts a thing of an act into its world.
type belt struct {
	xs []float64
	v  float64 // the genre's own speed at this pace
	// goodie and hazard complete the entity: its size and components.
	goodieSize, hazardSize float64
	goodieComponents       []string
	// got and hurt are the event of getting a thing, and of meeting trouble.
	got, hurt func(id string) gameir.Condition
}

// acts adds the belts and returns the art of the goodies and how long the
// game is expected to take.
func (c *compiler) acts(b belt) (goodieArt []string, session int) {
	n := c.n
	spacing := actSpacing[n.genre.ID]
	goodieArt = make([]string, len(n.Goodies))
	for k, g := range n.Goodies {
		goodieArt[k] = c.sprite(g, fmt.Sprintf("goodie%d-art", k+1), "goodie")
	}
	hazardArt := make([]string, len(n.Hazards))
	for k, h := range n.Hazards {
		hazardArt[k] = c.sprite(h, fmt.Sprintf("hazard%d-art", k+1), "hazard")
	}
	// What gets past the player meets the floor below the screen, and goes
	// round from there.
	c.entities = append(c.entities, gameir.Entity{
		ID: actFloorID, Kind: "decoration", Position: []float64{worldW / 2, actFloorY + actFloorH/2}, Size: []float64{worldW * 2, actFloorH},
		Components: []string{"collider", "physics_body"},
		Physics: &gameir.Physics{
			Body: "fixed", Shape: "cuboid", Sensor: true, ActiveEvents: boolp(true),
			CollisionGroups: &gameir.CollisionGroups{Memberships: []int{groupHero}, Filter: []int{groupGoodie, groupHazard}},
		},
		Render: &gameir.Render{Visible: boolp(false), Shape: &gameir.Shape{Type: "rounded_rect", Fill: "#ffffff"}},
	})

	ids := make([][]string, len(n.Acts))
	enter := make([][]gameir.Action, len(n.Acts))
	goodies, hazards := 0, 0
	for k, act := range n.Acts {
		v := math.Round(b.v * actSpeed[act.Speed])
		loop := spacing * float64(len(act.Rows))
		// The belt before it fills the screen and more; this one starts
		// where that one ends, so the rows never run into each other.
		top := actStartY[n.genre.ID]
		if k > 0 {
			top = actFloorY - spacing*float64(len(n.Acts[k-1].Rows)) - spacing
		}
		for j, row := range act.Rows {
			for col, what := range row {
				if what == '.' {
					continue
				}
				x, y := b.xs[col], top-float64(j)*spacing
				e := gameir.Entity{Position: []float64{x, y}, Properties: map[string]any{"act": k + 1, "loop": loop, "speed": v}}
				if n.genre.ID != "tap" {
					e.Render = look(thingLook)
				}
				var got []gameir.Action
				var when gameir.Condition
				times := 0
				if what == 'x' {
					hazards++
					e.ID, e.Kind = fmt.Sprintf("hazard-%d", hazards), "obstacle"
					e.AssetID = hazardArt[(hazards-1)%len(hazardArt)]
					e.Size, e.Components = []float64{b.hazardSize, b.hazardSize}, []string{"collider", "physics_body"}
					e.Physics = sensorBody(v, groupHazard)
					got = append(c.hitFX(e.ID), gameir.Action{Type: "change_health", Value: -1})
					when = b.hurt(e.ID)
				} else {
					kind := goodies % len(n.Goodies)
					goodies++
					e.ID, e.Kind, e.AssetID = fmt.Sprintf("goodie-%d", goodies), "pickup", goodieArt[kind]
					size := b.goodieSize
					times = 1
					if what == 'O' {
						// The same thing on a golden halo, so its size reads as
						// what it is worth.
						size, times = size*bigScale, BigCounts
						e.AssetID, e.Properties["prize"] = c.prize(goodieArt[kind], n.Goodies[kind].Name), true
						e.ZIndex = 1
					}
					e.Size, e.Components = []float64{size, size}, b.goodieComponents
					e.Physics = sensorBody(v, groupGoodie)
					got = append(c.catchFX(e.ID), gameir.Action{Type: "add_score", Target: "hero", Value: n.Goodies[kind].Points * times})
					when = b.got(e.ID)
				}
				e.Tweens = bob(goodies + hazards)
				again := gameir.Action{Type: "move_entity", Target: e.ID, Value: []any{0, -loop}}
				away := gameir.Action{Type: "teleport_entity", Target: e.ID, Value: []any{x, actParkY}}
				if k > 0 {
					e.Physics.InitialVelocity = []float64{0, 0}
					e.Position = []float64{x, actParkY}
					enter[k] = append(enter[k],
						gameir.Action{Type: "teleport_entity", Target: e.ID, Value: []any{x, y}},
						gameir.Action{Type: "set_velocity", Target: e.ID, Value: []any{0, v}})
				}
				ids[k] = append(ids[k], e.ID)
				c.entities = append(c.entities, e)

				count := []gameir.Action{}
				if what != 'x' && n.mechanic != "survive" {
					// One at a time, so no story line or rainbow band in
					// between is jumped over.
					for t := 0; t < times; t++ {
						count = append(count, gameir.Action{Type: "add_variable", Variable: progressVar, Value: 1})
					}
				}
				during := func(op string) []gameir.Predicate {
					return []gameir.Predicate{{Variable: actVar, Operator: op, Value: k}}
				}
				join := func(lists ...[]gameir.Action) []gameir.Action {
					var out []gameir.Action
					for _, l := range lists {
						out = append(out, l...)
					}
					return out
				}
				// The rule for afterwards is asked first: counting can begin
				// the next act, and then both would hold.
				c.rules = append(c.rules,
					gameir.Rule{ID: "after-" + e.ID, When: when, Conditions: during("neq"), Actions: join(got, []gameir.Action{away}, count)},
					gameir.Rule{ID: "get-" + e.ID, When: when, Conditions: during("eq"), Actions: join(got, []gameir.Action{again}, count)},
					// Physics names the two that met in either order.
					gameir.Rule{ID: "round-" + e.ID, When: gameir.Condition{Event: "contact_started", Source: actFloorID, Target: e.ID}, Conditions: during("eq"), Actions: []gameir.Action{again}},
					gameir.Rule{ID: "round-" + e.ID + "-too", When: gameir.Condition{Event: "contact_started", Source: e.ID, Target: actFloorID}, Conditions: during("eq"), Actions: []gameir.Action{again}},
				)
			}
		}
	}
	for k := 1; k < len(n.Acts); k++ {
		v := math.Round(b.v * actSpeed[n.Acts[k].Speed])
		actions := enter[k]
		// What is still on its way down keeps step with what follows it.
		for _, id := range ids[k-1] {
			actions = append(actions, gameir.Action{Type: "set_velocity", Target: id, Value: []any{0, v}})
		}
		actions = append(actions, gameir.Action{Type: "set_variable", Variable: actVar, Value: k})
		when := gameir.Condition{Event: "variable_changed"}
		conditions := []gameir.Predicate{{Variable: actVar, Operator: "eq", Value: k - 1}}
		if n.mechanic == "survive" {
			at := math.Round(float64(n.Goal*k) / float64(len(n.Acts)))
			when = gameir.Condition{Event: "timer_elapsed", Value: &at}
		} else {
			conditions = append(conditions, gameir.Predicate{Variable: progressVar, Operator: "gte", Value: n.actStart(k)})
		}
		for part := 0; len(actions) > 0; part++ {
			m := min(len(actions), 16)
			c.rules = append(c.rules, gameir.Rule{ID: fmt.Sprintf("act-%d-%d", k+1, part+1), When: when, Conditions: conditions, Actions: actions[:m:m]})
			actions = actions[m:]
		}
	}
	if n.mechanic == "survive" {
		return goodieArt, n.Goal
	}
	_, total := actCounts(n.Acts)
	return goodieArt, clampInt(int(math.Round(n.genre.actSeconds(n.Pace, n.Acts)*float64(n.Goal)/float64(total)/actRate)), 10, 1200)
}

// actRamp is the pacing the acts really have.
func (n normalized) actRamp() []gameir.ExpRampStep {
	out := make([]gameir.ExpRampStep, len(n.Acts))
	for k, a := range n.Acts {
		out[k] = gameir.ExpRampStep{At: float64(n.actStart(k)) / float64(n.Goal), SpeedMul: actSpeed[a.Speed]}
	}
	return out
}

func cloneActs(acts []Act) []Act {
	if acts == nil {
		return nil
	}
	out := make([]Act, len(acts))
	for i, a := range acts {
		out[i] = Act{Speed: a.Speed, Rows: append([]string(nil), a.Rows...)}
	}
	return out
}

// MendActs repairs small slips in a drawing without changing its idea: a row
// too long or too full, trouble before the player has moved, a hole of empty
// rows, more things than a game holds, a last act that is not faster, a way
// through that is closed. Models draw well and count badly; mending costs
// nothing where asking again costs a minute. What it cannot mend is left for
// Check to report.
func (r *Recipe) MendActs() {
	genre, ok := LookupGenre(r.Genre)
	cols := ActColumns(genre.ID)
	if !ok || cols == 0 || len(r.Acts) == 0 {
		return
	}
	if len(r.Acts) > MaxActs {
		r.Acts = r.Acts[:MaxActs]
	}
	quiet := quietRows
	if len(r.Goodies) == 0 {
		quiet = 1
	}
	things := 0
	for k := range r.Acts {
		a := &r.Acts[k]
		a.Speed = strings.ToLower(strings.TrimSpace(a.Speed))
		if _, ok := actSpeed[a.Speed]; !ok {
			a.Speed = ActSpeeds[min(k, len(ActSpeeds)-1)]
		}
		if len(a.Rows) > MaxActRows {
			a.Rows = a.Rows[:MaxActRows]
		}
		var rows []string
		for j, was := range a.Rows {
			row := []byte(strings.NewReplacer(" ", "", "0", "O", "X", "x", "-", ".", "_", ".").Replace(was))
			// One place too many or too few is a slip; more is another idea
			// of how wide the level is.
			if len(row) == cols+1 && row[cols] == '.' {
				row = row[:cols]
			} else if len(row) == cols-1 {
				row = append(row, '.')
			}
			get, bad := 0, 0
			for c, what := range row {
				switch what {
				case 'o', 'O':
					if get++; get > 2 || len(r.Goodies) == 0 {
						row[c] = '.'
					}
				case 'x':
					if bad++; bad > 2 || len(r.Hazards) == 0 || k == 0 && j < quiet {
						row[c] = '.'
					}
				}
			}
			line := string(row)
			if last := len(rows) - 1; last >= 0 && strings.Trim(line+rows[last], ".") == "" && len(a.Rows)-(j-len(rows)) > MinActRows {
				continue // one empty row is enough
			}
			rows = append(rows, line)
		}
		a.Rows = rows
		for _, row := range rows {
			things += len(row) - strings.Count(row, ".")
		}
	}
	if last := &r.Acts[len(r.Acts)-1]; actSpeed[last.Speed] <= actSpeed[r.Acts[0].Speed] {
		if r.Acts[0].Speed == "rush" {
			r.Acts[0].Speed = "steady"
		}
		at := slices.Index(ActSpeeds, r.Acts[0].Speed)
		last.Speed = ActSpeeds[min(max(at, 0)+1, len(ActSpeeds)-1)]
	}
	// Too many things: the fullest rows give one up first, the last of the
	// good things that they have two of, or trouble.
	for things > MaxActThings {
		k, j, most := 0, -1, 1
		for i := range r.Acts {
			for l, row := range r.Acts[i].Rows {
				if n := len(row) - strings.Count(row, "."); n > most {
					k, j, most = i, l, n
				}
			}
		}
		if j < 0 {
			break // one a row and still too many: Check says so
		}
		row := r.Acts[k].Rows[j]
		at := strings.LastIndexByte(row, 'x')
		if strings.Count(row, "o")+strings.Count(row, "O") > 1 && strings.Count(row, "x") < 2 {
			at = strings.LastIndexByte(row, 'o')
		}
		if at < 0 {
			at = strings.LastIndexAny(row, "oO")
		}
		r.Acts[k].Rows[j] = row[:at] + "." + row[at+1:]
		things--
	}
	if genre.ID == "tap" {
		return
	}
	for k := range r.Acts {
		a := &r.Acts[k]
		even := true
		for _, row := range a.Rows {
			even = even && len(row) == cols
		}
		// Open the way by taking out trouble, from the last row up.
		for j := len(a.Rows) - 1; even && j >= 0 && !hasWay(a.Rows, cols, actReach(genre.ID)); j-- {
			a.Rows[j] = strings.Replace(a.Rows[j], "x", ".", 1)
		}
	}
}
