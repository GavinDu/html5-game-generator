package creative

import (
	"slices"
	"strings"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// Journey is what a creator answered about where an adventure goes and who
// is met on the way. Empty fields are open.
type Journey struct {
	// Trail are recipe.PlaceIDs in the order they were picked.
	Trail []string
	// Adventure is one of recipe.AdventureIDs.
	Adventure string
	// Friends are the elements met on the way, first place first.
	Friends []model.Element
}

// finds is how many things each place of an adventure asks for.
var finds = map[string]int{"quick": 2, "regular": 3, "long": 4}

// PinJourney gives an adventure its trail: the places the creator picked,
// else the default journey for its scene. The friends they picked are met
// in the first places that have room for one (their own pictures first), and then the characters of
// their own pictures that play no other part, so whoever they drew is
// someone to help and not a bystander. Any other game is left alone, and
// calling it again changes nothing.
func PinJourney(doc *model.DesignDoc, j Journey, length string) {
	if doc == nil || doc.Recipe == nil || doc.Recipe.Genre != recipe.GenreAdventure {
		return
	}
	r := doc.Recipe
	r.Progress = ""
	if len(j.Trail) > 0 {
		r.Trail = recipe.TrailThrough(j.Trail, recipe.StartPlace(r.Scene))
	}
	r.FillTrail()
	if length == "" && r.Goal == 3*finds["regular"] {
		length = "regular" // what an open length means, however many places
	}
	if n, ok := finds[length]; ok {
		r.Goal = n * r.Counted()
	}
	pinnedScenery := map[string]bool{}
	var friends []model.Element
	if doc.Gist != nil {
		for _, s := range doc.Gist.Subjects {
			pinnedScenery[s.ElementID] = s.Role != "" && s.RoleFrom == "creator"
			for _, e := range doc.Elements {
				if e.ID == s.ElementID && s.Role == "friend" && s.RoleFrom == "creator" {
					friends = append(friends, e)
				}
			}
		}
	}
	friends = append(friends, j.Friends...)
	for _, a := range SceneryFor(doc) {
		for _, e := range doc.Elements {
			if e.ID == a.Sprite && e.Kind == "character" && !pinnedScenery[e.ID] {
				friends = append(friends, e)
			}
		}
	}
	// meet puts the next friend who is nobody else in this game in a place.
	meet := func(p *recipe.Place) {
		for len(friends) > 0 && p.Keeper == nil {
			f := friends[0]
			friends = friends[1:]
			if role, _ := roleOf(doc, f.ID); role != "" && role != "scenery" {
				continue
			}
			p.Keeper = &recipe.Actor{Name: f.Label, Sprite: f.ID}
			if !slices.ContainsFunc(doc.Elements, func(e model.Element) bool { return e.ID == f.ID }) {
				doc.Elements = append(append([]model.Element(nil), doc.Elements...), f)
			}
		}
	}
	// Whoever the story is about finding is found last.
	if doc.Gist != nil && len(r.Trail) > 1 {
		for _, s := range doc.Gist.Subjects {
			n := slices.IndexFunc(friends, func(e model.Element) bool { return s.Last && e.ID == s.ElementID })
			if end := &r.Trail[len(r.Trail)-1]; n >= 0 && end.Keeper == nil {
				friends[0], friends[n] = friends[n], friends[0]
				meet(end)
				break
			}
		}
	}
	// Someone who lives on the way is met at home.
	for i := range r.Trail {
		k, _ := recipe.LookupPlace(r.Trail[i].Scene)
		for n, f := range friends {
			if f.Label == k.Keeper && r.Trail[i].Keeper == nil {
				friends[0], friends[n] = friends[n], friends[0]
				meet(&r.Trail[i])
				break
			}
		}
	}
	for i := range r.Trail {
		p := &r.Trail[i]
		if k, ok := recipe.LookupPlace(p.Scene); !ok || k.Thing || p.Keeper != nil {
			continue
		}
		meet(p)
	}
}

// PinAdventure says what there is to do on an adventure: what the creator
// picked, else what their own words are about, else the most popular kind
// that suits the cast. The game is then named and told accordingly, but for a
// title of the creator's own. Any other game is left alone.
func PinAdventure(doc *model.DesignDoc, req SpecRequest) {
	if doc == nil || doc.Recipe == nil || doc.Recipe.Genre != recipe.GenreAdventure {
		return
	}
	r := doc.Recipe
	hazards := len(r.Hazards) > 0
	r.Adventure = req.Journey.Adventure
	if a, ok := recipe.LookupAdventure(r.Adventure); r.Adventure == "" || !ok || !a.Suits(hazards) {
		text := append([]string{req.Intent, req.Title}, req.Keywords...)
		if doc.Gist != nil {
			text = append(append(text, doc.Gist.Title), doc.Gist.Story...)
		}
		r.Adventure = AdventureFor(hazards, text...)
	}
	if r.Adventure == recipe.Friends {
		return
	}
	if req.Title == "" && (doc.Gist == nil || doc.Gist.Title == "") {
		r.Title = heuristicTitle(r, called(r.Hero.Name))
	}
	r.Hint, r.Pitch = "", PitchFor(r)
	r.WinText, r.LoseText = r.AdventureEnds()
}

// AdventureFor is the kind of adventure somebody's words are about, or the
// most popular one that suits a game with or without trouble.
func AdventureFor(hazards bool, text ...string) string {
	said := " " + strings.Join(strings.Fields(strings.Join(ideaWords(strings.Join(text, " . ")), " ")), " ") + " "
	best, most := "", 0
	for _, a := range recipe.Adventures() {
		if !a.Suits(hazards) {
			continue
		}
		if best == "" {
			best = a.ID
		}
		n := 0
		for _, w := range a.Words {
			if strings.Contains(said, " "+w+" ") || strings.Contains(said, " "+w+"s ") {
				n++
			}
		}
		if n > most {
			best, most = a.ID, n
		}
	}
	return best
}

// adventureTitle names a kind of adventure around its cast, "" for one that
// has no name of its own.
func adventureTitle(r *recipe.Recipe, hero string) string {
	a, ok := recipe.LookupAdventure(r.Adventure)
	if !ok || a.ID == recipe.Friends || r.Genre != recipe.GenreAdventure {
		return ""
	}
	if hero == unnamedHero {
		return "The " + titleWords(a.Name)
	}
	return unshaped(r).AdventureTitle()
}

// unshaped is a recipe whose cast has names that can be said: "gray friend"
// is none.
func unshaped(r *recipe.Recipe) *recipe.Recipe {
	out := r.Clone()
	for i := range out.Goodies {
		if shapeName(out.Goodies[i].Name) {
			out.Goodies[i].Name = "treasure"
		}
	}
	for i := range out.Hazards {
		if shapeName(out.Hazards[i].Name) {
			out.Hazards[i].Name = "monster"
		}
	}
	return out
}
