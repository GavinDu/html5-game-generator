package templates

import (
	"regexp"
	"strings"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/recipe"
)

// Every subject has a story: a hero begins and ends it, a place says what
// happens on the way, and every line fits with any cast in it.
func TestEverySubjectHasAStory(t *testing.T) {
	slot := regexp.MustCompile(`\{\w+\}`)
	seen := map[string]string{}
	for _, s := range Subjects() {
		v := s.Told()
		need := map[string]string{"open": v.Open, "dodge": v.Dodge, "win": v.Win}
		if s.Place != "" {
			need = map[string]string{"open": v.Open, "dodge": v.Dodge, "mid": v.Mid, "near": v.Near}
		}
		for part, line := range need {
			if line == "" {
				t.Errorf("%s has nothing to say for %s", s.ID, part)
			}
			for _, w := range slot.FindAllString(line, -1) {
				if w != "{hero}" && w != "{goodies}" && w != "{hazards}" || part == "dodge" && w == "{goodies}" || part == "open" && w == "{hazards}" {
					t.Errorf("%s: %q cannot be filled in %q", s.ID, w, line)
				}
			}
			full := strings.NewReplacer("{hero}", "the little explorer", "{goodies}", "chocolate cupcakes", "{hazards}", "vacuum cleaners").Replace(line)
			if len(full) > recipe.MaxStoryLine || part == "win" && len(full) > 80 {
				t.Errorf("%s: %d characters in %q", s.ID, len(full), full)
			}
			if other := seen[line]; other != "" && part != "dodge" {
				t.Errorf("%s and %s say the same: %q", s.ID, other, line)
			}
			seen[line] = s.ID
		}
	}
	for _, p := range packs {
		if w := creative.Voice(p.Words); w.Open == "" || w.Dodge == "" || w.Mid == "" || w.Near == "" || w.Win == "" || w.Lose == "" {
			t.Errorf("%s has a line missing: %+v", p.ID, w)
		}
	}
}

func TestTheStoryFollowsThePictures(t *testing.T) {
	pick := Pick{Pack: "garden"}
	got := Tell(pick, "cat", "beach")
	if got.Open != tales["cat"].Open || got.Mid != spots["beach"].Mid || got.Win != tales["cat"].Win || got.Lose != Voice(pick).Lose {
		t.Errorf("%+v", got)
	}
	if got := Tell(pick, "", "beach"); got.Open != spots["beach"].Open || got.Win != Voice(pick).Win {
		t.Errorf("a place with nobody in it begins the story: %+v", got)
	}
	if Tell(pick, "beach", "cat") != Voice(pick) {
		t.Error("a beach is no hero, and a cat no place")
	}
	for name, want := range map[string]string{"red motorcycle": "bike", "Cups": "drink", "tower": "city", "Grandma": "", "somebody": "", "person": ""} {
		if s, _ := SubjectNamed(name); s.ID != want {
			t.Errorf("%q is a %q, not a %q", name, want, s.ID)
		}
	}
	for _, id := range []string{"cat", "person", "toy", "robot", "drawing", "beach", "halloween", "animal"} {
		if s, ok := LookupSubject(id); !ok || s.Faceless() {
			t.Errorf("no face is ever drawn on a %s", id)
		}
	}
	for _, id := range []string{"drink", "bike", "flower", "fruit", "party"} {
		if s, _ := LookupSubject(id); !s.Faceless() {
			t.Errorf("a %s has no face of its own", id)
		}
	}
}
