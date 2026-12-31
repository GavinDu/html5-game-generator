// Package rules holds every game to the same few promises about how it looks
// and plays, and keeps them in one list (Book).
//
// Who checks a rule goes by what it takes. Plain code comes first and checks
// nearly everything, on the finished game itself. A small model that already
// runs on the creator's phone is asked only what code can't tell: what is in a
// photo. A language model is the last resort, is off unless somebody turns it
// on (Judge), and no game needs it to come out right.
//
// A game is checked when it is made, before anybody can play it (Keep). What a
// rule finds is put right by code where there is a way to, and checked again.
package rules

import "doodlequest/internal/media"

// Level is who checks a rule.
type Level string

const (
	Code  Level = "code"
	ML    Level = "ml"
	Model Level = "llm"
)

// Rule is one promise.
type Rule struct {
	ID    string
	Level Level
	// Says is the promise in words, with its limit.
	Says string
	// Fix is what happens to a game that breaks it.
	Fix string
}

// The rules' names.
const (
	Stretched  = "picture.stretched"
	Pixels     = "picture.pixels"
	Soft       = "picture.soft"
	Cut        = "picture.cut"
	Squares    = "picture.squares"
	Fill       = "size.fill"
	Proportion = "size.proportion"
	Even       = "size.even"
	Twice      = "size.twice"
	Apart      = "size.apart"
	Fits       = "size.fits"
	Weight     = "load.pixels"
	Winnable   = "play.winnable"
	Idle       = "play.idle"
	Balance    = "play.balance"
	Subject    = "photo.subject"
	Figure     = "photo.figure"
	Sense      = "size.sense"
	Unknown    = "size.unknown"
)

// Limits, in one place. A size is in the game's own pixels (a screen is 390 by
// 844 of them), a share is of the hero.
const (
	ScreenDensity = media.ScreenDensity
	// MinPixels is how many pixels a picture has for one of the screen's.
	MinPixels = 0.93
	// MaxEdge is how many screen pixels an edge inside a picture may take to
	// go from one color to the other; a place behind play may be quieter.
	MaxEdge, MaxEdgePlace = 3.2, 5.5
	// MaxStretch is how far a picture's shape may be from its own.
	MaxStretch = 0.02
	// MinFill is how much of its own square a picture fills, side to side or
	// top to bottom.
	MinFill = 0.9
	// Slim and EvenLimit: how much larger one ordinary thing may look than
	// another of its role.
	EvenLimit = 1.6
	// TwiceLimit is how much larger the same picture may be shown somewhere
	// else in play without a mark that says why.
	TwiceLimit = 1.25
	// MaxCover is how much of a thing the one beside it may hide.
	MaxCover = 0.12
	// SquareSize is one square of the pixel look; SquareSlack how far a
	// picture's may be from it.
	SquareSize, SquareSlack = media.SceneSquare, 0.35
	// MaxPixels is all the pictures of a game together. The player stops at
	// 33 million.
	MaxPixels = 28_000_000
)

// Share is how large something looks next to the hero, least and most.
type Share struct{ Min, Max float64 }

// Shares are the proportions of each kind of game. A kind that is not listed
// uses "".
var Shares = map[string]map[string]Share{
	"": {
		"goodie": {0.35, 0.85}, "prize": {0.55, 1.1}, "hazard": {0.4, 1}, "bonus": {0.35, 0.95}, "item": {0.55, 1},
		"scenery": {0.35, 1.1}, "keeper": {0.8, 2.1}, "friend": {0.6, 1.1}, "giant": {1.05, 2},
	},
	// A finger has to hit them.
	"pop":   {"goodie": {0.4, 1}, "prize": {0.6, 1.3}, "hazard": {0.4, 1}},
	"whack": {"goodie": {0.4, 1}, "prize": {0.6, 1.3}, "hazard": {0.4, 1}},
	// Small at first, and trouble is bigger until the hero outgrows it.
	"grow": {"goodie": {0.3, 0.85}, "hazard": {1.1, 2.3}, "bonus": {0.35, 1.05}},
}

func shareOf(mechanic, role string) (Share, bool) {
	if s, ok := Shares[mechanic][role]; ok {
		return s, true
	}
	s, ok := Shares[""][role]
	return s, ok
}

// Book is every rule there is, in the order they are checked.
var Book = []Rule{
	{Winnable, Code, "A good player can win the level (played on paper, in games that catch, dodge, survive, run or tap).", "The rules draw another level."},
	{Idle, Code, "Nobody wins by never touching the screen.", "The rules draw another level."},
	{Balance, Code, "Length, lives, speed and milestones fit each other (the experience checks of internal/validator).", "The design is made again without what broke it."},
	{Cut, Code, "Nothing ends in a straight cut where its photo ended.", "The missing part is completed or drawn, or the picture becomes a round badge."},
	{Stretched, Code, "A picture keeps its own shape, to within 2 percent.", "It is put on a square of its own; the player also fits it instead of stretching it."},
	{Pixels, Code, "A picture has at least 0.93 of its own pixels for each of the screen's, on an iPhone and on the largest iPad.", "It is drawn again at the size the screen needs."},
	{Soft, Code, "Edges in a picture take at most 3.2 screen pixels (5.5 in a place behind play).", "A photo too small for the screen is shown as a painting, whose edges are sharp at any size."},
	{Squares, Code, "In the pixel look every picture is made of squares of one size (1.5 of the game's pixels, give or take a third).", "It is drawn again in the right squares."},
	{Fill, Code, "A picture fills at least 90 percent of its own square, so its size on the screen is the size it was given.", "Its empty margin is cut away."},
	{Proportion, Code, "Things stay in proportion to the hero: what is collected looks 0.35 to 0.85 of its size, a prize 0.55 to 1.1, trouble 0.4 to 1, a friend 0.8 to 2.1, a giant that chases or waits 1.05 to 2 (tap and grow games have their own shares).", "Its picture is drawn larger or smaller; what it touches stays the same."},
	{Even, Code, "One thing to collect looks at most 1.6 times as large as another, and so does trouble.", "A slim picture is drawn larger and a full one smaller."},
	{Sense, Code, "What is large in real life never looks smaller than something small that does the same in the game (a castle and a berry).", "The large one is drawn larger, the small one smaller."},
	{Twice, Code, "The same picture is not shown at two sizes in play, unless a golden halo marks the big one as worth more.", "The recipe gives the big one its halo."},
	{Apart, Code, "Two things side by side hide at most 12 percent of each other.", "They are drawn smaller."},
	{Fits, Code, "Nothing in play or along the ground sticks out of the screen.", "It is drawn smaller."},
	{Weight, Code, "All pictures of a game together have at most 28 million pixels, so it opens on an older iPhone.", "Places get fewer pixels."},
	{Subject, ML, "Who or what a photo shows, cut out of it (Apple's Vision, on the creator's phone).", "Without an answer the photo becomes a round badge."},
	{Figure, ML, "How much of a person a photo shows before it ends (Apple's Vision, on the creator's phone).", "Without an answer the person sits in something drawn."},
	{Unknown, Model, "How large a thing is that no list here knows. Off unless a server turns it on.", "Without an answer the thing counts as middle-sized."},
}

// Lookup finds a rule by its name.
func Lookup(id string) (Rule, bool) {
	for _, r := range Book {
		if r.ID == id {
			return r, true
		}
	}
	return Rule{}, false
}
