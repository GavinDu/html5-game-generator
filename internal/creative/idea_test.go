package creative

import (
	"context"
	"testing"
)

func TestIdeaElementsRoles(t *testing.T) {
	cases := []struct {
		idea   string
		labels []string
	}{
		{"A cat who catches fish and dodges crabs", []string{"cat", "fish", "crabs"}},
		{"penguin collects snowflakes while avoiding falling icicles!", []string{"penguin", "snowflakes", "icicles"}},
		{"A brave robot dodges meteors", []string{"brave robot", "star", "meteors"}},
		{"my dog eats tacos", []string{"dog", "tacos"}},
		{"a frog who eats flies but never bees", []string{"frog", "flies", "bees"}},
		{"dragon, castle, knights", []string{"dragon", "castle", "knights"}},
		{"   ", []string{"hero"}},
		{"Catch the stars", []string{"hero", "stars"}},
	}
	for _, c := range cases {
		got := IdeaElements(c.idea)
		var labels []string
		for _, e := range got {
			labels = append(labels, e.Label)
		}
		if len(labels) != len(c.labels) {
			t.Fatalf("%q: labels %v, want %v", c.idea, labels, c.labels)
		}
		for i := range labels {
			if labels[i] != c.labels[i] {
				t.Fatalf("%q: labels %v, want %v", c.idea, labels, c.labels)
			}
		}
		if got[0].Kind != "character" {
			t.Fatalf("%q: hero kind %q", c.idea, got[0].Kind)
		}
	}
}

func TestIdeaElementsFeedHeuristicSpec(t *testing.T) {
	els := IdeaElements("a cat who catches fish and dodges crabs")
	doc, _, err := Heuristic{}.Specify(context.Background(), SpecRequest{Elements: els, Intent: "a cat who catches fish and dodges crabs"})
	if err != nil {
		t.Fatal(err)
	}
	r := doc.Recipe
	if r.Hero.Name != "cat" || len(r.Goodies) != 1 || r.Goodies[0].Name != "fish" || len(r.Hazards) != 1 || r.Hazards[0].Name != "crabs" {
		t.Fatalf("recipe roles: hero %q goodies %+v hazards %+v", r.Hero.Name, r.Goodies, r.Hazards)
	}
}

func TestIdeaElementsBoundsLongInput(t *testing.T) {
	long := ""
	for i := 0; i < 500; i++ {
		long += "supercalifragilistic "
	}
	for _, e := range IdeaElements(long) {
		if len([]rune(e.Label)) > 40 {
			t.Fatalf("label too long: %d", len(e.Label))
		}
	}
}
