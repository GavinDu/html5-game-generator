// Package templates is the ready-made half of making a game: the short
// questions a new creator answers, the ways to play, and the art packs
// ("worlds") that fill a game when the creator brings nothing of their
// own. Two picks, a way to play and a world, are a whole game.
//
// It adds no second generator. Ways to play are the recipe's mechanics
// (internal/recipe), looks are the styles a genre lists, and a template
// becomes a recipe through the same creative.Specifier contract, design
// checks, art stage and compiler as every other game.
package templates

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"doodlequest/internal/creative"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// Plays are the ways to play offered to a creator, in order; the first is
// the default. Each is a recipe mechanic.
var Plays = []string{"dodge", "catch", "survive", "pop", "whack"}

// MaxTitleRunes bounds a creator's own name for their game.
const MaxTitleRunes = 60

// Item is one piece of ready-made art.
type Item struct {
	ID   string // file name in art/<pack>/
	Name string // what players see it called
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
	// Sky is the background behind the art as drawn; every other style
	// brings its own.
	Sky  string
	Mood string
	// Titles names the game for each way to play.
	Titles map[string]string
}

var packs = []Pack{
	{
		ID: "space", Name: "Space", Sky: "#1f2a63", Mood: "adventurous",
		Hero: Item{"rocket", "rocket"}, Goodies: []Item{{"star", "star"}, {"planet", "planet"}},
		Hazard: Item{"asteroid", "asteroid"}, Scenery: Item{"moon", "moon"},
		Titles: map[string]string{
			"dodge": "Rocket Through the Rocks", "catch": "Star Catcher Rocket", "survive": "Asteroid Rush",
			"pop": "Tap the Night Sky", "whack": "Stars, Not Asteroids",
		},
	},
	{
		ID: "ocean", Name: "Ocean", Sky: "#0f5e8c", Mood: "calm",
		Hero: Item{"turtle", "turtle"}, Goodies: []Item{{"shell", "shell"}, {"starfish", "starfish"}},
		Hazard: Item{"jellyfish", "jellyfish"}, Scenery: Item{"coral", "coral"},
		Titles: map[string]string{
			"dodge": "Turtle's Treasure Swim", "catch": "The Shell Collector", "survive": "Jellyfish Current",
			"pop": "Tide Pool Taps", "whack": "Mind the Jellyfish",
		},
	},
	{
		ID: "garden", Name: "Garden", Sky: "#5fae7f", Mood: "playful",
		Hero: Item{"bunny", "bunny"}, Goodies: []Item{{"carrot", "carrot"}, {"strawberry", "strawberry"}},
		Hazard: Item{"cloud", "rain cloud"}, Scenery: Item{"mushroom", "mushroom"},
		Titles: map[string]string{
			"dodge": "Harvest Before the Rain", "catch": "Bunny's Big Harvest", "survive": "Stay Dry, Bunny",
			"pop": "Garden Pick and Tap", "whack": "Pick the Ripe Ones",
		},
	},
	{
		ID: "snack", Name: "Snacks", Sky: "#7a4fb5", Mood: "playful",
		Hero: Item{"hamster", "hamster"}, Goodies: []Item{{"cookie", "cookie"}, {"cupcake", "cupcake"}},
		Hazard: Item{"pepper", "hot pepper"}, Scenery: Item{"milk", "milk"},
		Titles: map[string]string{
			"dodge": "Sweets, Hold the Spice", "catch": "Hamster Snack Time", "survive": "Hot Pepper Storm",
			"pop": "Cookie Tap Party", "whack": "Too Hot to Tap",
		},
	},
	{
		ID: "spooky", Name: "Spooky night", Sky: "#2c1f52", Mood: "spooky",
		Hero: Item{"ghost", "little ghost"}, Goodies: []Item{{"candy", "candy"}, {"pumpkin", "pumpkin"}},
		Hazard: Item{"bat", "bat"}, Scenery: Item{"lantern", "lantern"},
		Titles: map[string]string{
			"dodge": "Candy Under the Bats", "catch": "Little Ghost's Treats", "survive": "Night of the Bats",
			"pop": "Tap or Treat", "whack": "Treats, Not Bats",
		},
	},
	{
		ID: "snow", Name: "Snow day", Sky: "#3a78b0", Mood: "calm",
		Hero: Item{"cub", "snow cub"}, Goodies: []Item{{"snowflake", "snowflake"}, {"mitten", "mitten"}},
		Hazard: Item{"icicle", "icicle"}, Scenery: Item{"snowman", "snowman"},
		Titles: map[string]string{
			"dodge": "Mittens and Icicles", "catch": "The First Snowfall", "survive": "Icicle Season",
			"pop": "Snowflake Taps", "whack": "Careful, Icicles",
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

// element is one item as a design element: its SourceRef tells ART to take
// the sprite from the pack instead of cutting it out of a picture.
func (p Pack) element(it Item, kind string) model.Element {
	return model.Element{
		ID: "art_" + p.ID + "_" + it.ID, Label: it.Name, Kind: kind,
		Description: "ready-made art from the " + p.Name + " world", SourceRef: refPrefix + p.ID + "/" + it.ID,
	}
}

// Elements is the pack's cast for one way to play, in role order: only the
// roles the mechanic uses, then the scenery.
func (p Pack) Elements(play string) []model.Element {
	_, m, ok := recipe.LookupMechanic(play)
	if !ok {
		return nil
	}
	out := []model.Element{p.element(p.Hero, "character")}
	if m.Goodies {
		for _, g := range p.Goodies {
			out = append(out, p.element(g, "prop"))
		}
	}
	if m.Hazards {
		out = append(out, p.element(p.Hazard, "prop"))
	}
	return append(out, p.element(p.Scenery, "prop"))
}

// Pick is what a creator chose on the short questions.
type Pick = model.TemplatePick

// Resolve checks a pick together with the request's genre and fills what
// it leaves open: the way to play names its genre, and a world with no way
// to play gets the first one its genre has. It returns the pick, the genre
// to build in, and a problem worded for the creator ("" when it is fine).
func Resolve(p Pick, genre string) (Pick, string, string) {
	p.Title = strings.Join(strings.Fields(p.Title), " ")
	if utf8.RuneCountInString(p.Title) > MaxTitleRunes {
		return p, genre, fmt.Sprintf("title can be at most %d characters", MaxTitleRunes)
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
	g, _, ok := recipe.LookupMechanic(p.Play)
	if !ok {
		return p, genre, "play must be one of " + strings.Join(Plays, ", ")
	}
	if genre != "" && genre != g.ID {
		return p, genre, fmt.Sprintf("play %q belongs to the %s genre, not %s", p.Play, g.ID, genre)
	}
	return p, g.ID, ""
}

// Spare is the ready-made art that fills a role the way to play needs and
// the creator's own content leaves empty: from the pack they picked, or a
// star and a rain cloud, which suit any game.
func Spare(pack string) creative.Spare {
	if p, ok := LookupPack(pack); ok {
		return creative.Spare{Goodie: p.element(p.Goodies[0], "prop"), Hazard: p.element(p.Hazard, "prop")}
	}
	space, _ := LookupPack("space")
	garden, _ := LookupPack("garden")
	return creative.Spare{Goodie: space.element(space.Goodies[0], "prop"), Hazard: garden.element(garden.Hazard, "prop")}
}

// Specifier designs a game made of picks alone. It is deterministic and
// calls no model, and its design goes through the same checks as one a
// model wrote.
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
	actor := func(it Item, points int) recipe.Actor {
		e := p.element(it, "prop")
		return recipe.Actor{Name: e.Label, Sprite: e.ID, Points: points}
	}
	// The defaults a beginner is not asked about: a gentle game of about
	// half a minute to a minute that a first try can win.
	r := &recipe.Recipe{
		Recipe: recipe.Version, Title: p.Titles[m.ID], Hero: actor(p.Hero, 0),
		Genre: g.ID, Style: req.Style, Pace: "normal", Goal: 12,
	}
	if m.Goodies {
		for _, it := range p.Goodies {
			r.Goodies = append(r.Goodies, actor(it, 1))
		}
	}
	if m.Hazards {
		r.Hazards = []recipe.Actor{actor(p.Hazard, 0)}
		r.Lives, r.Risk = 3, "low"
	}
	if m.ID == "survive" {
		// Hazards are all there is, so they come sooner but slower.
		r.Goal, r.Risk, r.Pace = 30, "normal", "calm"
	}
	if req.Style == "" || req.Style == "drawn" {
		r.Sky = p.Sky
	}
	r.Pitch = creative.PitchFor(r)
	return &model.DesignDoc{Elements: req.Elements, MusicMood: p.Mood, Recipe: r}, &model.LLMUsage{Provider: "template"}, nil
}
