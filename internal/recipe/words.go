package recipe

import (
	"slices"
	"strings"
)

// ShapeNouns name a drawn shape nobody has named, by its likely role: "gray
// friend" is a color and one of these.
var ShapeNouns = []string{"friend", "treasure", "trouble", "buddy"}

// ShapeName reports a name the rules gave a shape nobody named.
func ShapeName(name string) bool {
	words := strings.Fields(strings.ToLower(name))
	return len(words) > 1 && slices.Contains(ShapeNouns, words[len(words)-1])
}

// UnnamedHero stands in a sentence for a hero nobody has named: "gray
// friend" says what the rules saw, not who it is.
const UnnamedHero = "our hero"

// Spoken is a name in the middle of a sentence: "the cat", or the name it
// was given.
func Spoken(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || ShapeName(name) {
		return UnnamedHero
	}
	first, _, _ := strings.Cut(name, " ")
	switch first {
	case "the", "my", "our", "a", "an", "your":
		return name
	}
	if first == strings.ToLower(first) && !strings.ContainsAny(first[:1], "0123456789") {
		return "the " + name
	}
	return name
}

// Voiced finishes a line that speaks of or to a hero: somebody spoken to is
// "cat", not "the cat", and every sentence starts with a capital.
func Voiced(line, hero string) string {
	bare := strings.TrimPrefix(strings.TrimPrefix(hero, "the "), "our ")
	for _, end := range []string{"!", "?", "."} {
		line = strings.ReplaceAll(line, ", "+hero+end, ", "+bare+end)
	}
	return sentences(line)
}
