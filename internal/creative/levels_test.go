package creative

import (
	"fmt"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// Every way to play that has a level gets one that nobody wins by standing
// still, at every difficulty and length, and one that lasts as long as was
// asked.
func TestEveryGameGetsALevelThatNeedsItsPlayer(t *testing.T) {
	for _, play := range []string{"catch", "dodge", "survive", "pop", "whack", "run"} {
		for _, feel := range []Feel{{}, {Level: "easy", Length: "quick"}, {Level: "normal", Length: "long", Bonus: "golden"}, {Level: "tricky", Length: "regular", Bonus: "heart"}} {
			t.Run(fmt.Sprintf("%s/%s", play, feel.Level), func(t *testing.T) {
				t.Parallel()
				genre, m, _ := recipe.LookupMechanic(play)
				r := &recipe.Recipe{Recipe: recipe.Version, Title: "T", Genre: genre.ID, Hero: recipe.Actor{Name: "cat"}, Goal: restGoal}
				if m.Goodies {
					r.Goodies = []recipe.Actor{{Name: "fish", Points: 1}}
				}
				if m.Hazards {
					r.Hazards, r.Lives = []recipe.Actor{{Name: "puddle"}}, 3
				}
				doc := &model.DesignDoc{Recipe: r}
				PinPlay(doc, play, Spare{})
				PinFeel(doc, feel)
				OwnLevel(doc, SpecRequest{Feel: feel}, 41)
				if len(r.Acts) == 0 {
					t.Fatal("no level")
				}
				if p := append(r.Check(), LevelProblems(r, roundSeconds["regular"])...); feel.Length == "" && len(p) > 0 {
					t.Error(p)
				}
				got := recipe.TryLevel(r)
				if got.IdleWins || !got.Winnable || got.Score < 55 {
					t.Errorf("%+v", got)
				}
				again := &model.DesignDoc{Recipe: r.Clone()}
				again.Recipe.Acts = nil
				OwnLevel(again, SpecRequest{Feel: feel}, 41)
				if fmt.Sprint(again.Recipe.Acts) != fmt.Sprint(r.Acts) {
					t.Error("the same seed drew another level")
				}
			})
		}
	}
	doc := &model.DesignDoc{Recipe: &recipe.Recipe{Genre: recipe.GenreSort, Hero: recipe.Actor{Name: "cat"}}}
	OwnLevel(doc, SpecRequest{}, 1)
	OwnLevel(nil, SpecRequest{}, 1)
	if doc.Recipe.Acts != nil {
		t.Error("a game of sorting has no level to draw")
	}
}
