// Package templates is the ready-made half of making a game: the guided
// questions a creator answers, the ways to play, and the art packs
// ("worlds") that fill a game when the creator brings nothing of their
// own. Two picks, a way to play and a world, are a whole game; every other
// question has a default.
//
// It adds no second generator. Ways to play are the recipe's mechanics
// (internal/recipe), looks are the styles a genre lists, and a template
// becomes a recipe through the same creative.Specifier contract, design
// checks, art stage and compiler as every other game.
package templates

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"doodlequest/internal/creative"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// Plays are the ways to play offered to a creator, in order; the first is
// the default. Each is a recipe mechanic.
var Plays = []string{"quest", "wander", "dodge", "catch", "survive", "pop", "whack", "run", "grow", "sort"}

// Advanced reports whether a way to play is one a client keeps apart, for
// creators who go looking for it. A new game is an adventure.
func Advanced(play string) bool {
	g, _, ok := recipe.LookupMechanic(play)
	return ok && g.ID != recipe.GenreAdventure
}

// MaxTitleRunes bounds a creator's own name for their game.
const MaxTitleRunes = 60

// Item is one piece of ready-made art.
type Item struct {
	// ID is its file name in art/<pack>/, or a whole reference
	// ("more/bear") when a world borrows the art of another.
	ID   string
	Name string // what players see it called
}

// Ref is where an item of this world comes from.
func (p Pack) Ref(it Item) string {
	if strings.Contains(it.ID, "/") {
		return it.ID
	}
	return p.ID + "/" + it.ID
}

// Pack is one ready-made world: a cast that plays every way to play, with
// a name for the game each time. All art is original, drawn for this
// project (art/<pack>/*.svg).
type Pack struct {
	ID      string
	Name    string
	Hero    Item
	Goodies []Item
	Hazard  Item
	Scenery Item
	// Sky is the color behind the art on a card; the game itself plays in
	// the world's painted scene (media.BackdropPNG).
	Sky  string
	Mood string
	// Titles names the game for each way to play.
	Titles map[string]string
	// Words tell the world's small story while it plays: how it opens, the
	// line near the end, and what winning and losing say. {hero},
	// {goodies} and {hazards} stand for the cast, so they fit whoever the
	// creator put in it.
	Words Words
}

// Words are the lines a ready-made game says.
type Words struct {
	Open  string // with something to catch or tap
	Dodge string // when dodging is all there is
	Mid   string // half way
	Near  string
	Win   string
	Lose  string
}

var packs = []Pack{
	{
		ID: "space", Name: "Space", Sky: "#1f2a63", Mood: "adventurous",
		Hero: Item{"rocket", "rocket"}, Goodies: []Item{{"star", "star"}, {"planet", "planet"}},
		Hazard: Item{"asteroid", "asteroid"}, Scenery: Item{"moon", "moon"},
		Titles: map[string]string{
			"dodge": "Rocket Through the Rocks", "catch": "Star Catcher Rocket", "survive": "Asteroid Rush",
			"pop": "Tap the Night Sky", "whack": "Stars, Not Asteroids",
			"quest": "Rocket's Long Way Home", "wander": "Planet Picnic",
			"run": "Meteor Lane Dash", "grow": "The Rocket That Ate the Stars", "sort": "Tidy Up the Galaxy",
		},
		Words: Words{
			Open: "Three, two, one, lift-off! {hero} needs those {goodies}.", Dodge: "Hold on tight, {hero}! {hazards} ahead!",
			Mid: "Past the moon already! Don't look down!", Near: "Home planet in sight. Keep going!", Win: "Mission complete, {hero}!", Lose: "Bumpy landing! Ready for another launch?",
		},
	},
	{
		ID: "ocean", Name: "Ocean", Sky: "#0f5e8c", Mood: "calm",
		Hero: Item{"turtle", "turtle"}, Goodies: []Item{{"shell", "shell"}, {"starfish", "starfish"}},
		Hazard: Item{"jellyfish", "jellyfish"}, Scenery: Item{"coral", "coral"},
		Titles: map[string]string{
			"dodge": "Turtle's Treasure Swim", "catch": "The Shell Collector", "survive": "Jellyfish Current",
			"pop": "Tide Pool Taps", "whack": "Mind the Jellyfish",
			"quest": "The Shell Castle", "wander": "A Swim to Remember",
			"run": "Down the Big Current", "grow": "Small Turtle, Big Sea", "sort": "Beach Day Tidy-Up",
		},
		Words: Words{
			Open: "Splash! {hero} is off to find {goodies}.", Dodge: "Swim, {hero}! Here come the {hazards}!",
			Mid: "Down where the fish glow. Keep swimming!", Near: "The reef is glowing. Nearly there!", Win: "{hero} is the star of the sea!", Lose: "Washed back to shore. Dive in again?",
		},
	},
	{
		ID: "garden", Name: "Garden", Sky: "#5fae7f", Mood: "playful",
		Hero: Item{"bunny", "bunny"}, Goodies: []Item{{"carrot", "carrot"}, {"strawberry", "strawberry"}},
		Hazard: Item{"cloud", "rain cloud"}, Scenery: Item{"mushroom", "mushroom"},
		Titles: map[string]string{
			"dodge": "Harvest Before the Rain", "catch": "Bunny's Big Harvest", "survive": "Stay Dry, Bunny",
			"pop": "Garden Pick and Tap", "whack": "Pick the Ripe Ones",
			"quest": "Over the Hill and Far", "wander": "The Lost Basket",
			"run": "Bunny's Morning Run", "grow": "The Biggest Bunny", "sort": "Market Day Baskets",
		},
		Words: Words{
			Open: "Good morning! {hero} is filling a basket with {goodies}.", Dodge: "Quick, {hero}! {hazards} are on the way!",
			Mid: "A little sun, a little rain. Halfway there!", Near: "The basket is almost full!", Win: "What a harvest, {hero}!", Lose: "Oh, soggy socks! Try once more?",
		},
	},
	{
		ID: "snack", Name: "Snacks", Sky: "#7a4fb5", Mood: "playful",
		Hero: Item{"hamster", "hamster"}, Goodies: []Item{{"cookie", "cookie"}, {"cupcake", "cupcake"}},
		Hazard: Item{"pepper", "hot pepper"}, Scenery: Item{"milk", "milk"},
		Titles: map[string]string{
			"dodge": "Sweets, Hold the Spice", "catch": "Hamster Snack Time", "survive": "Hot Pepper Storm",
			"pop": "Cookie Tap Party", "whack": "Too Hot to Tap",
			"quest": "The Candy Hill Quest", "wander": "A Sweet Little Walk",
			"run": "Late for Snack Time", "grow": "One Very Full Hamster", "sort": "The Tidy Bakery",
		},
		Words: Words{
			Open: "Snack time! {hero} smells {goodies}.", Dodge: "Watch your plate, {hero}! {hazards} everywhere!",
			Mid: "Crunch, crunch! Is there room for more?", Near: "One more bite to go!", Win: "Yum! {hero} is happily full.", Lose: "Too much! Take a sip and try again.",
		},
	},
	{
		ID: "spooky", Name: "Spooky night", Sky: "#2c1f52", Mood: "spooky",
		Hero: Item{"ghost", "little ghost"}, Goodies: []Item{{"candy", "candy"}, {"pumpkin", "pumpkin"}},
		Hazard: Item{"bat", "bat"}, Scenery: Item{"lantern", "lantern"},
		Titles: map[string]string{
			"dodge": "Candy Under the Bats", "catch": "Little Ghost's Treats", "survive": "Night of the Bats",
			"pop": "Tap or Treat", "whack": "Treats, Not Bats",
			"quest": "The Bravest Little Ghost", "wander": "Moonlight Walk",
			"run": "Run Before Midnight", "grow": "The Ghost Who Grew", "sort": "Sorting the Treat Bag",
		},
		Words: Words{
			Open: "The moon is up. {hero} is out for {goodies}.", Dodge: "Shh, {hero}! The {hazards} are awake!",
			Mid: "Whoo goes there? Only an owl!", Near: "The sun is almost up!", Win: "{hero} rules the night!", Lose: "Boo! Got you. Go again?",
		},
	},
	{
		ID: "snow", Name: "Snow day", Sky: "#3a78b0", Mood: "calm",
		Hero: Item{"cub", "snow cub"}, Goodies: []Item{{"snowflake", "snowflake"}, {"mitten", "mitten"}},
		Hazard: Item{"icicle", "icicle"}, Scenery: Item{"snowman", "snowman"},
		Titles: map[string]string{
			"dodge": "Mittens and Icicles", "catch": "The First Snowfall", "survive": "Icicle Season",
			"pop": "Snowflake Taps", "whack": "Careful, Icicles",
			"quest": "Footprints in the Snow", "wander": "The Snow Cub's Walk",
			"run": "Snow Lane Sprint", "grow": "Snowball Cub", "sort": "The Mitten Drawer",
		},
		Words: Words{
			Open: "First snow! {hero} is collecting {goodies}.", Dodge: "Careful, {hero}! {hazards} up above!",
			Mid: "Snowflakes on every nose. Halfway there!", Near: "Hot cocoa is waiting. Nearly done!", Win: "{hero} wins the snow day!", Lose: "Brrr! Warm up and try again.",
		},
	},
	// The everyday worlds: where most pictures are taken. They borrow their
	// cast, and have a scene of their own.
	{
		ID: "forest", Name: "Forest", Sky: "#5fae80", Mood: "adventurous",
		Hero: Item{"more/bear", "bear"}, Goodies: []Item{{"more/leaf", "leaf"}, {"more/apple", "apple"}},
		Hazard: Item{"more/spider", "spider"}, Scenery: Item{"garden/mushroom", "mushroom"},
		Titles: map[string]string{
			"dodge": "Leaves and Spiders", "catch": "When the Leaves Fall", "survive": "Spiders Overhead",
			"pop": "Tap the Treetops", "whack": "Leaves, Not Spiders",
			"quest": "The Path Through the Trees", "wander": "A Quiet Walk in the Woods",
			"run": "The Forest Dash", "grow": "The Bear Who Ate the Orchard", "sort": "Tidy Up the Forest",
		},
		Words: Words{
			Open: "Deep in the forest, {hero} is gathering {goodies}.", Dodge: "Shh, {hero}! {hazards} up in the branches!",
			Mid: "A path of soft moss. Halfway there!", Near: "The trees are thinning. Nearly there!", Win: "The whole forest cheers for {hero}!", Lose: "Lost the trail! Shall we try again?",
		},
	},
	{
		ID: "beach", Name: "Beach", Sky: "#58b7ec", Mood: "playful",
		Hero: Item{"more/dog", "puppy"}, Goodies: []Item{{"ocean/shell", "shell"}, {"more/ball", "bouncy ball"}},
		Hazard: Item{"more/crab", "crab"}, Scenery: Item{"ocean/starfish", "starfish"},
		Titles: map[string]string{
			"dodge": "Shells and Pinchers", "catch": "Puppy's Beach Day", "survive": "Mind the Crabs",
			"pop": "Splash and Tap", "whack": "Shells, Not Crabs",
			"quest": "The Long Way Round the Bay", "wander": "A Stroll by the Sea",
			"run": "Race Along the Shore", "grow": "The Biggest Puppy on the Beach", "sort": "Pack Up the Beach Bag",
		},
		Words: Words{
			Open: "Sun is out! {hero} is looking for {goodies} in the sand.", Dodge: "Lift your toes, {hero}! {hazards} about!",
			Mid: "Dig, dig, splash! Halfway there!", Near: "One more wave, and the bucket is full!", Win: "Best beach day ever, {hero}!", Lose: "Sand everywhere! Shake it off and try again?",
		},
	},
	{
		ID: "city", Name: "City", Sky: "#7db8ee", Mood: "playful",
		Hero: Item{"more/car", "car"}, Goodies: []Item{{"more/coin", "coin"}, {"more/balloon", "balloon"}},
		Hazard: Item{"more/cone", "traffic cone"}, Scenery: Item{"spooky/lantern", "lantern"},
		Titles: map[string]string{
			"dodge": "Coins and Cones", "catch": "Balloons Over Main Street", "survive": "Roadworks Ahead",
			"pop": "Tap the Town", "whack": "Coins, Not Cones",
			"quest": "All Around the Town", "wander": "A Walk Downtown",
			"run": "Down Main Street", "grow": "The Little Car That Grew", "sort": "The Lost and Found",
		},
		Words: Words{
			Open: "The city is waking up, and {hero} is after {goodies}.", Dodge: "Beep beep! {hazards} ahead, {hero}!",
			Mid: "Up the hill and round the square. Halfway!", Near: "Just around the corner now!", Win: "The whole city waves at {hero}!", Lose: "Red light! Ready to go again?",
		},
	},
	{
		ID: "home", Name: "Home", Sky: "#ffcfa0", Mood: "calm",
		Hero: Item{"more/cat", "cat"}, Goodies: []Item{{"more/yarn", "yarn ball"}, {"snack/cookie", "cookie"}},
		Hazard: Item{"more/vacuum", "vacuum cleaner"}, Scenery: Item{"snack/milk", "milk"},
		Titles: map[string]string{
			"dodge": "The Cat and the Vacuum", "catch": "Rainy Day Yarn", "survive": "Cleaning Day",
			"pop": "Living Room Taps", "whack": "Yarn, Not Vacuums",
			"quest": "The Way Back to the Sofa", "wander": "Once Around the House",
			"run": "The Hallway Dash", "grow": "The Cat Who Filled the Sofa", "sort": "Tidy Up Time",
		},
		Words: Words{
			Open: "A quiet day at home, until {goodies} start to fall. Go, {hero}!", Dodge: "It's cleaning day! Hide, {hero}, here come the {hazards}!",
			Mid: "Over the cushions and under the table!", Near: "Nearly time for the sofa!", Win: "{hero} gets the best spot on the sofa!", Lose: "Oops, what a mess! One more try?",
		},
	},
}

// Packs returns the ready-made worlds in order; the first is the default.
func Packs() []Pack { return append([]Pack(nil), packs...) }

// LookupPack returns the pack with this ID.
func LookupPack(id string) (Pack, bool) {
	for _, p := range packs {
		if p.ID == id {
			return p, true
		}
	}
	return Pack{}, false
}

// Items lists every piece of art in the pack.
func (p Pack) Items() []Item {
	return append(append([]Item{p.Hero}, p.Goodies...), p.Hazard, p.Scenery)
}

// piece returns one of the pack's items as part of the cast.
func (p Pack) piece(it Item) CastItem { return byRef[p.Ref(it)] }

func (p Pack) element(it Item) model.Element { return p.piece(it).Element(it.Name) }

// casting is who plays a ready-made game once the creator's picks are in.
type casting struct {
	hero    CastItem
	goodies []CastItem
	hazards []CastItem
	mixed   bool // the creator recast it, so the world's own names don't fit
}

func (p Pack) casting(pick Pick) casting {
	c := casting{hero: p.piece(p.Hero)}
	if h, ok := byRef[pick.Hero]; ok && h.Ref() != c.hero.Ref() {
		c.hero, c.mixed = h, true
	}
	c.goodies = pieces(pick.Catch)
	for _, g := range c.goodies {
		c.mixed = c.mixed || g.Dir != p.ID
	}
	if len(c.goodies) == 0 {
		for _, g := range p.Goodies {
			c.goodies = append(c.goodies, p.piece(g))
		}
	}
	own := p.piece(p.Hazard)
	c.hazards = pieces(pick.Dodge)
	for _, h := range c.hazards {
		c.mixed = c.mixed || h.Ref() != own.Ref()
	}
	if len(c.hazards) == 0 {
		c.hazards = []CastItem{own}
	}
	return c
}

// pieces are the pieces of art named, each once.
func pieces(refs []string) []CastItem {
	var out []CastItem
	for i, ref := range refs {
		if it, ok := byRef[ref]; ok && !slices.Contains(refs[:i], ref) {
			out = append(out, it)
		}
	}
	return out
}

// Elements is the cast for a pick, in role order: only the roles the way
// to play uses, then the world's scenery.
func (p Pack) Elements(pick Pick) []model.Element {
	g, m, ok := recipe.LookupMechanic(pick.Play)
	if !ok {
		return nil
	}
	c := p.casting(pick)
	out := []model.Element{c.hero.Element(c.hero.Name)}
	if m.Goodies {
		for _, it := range c.goodies {
			out = append(out, it.Element(it.Name))
		}
	}
	if m.Hazards {
		for _, it := range c.hazards {
			out = append(out, it.Element(it.Name))
		}
	}
	if g.ID == recipe.GenreAdventure {
		// Its places bring their own scenery, and friends to meet.
		return append(out, Journey(pick).Friends...)
	}
	return append(out, p.element(p.Scenery))
}

// Pick is a creator's answers to the guided questions.
type Pick = model.TemplatePick

// Feel is the part of a pick that says how the game feels.
func Feel(p Pick) creative.Feel {
	return creative.Feel{Level: p.Level, Length: p.Length, Bonus: p.Surprise, Progress: p.Progress}
}

// Journey is the part of a pick that says where an adventure goes and who
// is met there. Whoever plays the hero is met by nobody.
func Journey(p Pick) creative.Journey {
	j := creative.Journey{Trail: p.Trail, Adventure: p.Adventure}
	for _, ref := range p.Meet {
		if c, ok := byRef[ref]; ok && ref != p.Hero {
			j.Friends = append(j.Friends, c.Element(c.Name))
		}
	}
	return j
}

// Most places and friends a pick can name.
const (
	MaxTrail = 5
	MaxMeet  = 3
)

// Resolve checks a pick together with the request's genre and fills what
// it leaves open: the way to play names its genre, a world with no way to
// play gets the first one its genre has, and casting with no world happens
// in the first world. An answer the way to play has no use for is dropped.
// It returns the pick, the genre to build in, and a problem worded for the
// creator ("" when it is fine).
func Resolve(p Pick, genre string) (Pick, string, string) {
	p.Title = strings.Join(strings.Fields(p.Title), " ")
	if utf8.RuneCountInString(p.Title) > MaxTitleRunes {
		return p, genre, fmt.Sprintf("title can be at most %d characters", MaxTitleRunes)
	}
	for _, q := range []struct {
		name, answer string
		choices      []creative.Choice
	}{
		{"level", p.Level, creative.Levels}, {"length", p.Length, creative.Lengths},
		{"surprise", p.Surprise, creative.BonusChoices}, {"progress", p.Progress, creative.ProgressChoices},
	} {
		var ids []string
		for _, c := range q.choices {
			ids = append(ids, c.ID)
		}
		if q.answer != "" && !slices.Contains(ids, q.answer) {
			return p, genre, q.name + " must be one of " + strings.Join(ids, ", ")
		}
	}
	// Only a story hangs on these, so what is not known is left out.
	if s, ok := LookupSubject(p.HeroKind); !ok || s.Place != "" {
		p.HeroKind = ""
	}
	if s, ok := LookupSubject(p.PlaceKind); !ok || s.Place == "" {
		p.PlaceKind = ""
	}
	for i, id := range p.Trail {
		if _, ok := recipe.LookupPlace(id); !ok {
			return p, genre, "trail must go through " + strings.Join(recipe.PlaceIDs, ", ")
		}
		if i > 0 && p.Trail[i-1] == id {
			return p, genre, "trail goes through the same place twice in a row"
		}
	}
	if _, ok := recipe.LookupAdventure(p.Adventure); !ok {
		return p, genre, "adventure must be one of " + strings.Join(recipe.AdventureIDs, ", ")
	}
	if len(p.Trail) > MaxTrail {
		return p, genre, fmt.Sprintf("pick at most %d places", MaxTrail)
	}
	if len(p.Meet) > MaxMeet {
		return p, genre, fmt.Sprintf("pick at most %d friends to meet", MaxMeet)
	}
	for _, c := range slices.Concat([][2]string{{"hero", p.Hero}}, pairs("hazard", p.Dodge), pairs("goodie", p.Catch), pairs("hero", p.Meet)) {
		if it, ok := byRef[c[1]]; c[1] != "" && (!ok || it.Role != c[0]) {
			return p, genre, fmt.Sprintf("there is no ready-made %s called %q", c[0], c[1])
		}
	}
	if len(p.Catch) > recipe.MaxGoodies {
		return p, genre, fmt.Sprintf("pick at most %d things to catch", recipe.MaxGoodies)
	}
	if len(p.Dodge) > recipe.MaxHazards {
		return p, genre, fmt.Sprintf("pick at most %d things to dodge", recipe.MaxHazards)
	}
	if p.Pack == "" && (p.Hero != "" || len(p.Catch) > 0 || len(p.Dodge) > 0) {
		p.Pack = packs[0].ID
	}
	if p.Pack != "" {
		if _, ok := LookupPack(p.Pack); !ok {
			ids := make([]string, len(packs))
			for i, k := range packs {
				ids[i] = k.ID
			}
			return p, genre, "pack must be one of " + strings.Join(ids, ", ")
		}
		for i := 0; p.Play == "" && i < len(Plays); i++ {
			if g, _, _ := recipe.LookupMechanic(Plays[i]); genre == "" || g.ID == genre {
				p.Play = Plays[i]
			}
		}
	}
	if p.Play == "" {
		return p, genre, ""
	}
	g, m, ok := recipe.LookupMechanic(p.Play)
	if !ok {
		return p, genre, "play must be one of " + strings.Join(Plays, ", ")
	}
	if genre != "" && genre != g.ID {
		return p, genre, fmt.Sprintf("play %q belongs to the %s genre, not %s", p.Play, g.ID, genre)
	}
	if !creative.Suits(p.Play, p.Surprise) {
		p.Surprise = ""
	}
	if !creative.Suits(p.Play, p.Progress) {
		p.Progress = ""
	}
	if g.ID != recipe.GenreAdventure {
		p.Trail, p.Meet, p.Adventure = nil, nil, ""
	}
	if a, _ := recipe.LookupAdventure(p.Adventure); !a.Suits(m.Hazards) {
		p.Adventure = "" // no game without trouble
	}
	return p, g.ID, ""
}

func pairs(role string, refs []string) [][2]string {
	out := make([][2]string, len(refs))
	for i, r := range refs {
		out[i] = [2]string{role, r}
	}
	return out
}

// Spare is the ready-made art that joins a creator's own content: what they
// picked to catch and to dodge, all of it, and one thing for a role the way
// to play needs and nothing fills, their world's or else a star and a rain
// cloud, which suit any game. The hero is only named with a world, when none
// of their pictures is one.
func Spare(pick Pick) creative.Spare {
	goodie, hazard := byRef["space/star"], byRef["garden/cloud"]
	if p, ok := LookupPack(pick.Pack); ok {
		c := p.casting(pick)
		goodie, hazard = c.goodies[0], c.hazards[0]
	}
	spare := creative.Spare{Goodie: goodie.Element(goodie.Name), Hazard: hazard.Element(hazard.Name)}
	for _, it := range pieces(pick.Catch) {
		spare.Catch = append(spare.Catch, it.Element(it.Name))
	}
	for _, it := range pieces(pick.Dodge) {
		spare.Dodge = append(spare.Dodge, it.Element(it.Name))
	}
	if p, ok := LookupPack(pick.Pack); ok {
		hero := p.casting(pick).hero
		spare.Hero = hero.Element(hero.Name)
	}
	return spare
}

// Specifier designs a game made of picks alone. It is deterministic and
// calls no model, and its design goes through the same checks as every
// other.
type Specifier struct{ Pick Pick }

var _ creative.Specifier = Specifier{}

func (s Specifier) Specify(_ context.Context, req creative.SpecRequest) (*model.DesignDoc, *model.LLMUsage, error) {
	p, ok := LookupPack(s.Pick.Pack)
	if !ok {
		return nil, nil, fmt.Errorf("unknown art pack %q", s.Pick.Pack)
	}
	g, m, ok := recipe.LookupMechanic(s.Pick.Play)
	if !ok {
		return nil, nil, fmt.Errorf("unknown way to play %q", s.Pick.Play)
	}
	actor := func(c CastItem, points int) recipe.Actor {
		return recipe.Actor{Name: c.Name, Sprite: c.Element(c.Name).ID, Points: points}
	}
	c := p.casting(s.Pick)
	// The defaults behind every question: a gentle game of about a minute
	// that a first try can win, with a surprise in it.
	r := &recipe.Recipe{
		Recipe: recipe.Version, Hero: actor(c.hero, 0),
		Genre: g.ID, Style: req.Style, Scene: p.ID,
	}
	if m.Goodies {
		for _, it := range c.goodies {
			r.Goodies = append(r.Goodies, actor(it, 1))
		}
	}
	if m.Hazards {
		for _, it := range c.hazards {
			r.Hazards = append(r.Hazards, actor(it, 0))
		}
	}
	doc := &model.DesignDoc{Elements: req.Elements, MusicMood: p.Mood, Recipe: r}
	creative.PinFeel(doc, creative.Feel{Level: Default("level", m.ID), Length: Default("length", m.ID),
		Bonus: Default("surprise", m.ID), Progress: Default("progress", m.ID)})
	r.Title = p.Titles[m.ID]
	if c.mixed {
		r.Title = mixedTitle(m.ID, c)
	}
	r.Pitch = creative.PitchFor(r)
	open := p.Words.Open
	if !m.Goodies {
		open = p.Words.Dodge
	}
	if g.ID != recipe.GenreAdventure { // whose places speak for themselves
		r.Story = []string{c.say(open), c.say(p.Words.Mid), c.say(p.Words.Near)}
	}
	r.WinText, r.LoseText = c.say(p.Words.Win), c.say(p.Words.Lose)
	return doc, &model.LLMUsage{Provider: "template"}, nil
}

// say puts the cast into a world's words.
func (c casting) say(line string) string {
	hero := recipe.Spoken(c.hero.Name)
	return recipe.Voiced(strings.NewReplacer("{hero}", hero, "{goodies}", recipe.Plural(c.goodies[0].Name),
		"{hazards}", recipe.Plural(c.hazards[0].Name)).Replace(line), hero)
}

// mixedTitle names a game whose cast the creator put together.
func mixedTitle(play string, c casting) string {
	hero, goodie, hazard := titleCase(c.hero.Name), titleCase(c.goodies[0].Name), titleCase(c.hazards[0].Name)
	switch play {
	case "catch":
		return hero + "'s " + goodie + " Hunt"
	case "survive":
		return hero + " Against the " + recipe.Plural(hazard)
	case "pop":
		return "Tap Tap " + goodie
	case "quest", "wander":
		return hero + "'s Big Adventure"
	case "run":
		return hero + "'s Big Dash"
	case "grow":
		return "The Biggest " + hero
	case "sort":
		return hero + " Sorts the " + recipe.Plural(goodie)
	case "whack":
		return recipe.Plural(goodie) + ", Not " + recipe.Plural(hazard)
	}
	return hero + " and the " + recipe.Plural(goodie)
}

func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		r, n := utf8.DecodeRuneInString(w)
		words[i] = string(unicode.ToUpper(r)) + w[n:]
	}
	return strings.Join(words, " ")
}
