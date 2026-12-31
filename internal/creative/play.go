package creative

import (
	"slices"
	"strings"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// playSurviveGoal is how long, in seconds, a game the creator chose to
// survive lasts when the design gives no usable time.
const playSurviveGoal = 30

// Spare is ready-made art for the roles a way to play needs. An empty
// Goodie falls back to a procedural star.
type Spare struct {
	// Catch and Dodge are what the creator picked. All of it is in the game,
	// next to their own pictures, as far as there is room.
	Catch, Dodge []model.Element
	Goodie       model.Element
	Hazard       model.Element
	// Hero plays when nobody in the creator's own content does.
	Hero model.Element
}

// PinPlay makes a design's roles fit the way to play the creator picked,
// whatever the specifier wrote: a mechanic is exactly the roles it fills,
// so catch loses its hazards, survive its goodies, and dodge gets both.
// The creator's own content comes first. A role they pinned on a picture
// stays (the game then plays the nearest mechanic of the same genre), what
// they drew or named is moved before anything is added, and only a role
// still empty is filled from spare. Calling it again changes nothing.
func PinPlay(doc *model.DesignDoc, play string, spare Spare) {
	if doc == nil || doc.Recipe == nil {
		return
	}
	r := doc.Recipe
	defer keepSpareElements(doc, spare)
	_, m, ok := recipe.LookupMechanic(play)
	if !ok {
		return
	}
	pinned, pictures := map[string]bool{}, map[string]bool{}
	if doc.Gist != nil {
		for _, s := range doc.Gist.Subjects {
			if s.ElementID != "" {
				pinned[s.ElementID] = s.RoleFrom == "creator"
				pictures[s.ElementID] = s.Picture
			}
		}
	}
	split := func(list []recipe.Actor) (keep, free []recipe.Actor) {
		for _, a := range list {
			if a.Sprite != "" && pinned[a.Sprite] {
				keep = append(keep, a)
			} else {
				free = append(free, a)
			}
		}
		return keep, free
	}
	changed := false
	if !m.Hazards {
		keep, free := split(r.Hazards)
		changed = changed || len(free) > 0
		r.Hazards = keep
		for _, a := range free {
			// A picture of the creator's is better caught than left out.
			if pictures[a.Sprite] && len(r.Goodies) < recipe.MaxGoodies {
				a.Points = 1
				r.Goodies = append(r.Goodies, a)
			}
		}
	}
	if !m.Goodies {
		keep, free := split(r.Goodies)
		changed = changed || len(free) > 0
		r.Goodies = keep
		for _, a := range free {
			// With nothing to dodge yet, what they drew comes at them. Other
			// pictures join in, so none of them is left out of the game.
			if a.Sprite != "" && len(r.Hazards) < recipe.MaxHazards && (len(r.Hazards) == 0 || pictures[a.Sprite]) {
				a.Points = 0
				r.Hazards = append(r.Hazards, a)
			}
		}
	}
	if m.Goodies {
		join(&r.Goodies, spare.Catch, 1, recipe.MaxGoodies)
	}
	if m.Hazards {
		join(&r.Hazards, spare.Dodge, 0, recipe.MaxHazards)
	}
	if m.Hazards && len(r.Hazards) == 0 {
		changed = true
		if _, free := split(r.Goodies); m.Goodies && len(r.Goodies) > 1 && len(free) > 0 {
			last := free[len(free)-1]
			r.Goodies = without(r.Goodies, last)
			last.Points = 0
			r.Hazards = []recipe.Actor{last}
		} else {
			r.Hazards = []recipe.Actor{{Name: spare.Hazard.Label, Sprite: spare.Hazard.ID}}
		}
	}
	if m.Goodies && len(r.Goodies) == 0 {
		changed = true
		r.Goodies = []recipe.Actor{{Name: "star", Points: 1}}
		if spare.Goodie.ID != "" {
			r.Goodies = []recipe.Actor{{Name: spare.Goodie.Label, Sprite: spare.Goodie.ID, Points: 1}}
		}
	}
	if len(r.Hazards) > 0 && r.Lives == 0 {
		r.Lives = 3
	}
	if r.Mechanic() == "survive" {
		if r.Goal < recipe.MinSurvive {
			r.Goal = playSurviveGoal
		}
		// Low risk holds hazards back for the first ten seconds, which is
		// an empty screen when hazards are all there is. Slower is gentler.
		if r.Risk == "" {
			r.Risk = "normal"
			if r.Pace == "" {
				r.Pace = "calm"
			}
		}
	}
	if changed {
		// Words written for the old roles would describe another game.
		r.Hint = ""
		if strings.TrimSpace(r.Pitch) != "" {
			r.Pitch = PitchFor(r)
		}
	}
}

// join adds what a creator picked to a role, each thing once and no more
// than the role holds.
func join(role *[]recipe.Actor, picked []model.Element, points, most int) {
	for _, e := range picked {
		if len(*role) < most && !slices.ContainsFunc(*role, func(a recipe.Actor) bool { return a.Sprite == e.ID }) {
			*role = append(*role, recipe.Actor{Name: e.Label, Sprite: e.ID, Points: points})
		}
	}
}

func without(list []recipe.Actor, drop recipe.Actor) []recipe.Actor {
	out := make([]recipe.Actor, 0, len(list))
	for _, a := range list {
		if a != drop {
			out = append(out, a)
		}
	}
	return out
}

// keepSpareElements lists the spare art a recipe uses among the design's
// elements, where ART finds every sprite.
func keepSpareElements(doc *model.DesignDoc, spare Spare) {
	for _, e := range slices.Concat([]model.Element{spare.Goodie, spare.Hazard, spare.Hero}, spare.Catch, spare.Dodge) {
		if e.ID == "" {
			continue
		}
		have := false
		for _, x := range doc.Elements {
			have = have || x.ID == e.ID
		}
		if role, _ := roleOf(doc, e.ID); !have && role != "" && role != "scenery" {
			doc.Elements = append(append([]model.Element(nil), doc.Elements...), e)
		}
	}
}

// PitchFor is the one-line pitch of a recipe, read from its roles.
func PitchFor(r *recipe.Recipe) string {
	if r.Genre == recipe.GenreAdventure {
		if p := unshaped(r).AdventurePitch(); p != "" {
			return clipText(p, 200)
		}
	}
	return clipText(heuristicPitch(r, spoken(r.Hero.Name)), 200)
}
