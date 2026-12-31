package recipe

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"slices"
	"strings"

	"doodlequest/internal/gameir"
)

// Adventure is one kind of adventure: what there is to do in each place of a
// journey, what gets in the way and how it ends. Every kind goes through the
// same places (places.go) with the same cast, and counts everything on the
// same variable, so a trail, a creator's pictures and their story work with
// all of them.
type Adventure struct {
	ID   string
	Name string
	// Blurb is what a creator reads when they pick it.
	Blurb string
	// Hazards says it is no game without trouble.
	Hazards bool
	// Words are what a creator says or shows when this is what they mean.
	Words []string
	// Pitch and Titles name a game of this kind, with {hero}, {things} and
	// {trouble}, and in titles {Hero}, {Things} and {Trouble}.
	Pitch  string
	Titles []string
	// Label is the goal on the start card, and Hint how to play it.
	Label, Hint string
	// lines are what is said on the way, a set or more of them: a game takes
	// one set, by its title.
	lines []adventureLines
	// place puts down what there is to do in one place, and returns what
	// happens when it is done, before the ways on open.
	place func(v *visit) []gameir.Action
}

// adventureLines are the words of one kind of adventure: when it begins, on
// arriving in a place and in the last one, when a place is done, when
// trouble strikes, and how it ends.
type adventureLines struct {
	Start, Place, Last, Ready, Oops, Win, Lose string
}

// The kinds of adventure. Friends came first, and is what a recipe that
// names none plays.
const (
	Friends  = "friends"
	Escape   = "escape"
	Chase    = "chase"
	Treasure = "treasure"
	Mystery  = "mystery"
	Night    = "night"
	Course   = "course"
	Rescue   = "rescue"
	Boss     = "boss"
)

var adventureList []Adventure

func init() {
	adventureList = []Adventure{
		{ID: Escape, Name: "Great escape", Blurb: "Gather what opens the gate and stay out of the guard's light.", Hazards: true, place: escapePlace,
			Words:  []string{"escape", "prison", "jail", "locked", "sneak", "break out", "key", "door", "gate", "fence", "cage"},
			Pitch:  "{hero} has to get out. Gather the {things}, stay out of the light and slip through the gate!",
			Titles: []string{"{Hero}'s Great Escape", "{Hero} Sneaks Out"}, Label: "Slip out through every gate", Hint: "Touch where to go. Stay out of the light",
			lines: []adventureLines{{
				Start: "Shh! {hero} has a plan. {n} {things} will open the gate.", Place: "Now {place}. Tiptoe, tiptoe!", Last: "The very last gate! {place} is the way to freedom.",
				Ready: "Click! The gate is open. Go, go, go!", Oops: "Spotted! Back to the start. Try that again, quietly.",
				Win: "Out at last! {hero} is free!", Lose: "Caught! There is always another plan."}}},
		{ID: Chase, Name: "Big chase", Blurb: "Something big is right behind you. Grab things and get away.", Hazards: true, place: chasePlace,
			Words:  []string{"chase", "chasing", "run away", "running", "giant", "behind", "fast", "hurry", "flee"},
			Pitch:  "A giant {foe} is right behind {hero}. Grab the {things} and keep moving!",
			Titles: []string{"Run, {Hero}, Run!", "{Hero} and the Very Big {Foe}"}, Label: "Get away from the giant {foe}", Hint: "Touch where to go, and keep moving",
			lines: []adventureLines{{
				Start: "What a quiet day. {hero} is picking up {things}. Wait, what was that?", Place: "Through {place}, quick! It is still coming!", Last: "One last dash, through {place}!",
				Ready: "That's all of them! Run for the exit!", Oops: "Bumped! Up you get, and keep running!",
				Win: "Phew! {hero} got clean away!", Lose: "Too slow this time! Ready, steady, go again?"}}},
		{ID: Mystery, Name: "Whodunit", Blurb: "Follow the clues, then point at who did it.", place: mysteryPlace,
			Words:  []string{"mystery", "clue", "detective", "secret", "suspect", "who", "missing", "hidden", "magnifying glass", "footprint"},
			Pitch:  "Somebody took the {things}! Look for clues, remember who is in the clear, and find out who did it.",
			Titles: []string{"Who Took the {Things}?", "Detective {Hero}"}, Label: "Find out who took the {things}", Hint: "Touch where to look. Remember who is in the clear",
			lines: []adventureLines{{
				Start: "The {things} are gone! {hero} is on the case. Look inside everything.", Place: "More clues in {place}! Look closely.", Last: "Everybody is here. Who took the {things}?",
				Ready: "A clue! It was not {suspect}.", Oops: "Ouch! Even detectives get bumped.",
				Win: "Case closed! They were for a surprise party!", Lose: "Not this time, detective. Look again?"}}},
		{ID: Course, Name: "Obstacle course", Blurb: "Cross lane after lane of moving trouble.", Hazards: true, place: coursePlace,
			Words:  []string{"obstacle", "course", "obby", "parkour", "jump", "climb", "race", "traffic", "road", "bridge", "track"},
			Pitch:  "Lane after lane of moving {trouble}, and {hero} has to get across. Watch, wait, go!",
			Titles: []string{"{Hero}'s Wobbly Way", "{Hero} Makes It Across"}, Label: "Make it across every place", Hint: "Touch where to go. Watch, wait, then go",
			lines: []adventureLines{{
				Start: "Ready, {hero}? Wait for a gap, then go!", Place: "They are quicker in {place}. Wait for it!", Last: "The last crossing! {place} is the trickiest of all.",
				Ready: "Got everything! Over to the other side!", Oops: "Bonk! Back to the start line.",
				Win: "Across the line! What a course!", Lose: "So close! Dust yourself off and go again."}}},
		{ID: Boss, Name: "Monster lair", Blurb: "Gather what you need, then face the giant at the end.", Hazards: true, place: bossPlace,
			Words:  []string{"monster", "boss", "dragon", "dungeon", "battle", "fight", "castle", "knight", "sword", "beast", "cave", "dinosaur"},
			Pitch:  "A giant {foe} is in a terrible mood. {hero} gathers {things} and goes to cheer it up.",
			Titles: []string{"{Hero} and the Grumpy Giant", "The Giant {Foe}"}, Label: "Cheer up the giant {foe}", Hint: "Touch where to go. Get past the giant",
			lines: []adventureLines{{
				Start: "Hear that grumbling? A giant {foe} is hungry. {hero} knows what it likes: {things}!", Place: "The grumbling gets louder in {place}.", Last: "There it is! Quick, bring it the {things}!",
				Ready: "Good, that is plenty. Onward!", Oops: "Whoa! Watch those big feet.",
				Win: "It was only hungry! Best friends forever.", Lose: "Still grumpy! Bring some more?"}}},
		{ID: Night, Name: "Until dawn", Blurb: "Stay up all night. Lights keep the creatures away.", Hazards: true, place: nightPlace,
			Words:  []string{"night", "dark", "survive", "survival", "camp", "camping", "tent", "campfire", "torch", "lantern", "moon", "sleepover"},
			Pitch:  "It is dark, and the {trouble} are awake. {hero} lights up the {things} to keep them away until morning.",
			Titles: []string{"{Hero} Stays Up All Night", "The Longest Night of {Hero}"}, Label: "Stay up until morning", Hint: "Touch where to go. Light things up before trouble comes close",
			lines: []adventureLines{{
				Start: "It is getting dark. The {things} glow, and the {trouble} do not like that!", Place: "It is dark in {place} too. Keep the lights on!", Last: "The last night, and the longest. Nearly morning!",
				Ready: "The sun is up! They all went home to bed.", Oops: "Boo! It gave {hero} a fright.",
				Win: "Good morning, {hero}! You did it!", Lose: "Yawn! Have a nap and try again."}}},
		{ID: Treasure, Name: "Treasure hunt", Blurb: "Read the map, remember it, and dig in the right spots.", place: treasurePlace,
			Words:  []string{"treasure", "map", "dig", "digging", "pirate", "buried", "chest", "gold", "island", "x marks the spot"},
			Pitch:  "An old map shows where to dig, but {hero} has to remember it. Find the {things} and the treasure chest!",
			Titles: []string{"{Hero} and the Treasure Map", "{Hero} Digs for Treasure"}, Label: "Find the treasure chest", Hint: "Look at the map, remember the crosses, then dig",
			lines: []adventureLines{{
				Start: "An old map! The crosses show where {n} {things} are buried.", Place: "The map leads to {place}. Remember the crosses!", Last: "The treasure is very close now. One more map!",
				Ready: "That is all of them! On to the next cross.", Oops: "Oops! Somebody was sleeping in there.",
				Win: "The chest is full of gold! Well dug, {hero}!", Lose: "Wrong spots! Look at the map again?"}}},
		{ID: Rescue, Name: "Rescue", Blurb: "Bring the lost ones home, one at a time.", place: rescuePlace,
			Words:  []string{"rescue", "save", "lost", "help", "firefighter", "fire truck", "ambulance", "baby", "bring home", "carry", "nest"},
			Pitch:  "The {things} are lost and far from home. {hero} carries them back, one at a time.",
			Titles: []string{"{Hero} to the Rescue", "{Hero} Brings Them Home"}, Label: "Bring the lost {things} home", Hint: "Touch where to go. Carry one home at a time",
			lines: []adventureLines{{
				Start: "{keeper} is worried. {n} {things} are lost! Carry them home, one by one.", Place: "More are lost in {place}. {keeper} is waiting for them.", Last: "The last lost ones are in {place}!",
				Ready: "Everybody is home. Thank you, {hero}!", Oops: "Eek! It slipped away. Go and get it back!",
				Win: "Everyone is home and safe. Hooray, {hero}!", Lose: "Don't worry, they are still waiting for you."}}},
		{ID: Friends, Name: "Helping friends", Blurb: "Meet someone in every place and find what they need.",
			Words: []string{"friend", "friends", "help", "together", "party", "family", "visit", "walk"},
			Pitch: "{hero} goes from place to place and finds what every friend needs.", Titles: []string{"{Hero}'s Big Adventure"}},
	}
	for _, a := range adventureList {
		AdventureIDs = append(AdventureIDs, a.ID)
	}
}

// AdventureIDs are the accepted kinds of adventure, the most popular first
// (docs/ADVENTURE.md says what that rests on).
var AdventureIDs []string

// Adventures returns the kinds of adventure, the most popular first.
func Adventures() []Adventure { return append([]Adventure(nil), adventureList...) }

// LookupAdventure returns a kind of adventure; "" is Friends.
func LookupAdventure(id string) (Adventure, bool) {
	if id == "" {
		id = Friends
	}
	for _, a := range adventureList {
		if a.ID == id {
			return a, true
		}
	}
	return Adventure{}, false
}

// Suits reports whether this kind can be played with, or without, trouble.
func (a Adventure) Suits(hazards bool) bool { return hazards || !a.Hazards }

// kind is the adventure a normalized recipe plays.
func (n normalized) kind() Adventure {
	a, _ := LookupAdventure(n.Adventure)
	return a
}

// AdventureTitle, AdventurePitch and AdventureEnds are the words of a game of
// this kind around its cast.
func (r *Recipe) AdventureTitle() string {
	a, ok := LookupAdventure(r.Adventure)
	if !ok || a.ID == Friends {
		return ""
	}
	seed := r.adventureSeed("title")
	// A long name is worth less than one that fits.
	for i := range a.Titles {
		if t := r.adventureWords(a.Titles[(int(seed%97)+i)%len(a.Titles)]); len(t) <= 40 {
			return t
		}
	}
	return clip(r.adventureWords(a.Titles[0]), maxTitle)
}

// AdventurePitch is what the game is about, in a sentence or two.
func (r *Recipe) AdventurePitch() string {
	a, _ := LookupAdventure(r.Adventure)
	if a.ID == Friends {
		return ""
	}
	return clip(r.adventureWords(a.Pitch), maxPitch)
}

// AdventureEnds are what winning and losing say.
func (r *Recipe) AdventureEnds() (win, lose string) {
	a, _ := LookupAdventure(r.Adventure)
	if a.ID == Friends {
		return "", ""
	}
	l := a.lines[r.adventureSeed("lines")%uint64(len(a.lines))]
	return clip(r.adventureWords(l.Win), maxLine), clip(r.adventureWords(l.Lose), maxLine)
}

// adventureSeed is a number that is always the same for the same game.
func (r *Recipe) adventureSeed(of string) uint64 {
	h := fnv.New64a()
	fmt.Fprint(h, of, r.Adventure, r.Hero.Name, r.Scene)
	for _, g := range r.Goodies {
		fmt.Fprint(h, "|", g.Name)
	}
	return h.Sum64() >> 1
}

func (r *Recipe) adventureWords(line string) string {
	hero := Spoken(r.Hero.Name)
	things, trouble := "things", "trouble"
	if len(r.Goodies) > 0 {
		things = plural(r.Goodies[0].Name)
	}
	if len(r.Hazards) > 0 {
		trouble = plural(r.Hazards[0].Name)
	}
	title := func(s string) string {
		words := strings.Fields(s)
		for i := range words {
			words[i] = upperFirst(words[i])
		}
		return strings.Join(words, " ")
	}
	line = strings.NewReplacer("{hero}", hero, "{things}", things, "{trouble}", trouble, "{foe}", r.foe().Name,
		"{Hero}", title(strings.TrimPrefix(hero, "the ")), "{Things}", title(things), "{Trouble}", title(trouble), "{Foe}", title(r.foe().Name)).Replace(line)
	return Voiced(line, hero)
}

// foe is who chases the hero, or waits in the lair: the last trouble there
// is, so that the others are met on the way.
func (r *Recipe) foe() Actor {
	if len(r.Hazards) == 0 {
		return Actor{Name: "monster"}
	}
	return r.Hazards[len(r.Hazards)-1]
}

// How big things are, and how much they get in the way, in kinds other than
// Friends.
const (
	foeSize     = 118.0
	giantSize   = 150.0
	lightSize   = 128.0
	moundSize   = 72.0
	suspectSize = 92.0
	farAway     = -60000.0 // where something that chases waits: it never gets here from there
	carryVar    = "carrying"
	nightVar    = "night"
	countedVar  = "counted" // progress again, a step behind while it changes
)

// board is a place with everything out of the way: the hero comes in at the
// top and leaves at the bottom, and slots are where things can stand.
type board struct {
	layout
	rows  []float64
	slots [][2]float64
	spare [][2]float64 // between the slots, for a place with little room
}

func boardFor(k PlaceKind, seed uint64) board {
	b := board{layout: layoutFor(k)}
	b.size = keeperSize
	top, bottom := b.area[1]+heroWalkSize/2+6, b.area[1]+b.area[3]-heroWalkSize/2-6
	b.left, b.top = [2]float64{56, top}, [2]float64{195, top}
	b.right, b.down = [2]float64{336, bottom - 4}, [2]float64{196, bottom - 4}
	if k.ID != "castle" { // its gate is in the picture
		b.gate = b.right
	}
	n := max(3, int((bottom-top)/92)+1)
	for i := 0; i < n; i++ {
		b.rows = append(b.rows, math.Round(top+float64(i)*(bottom-top)/float64(n-1)))
	}
	b.keeper = [2]float64{322, b.rows[0] + 4}
	ways := [][2]float64{b.left, b.top, b.right, b.down, b.gate, {24, b.area[1] + b.area[3] - 20}}
	for j, y := range b.rows {
		for i, x := range []float64{58, 195, 332, 126, 264} {
			p := [2]float64{x, y}
			if i > 2 && j+1 < len(b.rows) {
				p[1] = (y + b.rows[j+1]) / 2 // between the slots
			}
			switch room := nearest(p, ways); {
			case room > 92 && i < 3:
				b.slots = append(b.slots, p)
			case room > 60:
				b.spare = append(b.spare, p)
			}
		}
	}
	// A shuffle of its own for every place, so no two are alike.
	r := rand.New(rand.NewSource(int64(seed >> 1)))
	r.Shuffle(len(b.slots), func(i, j int) { b.slots[i], b.slots[j] = b.slots[j], b.slots[i] })
	return b
}

// nearest is how far p is from the nearest of them.
func nearest(p [2]float64, of [][2]float64) float64 {
	d := math.Inf(1)
	for _, q := range of {
		d = math.Min(d, math.Hypot(p[0]-q[0], p[1]-q[1]))
	}
	return d
}

// spread picks n slots, each as far from the last ones as there is, so the
// hero has to cross the place for them, keeping clear of what is given as far
// as there is room. It always finds n of them.
func (b board) spread(n int, clear float64, of ...[2]float64) [][2]float64 {
	free := func(from [][2]float64) [][2]float64 {
		return slices.DeleteFunc(slices.Clone(from), func(p [2]float64) bool { return nearest(p, of) < clear })
	}
	left := free(b.slots)
	for ; len(left) < n && clear > -20; clear -= 20 {
		left = free(append(slices.Clone(b.slots), b.spare...))
	}
	var out [][2]float64
	for len(out) < n && len(left) > 0 {
		best, far := 0, -1.0
		for i, p := range left {
			if d := nearest(p, out); d > far+1 {
				best, far = i, d
			}
			if len(out) == 0 {
				break
			}
		}
		out = append(out, left[best])
		left = slices.Delete(left, best, best+1)
	}
	return out
}

// mid is the row nearest the given share of the way down.
func (b board) mid(share float64) float64 {
	return math.Round(b.rows[0] + share*(b.rows[len(b.rows)-1]-b.rows[0]))
}

// deeds is what there is to count in a stop of this kind besides its finds.
func (a Adventure) deeds(last bool) int {
	switch {
	case a.ID == Friends, last && (a.ID == Mystery || a.ID == Treasure):
		return 1
	}
	return 0
}

// count is how many finds a stop has: a night is counted in ticks, a giant
// needs more, and at the end of a mystery there is only somebody to pick.
func (a Adventure) count(finds int, last bool) int {
	switch {
	case a.ID == Night:
		return 2*finds + 2
	case a.ID == Mystery && last:
		return 0
	case a.ID == Boss && last:
		return finds + 2
	}
	return finds
}

// dress gives every place of a journey the words and the layout of its kind
// of adventure. A creator's own pictures keep their names.
func (n normalized) dress(stops []stop) {
	a := n.kind()
	if a.ID == Friends {
		return
	}
	l := a.lines[n.adventureSeed("lines")%uint64(len(a.lines))]
	for i := range stops {
		for j := range stops[i].places {
			sp := &stops[i].places[j]
			seed := fnv.New64a()
			fmt.Fprint(seed, n.adventureSeed("board"), sp.id)
			sp.board = boardFor(sp.kind, seed.Sum64())
			sp.lay = sp.board.layout
			name := the(sp.kind.Name)
			if sp.photo > 0 {
				if name = n.photoName(sp.photo - 1); name == "this place" {
					name = "here"
				}
			}
			sp.kind.Enter, sp.kind.Done, sp.oops = l.Place, l.Ready, l.Oops
			if i == 0 {
				sp.kind.Enter = l.Start
			} else if i == len(stops)-1 {
				sp.kind.Enter = l.Last
			}
			foe := n.foe().Name
			trouble := "trouble"
			if len(n.Hazards) > 0 {
				trouble = plural(n.Hazards[0].Name)
			}
			if a.ID == Mystery && i == len(stops)-1 {
				// Nothing is left to find here, but it is still about the things.
				all := plural(n.Goodies[0].Name)
				sp.kind.Enter, sp.kind.Done = strings.ReplaceAll(sp.kind.Enter, "{things}", all), strings.ReplaceAll(sp.kind.Done, "{things}", all)
			}
			if sp.keeper != nil {
				sp.kind.Keeper = sp.keeper.Name
			} else if sp.kind.Thing || strings.HasSuffix(strings.ToLower(n.Hero.Name), sp.kind.Keeper) {
				sp.kind.Keeper = map[bool]string{true: "bunny", false: "octopus"}[sp.kind.Ground]
			}
			fill := strings.NewReplacer("{keeper}", Spoken(sp.kind.Keeper), "in {place}", inPlace(name), "{place}", name, "{foe}", foe, "{trouble}", trouble)
			sp.kind.Enter, sp.kind.Done, sp.oops = fill.Replace(sp.kind.Enter), fill.Replace(sp.kind.Done), fill.Replace(sp.oops)
		}
	}
}

func inPlace(name string) string {
	if name == "here" {
		return "here"
	}
	if name == "the moon" || name == "the tall ship" {
		return "on " + name
	}
	return "in " + name
}

// ground paints a place and everything that is only to look at.
func (v *visit) ground() {
	v.paint()
	if v.keeper != nil && v.c.n.kind().ID != Rescue {
		// Whoever the creator put here waves from the side.
		e := picture(v.name("friend"), v.c.character(*v.keeper), v.at([2]float64{v.lay.right[0] - 62, v.lay.right[1] - 66}), 70, 70, 4)
		if v.kind.ID == "castle" {
			e.Position = v.at([2]float64{306, 690})
		}
		e.Tweens = hop()
		v.c.entities = append(v.c.entities, e)
	}
}

// hazard is the art of the kth trouble of this place. All of them are met on
// the way.
func (v *visit) hazard(k int) string {
	v.used = max(v.used, k+1)
	return v.hazards[(v.from+k)%len(v.hazards)]
}

// need is how many troubles have to be here, for all of them to be met by
// the end.
func (v *visit) need() int {
	left := v.stops - v.step + 1
	return (max(0, len(v.hazards)-v.from) + left - 1) / left
}

// menace is something in the way with a body of its own.
func (v *visit) menace(part, art string, at []float64, size float64, b *gameir.Behavior, then ...gameir.Action) string {
	c, id := v.c, v.name(part)
	// What it bumps with is smaller than it looks, so a near miss is a miss.
	body := 0.8
	if size > 100 {
		body = 0.66
	}
	e := gameir.Entity{ID: id, Kind: "obstacle", AssetID: art, Position: at, Size: []float64{size * body, size * body}, ZIndex: 12, Render: look(1 / body),
		Components: []string{"collider", "physics_body"}, Physics: sensorBody(0, groupHazard), Behavior: b,
		Tweens: []gameir.Tween{wobble("scale_x", 0.94, 1.06, 380, 0)}}
	c.entities = append(c.entities, e)
	hit := append(c.hitFX("hero"), gameir.Action{Type: "change_health", Value: -1})
	if v.oops != "" {
		hit = append(hit, gameir.Action{Type: "show_text", Value: c.say(v.oops, v.spot)})
	}
	c.on("collision", id, append(hit, then...))
	v.menaces = append(v.menaces, id)
	return id
}

// again puts the hero back where they came in.
func (v *visit) again() gameir.Action { return gameir.Action{Type: "enter_place", Value: v.id} }

func far(x float64) []float64 { return []float64{x, farAway} }

func (v *visit) away(id string) gameir.Action {
	return gameir.Action{Type: "teleport_entity", Target: id, Value: []any{v.x + worldW/2, farAway}}
}

// calm puts away everything that gets in the way here.
func (v *visit) calm() []gameir.Action {
	var out []gameir.Action
	for _, id := range v.menaces {
		out = append(out, gameir.Action{Type: "destroy_entity", Target: id})
	}
	return out
}

func (v *visit) count() gameir.Action {
	return gameir.Action{Type: "add_variable", Variable: progressVar, Value: 1}
}

// counted is count where other variables change too: what happens at a count
// happens once, not every time any of them changes (compiler.at).
func (v *visit) counted() []gameir.Action {
	return []gameir.Action{v.count(), {Type: "add_variable", Variable: countedVar, Value: 1}}
}

func (v *visit) points(i int) gameir.Action {
	return gameir.Action{Type: "add_score", Target: "hero", Value: v.goodies[i%len(v.goodies)].Points}
}

// pickups puts the finds of a place in the open.
func (v *visit) pickups(at [][2]float64) {
	c := v.c
	for i, p := range at {
		e := touchable(fmt.Sprintf("%s-%d", v.name("find"), i+1), "pickup", v.arts[i%len(v.arts)], v.at(p), findSize, 5)
		e.Components = []string{"collider", "collectible", "physics_body"}
		e.Tweens = append(bob(i), wobble("offset_y", 0, -7, 700, i*130))
		c.entities = append(c.entities, e)
		c.on("collected", e.ID, append(c.catchFX(e.ID), v.points(i), gameir.Action{Type: "destroy_entity", Target: e.ID}, v.count()))
	}
}

// pace is how much faster trouble gets from the first place to the last.
func (v *visit) pace() float64 {
	speeds := map[string]float64{"calm": 0.8, "normal": 1.15, "fast": 1.3}
	return speeds[v.c.n.Pace] * (0.85 + 0.3*float64(v.step-1)/math.Max(1, float64(v.stops-1)))
}

// more reports whether a place has room for a second trouble: when the game
// is not going easy, or there are more kinds of it than places.
func (v *visit) more() bool {
	return v.c.n.Risk == "normal" || len(v.hazards) > v.stops
}

// escapePlace: a guard's light sweeps the place. Being seen costs a life and
// starts the place again, with everything found so far kept.
func escapePlace(v *visit) []gameir.Action {
	c := v.c
	lanes := []float64{v.board.mid(0.56)}
	if v.lay.area[3] > 560 {
		lanes = []float64{v.board.mid(0.36), v.board.mid(0.74)}
		if v.step == 1 && !v.more() {
			lanes = lanes[1:]
		}
	}
	for k, y := range lanes {
		light := v.menace(fmt.Sprintf("light-%d", k+1), "", v.at([2]float64{195, y}), lightSize,
			&gameir.Behavior{Type: "patrol", Speed: f64(v.pace() * (0.9 + 0.25*float64(k))), Range: f64(118)}, v.again())
		e := &c.entities[len(c.entities)-1]
		e.ZIndex, e.Tweens, e.Size = 3, nil, []float64{lightSize, lightSize} // light is what it looks
		e.Render = &gameir.Render{Alpha: f64(0.42), Shape: &gameir.Shape{Type: "circle", Fill: "#fff2a8", Stroke: "#ffd34f", StrokeWidth: f64(5)}}
		guard := picture(v.name(fmt.Sprintf("guard-%d", k+1)), v.hazard(k), v.at([2]float64{195, y}), 66, 66, 12)
		guard.Behavior = &gameir.Behavior{Type: "follow", Target: light}
		guard.Tweens = []gameir.Tween{wobble("offset_y", 0, -6, 300, 0)}
		c.entities = append(c.entities, guard)
	}
	if v.more() && len(v.hazards) > len(lanes)*v.stops {
		v.menace("trouble-1", v.hazard(len(lanes)), v.at([2]float64{195, v.board.rows[len(v.board.rows)-2]}), troubleSize,
			&gameir.Behavior{Type: "patrol", Speed: f64(v.pace()), Range: f64(90)})
	}
	v.pickups(v.board.spread(v.stop.finds, 0))
	return v.calm()
}

// chasePlace: something big comes after the hero, everywhere they go. It is
// slower than they are, so it never has to be met, but never rests.
func chasePlace(v *visit) []gameir.Action {
	c := v.c
	speed := walkSpeeds[c.n.Pace] * (0.38 + 0.16*float64(v.step-1)/math.Max(1, float64(v.stops-1)))
	if v.lay.area[3] < 560 {
		speed *= 0.82 // there is little room to get away in
	}
	// It comes from behind, and after a bump it starts again from there.
	behind := [2]float64{-150, v.lay.left[1] + 40}
	if v.below {
		behind = [2]float64{195, v.lay.top[1] - 260}
	}
	id := v.name("chaser")
	comes := send(id, v.at(behind))
	v.menace("chaser", v.foeArt, far(v.x), foeSize, &gameir.Behavior{Type: "chase", Speed: f64(speed)}, comes)
	if v.step == 1 {
		// It wakes up at the first thing that is picked up.
		c.at("chase-on", v.stop.base+1, []gameir.Action{comes, {Type: "play_sound", AssetID: c.sound(sfxBonk)}, {Type: "camera_shake", Value: 5},
			{Type: "show_text", Value: c.say("Uh-oh! A giant "+c.n.foe().Name+" is awake. Run, {hero}!", v.spot)}})
	} else {
		v.arriving = append(v.arriving, comes)
	}
	if len(c.n.Hazards) > 1 && (v.step > 1 || len(v.hazards) >= v.stops) {
		v.menace("trouble-1", v.hazard(0), v.at([2]float64{195, v.board.mid(0.55)}), troubleSize,
			&gameir.Behavior{Type: "patrol", Speed: f64(v.pace()), Range: f64(110)})
	}
	v.pickups(v.board.spread(v.stop.finds, 0))
	return v.calm()
}

// coursePlace: lanes of moving trouble from side to side, with safe rows
// between them.
func coursePlace(v *visit) []gameir.Action {
	top, bottom := v.board.rows[0], v.board.rows[len(v.board.rows)-1]
	lanes := max(1, min(3, int((bottom-top)/170)))
	gap := (bottom - top) / float64(lanes)
	safe := func(i int) float64 { return top + gap*float64(i) }
	for i := 0; i < lanes; i++ {
		y := math.Round(safe(i) + gap/2)
		speed := v.pace() * (0.9 + 0.16*float64((i+v.step)%3))
		if v.lay.area[3] < 560 {
			speed *= 0.78 // the lanes are close together
		}
		if i == lanes-1 && v.need() > lanes || i == lanes-1 && v.lay.area[3] > 560 && (v.step == v.stops || v.more() && v.step > 1) {
			for k, x := range []float64{100, 290} {
				v.menace(fmt.Sprintf("lane-%d-%d", i+1, k+1), v.hazard(i+k), v.at([2]float64{x, y}), 52, &gameir.Behavior{Type: "patrol", Speed: f64(speed), Range: f64(72)}, v.again())
			}
			continue
		}
		v.menace(fmt.Sprintf("lane-%d", i+1), v.hazard(i), v.at([2]float64{195, y}), 58, &gameir.Behavior{Type: "patrol", Speed: f64(speed), Range: f64(150)}, v.again())
	}
	// What there is to get lies on the safe rows and in the lanes, first on
	// one side and then on the other.
	var at [][2]float64
	for side := 0; side < 3; side++ {
		for i := 0; i < lanes; i++ {
			at = append(at, [2]float64{[]float64{332, 58, 195}[(i+side)%3], math.Round(safe(i+side%2) + gap/2*float64(1-side%2))})
		}
	}
	at = slices.DeleteFunc(at, func(p [2]float64) bool { return p[1] > bottom-50 && p[0] > 100 || p[1] < top+50 })
	// As many as are asked for, from the start to the far side.
	for len(at) > v.stop.finds {
		at = slices.Delete(at, len(at)/2, len(at)/2+1)
	}
	for i := len(at); i < v.stop.finds; i++ {
		at = append(at, [2]float64{[]float64{126, 264, 195}[i%3], math.Round(safe(0) + gap/2)})
	}
	v.pickups(at)
	return v.calm()
}

// nightPlace: creatures come closer in the dark, and the next light sends
// them back. It is over when the sun comes up, so there is no waiting it out
// without the lights.
func nightPlace(v *visit) []gameir.Action {
	c := v.c
	dark := picture(v.name("dark"), "", []float64{v.x + worldW/2, v.y + worldH/2}, worldW, worldH, -50)
	dark.Render = &gameir.Render{Alpha: f64(0.55), Shape: &gameir.Shape{Type: "rect", Fill: "#0b1033"}}
	c.entities = append(c.entities, dark)
	n := 1
	if v.step > 1 && v.stops > 2 || v.step > 1 && v.more() {
		n = 2
	}
	corners := [][2]float64{{-44, v.board.mid(1)}, {434, v.board.mid(0.5)}}
	var back []gameir.Action
	for k := 0; k < n; k++ {
		back = append(back, send(v.name(fmt.Sprintf("creature-%d", k+1)), v.at(corners[k])))
	}
	speed := map[string]float64{"calm": 200, "normal": 240, "fast": 215}[c.n.Pace] * (0.31 + 0.06*float64(v.step-1)/math.Max(1, float64(v.stops-1)))
	for k := 0; k < n; k++ {
		v.menace(fmt.Sprintf("creature-%d", k+1), v.hazard(k), far(v.x), troubleSize, &gameir.Behavior{Type: "chase", Speed: f64(speed * (1 + 0.12*float64(k)))}, back...)
	}
	// One light after another, round and round.
	at := v.board.spread(4, 0)
	light := func(i int) string { return v.name(fmt.Sprintf("light-%d", i%len(at)+1)) }
	for i, p := range at {
		pos := v.at(p)
		if i > 0 {
			pos = v.parked()
		}
		e := touchable(light(i), "trigger", v.arts[i%len(v.arts)], pos, findSize+4, 6)
		e.Tweens = append(bob(i), wobble("offset_y", 0, -7, 700, i*130))
		glow := ring(light(i)+"-glow", pos, 96)
		glow.Render.Visible, glow.ZIndex = nil, 3
		glow.Render.Shape.Fill = "#fff2a8"
		glow.Behavior = &gameir.Behavior{Type: "follow", Target: e.ID}
		c.entities = append(c.entities, e, glow)
		next := (i + 1) % len(at)
		actions := append(c.catchFX(e.ID), v.points(i), v.park(e.ID), send(light(next), v.at(at[next])))
		c.on("region_entered", e.ID, append(actions, back...))
	}
	for i := 1; i <= 4; i++ {
		c.at(v.name(fmt.Sprintf("dawn-%d", i)), v.stop.base+int(math.Ceil(float64(v.stop.finds*i)/4)), []gameir.Action{
			{Type: "set_alpha", Target: dark.ID, Value: []float64{0.44, 0.32, 0.18, 0}[i-1]}})
	}
	begin := append([]gameir.Action{{Type: "set_variable", Variable: nightVar, Value: v.step}}, back...)
	if v.step == 1 {
		c.at("night-on", 0, begin)
		c.rules[len(c.rules)-1].When, c.rules[len(c.rules)-1].Conditions = gameir.Condition{Event: "game_start"}, nil
	} else {
		v.arriving = append(v.arriving, begin...)
	}
	tick := nightTick
	if len(c.rules) == 0 || !slices.ContainsFunc(c.rules, func(r gameir.Rule) bool { return r.ID == fmt.Sprintf("night-%d", v.step) }) {
		c.rules = append(c.rules, gameir.Rule{ID: fmt.Sprintf("night-%d", v.step), When: gameir.Condition{Event: "timer_elapsed", Value: &tick},
			Conditions: []gameir.Predicate{{Variable: nightVar, Operator: "eq", Value: v.step}, {Variable: progressVar, Operator: "lt", Value: v.stop.base + v.stop.finds}},
			Actions:    append([]gameir.Action{{Type: "add_score", Target: "hero", Value: 1}}, v.counted()...)})
	}
	var out []gameir.Action
	for i := range at {
		out = append(out, v.park(light(i)))
	}
	return append(out, v.calm()...)
}

// nightTick is what one count of a night is, in seconds.
const nightTick = 1.5

// treasurePlace: a map lies where the hero comes in, and can be read only
// from there. Digging in the wrong spot wakes somebody up.
func treasurePlace(v *visit) []gameir.Action {
	c := v.c
	entry := v.lay.left
	if v.below {
		entry = v.lay.top
	}
	last := v.step == v.stops
	chest := v.lay.gate
	chest[1] -= 100
	if v.lay.gate[1] < v.board.mid(0.7) {
		chest = [2]float64{306, 690}
	}
	keep := [][2]float64{entry}
	if last {
		keep = append(keep, chest)
	}
	wrong := 2
	if v.more() && v.lay.area[3] > 560 {
		wrong = 3
	}
	at := v.board.spread(v.stop.finds+wrong, 108, keep...)
	wrong = len(at) - v.stop.finds
	// Which of them are right is a shuffle too: the far ones are not always it.
	order := rand.New(rand.NewSource(int64(c.n.adventureSeed(v.id) >> 1))).Perm(len(at))

	// The map is this very place, drawn small.
	const w, h = 150.0, 176.0
	mx, my := 292.0, v.lay.area[1]-104.0
	if v.lay.area[1] < 300 {
		mx, my = 292, v.lay.area[1]+76
	}
	if v.below {
		mx = 312
	}
	sheet := []gameir.Entity{picture(v.name("map-sheet"), "", v.at([2]float64{mx, my}), w, h, 30)}
	sheet[0].Render = &gameir.Render{Shape: &gameir.Shape{Type: "rounded_rect", Fill: "#f3dfae", Stroke: "#7a4a21", StrokeWidth: f64(5), CornerRadius: f64(12)}}
	small := func(p [2]float64) []float64 {
		fy := (p[1] - v.board.rows[0]) / math.Max(1, v.board.rows[len(v.board.rows)-1]-v.board.rows[0])
		return v.at([2]float64{mx + (p[0]-195)/137*(w/2-24), my - h/2 + 24 + fy*(h-48)})
	}
	you := picture(v.name("map-you"), c.heroArt, small(entry), 30, 30, 32)
	sheet = append(sheet, you)
	for i, p := range at {
		mark := picture(fmt.Sprintf("%s-%d", v.name("map-spot"), i+1), "", small(p), 14, 14, 31)
		mark.Render = &gameir.Render{Shape: &gameir.Shape{Type: "circle", Fill: "#b98a52"}}
		if order[i] < v.stop.finds {
			mark.AssetID, mark.Render, mark.Size = c.stock("red cross", "prop"), nil, []float64{34, 34}
			mark.Tweens = []gameir.Tween{wobble("scale", 0.9, 1.15, 420, i*90)}
		}
		sheet = append(sheet, mark)
	}
	open, fold := []gameir.Action{}, []gameir.Action{}
	for _, e := range sheet {
		if v.step > 1 {
			e = hidden(e)
		}
		c.entities = append(c.entities, e)
		open, fold = append(open, show(e.ID)), append(fold, hide(e.ID))
	}
	scroll := picture(v.name("map-here"), c.stock("treasure map", "prop"), v.at([2]float64{entry[0], entry[1] + 46}), 54, 54, 2)
	zone := touchable(v.name("hello"), "trigger", "", v.at(entry), 64, 0)
	zone.Render = &gameir.Render{Visible: boolp(false)}
	c.entities = append(c.entities, scroll, ring(v.name("map-ring"), v.at(entry), 118), zone)
	c.entities[len(c.entities)-2].Render.Visible = nil
	c.on("region_entered", zone.ID, open)
	c.on("region_exited", zone.ID, fold)
	c.rules[len(c.rules)-1].ID = "off-" + zone.ID
	v.arriving = append(v.arriving, open...)

	nth := 0
	for i, p := range at {
		pos := v.at(p)
		right := order[i] < v.stop.finds
		part := map[bool]string{true: "mound", false: "decoy"}[right]
		m := touchable(fmt.Sprintf("%s-%d", v.name(part), i+1), "trigger", c.stock("dirt mound", "prop"), pos, moundSize*0.32, 4)
		m.Render = look(1 / 0.32)
		hole := hidden(picture(fmt.Sprintf("%s-%d", v.name("hole"), i+1), c.stock("dug hole", "prop"), pos, moundSize, moundSize, 4))
		c.entities = append(c.entities, m, hole)
		dug := []gameir.Action{show(hole.ID), v.park(m.ID)}
		if right {
			inside := hidden(picture(fmt.Sprintf("%s-%d", v.name("inside"), i+1), v.arts[nth%len(v.arts)], []float64{pos[0], pos[1] - 16}, 42, 42, 6))
			inside.Tweens = []gameir.Tween{wobble("offset_y", 0, -8, 420, 0)}
			c.entities = append(c.entities, inside)
			c.on("region_entered", m.ID, append(append(c.catchFX(m.ID), v.points(nth), show(inside.ID)), append(dug, v.count())...))
			nth++
			continue
		}
		if len(v.hazards) == 0 {
			c.on("region_entered", m.ID, append([]gameir.Action{{Type: "play_sound", AssetID: c.sound(sfxPop)}, {Type: "show_text", Value: "Only an old sock! Look at the map again."}}, dug...))
			continue
		}
		who := hidden(picture(fmt.Sprintf("%s-%d", v.name("sleeper"), i+1), v.hazard(i), []float64{pos[0], pos[1] - 20}, troubleSize, troubleSize, 7))
		who.Tweens = hop()
		c.entities = append(c.entities, who)
		c.on("region_entered", m.ID, append(append(append(c.hitFX("hero"), gameir.Action{Type: "change_health", Value: -1},
			gameir.Action{Type: "show_text", Value: c.say(v.oops, v.spot)}), dug...), show(who.ID)))
	}
	if len(v.hazards) > 0 && v.step > 1 {
		v.menace("trouble-1", v.hazard(0), v.at([2]float64{195, v.board.mid(0.5)}), troubleSize, &gameir.Behavior{Type: "patrol", Speed: f64(v.pace()), Range: f64(120)})
	}
	if !last {
		return v.calm()
	}
	// The chest is there from the start, and opens at the very end.
	at2 := v.at(chest)
	shut := picture(v.name("chest-shut"), c.stock("treasure chest", "prop"), at2, 100, 100, 5)
	full := hidden(picture(v.name("chest-open"), c.stock("open treasure chest", "prop"), at2, 104, 104, 5))
	full.Tweens = []gameir.Tween{wobble("scale", 1, 1.06, 420, 0)}
	lid := touchable(v.name("chest"), "trigger", "", v.parked(), 70, 0)
	lid.Render = &gameir.Render{Visible: boolp(false)}
	c.entities = append(c.entities, ring(v.name("chest-ring"), at2, 122), shut, full, lid)
	c.on("region_entered", lid.ID, []gameir.Action{{Type: "emit_particles", Target: lid.ID, Value: 30}, {Type: "play_sound", AssetID: c.sound(sfxChime)},
		{Type: "add_score", Target: "hero", Value: 5}, hide(shut.ID), hide(v.name("chest-ring")), show(full.ID), v.park(lid.ID), v.count()})
	c.at(v.name("chest-ready"), v.stop.base+v.stop.finds, append(v.calm(), show(v.name("chest-ring")), send(lid.ID, at2),
		gameir.Action{Type: "show_text", Value: "The treasure chest! What is inside?"}))
	v.kind.Done = "Gold, gold, gold! Now for the way home."
	return nil
}

// rescuePlace: what is lost follows one at a time, and gets away again when
// trouble strikes.
func rescuePlace(v *visit) []gameir.Action {
	c := v.c
	art := ""
	if v.keeper != nil {
		art = c.character(*v.keeper)
	} else {
		art = c.character(Actor{Name: v.kind.Keeper})
	}
	home := v.at(v.lay.keeper)
	k := picture(v.name("keeper"), art, home, v.lay.size*0.9, v.lay.size*0.9, 4)
	k.Tweens = breathe()
	// It is there only while something is carried, so that coming close with
	// it always counts.
	spot := touchable(v.name("home"), "trigger", "", v.parked(), v.lay.size*0.6, 0)
	spot.Render = &gameir.Render{Visible: boolp(false)}
	c.entities = append(c.entities, ring(v.name("home-ring"), home, v.lay.size+22), k, spot)
	at := v.board.spread(v.stop.finds, 120, v.lay.keeper)
	nobody := gameir.Action{Type: "set_variable", Variable: carryVar, Value: 0}
	if len(v.hazards) > 0 {
		y := v.board.mid(0.52)
		v.menace("trouble-1", v.hazard(0), v.at([2]float64{195, y}), troubleSize, &gameir.Behavior{Type: "patrol", Speed: f64(v.pace()), Range: f64(118)})
		if v.more() || v.lay.area[3] > 560 && v.step > 1 {
			v.menace("trouble-2", v.hazard(1), v.at([2]float64{195, v.board.mid(0.82)}), troubleSize, &gameir.Behavior{Type: "patrol", Speed: f64(v.pace() * 1.25), Range: f64(100)})
		}
	}
	bumps := slices.Clone(v.menaces)
	for i, p := range at {
		id := fmt.Sprintf("%s-%d", v.name("lost"), i+1)
		ride, safe := fmt.Sprintf("%s-%d", v.name("riding"), i+1), fmt.Sprintf("%s-%d", v.name("safe"), i+1)
		pos, thing := v.at(p), v.arts[i%len(v.arts)]
		e := touchable(id, "trigger", thing, pos, findSize+2, 5)
		e.Tweens = []gameir.Tween{wobble("rotation", -9, 9, 260, i*120)}
		r := hidden(picture(ride, thing, pos, 40, 40, 21))
		r.Behavior = &gameir.Behavior{Type: "follow", Target: "hero"}
		r.Tweens = []gameir.Tween{wobble("offset_y", -56, -62, 300, 0)}
		in := hidden(picture(safe, thing, v.at([2]float64{v.lay.keeper[0] - 46 - 34*float64(i%2), v.lay.keeper[1] + 30 - 38*float64(i/2)}), 36, 36, 6))
		in.Tweens = hop()
		c.entities = append(c.entities, e, r, in)
		me := i + 1
		carrying := gameir.Predicate{Variable: carryVar, Operator: "eq", Value: me}
		when := func(id string, w gameir.Condition, is gameir.Predicate, do ...gameir.Action) {
			c.rules = append(c.rules, gameir.Rule{ID: id, When: w, Conditions: []gameir.Predicate{is}, Actions: do})
		}
		touch := func(target string) gameir.Condition {
			return gameir.Condition{Event: "region_entered", Source: "hero", Target: target}
		}
		when("bring-"+id, touch(spot.ID), carrying, append(append(c.catchFX(spot.ID), nobody, v.park(spot.ID), hide(ride), show(safe), hide(v.name("home-ring")), v.points(i)), v.counted()...)...)
		when("lift-"+id, touch(id), gameir.Predicate{Variable: carryVar, Operator: "eq", Value: 0},
			gameir.Action{Type: "play_sound", AssetID: c.sound(sfxPop)}, gameir.Action{Type: "set_variable", Variable: carryVar, Value: me}, v.park(id), send(spot.ID, home), show(ride), show(v.name("home-ring")))
		for _, m := range bumps {
			when("drop-"+id+"-"+m, gameir.Condition{Event: "collision", Source: "hero", Target: m}, carrying, nobody, v.park(spot.ID), hide(ride), hide(v.name("home-ring")), send(id, pos))
		}
	}
	return v.calm()
}

// bossPlace: what the giant likes is gathered on the way, with the usual
// trouble about. In the last place the giant itself is in the way, and every
// bite makes it smaller and friendlier.
func bossPlace(v *visit) []gameir.Action {
	c := v.c
	if v.step < v.stops {
		first := len(v.hazards) > v.stops-2
		if v.step > 1 || first {
			v.menace("trouble-1", v.hazard(0), v.at([2]float64{195, v.board.mid(0.4)}), troubleSize, &gameir.Behavior{Type: "patrol", Speed: f64(v.pace()), Range: f64(120)})
		}
		if v.step > 1 && v.more() || len(v.hazards) > v.stops-1 {
			v.menace("trouble-2", v.hazard(1), v.at([2]float64{195, v.board.mid(0.8)}), troubleSize, &gameir.Behavior{Type: "patrol", Speed: f64(v.pace() * 1.25), Range: f64(104)})
		}
		v.pickups(v.board.spread(v.stop.finds, 0))
		return v.calm()
	}
	y := v.board.mid(0.5)
	giant := v.menace("giant", v.foeArt, v.at([2]float64{195, y}), giantSize, &gameir.Behavior{Type: "patrol", Speed: f64(v.pace() * 0.95), Range: f64(104)})
	c.entities[len(c.entities)-1].ZIndex = 14
	top, bottom := v.board.rows[0], v.board.rows[len(v.board.rows)-1]
	var at [][2]float64
	for i := 0; i < v.stop.finds; i++ {
		// First on one side of it and then on the other.
		p := [2]float64{[]float64{332, 58, 195}[i%3], bottom}
		if i%2 == 1 {
			p = [2]float64{[]float64{195, 332, 58}[i%3], top}
		}
		if p[1] == bottom && p[0] > 300 && v.kind.ID != "castle" {
			p[0] = 262
		}
		at = append(at, p)
	}
	name := func(i int) string { return fmt.Sprintf("%s-%d", v.name("find"), i+1) }
	for i, p := range at {
		pos := v.at(p)
		if i > 0 {
			pos = v.parked()
		}
		e := touchable(name(i), "pickup", v.arts[i%len(v.arts)], pos, findSize+4, 5)
		e.Components = []string{"collider", "collectible", "physics_body"}
		e.Tweens = append(bob(i), wobble("offset_y", 0, -7, 700, 0))
		c.entities = append(c.entities, e)
		actions := append(c.catchFX(e.ID), v.points(i), gameir.Action{Type: "emit_particles", Target: giant, Value: 18},
			gameir.Action{Type: "scale_entity", Target: giant, Value: math.Round(100*(1-0.45*float64(i+1)/float64(len(at)))) / 100}, gameir.Action{Type: "destroy_entity", Target: e.ID})
		if i+1 < len(at) {
			actions = append(actions, send(name(i+1), v.at(at[i+1])))
		}
		c.on("collected", e.ID, append(actions, v.count()))
	}
	pal := hidden(picture(v.name("pal"), v.foeArt, v.at([2]float64{195, y}), 96, 96, 6))
	pal.Tweens = hop()
	c.entities = append(c.entities, pal)
	v.kind.Done = "Look at that smile! It was only hungry."
	return append(v.calm(), show(pal.ID), gameir.Action{Type: "emit_particles", Target: pal.ID, Value: 30})
}

// suspects are who might have done it: the creator's own friends first, then
// whoever lives on the way. There is one more than can be cleared, so at the
// end somebody has to be remembered.
func (c *compiler) suspects(stops int) []Actor {
	var out []Actor
	taken := map[string]bool{strings.ToLower(c.n.Hero.Name): true}
	add := func(a Actor) {
		if name := strings.ToLower(a.Name); len(out) < min(stops+1, 5) && !taken[name] && !strings.HasSuffix(strings.ToLower(c.n.Hero.Name), name) {
			taken[name] = true
			out = append(out, a)
		}
	}
	for _, k := range c.n.Keepers() {
		add(*k)
	}
	pool := []string{"bear", "penguin", "octopus", "robot", "frog", "unicorn", "dragon", "seahorse"}
	from := int(c.n.adventureSeed("suspects") % uint64(len(pool)))
	for i := range pool {
		add(Actor{Name: pool[(from+i)%len(pool)]})
	}
	return out
}

func (c *compiler) character(a Actor) string {
	if a.Sprite != "" {
		return c.sprite(a, a.Sprite, "keeper")
	}
	return c.stock(a.Name, "keeper")
}

// mysteryPlace: clues are hidden, and each place clears somebody. At the end
// everybody stands there, and the player has to know who is left.
func mysteryPlace(v *visit) []gameir.Action {
	c := v.c
	who := c.suspects(v.stops)
	guilty := int(c.n.adventureSeed("guilty") % uint64(len(who)))
	// The others are cleared in an order of their own.
	var clear []int
	for i := range who {
		if j := (guilty + 1 + i) % len(who); j != guilty {
			clear = append(clear, j)
		}
	}
	if v.step == v.stops {
		return v.lineup(who, guilty)
	}
	out := v.search()
	// A row of faces, and a cross over whoever it was not. It is gone in the
	// next place, so it has to be remembered.
	y := v.lay.area[1] - 60
	if y < 150 {
		y = 150
	}
	gap := 64.0
	x0 := 195 - gap*float64(len(who)-1)/2
	band := picture(v.name("row"), "", v.at([2]float64{195, y}), gap*float64(len(who))+12, 66, 24)
	band.Render = &gameir.Render{Shape: &gameir.Shape{Type: "rounded_rect", Fill: "#ffffff", Stroke: "#2b2140", StrokeWidth: f64(3), CornerRadius: f64(22)}}
	if c.n.style.ID == "neon" {
		band.Render.Shape.Fill, band.Render.Shape.Stroke = "#1b1238", "#62e6ff"
	}
	c.entities = append(c.entities, band)
	for i, a := range who {
		at := v.at([2]float64{x0 + gap*float64(i), y})
		c.entities = append(c.entities, picture(fmt.Sprintf("%s-%d", v.name("face"), i+1), c.character(a), at, 48, 48, 25))
		if i == clear[(v.step-1)%len(clear)] {
			x := hidden(picture(v.name("cleared"), c.stock("red cross", "prop"), at, 54, 54, 26))
			x.Tweens = []gameir.Tween{wobble("scale", 0.92, 1.12, 420, 0)}
			c.entities = append(c.entities, x)
			out = append(out, show(x.ID), gameir.Action{Type: "emit_particles", Target: x.ID, Value: 14})
			v.kind.Done = strings.ReplaceAll(v.kind.Done, "{suspect}", Spoken(a.Name))
		}
	}
	return append(out, v.calm()...)
}

// search hides the clues, and puts something in the way.
func (v *visit) search() []gameir.Action {
	c := v.c
	cover := v.kind.Cover
	if cover == "" {
		cover = "present"
		if !v.kind.Ground {
			cover = "clam"
		}
	}
	at := v.board.spread(v.stop.finds+1, 0)
	empty := int(c.n.adventureSeed(v.id) % uint64(len(at)))
	nth := 0
	for i, p := range at {
		pos := v.at(p)
		e := touchable(fmt.Sprintf("%s-%d", v.name("cover"), i+1), "trigger", c.stock(cover, "prop"), pos, coverSize*0.8, 5)
		e.Render = look(1.25)
		e.Tweens = []gameir.Tween{wobble("rotation", -4, 4, 460, i*210)}
		open := hidden(picture(fmt.Sprintf("%s-%d", v.name("opened"), i+1), c.stock("open "+cover, "prop"), pos, coverSize, coverSize, 5))
		c.entities = append(c.entities, e, open)
		if i == empty {
			c.on("region_entered", e.ID, []gameir.Action{{Type: "emit_particles", Target: e.ID, Value: 5}, {Type: "play_sound", AssetID: c.sound(sfxPop)},
				{Type: "show_text", Value: "No clue in this one!"}, show(open.ID), v.park(e.ID)})
			continue
		}
		inside := hidden(picture(fmt.Sprintf("%s-%d", v.name("inside"), i+1), v.arts[nth%len(v.arts)], []float64{pos[0], pos[1] - 8}, 38, 38, 6))
		inside.Tweens = []gameir.Tween{wobble("offset_y", 0, -8, 420, 0)}
		c.entities = append(c.entities, inside)
		c.on("region_entered", e.ID, append(c.catchFX(e.ID), v.points(nth), show(open.ID), show(inside.ID), v.park(e.ID), v.count()))
		nth++
	}
	if len(v.hazards) > 0 {
		v.menace("trouble-1", v.hazard(0), v.at([2]float64{195, v.board.mid(0.5)}), troubleSize, &gameir.Behavior{Type: "patrol", Speed: f64(v.pace()), Range: f64(120)})
		if v.more() || v.need() > 1 {
			v.menace("trouble-2", v.hazard(1), v.at([2]float64{195, v.board.mid(0.82)}), troubleSize, &gameir.Behavior{Type: "patrol", Speed: f64(v.pace() * 1.25), Range: f64(100)})
		}
	}
	return nil
}

// lineup stands everybody up. Pointing at the wrong one costs a life, and
// they go home.
func (v *visit) lineup(who []Actor, guilty int) []gameir.Action {
	c := v.c
	if v.need() > 0 {
		v.menace("trouble-1", v.hazard(0), v.at([2]float64{195, v.board.mid(0.5)}), troubleSize*0.8, &gameir.Behavior{Type: "patrol", Speed: f64(v.pace() * 0.8), Range: f64(120)})
	}
	at := v.board.spread(len(who), 0)
	for i, a := range who {
		pos := v.at(at[i])
		part := "suspect"
		if i == guilty {
			part = "culprit"
		}
		id := fmt.Sprintf("%s-%d", v.name(part), i+1)
		e := touchable(id, "trigger", c.character(a), pos, suspectSize*0.55, 5)
		e.Render = look(1 / 0.55)
		e.Tweens = breathe()
		c.entities = append(c.entities, e)
		if i == guilty {
			found := hidden(picture(id+"-found", c.character(a), pos, suspectSize*1.1, suspectSize*1.1, 6))
			found.Tweens = hop()
			c.entities = append(c.entities, found)
			c.on("region_entered", id, []gameir.Action{{Type: "emit_particles", Target: id, Value: 30}, {Type: "play_sound", AssetID: c.sound(sfxChime)},
				{Type: "add_score", Target: "hero", Value: 5}, show(found.ID), v.park(id), v.count()})
			v.kind.Done = "It was " + Spoken(a.Name) + "! The " + plural(c.n.Goodies[0].Name) + " are for a surprise party!"
			continue
		}
		gone := hidden(picture(id+"-no", c.stock("red cross", "prop"), pos, 60, 60, 6))
		c.entities = append(c.entities, gone)
		no := append(c.hitFX("hero"), gameir.Action{Type: "show_text", Value: c.say("Not "+Spoken(a.Name)+"! Think back, {hero}. Who had no cross?", v.spot)}, show(gone.ID), v.park(id))
		if c.n.Lives > 0 {
			no = append(no, gameir.Action{Type: "change_health", Value: -1})
		}
		c.on("region_entered", id, no)
	}
	return v.calm()
}

// setHazards says what gets in the way in a place. Whoever chases, or waits
// in the lair, is not met before.
func (v *visit) setHazards(a Adventure, art []string) {
	v.hazards = art
	if len(art) == 0 {
		return
	}
	v.foeArt = art[len(art)-1]
	if (a.ID == Chase || a.ID == Boss) && len(art) > 1 {
		v.hazards = art[:len(art)-1]
	}
}

// met is whoever cheers for this place at the end.
func (v *visit) met() string {
	if v.keeper != nil {
		return v.c.character(*v.keeper)
	}
	return v.c.character(Actor{Name: v.kind.Keeper})
}

// arriving adds what happens on coming into a place, by whichever way.
func (c *compiler) arriving(v visit) {
	if len(v.arriving) == 0 {
		return
	}
	for _, way := range c.waysTo[v.id] {
		for part, left := 0, v.arriving; len(left) > 0; part++ {
			k := min(len(left), 16)
			c.rules = append(c.rules, gameir.Rule{ID: fmt.Sprintf("arrive-%s-%d", way, part+1),
				When: gameir.Condition{Event: "region_entered", Source: "hero", Target: way}, Actions: left[:k:k]})
			left = left[k:]
		}
	}
}

// seconds is about how long a round takes somebody who knows what to do.
func (a Adventure) seconds(stops []stop) int {
	each, place := 2.0, 3.5
	switch a.ID {
	case Night:
		each, place = nightTick, 1.5
	case Rescue:
		each = 3.2
	}
	secs := 0.0
	for _, s := range stops {
		secs += place + each*float64(s.finds)
	}
	return clampInt(int(math.Round(secs)), 10, 1200)
}
