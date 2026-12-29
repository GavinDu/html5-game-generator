package creative

import (
	"maps"
	"slices"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// Feel is what a creator answered about how a game feels to play. Every
// field is optional; an answer always wins over what their words suggest.
type Feel struct {
	Level    string // Levels
	Length   string // Lengths
	Bonus    string // recipe.Bonuses, or "none"
	Progress string // recipe.Progress
}

// Choice is one answer to a question.
type Choice struct {
	ID, Name, Blurb string
}

// NoBonus is the answer that leaves the surprise out.
const NoBonus = "none"

// The answers, in the order they are offered.
var (
	Levels = []Choice{
		{"easy", "Easy", "Slow, with extra lives."},
		{"normal", "Just right", "A steady pace and three lives."},
		{"tricky", "Tricky", "Fast, with two lives."},
	}
	Lengths = []Choice{
		{"quick", "Quick", "Over in a flash."},
		{"regular", "Regular", "About a minute."},
		{"long", "Long", "Keep going for a while."},
	}
	BonusChoices = []Choice{
		{"golden", "Golden star", "A golden star swoops in, worth 5 points."},
		{"heart", "Extra heart", "A heart drops in and gives a life back."},
		{NoBonus, "No surprise", "Just the game."},
	}
	ProgressChoices = []Choice{
		{"rainbow", "A rainbow", "Color it in, band by band."},
		{"path", "A run home", "The hero runs to the door."},
	}
)

type level struct {
	pace, risk string
	lives      int
}

// levels is what each level sets. Hazards hold back at low risk; when they
// are all there is (survive), that would be an empty screen, so a slower
// pace is what makes it easier.
var levels = map[string]level{
	"easy":   {"calm", "low", 5},
	"normal": {"normal", "low", 3},
	"tricky": {"fast", "normal", 2},
}

// goals is how many to catch, and how many seconds to last.
// A thing is sorted in a second or two, so a round of sorting has more.
// An adventure's length is how much each place asks for (PinJourney).
var goals = map[string][2]int{"quick": {8, 20}, "regular": {12, 30}, "long": {20, 45}}

// The same goes for eating, where the next bite is never far.
var sortGoals = map[string]int{"quick": 12, "regular": 20, "long": 30}

// restGoal is the goal the rules start from when nobody says how long a
// round is.
const restGoal = 12

func quickToGet(genre string) bool { return genre == recipe.GenreSort || genre == recipe.GenreGrow }

// PinFeel applies the creator's answers to a design. An answer that means
// nothing for its way to play (a heart when nothing can be lost) is left
// out. Calling it again changes nothing.
func PinFeel(doc *model.DesignDoc, f Feel) {
	if doc == nil || doc.Recipe == nil {
		return
	}
	r := doc.Recipe
	survive := r.Mechanic() == "survive"
	if l, ok := levels[f.Level]; ok {
		r.Pace, r.Risk, r.Lives = l.pace, "", 0
		if len(r.Hazards) > 0 {
			r.Risk, r.Lives = l.risk, l.lives
		}
		if survive {
			r.Risk = "normal"
		}
	}
	if g, ok := goals[f.Length]; ok && r.Genre == recipe.GenreAdventure {
		// The default journey is as long as what there is to find.
		r.Goal = 3 * finds[f.Length]
	} else if ok {
		r.Goal = g[0]
		if survive {
			r.Goal = g[1]
		}
		if quickToGet(r.Genre) {
			r.Goal = sortGoals[f.Length]
		}
	} else if quickToGet(r.Genre) && r.Goal == restGoal {
		r.Goal = sortGoals["regular"]
	}
	switch f.Bonus {
	case "golden", "heart":
		r.Bonus = f.Bonus
	case NoBonus:
		r.Bonus = ""
	}
	if f.Progress != "" {
		r.Progress = f.Progress
	}
	if len(r.Goodies) == 0 && r.Bonus == "golden" || len(r.Hazards) == 0 && r.Bonus == "heart" {
		r.Bonus = ""
	}
	if r.Progress == "path" && (r.Genre == "tap" || r.Genre == recipe.GenreSort || survive) || r.Genre == recipe.GenreAdventure {
		r.Progress = ""
	}
}

// Suits reports whether an answer about the surprise or the progress
// picture means something for a way to play.
func Suits(play, answer string) bool {
	g, m, ok := recipe.LookupMechanic(play)
	switch {
	case !ok:
		return true
	case answer == "golden":
		return m.Goodies
	case answer == "heart":
		return m.Hazards
	case answer == "rainbow":
		// On an adventure the places themselves show how far it is.
		return m.Goodies && g.ID != recipe.GenreAdventure
	case answer == "path":
		return m.Goodies && g.ID != "tap" && g.ID != recipe.GenreSort && g.ID != recipe.GenreAdventure
	}
	return true
}

// sceneWords name a place in a creator's own words, most telling first.
var sceneWords = []struct {
	scene string
	words map[string]bool
}{
	{"ocean", words("ocean", "sea", "underwater", "fish", "fishes", "shark", "sharks", "whale", "whales", "mermaid", "mermaids",
		"turtle", "octopus", "submarine", "dolphin", "dolphins", "shell", "shells", "jellyfish", "swim", "swims", "swimming", "pirate", "pirates")},
	{"space", words("space", "rocket", "rockets", "planet", "planets", "alien", "aliens", "astronaut", "astronauts", "moon",
		"asteroid", "asteroids", "meteor", "meteors", "galaxy", "comet", "comets", "robot", "robots", "spaceship", "ufo")},
	{"spooky", words("spooky", "ghost", "ghosts", "haunted", "halloween", "witch", "witches", "bat", "bats", "vampire", "zombie",
		"zombies", "skeleton", "skeletons", "monster", "monsters", "pumpkin", "pumpkins", "midnight", "scary", "castle")},
	{"snow", words("snow", "snowy", "snowflake", "snowflakes", "snowman", "ice", "icy", "icicle", "icicles", "penguin", "penguins",
		"winter", "cold", "christmas", "santa", "sled", "polar", "frozen", "mitten", "mittens")},
	{"snack", words("candy", "candies", "cake", "cakes", "cookie", "cookies", "cupcake", "cupcakes", "donut", "donuts", "snack",
		"snacks", "sweets", "chocolate", "pizza", "lollipop", "icecream", "birthday", "treats", "taco", "tacos")},
	{"beach", words("beach", "seaside", "shore", "sand", "sandcastle", "surf", "surfing", "bucket", "palm", "crab", "crabs")},
	{"forest", words("forest", "woods", "woodland", "jungle", "squirrel", "squirrels", "acorn", "acorns", "bear", "bears", "owl", "fox", "hike", "hiking", "camping")},
	{"city", words("city", "town", "street", "road", "building", "tower", "bridge", "car", "cars", "bus", "taxi", "truck", "traffic", "skyscraper", "motorcycle", "bike", "bicycle", "scooter")},
	{"home", words("home", "house", "room", "sofa", "bedroom", "kitchen", "cat", "kitten", "vacuum", "yarn", "toys", "teddy", "coffee", "tea", "socks")},
	{"garden", words("garden", "flower", "flowers", "bee", "bees", "bunny", "rabbit", "carrot", "carrots", "farm", "butterfly",
		"butterflies", "tree", "trees", "park", "apple", "apples", "strawberry", "strawberries", "frog", "frogs",
		"flies", "bug", "bugs", "ladybug", "dog", "puppy", "backyard", "picnic")},
}

// SceneWords are the words that place a game in a scene, in order.
func SceneWords(scene string) []string {
	for _, s := range sceneWords {
		if s.scene == scene {
			return slices.Sorted(maps.Keys(s.words))
		}
	}
	return nil
}

// SceneFor picks the painted place a creator's words describe: the one
// most of them belong to, else one that suits the mood.
func SceneFor(mood string, text ...string) string {
	best, most := "", 0
	seen := map[string]bool{}
	for _, t := range text {
		for _, w := range ideaWords(t) {
			seen[w] = true
		}
	}
	for _, s := range sceneWords {
		n := 0
		for w := range s.words {
			if seen[w] {
				n++
			}
		}
		if n > most {
			best, most = s.scene, n
		}
	}
	switch {
	case best != "":
		return best
	case mood == "spooky":
		return "spooky"
	}
	return "sky"
}
