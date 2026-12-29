package recipe

import (
	"math"
	"slices"
)

// A trial plays a drawn level on paper: the same handful of players as the
// play lab (tools/playtest/play-lab.mjs), moving the same way over the same
// falling things, scored by the same yardstick, but in a few milliseconds
// and without a browser, a runtime or Node. It knows nothing of looks and
// story. It is how a server with no play lab still picks a level that needs
// its player instead of the first one the rules draw; internal/recipe's
// tests hold it to what the lab says about the same games.

// Trial is what playing a level on paper showed.
type Trial struct {
	// Score is 0 to 100, as the play lab scores.
	Score float64
	// IdleWins says somebody who never touches the screen wins: a level to
	// throw away, whatever else is good about it.
	IdleWins bool
	// Winnable says a good player gets there.
	Winnable bool
	// Seconds is about how long a typical round takes.
	Seconds float64
}

// trialPlayer is who plays: how old what they react to is and how often they
// decide (in looks, twenty a second), how far off a finger lands, how often
// they do nothing, and how they weigh getting things against trouble.
type trialPlayer struct {
	see, act   int
	aim, lapse float64
	want, fear float64
	seeds      int
}

const (
	trialGood = iota
	trialTypical
	trialBeginner
	trialGreedy
	trialTimid
	trialIdle
)

var trialPlayers = [...]trialPlayer{
	trialGood:     {3, 2, 4, 0, 1, 1.6, 2},
	trialTypical:  {6, 5, 14, 0.05, 1, 1.4, 3},
	trialBeginner: {11, 10, 30, 0.2, 1, 0.7, 3},
	trialGreedy:   {6, 5, 14, 0.05, 1, 0, 2},
	trialTimid:    {6, 5, 14, 0.05, 0, 2, 2},
	trialIdle:     {seeds: 1},
}

const (
	trialStep = 1.0 / 20
	// trialCooldown is how long after a hit nothing else hurts.
	trialCooldown = 1.2
)

// trialThing is one thing of the level: '0' is nothing, else as drawn, or
// '*' for the bonus.
type trialThing struct {
	what       byte
	x, y, w, v float64
	loop       float64
	act        int
	in         bool
}

type trialArrival struct {
	t, x float64
	what byte
}

type trialRun struct {
	won               bool
	progress, seconds float64
	health, lives     int
	hits              int
	gains             []float64
	arrivals          []trialArrival
	quiet             float64
}

// TryLevel plays the recipe's drawn level. A recipe without one scores 0.
func TryLevel(r *Recipe) Trial {
	n := normalize(r)
	if len(n.Acts) == 0 || ActColumns(n.genre.ID) == 0 {
		return Trial{}
	}
	// The cheapest question first: most levels to throw away win themselves.
	idle := n.tryOnce(trialIdle, 0)
	if idle.won {
		return Trial{IdleWins: true, Winnable: true, Score: 30}
	}
	var runs [len(trialPlayers)][]trialRun
	runs[trialIdle] = []trialRun{idle}
	for who, p := range trialPlayers[:trialIdle] {
		for s := 0; s < p.seeds; s++ {
			runs[who] = append(runs[who], n.tryOnce(who, s+1))
		}
	}
	return n.judge(runs[:])
}

// level lays the things out as compiler.acts does.
func (n normalized) trialThings() []trialThing {
	good, bad := goodieSize, hazardSize
	xs := []float64{45, 120, 195, 270, 345}
	switch n.genre.ID {
	case GenreRunner:
		good, bad, xs = runGoodieSize, runHazardSize, runLanes[:]
	case "tap":
		good, bad = tapTargetSize*0.94, tapTargetSize
		xs = make([]float64, ActColumns("tap"))
		for i := range xs {
			xs[i] = laneX(i, len(xs), tapTargetSize)
		}
	}
	spacing := actSpacing[n.genre.ID]
	var out []trialThing
	for k, act := range n.Acts {
		top := actStartY[n.genre.ID]
		if k > 0 {
			top = actFloorY - spacing*float64(len(n.Acts[k-1].Rows)) - spacing
		}
		for j, row := range act.Rows {
			for col := range row {
				if row[col] == '.' {
					continue
				}
				w := good
				switch row[col] {
				case 'x':
					w = bad
				case 'O':
					w = good * bigScale
				}
				out = append(out, trialThing{what: row[col], x: xs[col], y: top - float64(j)*spacing, w: w, act: k,
					v: math.Round(n.speeds[0] * actSpeed[act.Speed]), loop: spacing * float64(len(act.Rows))})
			}
		}
	}
	return out
}

type trialRandom uint64

func (r *trialRandom) float() float64 {
	*r = *r*6364136223846793005 + 1442695040888963407
	return float64(uint64(*r)>>33) / (1 << 31)
}

// tryOnce plays one round as one player.
func (n normalized) tryOnce(who, seed int) trialRun {
	p := trialPlayers[who]
	rng := trialRandom(uint64(seed)*7919 + uint64(who)*104729 + 11)
	for i := 0; i < 3; i++ {
		rng.float()
	}
	things := n.trialThings()
	tap, lanes, survive := n.genre.ID == "tap", n.genre.ID == GenreRunner, n.mechanic == "survive"
	heroAt := heroY
	if lanes {
		heroAt = runHeroY
	}
	run := trialRun{lives: n.Lives, health: n.Lives}
	hero, finger, goal := worldW/2, worldW/2, math.NaN()
	act, count, next, hurtAt := 0, 0, 0, -10.0
	limit := math.Min(150, math.Max(60, 3*n.genre.actSeconds(n.Pace, n.Acts)))
	bonusEvery := 0.0
	switch n.Bonus {
	case "golden":
		bonusEvery = goldenEverySec
	case "heart":
		bonusEvery = heartEverySec
	}
	// What waits for its act stands still, nearly all of it above the screen
	// where nobody sees or meets it. So only what has begun or shows is
	// looked at, with the bonus last.
	level, added := things, make([]bool, len(things))
	things = append(make([]trialThing, 0, len(level)+1), trialThing{what: '*', w: bonusSize, y: bonusParkY, x: n.bonusX(0)})
	begin := func() {
		bonus := things[len(things)-1]
		things = things[:len(things)-1]
		for i, t := range level {
			if added[i] || t.act > act && t.y <= 0 {
				continue
			}
			if added[i] = true; t.act > act {
				t.v = 0
			}
			things = append(things, t)
		}
		things = append(things, bonus)
	}
	begin()
	// Each act is worked out once: when it begins, and how fast it goes.
	starts, speeds := make([]int, len(n.Acts)), make([]float64, len(n.Acts))
	for k, a := range n.Acts {
		starts[k], speeds[k] = n.actStart(k), math.Round(n.speeds[0]*actSpeed[a.Speed])
	}
	drops := 0
	get := func(i int, now float64) {
		t := &things[i]
		switch t.what {
		case 'x':
			if now-hurtAt >= trialCooldown {
				hurtAt = now
				run.health--
				run.hits++
			}
		case '*':
			if n.Bonus == "heart" {
				run.health = min(run.health+1, run.lives)
			} else {
				count++
				run.gains = append(run.gains, now)
			}
			t.y, t.v = bonusParkY, 0
			return
		case 'O':
			count += BigCounts
			run.gains = append(run.gains, now)
		default:
			count++
			run.gains = append(run.gains, now)
		}
		if t.act == act {
			t.y -= t.loop
		} else {
			t.y = actParkY
		}
	}
	ended := false
	for step := 0; !ended; step++ {
		now := float64(step) * trialStep
		if now >= limit {
			break
		}
		// Decide.
		if p.act > 0 && step >= next {
			next = step + p.act
			if tap {
				next = step + p.act*2
				if p.act < 4 {
					next = step + p.act*3
				}
			}
			if rng.float() >= p.lapse {
				off := func() float64 { return (rng.float() + rng.float() - 1) * p.aim }
				back := float64(p.see) * trialStep // what they see is this old
				switch {
				case tap:
					if i := trialPick(things, back, p, &rng); i >= 0 {
						t := things[i]
						dx, dy := off(), off()+0.15*back*t.v
						if math.Abs(dx) <= t.w/2 && math.Abs(dy) <= t.w/2 {
							get(i, now)
						}
					}
				case lanes:
					hero += trialLane(things, back, hero, p) * (runLanes[1] - runLanes[0])
				default:
					goal = trialSteer(things, back, hero, heroAt, p) + off()
				}
			}
		}
		if !tap && !lanes && !math.IsNaN(goal) {
			d := goal - finger
			finger += math.Copysign(math.Min(math.Abs(d), 1100*trialStep), d)
			hero = math.Min(math.Max(finger, heroSize/2), worldW-heroSize/2)
		}
		// Move, and meet.
		if bonusEvery > 0 && step > 0 && step%int(bonusEvery/trialStep) == 0 {
			b := &things[len(things)-1]
			b.y, b.v, b.x = respawnY, math.Round(n.speeds[0]*bonusSpeedMul), n.bonusX(drops)
			drops++
		}
		busy := false
		for i := range things {
			t := &things[i]
			if t.y == actParkY {
				continue // gone for good
			}
			t.y += t.v * trialStep
			if near := (heroSize + t.w) / 2; !tap && math.Abs(t.y-heroAt) < near && math.Hypot(t.x-hero, t.y-heroAt) < near {
				get(i, now)
			} else if t.y > actFloorY {
				switch {
				case t.what == '*':
					t.y, t.v = bonusParkY, 0
				case t.act == act:
					t.y -= t.loop
				default:
					t.y = actParkY
				}
			}
			in := t.y > 0 && t.y < worldH
			busy = busy || in
			if in && !t.in && t.what != '*' {
				run.arrivals = append(run.arrivals, trialArrival{t: now, x: t.x / worldW, what: t.what})
			}
			t.in = in
		}
		if !busy {
			run.quiet += trialStep
		}
		// The next act?
		if act+1 < len(n.Acts) && (survive && now >= math.Round(float64(n.Goal*(act+1))/float64(len(n.Acts))) || !survive && count >= starts[act+1]) {
			act++
			for i := range things {
				if t := things[i]; t.what != '*' && (t.act == act-1 || t.act == act) {
					things[i].v = speeds[act]
				}
			}
			begin()
		}
		run.seconds = now
		run.won = survive && now >= float64(n.Goal) || !survive && count >= n.Goal
		ended = run.won || n.Lives > 0 && run.health <= 0
	}
	run.progress = math.Min(1, float64(count)/float64(n.Goal))
	if survive {
		run.progress = math.Min(1, run.seconds/float64(n.Goal))
	}
	return run
}

// trialSteer is where a sliding hero should be: under what is worth getting
// soonest, clear of what is about to land there.
func trialSteer(things []trialThing, back, me, heroAt float64, p trialPlayer) float64 {
	type coming struct {
		t, x, w, reach float64
		bad            bool
	}
	var list [16]coming
	k := 0
	for i := range things {
		t := &things[i]
		v := t.v
		y := t.y - v*back
		if v <= 5 || y < -10 || k == len(list) {
			continue
		}
		if at := (heroAt - y) / v; at > -0.3 && at < 2.6 {
			list[k] = coming{math.Max(at, 0), t.x, t.w, (heroSize + t.w) / 2, t.what == 'x'}
			k++
		}
	}
	best, most := me, math.Inf(-1)
	for x := 40.0; x <= worldW-40; x += 10 {
		value := -math.Abs(x-me) / 900
		for _, c := range list[:k] {
			off := math.Abs(x - c.x)
			if !c.bad && off < c.reach-8 {
				value += p.want * (c.w / 44) / (0.5 + c.t)
			}
			if c.bad && off < c.reach+8 {
				value -= p.fear * 4 / (0.4 + c.t)
			}
			if c.bad && c.t < 0.3 && (c.x-me)*(x-c.x) > 0 {
				value -= p.fear * 8
			}
		}
		if value > most+1e-9 {
			best, most = x, value
		}
	}
	return best
}

// trialLane is which way a runner changes lane: -1, 0 or 1.
func trialLane(things []trialThing, back, me float64, p trialPlayer) float64 {
	lane := func(x float64) int {
		return clampInt(int(math.Round((x-runLanes[0])/(runLanes[1]-runLanes[0]))), 0, 2)
	}
	var danger [3]bool
	at, to, low := lane(me), -1, 0.0
	for i := range things {
		t := &things[i]
		if y := t.y - t.v*back; t.what == 'x' && p.fear > 0 && y > runHeroY-250 && y < runHeroY+70 {
			danger[lane(t.x)] = true
		}
	}
	for i := range things {
		t := &things[i]
		if y := t.y - t.v*back; t.what != 'x' && p.want >= 0.5 && y > 0 && y < runHeroY+20 && !danger[lane(t.x)] && (to < 0 || y > low) {
			to, low = lane(t.x), y
		}
	}
	if to < 0 {
		to = at
	}
	if danger[to] {
		to = at
		for _, l := range [...]int{at, 1, 0, 2} {
			if !danger[l] {
				to = l
				break
			}
		}
	}
	step := clampInt(to-at, -1, 1)
	if step != 0 && danger[at+step] && !danger[at] {
		return 0
	}
	return float64(step)
}

// trialPick is what a tapping player goes for next, -1 for nothing.
func trialPick(things []trialThing, back float64, p trialPlayer, rng *trialRandom) int {
	lowest, first, safest := -1, -1, -1
	at := func(i int) float64 { return things[i].y - things[i].v*back }
	for i := range things {
		y := at(i)
		if y <= 24 || y >= worldH-24 {
			continue
		}
		if lowest < 0 || y > at(lowest) {
			lowest = i
		}
		if things[i].what == 'x' {
			continue
		}
		if first < 0 || y > at(first) {
			first = i
		}
		safe := true
		for j := range things {
			if near := (things[i].w + things[j].w) / 2; things[j].what == 'x' && math.Abs(things[j].y-things[i].y) <= near && math.Hypot(things[j].x-things[i].x, things[j].y-things[i].y) <= near {
				safe = false
				break
			}
		}
		if safe && (safest < 0 || y > at(safest)) {
			safest = i
		}
	}
	switch {
	case p.fear == 0:
		return lowest
	case p.want < 0.5:
		if rng.float() < 0.35 {
			return safest
		}
		return -1
	case safest >= 0:
		return safest
	}
	return first
}

// judge scores the runs as tools/playtest/play-measures.mjs does.
func (n normalized) judge(runs [][]trialRun) Trial {
	mean := func(who int, f func(trialRun) float64) float64 {
		sum := 0.0
		for _, r := range runs[who] {
			sum += f(r)
		}
		return sum / float64(len(runs[who]))
	}
	clamp := func(v float64) float64 { return math.Min(1, math.Max(0, v)) }
	rise := func(v, from, to float64) float64 { return 100 * clamp((v-from)/(to-from)) }
	survive, danger := n.mechanic == "survive", n.Lives > 0
	target := float64(n.Goal)
	if survive {
		target = 1
	}
	won := func(r trialRun) float64 {
		if r.won {
			return 1
		}
		return 0
	}
	reach := func(r trialRun) float64 { return r.progress }
	went := func(r trialRun) float64 {
		if !r.won {
			return r.progress
		}
		if r.lives == 0 {
			return 1.25
		}
		return 1 + 0.5*clamp(float64(r.health)/float64(r.lives))
	}
	pace := func(r trialRun) float64 { return r.progress * target / math.Max(r.seconds, 0.1) }
	fast := 1e-9
	for _, list := range runs {
		for _, r := range list {
			fast = math.Max(fast, pace(r))
		}
	}
	skill := func(who int) float64 { return mean(who, went) + 0.5*mean(who, pace)/fast }
	hits := func(r trialRun) float64 { return float64(r.hits) }
	seconds := mean(trialTypical, func(r trialRun) float64 { return r.seconds })
	longest := slices.MaxFunc(runs[trialTypical], func(a, b trialRun) int {
		if a.seconds < b.seconds {
			return -1
		}
		return 1
	})

	sum, weight := 0.0, 0.0
	part := func(w, v float64) { sum += w * v; weight += w }
	part(20, 40*mean(trialGood, won)+30*clamp(mean(trialTypical, won)/0.5)+30*clamp(mean(trialBeginner, reach)/0.6))
	part(15, 100-rise(mean(trialIdle, reach), 0.3, 0.9))
	part(15, rise(skill(trialGood)-skill(trialBeginner), 0.05, 0.4))
	choice := 0.0
	if danger {
		cost := mean(trialGreedy, hits) - mean(trialTypical, hits)
		bold := mean(trialTypical, pace)/math.Max(mean(trialTimid, pace), 1e-9) - 1
		choice = 100 * math.Sqrt(clamp(cost/2)*clamp(bold/0.6))
	}
	part(15, choice)
	load, trouble := longest.loads()
	more := 50 * clamp((load[1]-load[0])/math.Max(0.25*load[0], 0.05))
	if danger {
		part(10, more+50*clamp((trouble[1]-trouble[0])/math.Max(0.5*trouble[0], 0.1)))
	} else {
		part(10, 2*more)
	}
	part(10, rise(longest.variety(), 0.3, 0.9))
	declared := target
	if !survive {
		_, total := actCounts(n.Acts)
		declared = math.Max(10, n.genre.actSeconds(n.Pace, n.Acts)*target/math.Max(float64(total), 1)/actRate)
	} else {
		declared = float64(n.Goal)
	}
	ratio := seconds / declared
	part(8, min(rise(ratio, 0.3, 0.7), 100-rise(ratio, 1.6, 2.6), rise(seconds, 6, 15)))
	quiet := mean(trialTypical, func(r trialRun) float64 { return r.quiet / math.Max(1, r.seconds) })
	flow := 100 - rise(quiet, 0.12, 0.5)
	if !survive {
		first := mean(trialTypical, func(r trialRun) float64 {
			if len(r.gains) == 0 {
				return r.seconds
			}
			return r.gains[0]
		})
		flow = min(flow, 100-rise(first, 5, 12), 100-rise(mean(trialTypical, trialRun.dry), 7, 15))
	}
	part(7, flow)
	out := Trial{Score: sum / weight, Winnable: mean(trialGood, won) > 0, Seconds: seconds}
	if !out.Winnable {
		out.Score = math.Min(out.Score, 40)
	}
	return out
}

// loads is how many things a second came down in the first and the last
// third of a round, and how much of it was trouble.
func (r trialRun) loads() (load, trouble [2]float64) {
	third := math.Max(r.seconds, 1) / 3
	for _, a := range r.arrivals {
		k := -1
		switch {
		case a.t > 0.5 && a.t < third:
			k = 0
		case a.t >= 2*third:
			k = 1
		}
		if k < 0 {
			continue
		}
		load[k] += 1 / third
		if a.what == 'x' {
			trouble[k] += 1 / third
		}
	}
	return
}

// variety is how much of what comes down is new, by runs of three.
func (r trialRun) variety() float64 {
	if len(r.arrivals) < 6 {
		return 0
	}
	sign := func(a trialArrival) [2]byte { return [2]byte{a.what, byte(min(4, int(a.x*5)))} }
	seen := map[[3][2]byte]bool{}
	for i := 2; i < len(r.arrivals); i++ {
		seen[[3][2]byte{sign(r.arrivals[i-2]), sign(r.arrivals[i-1]), sign(r.arrivals[i])}] = true
	}
	return float64(len(seen)) / float64(len(r.arrivals)-2)
}

// dry is the longest wait for the next good thing.
func (r trialRun) dry() float64 {
	last, most := 0.0, 0.0
	for _, g := range append(slices.Clone(r.gains), r.seconds) {
		most, last = math.Max(most, g-last), g
	}
	return most
}
