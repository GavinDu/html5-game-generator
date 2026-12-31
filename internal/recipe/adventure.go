package recipe

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
)

// GenreAdventure is the genre whose games are journeys.
const GenreAdventure = "adventure"

// The adventure genre: one world made of places (gameir.Place). The hero
// walks or swims to where the player points. In each place someone needs
// something: the bubble over them shows what and how much. Finding it all
// and bringing it to them opens the way on, one choice of two ways lies in
// the middle, and the last place's gate ends the game.
//
// Everything is counted on one variable, the shared progress counter, so
// what happens at each count happens once: place k starts at the total of
// the places before it, and two places the player chooses between are worth
// the same.
const (
	heroWalkSize   = 84.0
	findSize       = 46.0
	coverSize      = 84.0
	keeperSize     = 108.0
	wheelSize      = 172.0
	waySize        = 86.0
	troubleSize    = 60.0
	journeyGraceMs = 2400
	parkedY        = -4000.0 // where things wait until they are needed
	gold           = "#ffd34f"
)

// walkSpeeds is how fast the hero moves, and trouble how fast hazards
// swing back and forth (radians per second), at each pace.
var walkSpeeds = map[string]float64{"calm": 210, "normal": 240, "fast": 280}
var troubleSpeeds = map[string]float64{"calm": 0.8, "normal": 1.15, "fast": 1.6}

// layout is where things stand in a place, in its own 390x844 pixels.
type layout struct {
	area    [4]float64
	keeper  [2]float64
	finds   [maxCovers][2]float64
	trouble [2][3]float64 // x, y and how far it swings; the first swings up and down, the second sideways
	right   [2]float64    // the way on to the right
	down    [2]float64    // the way on downward
	left    [2]float64    // arriving from the left
	top     [2]float64    // arriving from above
	gate    [2]float64    // the way out, in the last place
	size    float64       // the keeper's
}

var (
	swimLayout = layout{
		area: [4]float64{10, 160, 370, 670}, keeper: [2]float64{288, 318},
		finds:   [maxCovers][2]float64{{74, 326}, {318, 512}, {84, 604}, {206, 664}, {186, 424}},
		trouble: [2][3]float64{{196, 540, 96}, {190, 726, 90}},
		right:   [2]float64{338, 640}, down: [2]float64{196, 772}, left: [2]float64{54, 466}, top: [2]float64{196, 214}, gate: [2]float64{338, 640},
	}
	groundLayout = layout{
		area: [4]float64{10, 372, 370, 458}, keeper: [2]float64{288, 420},
		finds:   [maxCovers][2]float64{{128, 418}, {316, 560}, {92, 700}, {226, 640}, {196, 500}},
		trouble: [2][3]float64{{196, 590, 76}, {180, 780, 90}},
		right:   [2]float64{338, 668}, down: [2]float64{212, 770}, left: [2]float64{54, 540}, top: [2]float64{180, 430}, gate: [2]float64{338, 668},
	}
	layouts = map[string]layout{
		"ship": {area: [4]float64{10, 520, 370, 310}, keeper: [2]float64{236, 520}, size: wheelSize,
			finds: groundLayout.finds, trouble: groundLayout.trouble,
			right: [2]float64{338, 700}, down: [2]float64{196, 770}, left: [2]float64{70, 700}, top: [2]float64{70, 700}, gate: [2]float64{338, 700}},
		"castle": {area: swimLayout.area, keeper: [2]float64{306, 684},
			finds:   [maxCovers][2]float64{{58, 356}, {332, 372}, {74, 566}, {88, 756}, {204, 760}},
			trouble: [2][3]float64{{180, 640, 76}, {190, 560, 90}},
			right:   [2]float64{338, 700}, down: [2]float64{196, 772}, left: [2]float64{54, 466}, top: [2]float64{196, 214}, gate: [2]float64{195, 452}},
	}
)

func layoutFor(k PlaceKind) layout {
	l, ok := layouts[k.ID]
	switch {
	case ok:
	case k.Ground:
		l = groundLayout
	default:
		l = swimLayout
	}
	if l.size == 0 {
		l.size = keeperSize
	}
	return l
}

// stop is one step of the journey: a place, or two to choose between.
type stop struct {
	places []spot
	finds  int // things to find in each of its places
	deeds  int // what else there is to do there: 0 or 1
	base   int // progress on arriving
}

// spot is one place where it lies in the world.
type spot struct {
	id     string
	kind   PlaceKind
	lay    layout
	x, y   float64
	keeper *Actor
	below  bool // arrived at from above
	// finds are the things to find here, by goodie, one for each.
	finds []int
	// oops and board belong to the kinds of adventure other than Friends.
	oops  string
	board board
	photo int // which of the creator's pictures it is, from 1; 0 is none
}

// at turns a place's own coordinates into the world's.
func (s spot) at(p [2]float64) []float64 { return []float64{s.x + p[0], s.y + p[1]} }

// plan lays the trail out. A choice puts one place below and the other to
// the right, and the next place where both lead: the four corners of a
// square, so the camera always moves straight.
func (n normalized) plan() []stop {
	kind := n.kind()
	places := 0
	for _, p := range n.Trail {
		if k, _ := LookupPlace(p.Scene); k.Task != "turn" || kind.ID != Friends {
			places++
		}
	}
	finds := clampInt(int(math.Round(float64(n.Goal)/float64(places))), minFinds, maxFinds)
	if kind.ID == Mystery {
		places = max(1, places-1) // the last is for pointing at who did it
	}
	// Room for one of every kind.
	finds = max(finds, (len(n.Goodies)+places-1)/places)
	var out []stop
	base := 0
	x, y := 0.0, 0.0
	put := func(i int, letter string, p Place, x, y float64, below bool) spot {
		k, _ := LookupPlace(p.Scene)
		if k.Thing && p.Keeper != nil && kind.ID == Friends {
			// Someone stands where the thing was.
			k.Enter, k.Ask, k.Done = "Look who is here! It is {keeper}.", "Can you find my {n} {things}?", "Thank you, {hero}! Off you go!"
		}
		return spot{id: fmt.Sprintf("p%d%s", i+1, letter), kind: k, lay: layoutFor(k), x: x, y: y, keeper: p.Keeper, below: below}
	}
	for i, p := range n.Trail {
		s := stop{base: base, deeds: kind.deeds(i == len(n.Trail)-1)}
		if k, _ := LookupPlace(p.Scene); k.Task != "turn" || kind.ID != Friends {
			s.finds = kind.count(finds, i == len(n.Trail)-1)
		}
		switch {
		case i == 0:
			s.places = []spot{put(i, "a", p, x, y, false)}
		case p.Or != nil:
			s.places = []spot{put(i, "a", p, x, y+worldH, true), put(i, "b", *p.Or, x+worldW, y, false)}
			x, y = x+worldW, y+worldH
		case n.Trail[i-1].Or != nil:
			// From below it is to the right, and from the right, below.
			s.places = []spot{put(i, "a", p, x, y, false)}
		default:
			was, _ := LookupPlace(n.Trail[i-1].Scene)
			is, _ := LookupPlace(p.Scene)
			below := is.Depth > was.Depth
			if below {
				y += worldH
			} else {
				x += worldW
			}
			s.places = []spot{put(i, "a", p, x, y, below)}
		}
		base += s.finds + s.deeds
		out = append(out, s)
	}
	n.share(out)
	return out
}

// share decides what there is to find in each place. A place asks for one
// kind of thing, as long as every kind is met whichever way the player goes.
// Otherwise the two of a choice ask for the same, and places ask for several
// kinds when there are more kinds than places.
func (n normalized) share(stops []stop) {
	kinds, seen, places := len(n.Goodies), 0, 0
	missed := [2]map[int]bool{{}, {}}
	for way := range missed {
		for k := range n.Goodies {
			missed[way][k] = true
		}
	}
	fill := func(s *stop, j int, of ...int) {
		s.places[j].finds = make([]int, s.finds)
		for i := range s.places[j].finds {
			s.places[j].finds[i] = of[i%len(of)]
		}
	}
	for i := range stops {
		s := &stops[i]
		for j := range s.places {
			fill(s, j, seen%kinds)
			for way := range missed {
				if s.finds > 0 && way%len(s.places) == j {
					delete(missed[way], seen%kinds)
				}
			}
			seen++
		}
		if s.finds > 0 {
			places++
		}
	}
	if len(missed[0])+len(missed[1]) == 0 {
		return
	}
	at := 0
	for i := range stops {
		s := &stops[i]
		if s.finds == 0 {
			continue
		}
		of := []int{at % kinds}
		for k := at + places; k < kinds; k += places {
			of = append(of, k)
		}
		for j := range s.places {
			fill(s, j, of...)
		}
		at++
	}
}

func compileAdventure(c *compiler) genrePlay {
	n := c.n
	hero := c.sprite(n.Hero, "hero-art", "hero")
	heroFilter := []int{groupGoodie}
	if len(n.Hazards) > 0 {
		heroFilter = append(heroFilter, groupHazard)
	}
	stops := n.plan()
	spots, at := 0, 0
	for _, s := range stops {
		spots += len(s.places)
	}
	for i := range stops {
		for j := range stops[i].places {
			if k := n.photoAt(at, spots); k >= 0 {
				sp := &stops[i].places[j]
				sp.photo, sp.kind = k+1, sp.kind.shown(n.photoName(k), at, at == spots-1)
			}
			at++
		}
	}
	kind := n.kind()
	n.dress(stops)
	first, last := stops[0].places[0], stops[len(stops)-1].places[0]
	end := stops[len(stops)-1]
	goal := end.base + end.finds + end.deeds + 1 // and the gate
	c.entities = append(c.entities, gameir.Entity{
		ID: "hero", Kind: "player", AssetID: hero, Position: first.at(first.lay.left), Size: []float64{heroWalkSize, heroWalkSize}, ZIndex: 20,
		Components: []string{"movement", "collider", "score", "physics_body"},
		Physics: &gameir.Physics{
			Body: "kinematic_position", Shape: "ball", ActiveEvents: boolp(true),
			CollisionGroups: &gameir.CollisionGroups{Memberships: []int{groupHero}, Filter: heroFilter},
		},
		Tweens: breathe(),
	})
	goodieArt := make([]string, len(n.Goodies))
	for k, g := range n.Goodies {
		goodieArt[k] = c.sprite(g, fmt.Sprintf("goodie%d-art", k+1), "goodie")
	}
	hazardArt := make([]string, len(n.Hazards))
	for k, h := range n.Hazards {
		hazardArt[k] = c.sprite(h, fmt.Sprintf("hazard%d-art", k+1), "hazard")
	}

	told := storyMoments(n.Story, len(stops))
	var places []gameir.Place
	var friends []string // keepers' art, to cheer at the end
	world := []float64{0, 0}
	seen, from := 0, 0
	for i := range stops {
		s := &stops[i]
		var next *stop
		if i+1 < len(stops) {
			next = &stops[i+1]
		}
		var ready, opened []gameir.Action
		fewest := math.MaxInt
		for j, sp := range s.places {
			v := visit{c: c, stop: s, spot: sp, step: i + 1, stops: len(stops)}
			if sp.photo > 0 {
				v.photo = n.Photos[sp.photo-1]
			}
			if k := spots + seen; k < len(n.Photos) {
				v.later = n.Photos[k]
			}
			v.order = seen
			seen++
			for _, k := range sp.finds {
				v.goodies, v.arts = append(v.goodies, n.Goodies[k]), append(v.arts, goodieArt[k])
			}
			if line := told[i].enter; line != "" {
				v.kind.Enter = line
			}
			if line := told[i].done; line != "" {
				v.kind.Done = line
			}
			entry := v.lay.left
			if v.below {
				entry = v.lay.top
			}
			at := v.at(entry)
			places = append(places, gameir.Place{ID: v.id, Name: v.kind.Name, Step: i + 1,
				Bounds: []float64{v.x, v.y, worldW, worldH},
				Area:   []float64{v.x + v.lay.area[0], v.y + v.lay.area[1], v.lay.area[2], v.lay.area[3]}, Entry: at})
			world[0], world[1] = math.Max(world[0], v.x+worldW), math.Max(world[1], v.y+worldH)
			if kind.ID != Friends {
				v.setHazards(kind, hazardArt)
				v.from = from
				v.ground()
				if j == 0 && i < len(stops)-1 && kind.ID != Mystery { // where everybody stands there anyway
					friends = append(friends, v.met())
				}
				done := kind.place(&v)
				fewest = min(fewest, v.used)
				if told[i].done != "" {
					v.kind.Done = told[i].done
				}
				opened = append(opened, gameir.Action{Type: "show_text", Value: c.say(v.kind.Done, v.spot)})
				opened = append(append(opened, done...), v.ways(next)...)
				if next == nil {
					opened = append(opened, v.finale(friends)...)
				} else if j == 0 && n.Lives > 0 && n.Risk != "normal" {
					// As with a friend helped (open): a place done gives a heart.
					opened = append(opened, gameir.Action{Type: "change_health", Value: 1})
				}
				c.arriving(v)
				continue
			}
			art := v.scenery()
			if j == 0 && i < len(stops)-1 && v.kind.Task != "turn" {
				friends = append(friends, art)
			}
			v.things()
			if i > 0 && len(hazardArt) > 0 {
				v.trouble(hazardArt, i)
			}
			ready = append(ready, v.ready()...)
			opened = append(opened, v.open(next)...)
			if next == nil {
				if i > 0 && len(hazardArt) > 0 {
					// Nothing spoils the party.
					for k := 0; k < v.troubles(); k++ {
						opened = append(opened, gameir.Action{Type: "destroy_entity", Target: fmt.Sprintf("%s-%d", v.name("trouble"), k+1)})
					}
				}
				opened = append(opened, v.finale(friends)...)
			}
		}
		if kind.ID != Friends {
			from += fewest
		}
		if s.finds > 0 && kind.ID == Friends {
			c.at(fmt.Sprintf("s%d-ready", i+1), s.base+s.finds, append([]gameir.Action{{Type: "play_sound", AssetID: c.sound(sfxChime)}}, ready...))
		}
		c.at(fmt.Sprintf("s%d-open", i+1), s.base+s.finds+s.deeds, append([]gameir.Action{{Type: "play_sound", AssetID: c.sound(sfxChime)}}, opened...))
	}
	if enter := first.kind.Enter; c.rules[0].ID == "start-theme" {
		if line := told[0].enter; line != "" {
			enter = line
		}
		c.rules[0].Actions = []gameir.Action{{Type: "play_sound", AssetID: themeAsset}, {Type: "show_text", Value: c.say(enter, first)}}
	}
	c.surprise(stops)
	c.sceneryAlong(stops)
	c.rules = append(c.rules, gameir.Rule{
		ID: "win", When: gameir.Condition{Event: "variable_changed"},
		Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "gte", Value: goal}},
		Actions:    c.winActions(),
	})

	exp := c.baseExperience("explorer", "drag_free", 0)
	exp.Controls.MoveSpeed = walkSpeeds[n.Pace]
	exp.Objective = gameir.ExpObjective{Kind: "collect", Target: goal, ProgressVariable: progressVar,
		Label: clip(n.wayTo(last.kind, spots), maxTitle)}
	exp.HUD = gameir.ExpHUD{Left: "objective_progress", Right: "score"}
	if n.Lives > 0 {
		exp.HUD.Right = "health"
	}
	// About five seconds to cross a place and two for each thing in it.
	secs := 0
	for _, s := range stops {
		secs += 6 + 3*s.finds
	}
	if kind.ID != Friends {
		secs = kind.seconds(stops)
		exp.Objective.Label = clip(n.adventureWords(kind.Label), maxTitle)
	}
	exp.Pacing.TargetSessionSec = clampInt(secs, 10, 1200)
	exp.Pacing.FirstRewardWithinSec = 8
	c.failure(exp)
	if n.Lives > 0 {
		// Trouble swings where the hero has to pass. Time to get past it after
		// a bump, so that one meeting costs one life.
		exp.Failure.InvulnerableMs = journeyGraceMs
	}
	if kind.ID == Friends {
		c.hint(exp, "Touch where to go. A golden ring shows what is next")
	} else {
		c.hint(exp, kind.Hint)
	}
	c.exp = exp
	return genrePlay{hero: hero, goodieArt: goodieArt, bindings: []bindingSpec{{"move", "drag"}, {"move", "tap"}},
		world: world, places: places, ground: media.SceneColor(first.kind.ID, n.style.ID)}
}

// photoAt is which of the creator's pictures the kth of the journey's places
// is, or -1. A journey begins in the first and ends in the last, so with one
// picture it comes back to where it began.
func (n normalized) photoAt(k, places int) int {
	switch last := len(n.Photos) - 1; {
	case last < 0:
		return -1
	case last >= places && k < places:
		return k // more pictures than places; the rest follow (visit.later)
	case k == places-1:
		return last
	case k == 0 || k < last:
		return k
	}
	return -1
}

// photoName is what the kth picture's place is called in a sentence.
func (n normalized) photoName(k int) string {
	if k < len(n.PhotoNames) && strings.TrimSpace(n.PhotoNames[k]) != "" {
		return Spoken(n.PhotoNames[k])
	}
	return "this place"
}

// wayTo is what an adventure is about: where it leads.
func (n normalized) wayTo(last PlaceKind, places int) string {
	k := n.photoAt(places-1, places)
	if k < 0 {
		return "Find the way to " + the(last.Name)
	}
	back := ""
	if k == n.photoAt(0, places) {
		back = "back "
	}
	name := n.photoName(k)
	if name == "this place" {
		name = "the photo"
	}
	return "Find the way " + back + "to " + name
}

// photoWords are what is said in a place that is the creator's own picture.
// The painted place it stands in for has words of its own, which would talk
// about snow or candy that is not there.
var photoWords = []struct{ enter, ask, done string }{
	{"Off we go! {hero} sets out from {place}.", "Can you find my {n} {things}?", "My {things}! Thank you, {hero}!"},
	{"Look, {place}! {hero} has never been this close.", "Have you seen {n} {things} around here?", "You found them all! What a friend!"},
	{"And this is {place}. Somebody is waving at {hero}!", "I lost {n} {things} somewhere here.", "Hooray! All of them! Thank you, {hero}!"},
}

// shown is a painted place with the creator's picture in its stead.
func (k PlaceKind) shown(name string, at int, last bool) PlaceKind {
	w := photoWords[at%len(photoWords)]
	if last {
		w.enter, w.ask, w.done = "There it is, {place}! Only one thing left to do.", "Bring me {n} {things}, and we can celebrate!", "You made it, {hero}!"
	}
	if k.Task == "peek" {
		w.ask = "Peek inside, and find {n} {things}!"
	}
	if k.Task == "turn" {
		w.ask, w.done = k.Ask, "Here we go! Hold on tight!"
	} else if k.Thing {
		w.ask, w.done = k.Ask, k.Done
	}
	k.Name = upperFirst(name)
	k.Life = nil
	fill := strings.NewReplacer("{place}", name)
	k.Enter, k.Ask, k.Done = fill.Replace(w.enter), fill.Replace(w.ask), fill.Replace(w.done)
	return k
}

// moment is what a creator's own story says at a stop.
type moment struct{ enter, done string }

// storyMoments spreads a creator's story lines over the journey: on
// arriving, first line first and last line last, and when there are more
// lines than places, also when a place's task is done.
func storyMoments(story []string, stops int) []moment {
	out := make([]moment, stops)
	k := len(story)
	switch {
	case k == 0:
	case k == 1:
		out[0].enter = story[0]
	case k <= stops:
		for i, line := range story {
			out[int(math.Round(float64(i*(stops-1))/float64(k-1)))].enter = line
		}
	default:
		// Arriving and finishing, in turn, until every line has its moment.
		slots := make([]*string, 0, 2*stops)
		for i := range out {
			slots = append(slots, &out[i].enter, &out[i].done)
		}
		for i, line := range story {
			*slots[min(int(math.Round(float64(i*(len(slots)-1))/float64(k-1))), len(slots)-1)] = line
		}
	}
	return out
}

// at adds a rule that runs once, when progress reaches a count. A long list
// of actions is split, since one rule holds sixteen.
func (c *compiler) at(id string, count int, actions []gameir.Action) {
	for part := 0; len(actions) > 0; part++ {
		k := min(len(actions), 16)
		rule := gameir.Rule{ID: id, When: gameir.Condition{Event: "variable_changed"},
			Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "eq", Value: count}}, Actions: actions[:k:k]}
		if kind := c.n.kind().ID; kind == Night || kind == Rescue {
			rule.Conditions = append(rule.Conditions, gameir.Predicate{Variable: countedVar, Operator: "lt", Value: count})
		}
		if part > 0 {
			rule.ID = fmt.Sprintf("%s-%d", id, part+1)
		}
		c.rules = append(c.rules, rule)
		actions = actions[k:]
	}
}

// on adds a rule for the hero reaching a thing, split like at.
func (c *compiler) on(event, id string, actions []gameir.Action) {
	for part := 0; len(actions) > 0; part++ {
		k := min(len(actions), 16)
		rule := gameir.Rule{ID: "on-" + id, When: gameir.Condition{Event: event, Source: "hero", Target: id}, Actions: actions[:k:k]}
		if part > 0 {
			rule.ID = fmt.Sprintf("on-%s-%d", id, part+1)
		}
		c.rules = append(c.rules, rule)
		actions = actions[k:]
	}
}

// stock registers ready-made art by its name (a clam, the way on) and
// returns its asset ID. Role is prop or keeper.
func (c *compiler) stock(name, role string) string {
	id := "art-" + strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(name))
	id = clip(id, 60)
	if c.assets[id] {
		return id
	}
	c.assets[id] = true
	c.assetIDs = append(c.assetIDs, gameir.Asset{ID: id, Kind: "image", URI: "sprites/" + id + ".png", MIMEType: "image/png", Source: "platform", AltText: name})
	c.sprites = append(c.sprites, Sprite{AssetID: id, Name: name, Role: role})
	return id
}

// touchable is a still thing the hero can reach.
func touchable(id, kind, art string, at []float64, size float64, z int) gameir.Entity {
	return gameir.Entity{ID: id, Kind: kind, AssetID: art, Position: at, Size: []float64{size, size}, ZIndex: z,
		Components: []string{"collider", "physics_body"}, Physics: sensorBody(0, groupGoodie)}
}

// picture is something only to look at.
func picture(id, art string, at []float64, w, h float64, z int) gameir.Entity {
	return gameir.Entity{ID: id, Kind: "decoration", AssetID: art, Position: at, Size: []float64{w, h}, ZIndex: z, Components: []string{}}
}

func hidden(e gameir.Entity) gameir.Entity {
	r := gameir.Render{}
	if e.Render != nil {
		r = *e.Render
	}
	r.Visible = boolp(false)
	e.Render = &r
	return e
}

func show(id string) gameir.Action {
	return gameir.Action{Type: "set_visible", Target: id, Value: true}
}
func hide(id string) gameir.Action {
	return gameir.Action{Type: "set_visible", Target: id, Value: false}
}
func send(id string, at []float64) gameir.Action {
	return gameir.Action{Type: "teleport_entity", Target: id, Value: []any{at[0], at[1]}}
}
func (sp spot) park(id string) gameir.Action {
	return gameir.Action{Type: "teleport_entity", Target: id, Value: []any{sp.x + worldW/2, parkedY}}
}
func (sp spot) parked() []float64 { return []float64{sp.x + worldW/2, parkedY} }

// ring marks what to do next: a golden ring that beats.
func ring(id string, at []float64, size float64) gameir.Entity {
	return gameir.Entity{ID: id, Kind: "decoration", Position: at, Size: []float64{size, size}, ZIndex: 2, Components: []string{},
		Render: &gameir.Render{Visible: boolp(false), Shape: &gameir.Shape{Type: "circle", Stroke: gold, StrokeWidth: f64(7)}},
		Tweens: []gameir.Tween{wobble("scale", 0.9, 1.12, 520, 0), wobble("alpha", 0.55, 1, 520, 0)}}
}

// visit builds one place.
type visit struct {
	spot
	c           *compiler
	stop        *stop
	step, stops int
	// order is which place of the journey this is, both of a choice counted.
	order int
	// hazards are the pictures of what gets in the way here, foeArt the one
	// that chases or waits in the lair, and menaces what is in the way. Only
	// the kinds of adventure other than Friends have them.
	// The first one here is number from, and used is how many there are.
	hazards    []string
	from, used int
	foeArt     string
	menaces    []string
	arriving   []gameir.Action
	// goodies are the things to find here, one for each, and arts their
	// pictures.
	goodies []Actor
	arts    []string
	// photo is the creator's own picture of this place, if they have one.
	photo string
	// later is another picture, for a journey with more of them than
	// places: the place turns into it once its task is done.
	later string
}

func (v *visit) name(part string) string { return v.id + "-" + part }

// spins and opens say how a keeper shows that its task is done: everyone
// else hops for joy.
var spins = map[string]bool{"ship's wheel": true}
var opens = map[string]string{"treasure chest": "open treasure chest"}

func hop() []gameir.Tween {
	return []gameir.Tween{wobble("offset_y", 0, -16, 260, 0), wobble("scale_x", 1, 1.06, 260, 0)}
}

// scenery puts down the painted ground, what lives there, and the keeper
// with a bubble that shows what is wanted. It returns the keeper's art.
func (v *visit) scenery() string {
	c := v.c
	v.paint()

	keeper := Actor{Name: v.kind.Keeper}
	if strings.HasSuffix(strings.ToLower(c.n.Hero.Name), keeper.Name) {
		// Nobody meets themselves.
		keeper.Name = map[bool]string{true: "bunny", false: "octopus"}[v.kind.Ground]
	}
	var keeperArt string
	if v.keeper != nil {
		keeper = *v.keeper
	}
	v.kind.Keeper = keeper.Name
	if keeper.Sprite != "" {
		keeperArt = c.sprite(keeper, keeper.Sprite, "keeper")
	} else {
		keeperArt = c.stock(keeper.Name, "keeper")
	}
	at := v.at(v.lay.keeper)
	idle := picture(v.name("keeper"), keeperArt, at, v.lay.size, v.lay.size, 4)
	done := hidden(picture(v.name("keeper-done"), keeperArt, at, v.lay.size, v.lay.size, 4))
	switch {
	case spins[keeper.Name]:
		done.Tweens = []gameir.Tween{{Property: "rotation", From: 0, To: 360, DurationMS: 1100, Repeat: -1}}
	case opens[keeper.Name] != "":
		done.AssetID = c.stock(opens[keeper.Name], "prop")
		done.Tweens = []gameir.Tween{wobble("scale", 1, 1.06, 420, 0)}
	default:
		idle.Tweens = breathe()
		done.Tweens = hop()
	}
	c.entities = append(c.entities, ring(v.name("ring"), at, v.lay.size+22), idle, done)

	ready := touchable(v.name("ready"), "trigger", "", at, v.lay.size*0.7, 0)
	ready.Render = &gameir.Render{Visible: boolp(false)}
	if v.stop.finds == 0 {
		// Nothing to find first: this is what is next.
		c.entities[len(c.entities)-3].Render.Visible = nil
		c.entities = append(c.entities, ready)
		return keeperArt
	}
	hello := ready
	hello.ID = v.name("hello")
	hello.Size = []float64{v.lay.size + 10, v.lay.size + 10}
	ready.Position = v.parked()
	c.entities = append(c.entities, ready, hello)
	c.on("region_entered", hello.ID, []gameir.Action{
		{Type: "show_text", Value: c.say(v.kind.Ask, v.spot)},
	})

	// The bubble: one faint picture for each thing wanted, filled in as
	// they are found, so nobody needs to read to know.
	const gap = 34.0
	w := float64(v.stop.finds)*gap + 16
	bx := math.Min(math.Max(v.lay.keeper[0], w/2+8), worldW-w/2-8)
	by := v.lay.keeper[1] - v.lay.size/2 - 26
	c.entities = append(c.entities, gameir.Entity{ID: v.name("bubble"), Kind: "decoration", Position: v.at([2]float64{bx, by}), Size: []float64{w, 44}, ZIndex: 6,
		Components: []string{}, Render: &gameir.Render{Shape: &gameir.Shape{Type: "rounded_rect", Fill: "#ffffff", Stroke: "#2b2140", StrokeWidth: f64(3), CornerRadius: f64(20)}}})
	for i := 0; i < v.stop.finds; i++ {
		at := v.at([2]float64{bx - w/2 + 8 + gap*(float64(i)+0.5), by})
		faint := picture(fmt.Sprintf("%s-%d", v.name("want"), i+1), v.arts[i], at, 28, 28, 7)
		faint.Render = &gameir.Render{Alpha: f64(0.28)}
		c.entities = append(c.entities, faint, hidden(picture(v.got(i), v.arts[i], at, 30, 30, 8)))
	}
	return keeperArt
}

// paint puts down the painted ground, or the creator's own picture, and what
// lives there.
func (v *visit) paint() {
	c := v.c
	art := "backdrop-" + v.kind.ID
	if v.photo != "" {
		art = c.photo(v.photo)
	} else if !c.assets[art] {
		c.assets[art] = true
		c.assetIDs = append(c.assetIDs, gameir.Asset{ID: art, Kind: "image", URI: "sprites/" + art + ".png", MIMEType: "image/png", Source: "generated", AltText: v.kind.Name})
		c.sprites = append(c.sprites, Sprite{AssetID: art, Name: v.kind.Name, Role: "backdrop", Scene: v.kind.ID})
	}
	c.entities = append(c.entities, picture(v.name("ground"), art, []float64{v.x + worldW/2, v.y + worldH/2}, worldW, worldH, -100))
	if v.later != "" {
		c.entities = append(c.entities, hidden(picture(v.name("later"), c.photo(v.later), []float64{v.x + worldW/2, v.y + worldH/2}, worldW, worldH, -99)))
	}
	for i, name := range v.kind.Life {
		pos := [][2]float64{{110, 236}, {268, 180}}[i%2]
		if v.kind.ID == "castle" {
			pos = [][2]float64{{66, 236}, {336, 250}}[i%2]
		}
		e := picture(fmt.Sprintf("%s-%d", v.name("life"), i+1), c.stock(name, "prop"), v.at(pos), 50, 50, -50)
		e.Render = &gameir.Render{Alpha: f64(0.8)}
		e.Behavior = &gameir.Behavior{Type: "drift", Speed: f64(0.5 + 0.17*float64(i)), Range: f64(30)}
		c.entities = append(c.entities, e)
	}
}

// things puts down what there is to find, in the open or under covers.
func (v *visit) things() {
	c := v.c
	mixed := v.kinds() > 1
	found := func(at string, i int) []gameir.Action {
		out := append(c.catchFX(at),
			gameir.Action{Type: "add_score", Target: "hero", Value: v.goodies[i].Points})
		if mixed {
			// Of several kinds, the bubble fills in the one that was found.
			out = append(out, show(v.got(i)))
		}
		return out
	}
	count := gameir.Action{Type: "add_variable", Variable: progressVar, Value: 1}
	covers := v.stop.finds
	if v.kind.Task == "peek" {
		covers++ // one of them is empty
	}
	for i := 0; i < covers && v.stop.finds > 0; i++ {
		at := v.at(v.lay.finds[i])
		if v.kind.Task != "peek" {
			e := touchable(fmt.Sprintf("%s-%d", v.name("find"), i+1), "pickup", v.arts[i], at, findSize, 5)
			e.Components = []string{"collider", "collectible", "physics_body"}
			e.Tweens = append(bob(i), wobble("offset_y", 0, -7, 700, i*130))
			c.entities = append(c.entities, e)
			c.on("collected", e.ID, append(found(e.ID, i), gameir.Action{Type: "destroy_entity", Target: e.ID}, count))
			continue
		}
		cover := touchable(fmt.Sprintf("%s-%d", v.name("cover"), i+1), "trigger", c.stock(v.kind.Cover, "prop"), at, coverSize, 5)
		cover.Tweens = []gameir.Tween{wobble("rotation", -4, 4, 460, i*210)}
		open := hidden(picture(fmt.Sprintf("%s-%d", v.name("opened"), i+1), c.stock("open "+v.kind.Cover, "prop"), at, coverSize, coverSize, 5))
		c.entities = append(c.entities, cover, open)
		if i == 1 {
			c.on("region_entered", cover.ID, []gameir.Action{
				{Type: "emit_particles", Target: cover.ID, Value: 5}, {Type: "play_sound", AssetID: c.sound(sfxPop)},
				{Type: "show_text", Value: "Nobody home in this one!"}, show(open.ID), v.park(cover.ID),
			})
			continue
		}
		// The empty one is the second, so what comes after it is one less.
		thing := i
		if i > 1 {
			thing--
		}
		inside := hidden(picture(fmt.Sprintf("%s-%d", v.name("inside"), i+1), v.arts[thing], []float64{at[0], at[1] - 8}, 38, 38, 6))
		inside.Tweens = []gameir.Tween{wobble("offset_y", 0, -8, 420, 0)}
		c.entities = append(c.entities, inside)
		c.on("region_entered", cover.ID, append(found(cover.ID, thing), show(open.ID), show(inside.ID), v.park(cover.ID), count))
	}
	for i := 0; i < v.stop.finds && !mixed; i++ {
		c.at("found-"+v.got(i), v.stop.base+i+1, []gameir.Action{show(v.got(i))})
	}
}

func (v *visit) got(i int) string { return fmt.Sprintf("%s-%d", v.name("got"), i+1) }

// kinds is how many kinds of thing there are to find here.
func (sp spot) kinds() int {
	seen := map[int]bool{}
	for _, k := range sp.finds {
		seen[k] = true
	}
	return len(seen)
}

// trouble puts in what gets in the way: one that swings up and down, and
// when the game is not going easy, or there are more kinds than places,
// another that swings from side to side.
func (v *visit) trouble(art []string, i int) {
	for k := 0; k < v.troubles(); k++ {
		t := v.lay.trouble[k]
		kind := []string{"oscillate", "patrol"}[k]
		e := gameir.Entity{ID: fmt.Sprintf("%s-%d", v.name("trouble"), k+1), Kind: "obstacle", AssetID: art[(i-1+k)%len(art)],
			Position: v.at([2]float64{t[0], t[1]}), Size: []float64{troubleSize, troubleSize}, ZIndex: 12,
			Components: []string{"collider", "physics_body"}, Physics: sensorBody(0, groupHazard),
			Behavior: &gameir.Behavior{Type: kind, Speed: f64(troubleSpeeds[v.c.n.Pace] * (1 + 0.25*float64(k))), Range: f64(t[2])},
			Tweens:   []gameir.Tween{wobble("scale_x", 0.94, 1.08, 380, 0)}}
		v.c.entities = append(v.c.entities, e)
		v.c.on("collision", e.ID, append(v.c.hitFX("hero"), gameir.Action{Type: "change_health", Value: -1}))
	}
}

func (v *visit) troubles() int {
	if v.c.n.Risk == "normal" || len(v.c.n.Hazards) >= v.stops {
		return 2
	}
	return 1
}

// lastTrouble is a kind of trouble that a journey of two places has no room
// for until the things there are found, or -1.
func (v *visit) lastTrouble() int {
	if v.stops == 2 && v.step == 2 && len(v.c.n.Hazards) > 2 {
		return 2
	}
	return -1
}

// ready is what happens when everything here is found: the keeper is the
// next thing to reach.
func (v *visit) ready() []gameir.Action {
	at := v.at(v.lay.keeper)
	out := []gameir.Action{show(v.name("ring")), v.park(v.name("hello")), send(v.name("ready"), at)}
	if k := v.lastTrouble(); k >= 0 {
		art := v.c.sprite(v.c.n.Hazards[k], fmt.Sprintf("hazard%d-art", k+1), "hazard")
		out = append(out, gameir.Action{Type: "set_asset", Target: v.name("trouble") + "-1", AssetID: art})
	}
	return out
}

// open adds the keeper's thanks and the ways on, and returns what opens
// them.
func (v *visit) open(next *stop) []gameir.Action {
	c := v.c
	thanks := []gameir.Action{
		{Type: "emit_particles", Target: v.name("ready"), Value: 26},
		{Type: "show_text", Value: c.say(v.kind.Done, v.spot)},
		{Type: "add_score", Target: "hero", Value: 2},
		hide(v.name("ring")), hide(v.name("keeper")), show(v.name("keeper-done")),
		v.park(v.name("ready")),
		{Type: "add_variable", Variable: progressVar, Value: 1},
	}
	if v.later != "" {
		thanks = append(thanks, show(v.name("later")))
	}
	if c.n.Lives > 0 && c.n.Risk != "normal" && v.stop.finds > 0 {
		// A friend helped gives a heart, so a few bumps never end a gentle
		// journey near its end.
		thanks = append(thanks, gameir.Action{Type: "change_health", Value: 1})
	}
	c.on("region_entered", v.name("ready"), thanks)
	return v.ways(next)
}

// ways adds the ways on, and returns what opens them.
func (v *visit) ways(next *stop) []gameir.Action {
	c := v.c
	type way struct {
		to    *spot
		at    [2]float64
		label string
	}
	var ways []way
	if next == nil {
		ways = []way{{nil, v.lay.gate, ""}}
	} else {
		for i := range next.places {
			to := &next.places[i]
			w := way{to, v.lay.right, to.kind.Name}
			// It lies below when it is lower in the world.
			if to.y > v.y {
				w.at = v.lay.down
			}
			ways = append(ways, w)
		}
	}
	var opened []gameir.Action
	for i, w := range ways {
		id := fmt.Sprintf("%s-%d", v.name("way"), i+1)
		art := "way on"
		if w.to == nil {
			art = "way out"
		}
		at := v.at(w.at)
		e := touchable(id, "trigger", c.stock(art, "prop"), v.parked(), waySize, 3)
		if w.to != nil && w.to.y > v.y {
			e.AssetID = c.stock("way down", "prop")
		}
		e.Tweens = []gameir.Tween{wobble("scale", 0.94, 1.08, 480, 0)}
		mark := ring(id+"-ring", at, waySize+20)
		c.entities = append(c.entities, e, mark)
		opened = append(opened, send(id, at), show(mark.ID))
		if len(ways) > 1 {
			label := gameir.Entity{ID: id + "-label", Kind: "text", Position: []float64{math.Min(at[0], v.x+worldW-78), at[1] - waySize/2 - 26}, Size: []float64{150, 24}, ZIndex: 9,
				Components: []string{}, Render: &gameir.Render{Visible: boolp(false), Text: &gameir.TextSpec{Content: w.label, FontSize: f64(17), FontWeight: "800",
					Fill: "#ffffff", Stroke: "#2b2140", StrokeWidth: f64(5), Align: "center"}}}
			c.entities = append(c.entities, label)
			opened = append(opened, show(label.ID))
		}
		if c.n.kind().ID == Escape {
			// A gate that is shut until then.
			gate := picture(id+"-gate", c.stock("shut gate", "prop"), at, waySize, waySize, 3)
			c.entities = append(c.entities, gate)
			opened = append(opened, hide(gate.ID))
		}
		if w.to == nil {
			c.on("region_entered", id, []gameir.Action{{Type: "add_variable", Variable: progressVar, Value: 1}})
			continue
		}
		c.on("region_entered", id, []gameir.Action{
			{Type: "play_sound", AssetID: c.sound(sfxPop)},
			{Type: "enter_place", Value: w.to.id},
			{Type: "show_text", Value: c.arrival(*w.to)},
		})
		if c.waysTo == nil {
			c.waysTo = map[string][]string{}
		}
		c.waysTo[w.to.id] = append(c.waysTo[w.to.id], id)
	}
	return opened
}

// arrival is the line for arriving at a place.
func (c *compiler) arrival(to spot) string {
	stops := c.n.plan()
	told := storyMoments(c.n.Story, len(stops))
	line := to.kind.Enter
	for i := range stops {
		for _, sp := range stops[i].places {
			if own := told[i].enter; sp.id == to.id && own != "" {
				line = own
			}
		}
	}
	if to.keeper != nil {
		to.kind.Keeper = to.keeper.Name
	}
	return c.say(line, to)
}

// finale fills the last place with everyone met on the way.
func (v *visit) finale(friends []string) []gameir.Action {
	var out []gameir.Action
	g := v.lay.gate
	spots := [][2]float64{{math.Max(g[0]-112, 48), g[1] + 88}, {math.Min(g[0]+20, 342), g[1] + 128}, {math.Max(g[0]-50, 60), g[1] + 140}}
	if len(v.board.slots) > 0 && g[1] > 700 {
		spots = [][2]float64{{g[0] - 96, g[1] - 60}, {g[0] - 6, g[1] - 92}, {g[0] - 150, g[1] + 4}}
	}
	for i, art := range friends {
		if i == len(spots) {
			break
		}
		e := hidden(picture(fmt.Sprintf("%s-%d", v.name("cheer"), i+1), art, v.at(spots[i]), 78, 78, 11))
		e.Tweens = hop()
		e.Tweens[0].DelayMS = i * 90
		v.c.entities = append(v.c.entities, e)
		out = append(out, show(e.ID), gameir.Action{Type: "emit_particles", Target: e.ID, Value: 22})
	}
	return append(out, gameir.Action{Type: "camera_shake", Value: 3})
}

// surprise hides the recipe's bonus in the second place, off the way.
func (c *compiler) surprise(stops []stop) {
	kind := c.n.Bonus
	if kind == "" || len(stops) < 2 {
		return
	}
	art := c.progressArt("bonus-"+kind, map[string]string{"golden": "golden star", "heart": "extra heart"}[kind], "bonus", 0)
	for _, sp := range stops[1].places {
		at := [2]float64{44, sp.lay.area[1] + sp.lay.area[3] - 40}
		e := touchable(sp.id+"-bonus", "pickup", art, sp.at(at), 48, 5)
		e.Components = []string{"collider", "collectible", "physics_body"}
		e.Behavior = &gameir.Behavior{Type: "patrol", Speed: f64(1.5), Range: f64(16)}
		e.Tweens = []gameir.Tween{wobble("scale", 0.88, 1.16, 380, 0)}
		c.entities = append(c.entities, e)
		gain := gameir.Action{Type: "add_score", Target: "hero", Value: BonusPoints}
		if kind == "heart" {
			gain = gameir.Action{Type: "change_health", Value: 1}
		}
		c.on("collected", e.ID, []gameir.Action{
			{Type: "emit_particles", Target: e.ID, Value: 26}, {Type: "play_sound", AssetID: c.sound(sfxChime)}, gain,
			{Type: "destroy_entity", Target: e.ID},
		})
	}
}

// sceneryAlong shows what else the creator drew, one piece in each place
// and then a second and a third, out of the way of what there is to do.
func (c *compiler) sceneryAlong(stops []stop) {
	k := 0
	for _, s := range c.opts.Scenery {
		if c.assets[s.Sprite] || k >= 3*len(stops) {
			continue
		}
		sp := stops[k%len(stops)].places[0]
		low := sp.lay.area[1] + sp.lay.area[3] - 30
		at := [][2]float64{{346, low}, {44, sp.lay.area[1] + 30}, {284, low}}[k/len(stops)]
		if len(sp.board.rows) > 0 {
			// Between the columns, where nobody comes in or goes out.
			at = [][2]float64{{126, low}, {262, sp.lay.area[1] + 24}, {126, sp.board.mid(0.5)}}[k/len(stops)]
		}
		k++
		art := c.sprite(cleanActor(s, false), s.Sprite, "scenery")
		e := picture(fmt.Sprintf("scenery-%d", k), art, sp.at(at), 58, 58, 1)
		e.Tweens = []gameir.Tween{wobble("rotation", -4, 4, 1400, k*300)}
		c.entities = append(c.entities, e)
	}
}

// say fills in a line of the journey.
func (c *compiler) say(line string, at spot) string {
	counted, things := c.n.wanted(at.finds)
	line = strings.ReplaceAll(line, "{n} {things}", counted)
	hero := Spoken(c.n.Hero.Name)
	keeper := at.kind.Keeper
	line = strings.NewReplacer("{hero}", hero, "{keeper}", keeper, "{things}", things).Replace(line)
	for _, v := range "aeiou" {
		line = strings.ReplaceAll(strings.ReplaceAll(line, " a "+string(v), " an "+string(v)), "A "+string(v), "An "+string(v))
	}
	return clip(Voiced(line, hero), MaxStoryLine)
}

// wanted is what a place asks for in words: "3 shells" and "shells", or
// "2 shells and 1 pearl" and "shells and pearls".
func (n normalized) wanted(finds []int) (counted, things string) {
	var kinds []int
	each := map[int]int{}
	for _, k := range finds {
		if each[k]++; each[k] == 1 {
			kinds = append(kinds, k)
		}
	}
	if len(kinds) == 1 {
		name := n.Goodies[kinds[0]].Name
		if len(finds) != 1 {
			name = plural(name)
		}
		return fmt.Sprintf("%d %s", len(finds), name), name
	}
	var some, names []string
	for _, k := range kinds {
		name := n.Goodies[k].Name
		names = append(names, plural(name))
		if each[k] != 1 {
			name = plural(name)
		}
		some = append(some, fmt.Sprintf("%d %s", each[k], name))
	}
	if counted, things = andList(some), andList(names); len(counted) > 48 || len(things) == 0 {
		return fmt.Sprintf("%d things", len(finds)), "things"
	}
	return counted, things
}

// andList is "a, b and c".
func andList(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// sentences starts every sentence with a capital.
func sentences(line string) string {
	start := true
	return strings.Map(func(r rune) rune {
		switch {
		case r == '!' || r == '?' || r == '.':
			start = true
		case start && unicode.IsLetter(r):
			start = false
			return unicode.ToUpper(r)
		case !unicode.IsSpace(r) && r != '"' && r != '\'':
			start = false
		}
		return r
	}, line)
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// the names a place in a sentence.
func the(name string) string {
	name = lowerFirst(name)
	if !strings.HasPrefix(name, "the ") {
		name = "the " + name
	}
	return name
}

func lowerFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToLower(r)) + s[n:]
}
