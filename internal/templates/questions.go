package templates

import (
	"slices"

	"doodlequest/internal/creative"
	"doodlequest/internal/recipe"
)

// Question is one guided question. Every one has a default answer, so a
// creator can stop answering at any point and still get a whole game.
type Question struct {
	ID     string
	Prompt string
	// Step groups questions into the pages of the guided flow.
	Step    string
	Default string
	// Choices are the answers. Plays, when set, are the ways to play an
	// answer or the whole question means something for.
	Choices []Answer
	Plays   []string
	// Max is how many answers can be picked (1 unless it says more). Most,
	// where it is set, is the real limit: clients from before it only know
	// how to show and send Max.
	Max, Most int
}

// Answer is one choice.
type Answer struct {
	creative.Choice
	// Art is the CastItem ref whose picture shows it, for casting answers,
	// or a place's ("place/reef").
	Art   string
	Plays []string
	// Words are the things and places in a creator's pictures or idea that
	// this answer goes with. A client matches them to recommend answers
	// (docs/GUIDED_FLOW.md).
	Words []string
}

// Questions is the standard guided flow, in order. Each answer changes the
// game that comes out; docs/GUIDED_FLOW.md says how.
func Questions() []Question {
	var plays, worlds, looks []Answer
	for _, id := range Plays {
		_, m, _ := recipe.LookupMechanic(id)
		plays = append(plays, Answer{Choice: creative.Choice{ID: m.ID, Name: m.Name, Blurb: m.Blurb}})
	}
	for _, p := range packs {
		worlds = append(worlds, Answer{Choice: creative.Choice{ID: p.ID, Name: p.Name}, Art: p.piece(p.Hero).Ref(), Words: creative.SceneWords(p.ID)})
	}
	for _, st := range recipe.Styles() {
		var suits []string
		for _, id := range Plays {
			if g, _, _ := recipe.LookupMechanic(id); g.Suits(st.ID) {
				suits = append(suits, id)
			}
		}
		looks = append(looks, Answer{Choice: creative.Choice{ID: st.ID, Name: st.Name, Blurb: st.Summary}, Plays: suits})
	}
	with := func(use func(recipe.GenreMechanic) bool) []string {
		var out []string
		for _, id := range Plays {
			if _, m, _ := recipe.LookupMechanic(id); use(m) {
				out = append(out, id)
			}
		}
		return out
	}
	catching := with(func(m recipe.GenreMechanic) bool { return m.Goodies })
	dodging := with(func(m recipe.GenreMechanic) bool { return m.Hazards })
	// The path has no place in every catching game, and one answer is no
	// question.
	progress := with(func(m recipe.GenreMechanic) bool { return creative.Suits(m.ID, "path") })
	var places []Answer
	for _, k := range recipe.PlaceKinds() {
		places = append(places, Answer{Choice: creative.Choice{ID: k.ID, Name: k.Name}, Art: PlaceArt + "/" + k.ID, Words: creative.SceneWords(recipe.PlaceScene(k.ID))})
	}
	exploring := with(func(m recipe.GenreMechanic) bool {
		g, _, _ := recipe.LookupMechanic(m.ID)
		return g.ID == recipe.GenreAdventure
	})
	var kinds []Answer
	for _, a := range recipe.Adventures() {
		k := Answer{Choice: creative.Choice{ID: a.ID, Name: a.Name, Blurb: a.Blurb}, Art: adventureArt[a.ID], Words: a.Words}
		if a.Hazards {
			k.Plays = with(func(m recipe.GenreMechanic) bool { return m.Hazards && slices.Contains(exploring, m.ID) })
		}
		kinds = append(kinds, k)
	}
	return []Question{
		{ID: "play", Step: "play", Prompt: "How do you play?", Default: Plays[0], Choices: plays, Max: 1},
		{ID: "adventure", Step: "play", Prompt: "What kind of adventure?", Default: recipe.AdventureIDs[0], Choices: kinds, Plays: exploring, Max: 1},
		{ID: "pack", Step: "world", Prompt: "Where does it happen?", Default: packs[0].ID, Choices: worlds, Max: 1},
		{ID: "hero", Step: "cast", Prompt: "Who is the hero?", Choices: castAnswers("hero"), Max: 1},
		{ID: "catch", Step: "cast", Prompt: "What do you collect?", Choices: castAnswers("goodie"), Plays: catching, Max: 2, Most: recipe.MaxGoodies},
		{ID: "dodge", Step: "cast", Prompt: "What gets in the way?", Choices: castAnswers("hazard"), Plays: dodging, Max: 1, Most: recipe.MaxHazards},
		{ID: "trail", Step: "cast", Prompt: "Where does the adventure go?", Choices: places, Plays: exploring, Max: MaxTrail},
		{ID: "meet", Step: "cast", Prompt: "Who do you meet?", Choices: castAnswers("hero"), Plays: exploring, Max: MaxMeet},
		{ID: "level", Step: "feel", Prompt: "How hard is it?", Default: "normal", Choices: answers(creative.Levels), Max: 1},
		{ID: "length", Step: "feel", Prompt: "How long is a round?", Default: "regular", Choices: answers(creative.Lengths), Max: 1},
		{ID: "surprise", Step: "feel", Prompt: "Any surprises?", Default: "golden", Choices: answers(creative.BonusChoices), Max: 1},
		{ID: "progress", Step: "feel", Prompt: "What shows you're winning?", Default: "rainbow", Choices: answers(creative.ProgressChoices),
			Plays: progress, Max: 1},
		{ID: "style", Step: "look", Prompt: "How does it look?", Default: recipe.StyleIDs[0], Choices: looks, Max: 1},
	}
}

// adventureArt is the picture that shows each kind of adventure.
var adventureArt = map[string]string{
	recipe.Escape: "more/shut-gate", recipe.Chase: "more/monster", recipe.Mystery: "more/open-clam", recipe.Course: "more/cone",
	recipe.Night: "spooky/lantern", recipe.Treasure: "more/treasure-map", recipe.Rescue: "more/heart", recipe.Boss: "more/dragon",
	recipe.Friends: "more/bear",
}

// PlaceArt is the art directory of the places an adventure goes through,
// whose pictures are painted (media.PlacePNG), not drawn.
const PlaceArt = "place"

func answers(cs []creative.Choice) []Answer {
	out := make([]Answer, len(cs))
	for i, c := range cs {
		out[i] = Answer{Choice: c}
		for _, id := range Plays {
			if creative.Suits(id, c.ID) {
				out[i].Plays = append(out[i].Plays, id)
			}
		}
		if len(out[i].Plays) == len(Plays) {
			out[i].Plays = nil
		}
	}
	return out
}

// castAnswers offers a role's art. The default is the world's own piece,
// so these questions name none.
func castAnswers(role string) []Answer {
	var out []Answer
	for _, c := range Cast(role) {
		out = append(out, Answer{Choice: creative.Choice{ID: c.Ref(), Name: c.Name}, Art: c.Ref(), Words: c.Words()})
	}
	return out
}

// Default is what a question left unanswered means for a way to play: its
// default when that suits, else the first answer that does ("" when none
// does).
func Default(question, play string) string {
	for _, q := range Questions() {
		if q.ID != question {
			continue
		}
		suits := func(a Answer) bool { return len(a.Plays) == 0 || slices.Contains(a.Plays, play) }
		for _, a := range q.Choices {
			if a.ID == q.Default && suits(a) {
				return a.ID
			}
		}
		for _, a := range q.Choices {
			if suits(a) {
				return a.ID
			}
		}
	}
	return ""
}
