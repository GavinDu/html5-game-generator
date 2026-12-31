package recipe

import "strings"

// PlaceKind is one kind of place an adventure can go through: its painted
// ground, who is there, what they need, and the words for it. A recipe
// names places by ID; everything else about a place is here, so a trail of
// IDs is already a whole journey.
type PlaceKind struct {
	ID   string
	Name string // on signs: "the reef" reads "Reef"
	// Task is what there is to do: bring (find things and take them to
	// whoever is here), peek (the same, but the things are hidden) or turn
	// (reach the thing here and set it going).
	Task string
	// Keeper is who or what the place is about.
	Keeper string
	// Thing says the keeper is an object, whose words don't fit a friend.
	Thing bool
	// Cover hides things in a peek place.
	Cover string
	// Depth orders places that lie over each other: going deeper scrolls
	// down, and every other step scrolls to the right.
	Depth int
	// Ground places are walked on; the others are floated or swum through.
	Ground bool
	// Life is what else moves here. It is only to look at.
	Life []string
	// Enter, Ask and Done are said on arriving, on meeting the keeper, and
	// when the task is done. {hero}, {keeper}, {n} and {things} are filled in.
	Enter, Ask, Done string
	// Next are the places a journey that starts here goes through by
	// default; the two before the last are a choice.
	Next []string
}

// Tasks are what a place can ask for.
var Tasks = []string{"bring", "peek", "turn"}

var placeKinds = []PlaceKind{
	{ID: "ship", Name: "The tall ship", Task: "turn", Keeper: "ship's wheel", Thing: true, Ground: true,
		Enter: "All aboard! {hero} spots the big wheel.", Ask: "Give the wheel a spin!",
		Done: "Splash! The ship dives under the waves!", Next: []string{"reef", "kelp", "grotto", "castle"}},
	{ID: "reef", Name: "Coral reef", Task: "bring", Keeper: "mermaid", Depth: 1, Life: []string{"spotted fish", "ray"},
		Enter: "The coral reef! A {keeper} is waving.", Ask: "Can you find my {n} {things}?",
		Done: "My {things}! Thank you, {hero}!", Next: []string{"kelp", "grotto", "castle"}},
	{ID: "kelp", Name: "Seahorse meadow", Task: "peek", Keeper: "seahorse", Cover: "clam", Depth: 1, Life: []string{"spotted fish"},
		Enter: "Shh! {things} are hiding in the clams.", Ask: "Peek in the clams for {n} {things}!",
		Done: "You found them all! Giddy-up!", Next: []string{"reef", "grotto", "castle"}},
	{ID: "grotto", Name: "Glowing cave", Task: "peek", Keeper: "treasure chest", Thing: true, Cover: "clam", Depth: 1, Life: []string{"octopus"},
		Enter: "A glowing cave, and an old {keeper}!", Ask: "It opens with {n} {things}.",
		Done: "Click! The {keeper} is full of gold!", Next: []string{"kelp", "reef", "castle"}},
	{ID: "castle", Name: "Shell castle", Task: "bring", Keeper: "mermaid queen", Depth: 1, Life: []string{"spotted fish", "seahorse"},
		Enter: "The shell castle! The gate is shut.", Ask: "Bring me {n} {things} and the gate will open.",
		Done: "Welcome, {hero}! The gate is open!", Next: []string{"reef", "kelp", "grotto"}},
	{ID: "moon", Name: "The moon", Task: "bring", Keeper: "robot", Ground: true,
		Enter: "One small hop! {hero} is on the moon.", Ask: "Beep! I lost {n} {things}.",
		Done: "Beep boop! All fixed, {hero}!", Next: []string{"hollow", "snowfield", "sweets", "meadow"}},
	{ID: "meadow", Name: "Sunny meadow", Task: "bring", Keeper: "unicorn", Ground: true,
		Enter: "A sunny meadow! Who is that by the path?", Ask: "Have you seen my {n} {things}?",
		Done: "You found them! What a friend!", Next: []string{"snowfield", "hollow", "sweets", "moon"}},
	{ID: "sweets", Name: "Candy hills", Task: "peek", Keeper: "bear", Cover: "present", Ground: true,
		Enter: "Candy hills! What is in the presents?", Ask: "Open the presents. I need {n} {things}!",
		Done: "Yum and thank you, {hero}!", Next: []string{"hollow", "meadow", "snowfield", "moon"}},
	{ID: "hollow", Name: "Pumpkin hollow", Task: "peek", Keeper: "little ghost", Cover: "present", Ground: true,
		Enter: "It is dark here. {hero} is brave.", Ask: "Boo! Help me find {n} {things}?",
		Done: "Hee hee! You are not scared at all!", Next: []string{"snowfield", "meadow", "sweets", "moon"}},
	{ID: "snowfield", Name: "Snowfield", Task: "bring", Keeper: "penguin", Ground: true,
		Enter: "Brrr! Fresh snow, and small footprints.", Ask: "My {n} {things} are in the snow!",
		Done: "Hooray! Belly slide!", Next: []string{"meadow", "hollow", "sweets", "moon"}},
}

// PlaceIDs are the places a trail can go through.
var PlaceIDs = ids(placeKinds, func(p PlaceKind) string { return p.ID })

// PlaceKinds returns the places in a stable order.
func PlaceKinds() []PlaceKind { return append([]PlaceKind(nil), placeKinds...) }

// LookupPlace returns the place with this ID.
func LookupPlace(id string) (PlaceKind, bool) {
	for _, p := range placeKinds {
		if p.ID == id {
			return p, true
		}
	}
	return PlaceKind{}, false
}

// startPlaces is where a journey begins in each painted scene.
var startPlaces = map[string]string{
	"space": "moon", "ocean": "ship", "garden": "meadow", "snack": "sweets", "spooky": "hollow", "snow": "snowfield",
	"forest": "hollow", "beach": "ship", "city": "meadow", "home": "sweets",
}

// StartPlace is where a journey begins for a scene; a scene with no place
// of its own starts in the meadow.
func StartPlace(scene string) string {
	if p, ok := startPlaces[scene]; ok {
		return p
	}
	return "meadow"
}

// PlaceScene is the painted scene a place belongs to: the one whose journey
// starts there, or for the other places under the sea, the ocean.
func PlaceScene(id string) string {
	for _, scene := range []string{"space", "ocean", "garden", "snack", "spooky", "snow"} {
		if startPlaces[scene] == id {
			return scene
		}
	}
	return "ocean"
}

// Place is one stop on an adventure's trail. Only Scene is required.
type Place struct {
	Scene string `json:"scene"`
	// Keeper is who the hero meets here in place of the place's own.
	Keeper *Actor `json:"keeper,omitempty"`
	// Or is another place the player can choose instead of this one.
	Or *Place `json:"or,omitempty"`
}

// Limits of a trail, and of the things to find in one place.
const (
	MinStops  = 2
	MaxStops  = 6
	minFinds  = 2
	maxFinds  = 4
	maxCovers = maxFinds + 1
)

// DefaultTrail is the journey that starts at a place when none was chosen:
// longer when there is more to find, with a choice of two ways on all but
// the shortest.
func DefaultTrail(start string, goal int) []Place {
	k, ok := LookupPlace(start)
	if !ok {
		k = placeKinds[0]
	}
	first, a, b, last := Place{Scene: k.ID}, Place{Scene: k.Next[0]}, Place{Scene: k.Next[1]}, Place{Scene: k.Next[len(k.Next)-1]}
	if len(k.Next) > 3 { // a place of its own before the choice
		a, b = Place{Scene: k.Next[1]}, Place{Scene: k.Next[2]}
		if goal <= 7 {
			return []Place{first, {Scene: k.Next[0]}, last}
		}
		a.Or = &b
		return []Place{first, {Scene: k.Next[0]}, a, last}
	}
	if goal <= 7 {
		return []Place{first, a, last}
	}
	a.Or = &b
	return []Place{first, a, last}
}

// TrailThrough is the journey through the places a creator picked, in the
// order they picked them. One place alone is where the journey from start
// ends up, with another on the way; when it is start, that is the default
// journey (nil). With four or more, the two
// before the last are a choice, as on the default journey, when both have
// something to find.
func TrailThrough(picks []string, start string) []Place {
	if len(picks) == 1 {
		if start == picks[0] {
			return nil
		}
		way := []string{start, picks[0]}
		if k, ok := LookupPlace(start); ok {
			for _, id := range k.Next {
				if id != picks[0] {
					way = []string{start, id, picks[0]}
					break
				}
			}
		}
		picks = way
	}
	var out []Place
	for i := 0; i < len(picks); i++ {
		p := Place{Scene: picks[i]}
		if len(picks) >= 4 && i == len(picks)-3 {
			a, _ := LookupPlace(picks[i])
			b, _ := LookupPlace(picks[i+1])
			if a.Task != "turn" && b.Task != "turn" && a.ID != b.ID {
				i++
				p.Or = &Place{Scene: b.ID}
			}
		}
		out = append(out, p)
	}
	return out
}

// FindStops is how many of a trail's stops have something to find.
func FindStops(trail []Place) int {
	n := 0
	for _, p := range trail {
		if k, ok := LookupPlace(p.Scene); ok && k.Task != "turn" {
			n++
		}
	}
	return n
}

// Counted is how many stops of its trail an adventure spreads its goal over:
// where there is something to find. In the kinds of adventure other than
// Friends that is every one.
func (r *Recipe) Counted() int {
	if r.Adventure != "" && r.Adventure != Friends {
		return len(r.Trail)
	}
	return FindStops(r.Trail)
}

// FillTrail gives an adventure that names no trail the default one for its
// scene, so whatever reads the recipe sees where it goes. Any other recipe
// is left alone.
func (r *Recipe) FillTrail() {
	if g, ok := LookupGenre(r.Genre); ok && g.ID == GenreAdventure && len(r.Trail) == 0 {
		r.Trail = DefaultTrail(StartPlace(r.Scene), r.Goal)
	}
}

// eachPlace calls f for every place on the trail, choices included.
func eachPlace(trail []Place, f func(path string, p *Place)) {
	for i := range trail {
		path := "trail[" + string(rune('0'+i)) + "]"
		f(path, &trail[i])
		if trail[i].Or != nil {
			f(path+".or", trail[i].Or)
		}
	}
}

// Keepers returns the actors a creator put on the trail, for whoever needs
// to know every sprite a recipe names.
func (r *Recipe) Keepers() []*Actor {
	var out []*Actor
	eachPlace(r.Trail, func(_ string, p *Place) {
		if p.Keeper != nil {
			out = append(out, p.Keeper)
		}
	})
	return out
}

func cloneTrail(trail []Place) []Place {
	if trail == nil {
		return nil
	}
	out := append([]Place(nil), trail...)
	eachPlace(out, func(_ string, p *Place) {
		if p.Keeper != nil {
			k := *p.Keeper
			p.Keeper = &k
		}
		if p.Or != nil {
			or := *p.Or
			p.Or = &or
		}
	})
	return out
}

// cleanTrail is a trail with its keepers' names tidied.
func cleanTrail(trail []Place) []Place {
	out := cloneTrail(trail)
	eachPlace(out, func(_ string, p *Place) {
		if p.Keeper != nil {
			*p.Keeper = cleanActor(*p.Keeper, false)
		}
	})
	return out
}

// checkTrail reports what stops a trail from being walked.
func (r *Recipe) checkTrail(genre Genre, add func(string, ...any), checkActor func(string, Actor, bool)) {
	if len(r.Trail) == 0 {
		return
	}
	if genre.ID != GenreAdventure {
		add("trail is only for the %s genre", GenreAdventure)
		return
	}
	if len(r.Trail) < MinStops || len(r.Trail) > MaxStops {
		add("a trail goes through %d to %d places", MinStops, MaxStops)
		return
	}
	finds := false
	eachPlace(r.Trail, func(path string, p *Place) {
		k, ok := LookupPlace(p.Scene)
		if !ok {
			add("%s.scene must be one of %s", path, strings.Join(PlaceIDs, ", "))
		}
		finds = finds || k.Task != "turn"
		if p.Keeper != nil {
			checkActor(path+".keeper", *p.Keeper, false)
		}
	})
	if !finds {
		add("the trail needs a place with something to find")
	}
	for i, p := range r.Trail {
		if p.Or == nil {
			continue
		}
		switch {
		case i == 0 || i == len(r.Trail)-1:
			add("trail[%d] cannot be a choice; a trail starts and ends in one place", i)
		case r.Trail[i-1].Or != nil:
			add("trail[%d] cannot be a choice right after another", i)
		case p.Or.Or != nil:
			add("trail[%d] can offer two places at most", i)
		case p.Or.Scene == p.Scene:
			add("trail[%d] offers the same place twice", i)
		}
		if a, ok := LookupPlace(p.Scene); ok {
			if b, ok := LookupPlace(p.Or.Scene); ok && (a.Task == "turn") != (b.Task == "turn") {
				add("trail[%d] offers places that are not worth the same; pick two with something to find", i)
			}
		}
	}
}
