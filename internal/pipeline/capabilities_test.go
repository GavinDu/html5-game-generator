package pipeline

import (
	"strings"
	"testing"

	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
	"doodlequest/internal/store"
)

// Every game the pipeline publishes, new or remixed, names every runtime
// capability it uses, so a host that lacks one can refuse it up front.
func TestPublishedGamesDeclareEveryCapabilityTheyUse(t *testing.T) {
	st := store.NewMemoryStore()
	r := NewRunner(st)
	r.ConfigureCreative("fake", nil, &scriptedSpecifier{designs: []*model.DesignDoc{goodDodger()}})
	parent := publishRecipeParent(t, st, r)
	waitPipelineStatus(t, st, startRemix(st, r, parent, "capremix1", StartOptions{Genre: "tap"}).ID, model.JobDone)
	for _, id := range []string{parent.ID, "capremix1"} {
		g, ok := st.GetGame(id)
		if !ok || g.GameIR == nil {
			t.Fatalf("game %s was not published", id)
		}
		if missing := gameir.UndeclaredCapabilities(g.GameIR); len(missing) > 0 {
			t.Fatalf("game %s uses undeclared capabilities %s", id, strings.Join(missing, ", "))
		}
		if len(gameir.RequiredCapabilities(g.GameIR)) < 4 {
			t.Fatalf("game %s required capabilities look incomplete: %v", id, gameir.RequiredCapabilities(g.GameIR))
		}
	}
}
