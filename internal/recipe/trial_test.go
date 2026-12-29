package recipe

import "testing"

func level(goodies, hazards bool, acts ...Act) *Recipe {
	r := &Recipe{Recipe: Version, Title: "Test", Hero: Actor{Name: "cat"}, Acts: acts}
	if goodies {
		r.Goodies = []Actor{{Name: "fish", Points: 1}}
	}
	if hazards {
		r.Hazards, r.Lives = []Actor{{Name: "puddle"}}, 3
	}
	r.Goal = GoalFor(r, 30)
	return r
}

// A level that falls into the hero's lap is found out, and one that has to
// be played is not.
func TestATrialKnowsALevelThatPlaysItself(t *testing.T) {
	lap := Act{Rows: []string{"..o..", "..o..", ".o...", "..o..", "..o.."}}
	quick := Act{Speed: "quick", Rows: []string{"..o..", "..o..", "..o..", "...o.", "..o.."}}
	if got := TryLevel(level(true, false, lap, quick)); !got.IdleWins || got.Score > 55 {
		t.Errorf("standing still wins this one: %+v", got)
	}
	sides := Act{Rows: []string{"o....", "....o", "x....", ".o.x.", "...o.", "o.x..", "....o"}}
	sides.Rows[2] = ".o..."
	busy := Act{Speed: "quick", Rows: []string{"o.x..", "..x.o", ".ox..", "..xo.", "O.x..", "..x.o", ".ox.."}}
	got := TryLevel(level(true, true, sides, busy))
	if got.IdleWins || !got.Winnable || got.Score < 60 {
		t.Errorf("this one has to be played: %+v", got)
	}
	if again := TryLevel(level(true, true, sides, busy)); again != got {
		t.Errorf("the same level got %+v, then %+v", got, again)
	}
	if none := TryLevel(level(true, false)); none != (Trial{}) {
		t.Errorf("no level, no trial: %+v", none)
	}
}
