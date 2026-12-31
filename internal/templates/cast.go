package templates

import (
	"slices"
	"strings"

	"doodlequest/internal/model"
)

// The cast is every piece of ready-made art a creator can put in a game:
// the worlds' own, and more drawn for no world in particular. It also
// dresses what a creator only named: "a cat who catches fish" gets the
// drawn cat and the drawn fish.

// more is the art directory of the pieces that belong to no world.
const more = "more"

// CastItem is one piece of the cast.
type CastItem struct {
	Item
	Dir   string // art directory: a world, or "more"
	Role  string // the role it was drawn for: hero, goodie, hazard, scenery or prop
	words []string
}

// Ref names a piece in a request: "ocean/turtle".
func (c CastItem) Ref() string { return c.Dir + "/" + c.ID }

// Words are every name the piece goes by, its own first.
func (c CastItem) Words() []string {
	out := []string{c.Name}
	for _, w := range append([]string{c.ID}, c.words...) {
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

func piece(role, id, name string, words ...string) CastItem {
	return CastItem{Item: Item{ID: id, Name: name}, Dir: more, Role: role, words: words}
}

var extras = []CastItem{
	piece("hero", "cat", "cat", "kitty", "kitten"),
	piece("hero", "dog", "puppy", "dog", "doggy", "pup"),
	piece("hero", "unicorn", "unicorn", "pony", "horse"),
	piece("hero", "dino", "dinosaur", "dino", "rex", "lizard", "crocodile"),
	piece("hero", "dragon", "dragon"),
	piece("hero", "robot", "robot", "android", "bot"),
	piece("hero", "bear", "bear", "teddy"),
	piece("hero", "penguin", "penguin"),
	piece("hero", "frog", "frog", "toad"),
	piece("hero", "princess", "princess", "queen", "girl"),
	piece("hero", "explorer", "little explorer", "explorer", "adventurer", "captain", "sailor"),
	piece("hero", "mermaid", "mermaid", "merman"),
	piece("hero", "mermaid-queen", "mermaid queen"),
	piece("hero", "seahorse", "seahorse"),
	piece("hero", "octopus", "octopus", "squid"),
	piece("hero", "car", "car", "truck", "racer", "taxi"),
	piece("goodie", "heart", "heart", "love"),
	piece("goodie", "gem", "gem", "diamond", "jewel", "crystal", "treasure", "shard"),
	piece("goodie", "coin", "coin", "gold", "money", "medal"),
	piece("goodie", "fish", "fish", "tuna", "salmon", "goldfish"),
	piece("goodie", "apple", "apple", "fruit"),
	piece("goodie", "flower", "flower", "daisy", "blossom", "rose"),
	piece("goodie", "balloon", "balloon"),
	piece("goodie", "bone", "bone"),
	piece("goodie", "pearl", "pearl"),
	piece("goodie", "ball", "bouncy ball", "football", "basketball", "baseball"),
	piece("goodie", "yarn", "yarn ball", "yarn", "wool"),
	piece("goodie", "leaf", "leaf", "leaves"),
	piece("goodie", "note", "music note", "note", "song"),
	piece("goodie", "crayon", "crayon", "pencil", "paintbrush"),
	piece("hazard", "crab", "crab", "lobster"),
	piece("hazard", "bee", "bee", "wasp", "hornet"),
	piece("hazard", "spider", "spider"),
	piece("hazard", "monster", "monster", "demon", "villain", "ogre"),
	piece("hazard", "bolt", "lightning bolt", "lightning", "thunder", "storm", "thunderstorm"),
	piece("hazard", "fire", "fire", "flame", "lava", "fireball"),
	piece("hazard", "puddle", "puddle", "splash"),
	piece("hazard", "vacuum", "vacuum cleaner", "vacuum"),
	piece("hazard", "cone", "traffic cone"),
	piece("hazard", "sock", "smelly sock", "sock"),
	piece("hazard", "eraser", "eraser"),
	// What the places of an adventure are furnished with.
	piece("prop", "wheel", "ship's wheel", "wheel"),
	piece("prop", "chest", "treasure chest", "chest"),
	piece("prop", "open-chest", "open treasure chest"),
	piece("prop", "clam", "clam", "oyster"),
	piece("prop", "open-clam", "open clam"),
	piece("prop", "present", "present", "gift", "parcel"),
	piece("prop", "open-present", "open present"),
	piece("prop", "bubblefish", "spotted fish"),
	piece("prop", "ray", "ray", "stingray"),
	piece("prop", "way-on", "way on"),
	piece("prop", "way-down", "way down"),
	piece("prop", "way-out", "way out"),
	piece("prop", "shut-gate", "shut gate"),
	piece("prop", "dirt-mound", "dirt mound"),
	piece("prop", "dug-hole", "dug hole"),
	piece("prop", "treasure-map", "treasure map"),
	piece("prop", "red-cross", "red cross"),
}

// packWords are other names for the worlds' own art.
var packWords = map[string][]string{
	"space/rocket": {"spaceship", "ship", "astronaut"}, "space/asteroid": {"meteor", "comet", "rock"},
	"garden/bunny": {"rabbit", "hare"}, "garden/cloud": {"cloud", "rain"}, "snack/pepper": {"pepper", "chili"},
	"snack/cupcake": {"cake", "muffin"}, "spooky/candy": {"sweet", "treat"}, "spooky/ghost": {"ghost", "spirit"},
	"snow/cub": {"cub"}, "snow/icicle": {"ice"}, "snow/mitten": {"glove"}, "snack/hamster": {"mouse"},
	"ocean/shell": {"seashell"}, "snow/snowflake": {"snow"},
}

// cast lists the worlds' art in world order, then the extras, and byRef
// and byWord find a piece by its Ref and by any of its names.
var cast, byRef, byWord = buildCast()

func buildCast() ([]CastItem, map[string]CastItem, map[string]CastItem) {
	var all []CastItem
	for _, p := range packs {
		add := func(role string, it Item) {
			if strings.Contains(it.ID, "/") {
				return // borrowed, and listed where it belongs
			}
			c := CastItem{Item: it, Dir: p.ID, Role: role}
			c.words = packWords[c.Ref()]
			all = append(all, c)
		}
		add("hero", p.Hero)
		for _, g := range p.Goodies {
			add("goodie", g)
		}
		add("hazard", p.Hazard)
		add("scenery", p.Scenery)
	}
	all = append(all, extras...)
	refs, words := map[string]CastItem{}, map[string]CastItem{}
	for _, c := range all {
		refs[c.Ref()] = c
		for _, w := range append([]string{c.Name, c.ID}, c.words...) {
			if _, taken := words[w]; !taken {
				words[w] = c
			}
		}
	}
	return all, refs, words
}

// Cast returns every piece drawn for a role, in the order it is offered.
func Cast(role string) []CastItem {
	var out []CastItem
	for _, c := range cast {
		if c.Role == role {
			out = append(out, c)
		}
	}
	return out
}

// Element is the piece as a design element named name.
func (c CastItem) Element(name string) model.Element {
	return model.Element{
		ID: "art_" + c.Dir + "_" + c.ID, Label: name, Kind: map[bool]string{true: "character", false: "prop"}[c.Role == "hero"],
		Description: "ready-made art", SourceRef: refPrefix + c.Ref(),
	}
}

// ArtFor finds ready-made art for something a creator named: the whole
// name first, then its last word ("a sleepy orange cat" is a cat).
func ArtFor(name string) (CastItem, bool) {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(name)))
	if len(fields) == 0 {
		return CastItem{}, false
	}
	for _, w := range []string{strings.Join(fields, " "), fields[len(fields)-1]} {
		for _, form := range singular(w) {
			if c, ok := byWord[form]; ok {
				return c, true
			}
		}
	}
	return CastItem{}, false
}

// singular lists what an English word could be the plural of, itself first.
func singular(w string) []string {
	out := []string{w}
	if s, ok := strings.CutSuffix(w, "ies"); ok {
		out = append(out, s+"y")
	}
	if s, ok := strings.CutSuffix(w, "es"); ok {
		out = append(out, s)
	}
	if s, ok := strings.CutSuffix(w, "s"); ok {
		out = append(out, s)
	}
	return out
}
