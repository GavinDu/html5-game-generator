package recipe

import "doodlequest/internal/gameir"

// Genres and styles are two independent layers of a recipe.
//
// A genre is how a game is played: what the player manipulates, which
// controls do it, what each recipe role (hero, goodies, hazards) does, and
// how a run is won or lost. It owns every rule, body and number the
// compiler emits for play, and it knows nothing about looks.
//
// A style is how a game looks: the background, how lively the feedback is,
// and how the art stage restyles every sprite (internal/restyle), the
// creator's own drawn or photographed art included. A style never changes
// a rule, a body or a number, so restyling cannot break play or balance.
//
// Each genre lists the styles that suit it, best first. A recipe may only
// pick a style its genre lists, so a generator chooses play first and then
// a look made for it.
//
// Adding a genre is one entry here plus one compile function and its
// tests; the recipe stays the same three or four creative fields.

// Genre is one way to play.
type Genre struct {
	ID      string
	Name    string
	Summary string // one line, used in prompts and the recipe schema
	// Controls lists the recipe controls values this genre accepts; the
	// first is the default.
	Controls []string
	// Styles lists the styles that suit this genre, best first; the first
	// is the default.
	Styles []string
	// Mechanics describes what the recipe's roles make of this genre, in
	// the order Mechanic derives them.
	Mechanics []GenreMechanic
	// needsGoodie: a recipe of this genre must have at least one goodie.
	needsGoodie bool
	// speeds is how fast goodies and hazards move at each pace (px/s).
	speeds   map[string][2]float64
	mechanic func(r *Recipe) string
	compile  func(c *compiler) genrePlay
}

// GenreMechanic is one shape of game a genre produces from the recipe's
// roles (for example falling: goodies only is catch).
type GenreMechanic struct {
	ID    string
	Roles string // which roles produce it, in words
	Play  string // what the player does, in words
	// Name and Blurb are what a creator reads when they pick how their
	// game plays (GET /v1/templates).
	Name  string
	Blurb string
	// Goodies and Hazards are the roles that produce it: a recipe of this
	// genre with exactly these roles filled plays this mechanic.
	Goodies bool
	Hazards bool
}

// genrePlay is what a genre's compile function returns to the shared
// compiler: the hero's asset, the art of each goodie kind, the control
// bindings and the experience block (objective, failure, HUD, pacing).
type genrePlay struct {
	hero      string
	goodieArt []string
	bindings  []bindingSpec
	// world, places and ground are set by a genre whose world is bigger
	// than the screen: its size, its places and the color around it.
	world  []float64
	places []gameir.Place
	ground string
}

type bindingSpec struct{ action, input string }

var genreList = []Genre{
	{
		ID:       "falling",
		Name:     "Falling objects",
		Summary:  "The hero slides along the bottom of the screen and catches or dodges things that fall from the sky.",
		Controls: []string{"drag", "tap"},
		Styles:   []string{"drawn", "sticker", "pixel", "cozy"},
		Mechanics: []GenreMechanic{
			{ID: "catch", Roles: "goodies only", Play: "move the hero to catch falling goodies; no way to lose",
				Name: "Catch", Blurb: "Slide to catch what falls. You can't lose.", Goodies: true},
			{ID: "dodge", Roles: "goodies and hazards", Play: "catch goodies and dodge hazards; each hit costs a life",
				Name: "Catch and dodge", Blurb: "Catch the good things and dodge the bad ones.", Goodies: true, Hazards: true},
			{ID: "survive", Roles: "hazards only", Play: "dodge everything until time runs out",
				Name: "Dodge", Blurb: "Dodge everything until time runs out.", Hazards: true},
		},
		speeds: map[string][2]float64{
			"calm":   {120, 140},
			"normal": {150, 175},
			"fast":   {185, 215},
		},
		mechanic: func(r *Recipe) string {
			switch {
			case len(r.Goodies) > 0 && len(r.Hazards) > 0:
				return "dodge"
			case len(r.Hazards) > 0:
				return "survive"
			default:
				return "catch"
			}
		},
		compile: compileFalling,
	},
	{
		ID:          "tap",
		Name:        "Tap the targets",
		Summary:     "Things drift down the screen and the player taps them directly; the hero dashes to each tap.",
		Controls:    []string{"tap"},
		Styles:      []string{"drawn", "sticker", "neon", "cozy"},
		needsGoodie: true,
		Mechanics: []GenreMechanic{
			{ID: "pop", Roles: "goodies only", Play: "tap goodies before they drift away; no way to lose",
				Name: "Tap", Blurb: "Tap things before they drift away. You can't lose.", Goodies: true},
			{ID: "whack", Roles: "goodies and hazards", Play: "tap goodies but never hazards; tapping a hazard costs a life",
				Name: "Tap with care", Blurb: "Tap the good things, never the bad ones.", Goodies: true, Hazards: true},
		},
		speeds: map[string][2]float64{
			"calm":   {85, 95},
			"normal": {105, 115},
			"fast":   {135, 150},
		},
		mechanic: func(r *Recipe) string {
			if len(r.Hazards) > 0 {
				return "whack"
			}
			return "pop"
		},
		compile: compileTap,
	},
	{
		ID:          GenreAdventure,
		Name:        "Adventure",
		Summary:     "The hero travels from place to place, finds what someone there needs, and picks the way on.",
		Controls:    []string{"drag"},
		Styles:      []string{"drawn", "sticker", "neon", "pixel", "cozy"},
		needsGoodie: true,
		Mechanics: []GenreMechanic{
			{ID: "quest", Roles: "goodies and hazards", Play: "lead the hero from place to place, find what each friend needs and mind the hazards; each hit costs a life",
				Name: "Adventure", Blurb: "Explore places, help friends and find the way.", Goodies: true, Hazards: true},
			{ID: "wander", Roles: "goodies only", Play: "lead the hero from place to place and find what each friend needs; no way to lose",
				Name: "Gentle adventure", Blurb: "Explore at your own pace. You can't lose.", Goodies: true},
		},
		mechanic: func(r *Recipe) string {
			if len(r.Hazards) > 0 {
				return "quest"
			}
			return "wander"
		},
		compile: compileAdventure,
	},
	// The next three came from what is popular now (internal/ideas). Each is
	// one way to play: without hazards it is the same game, and cannot be lost.
	{
		ID:          GenreRunner,
		Name:        "Runner",
		Summary:     "The hero runs down three lanes; a tap on the left or right changes lane to grab things and miss trouble.",
		Controls:    []string{"tap"},
		Styles:      []string{"drawn", "cozy", "sticker", "neon", "pixel"},
		needsGoodie: true,
		Mechanics: []GenreMechanic{
			{ID: "run", Roles: "goodies and hazards", Play: "change lanes to grab goodies and miss hazards; each hit costs a life",
				Name: "Run the lanes", Blurb: "Switch lanes, grab the good things, miss the bad ones.", Goodies: true, Hazards: true},
		},
		speeds: map[string][2]float64{
			"calm":   {170, 190},
			"normal": {215, 240},
			"fast":   {270, 300},
		},
		mechanic: func(*Recipe) string { return "run" },
		compile:  compileRunner,
	},
	{
		ID:          GenreGrow,
		Name:        "Eat and grow",
		Summary:     "The hero follows the finger, eats what is smaller, grows, and ends up big enough to eat the hazards too.",
		Controls:    []string{"drag"},
		Styles:      []string{"drawn", "cozy", "sticker", "neon", "pixel"},
		needsGoodie: true,
		Mechanics: []GenreMechanic{
			{ID: "grow", Roles: "goodies and hazards", Play: "eat goodies to grow and keep clear of hazards until the hero is bigger than they are",
				Name: "Eat and grow", Blurb: "Eat small things, get big, then eat the big ones.", Goodies: true, Hazards: true},
		},
		speeds: map[string][2]float64{
			"calm":   {70, 78},
			"normal": {92, 104},
			"fast":   {120, 138},
		},
		mechanic: func(*Recipe) string { return "grow" },
		compile:  compileGrow,
	},
	{
		ID:          GenreSort,
		Name:        "Sort it",
		Summary:     "Things come down one at a time and the player taps the basket each belongs in; hazards have a basket of their own.",
		Controls:    []string{"tap"},
		Styles:      []string{"drawn", "cozy", "sticker", "neon"},
		needsGoodie: true,
		Mechanics: []GenreMechanic{
			{ID: "sort", Roles: "goodies and hazards", Play: "tap the basket each thing belongs in before it lands; a wrong basket costs a life",
				Name: "Sort it", Blurb: "Tap the basket each thing belongs in.", Goodies: true, Hazards: true},
		},
		speeds: map[string][2]float64{
			"calm":   {62, 62},
			"normal": {92, 92},
			"fast":   {140, 140},
		},
		mechanic: func(*Recipe) string { return "sort" },
		compile:  compileSort,
	},
}

// The genres that need naming elsewhere.
const (
	GenreRunner = "runner"
	GenreGrow   = "grow"
	GenreSort   = "sort"
)

// NeedsGoodie reports whether the genre has no game without something to
// catch, tap or find.
func (g Genre) NeedsGoodie() bool { return g.needsGoodie }

// LookupMechanic returns the mechanic with this ID and the genre it belongs
// to. Mechanic IDs are unique across genres, so naming one says both.
func LookupMechanic(id string) (Genre, GenreMechanic, bool) {
	for _, g := range genreList {
		for _, m := range g.Mechanics {
			if m.ID == id {
				return g, m, true
			}
		}
	}
	return Genre{}, GenreMechanic{}, false
}

// Style is one look. It never changes play.
type Style struct {
	ID      string
	Name    string
	Summary string // one line, used in prompts and the recipe schema
	// Sky is the background used when the recipe sets none ("" keeps the
	// player's default background).
	Sky string
	// Juice is the experience feedback level: standard or rich.
	Juice string
}

var styleList = []Style{
	{ID: "drawn", Name: "As drawn", Summary: "keeps the creator's own art exactly as it is", Juice: "standard"},
	{ID: "sticker", Name: "Sticker", Summary: "flat bright colors with a thick white sticker border", Sky: "#fff4d6", Juice: "rich"},
	{ID: "pixel", Name: "Pixel art", Summary: "chunky retro pixels in a few of the drawing's own colors", Sky: "#1d2b53", Juice: "standard"},
	{ID: "cozy", Name: "Cozy", Summary: "soft warm pastels with a gentle painted edge", Sky: "#f6e7d3", Juice: "standard"},
	{ID: "neon", Name: "Neon", Summary: "glowing outlines on a dark night", Sky: "#0d0221", Juice: "rich"},
}

// GenreIDs and StyleIDs are the accepted genre and style values.
var (
	GenreIDs = ids(genreList, func(g Genre) string { return g.ID })
	StyleIDs = ids(styleList, func(s Style) string { return s.ID })
)

// DefaultGenre is the genre of a recipe that names none, so every recipe
// written before genres existed compiles to the same game.
const DefaultGenre = "falling"

// Genres returns the genre catalog in a stable order.
func Genres() []Genre { return append([]Genre(nil), genreList...) }

// Styles returns the style catalog in a stable order.
func Styles() []Style { return append([]Style(nil), styleList...) }

// LookupGenre returns the genre with this ID; "" is the default genre.
func LookupGenre(id string) (Genre, bool) {
	if id == "" {
		id = DefaultGenre
	}
	for _, g := range genreList {
		if g.ID == id {
			return g, true
		}
	}
	return Genre{}, false
}

// LookupStyle returns the style with this ID.
func LookupStyle(id string) (Style, bool) {
	for _, s := range styleList {
		if s.ID == id {
			return s, true
		}
	}
	return Style{}, false
}

// Suits reports whether the genre lists the style.
func (g Genre) Suits(style string) bool { return contains(g.Styles, style) }

func ids[T any](list []T, id func(T) string) []string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = id(v)
	}
	return out
}

// StyleOf returns the style a recipe's game is drawn in: its own style when
// it names one, else its genre's default (the first style the genre lists).
// A nil recipe, or one with an unknown genre, is drawn as is.
func StyleOf(r *Recipe) string {
	if r == nil {
		return "drawn"
	}
	g, ok := LookupGenre(r.Genre)
	if !ok {
		return "drawn"
	}
	if r.Style != "" && g.Suits(r.Style) {
		return r.Style
	}
	return g.Styles[0]
}
