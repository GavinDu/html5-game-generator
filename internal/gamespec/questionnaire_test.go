package gamespec

import "testing"

// Every factor says what generation does with it, and the table names no
// factor that is not asked.
func TestEveryFactorSaysWhatBecomesOfIt(t *testing.T) {
	counts := map[string]int{}
	seen := map[string]bool{}
	for _, f := range Questionnaire() {
		seen[f.Key] = true
		counts[f.Use]++
		switch f.Use {
		case UseAsked, UseSet:
			if f.Becomes == "" {
				t.Errorf("%s does not say what it became", f.Key)
			}
		case UseUnused:
		default:
			t.Errorf("%s has no use", f.Key)
		}
	}
	for key := range factorUse {
		if !seen[key] {
			t.Errorf("factorUse names %q, which is not a factor", key)
		}
	}
	t.Logf("%v of %d", counts, len(seen))
	if counts[UseAsked] != 7 {
		t.Errorf("%d factors are asked; the guided questions settle the way to play, world, look, name, level, length and surprise", counts[UseAsked])
	}
}
