package recipe_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"doodlequest/internal/gameir"
	"doodlequest/internal/recipe"
)

// storyShows maps each show_text value to the rule that shows it, with the
// threshold it fires at (-1 for game_start).
type storyShow struct {
	rule string
	at   int
	vari string
}

func storyShows(t *testing.T, ir *gameir.Document) map[string]storyShow {
	t.Helper()
	out := map[string]storyShow{}
	for _, rule := range ir.Rules {
		for _, a := range rule.Actions {
			if a.Type != "show_text" || rule.ID == "win" {
				continue
			}
			text, _ := a.Value.(string)
			show := storyShow{rule: rule.ID, at: -1}
			if rule.When.Event != "game_start" {
				if len(rule.Conditions) != 1 || rule.Conditions[0].Operator != "eq" {
					t.Fatalf("story rule %s must fire on one eq threshold: %+v", rule.ID, rule.Conditions)
				}
				show.vari = rule.Conditions[0].Variable
				switch v := rule.Conditions[0].Value.(type) {
				case int:
					show.at = v
				case float64:
					show.at = int(v)
				}
			}
			if _, dup := out[text]; dup {
				t.Fatalf("story line %q shown twice", text)
			}
			out[text] = show
		}
	}
	return out
}

// Every story line is told once, in order: the first when play starts and
// the rest on rising catch counts, all before the win. A goal smaller than
// the story is raised so no two lines share a catch.
func TestStoryLinesAreToldInOrderAsTheGoalFills(t *testing.T) {
	for _, genre := range []string{"falling", "tap"} {
		for lines := 1; lines <= recipe.MaxStory; lines++ {
			for _, goal := range []int{0, 5, 7, 30} {
				r := &recipe.Recipe{Recipe: "1", Title: "Story", Genre: genre, Hero: recipe.Actor{Name: "cat"},
					Goodies: []recipe.Actor{{Name: "fish"}}, Goal: goal}
				for i := 0; i < lines; i++ {
					r.Story = append(r.Story, fmt.Sprintf("line %d", i+1))
				}
				t.Run(fmt.Sprintf("%s-%d-lines-goal-%d", genre, lines, goal), func(t *testing.T) {
					_, res := compileChecked(t, r, recipe.Options{GameID: "story"})
					target := res.IR.Experience.Objective.Target
					if target < lines {
						t.Fatalf("goal %d is below %d story lines", target, lines)
					}
					shows := storyShows(t, res.IR)
					prev := -2
					for i := 0; i < lines; i++ {
						s, ok := shows[fmt.Sprintf("line %d", i+1)]
						if !ok {
							t.Fatalf("line %d is never shown", i+1)
						}
						if i == 0 && s.at != -1 {
							t.Fatalf("the first line must show at game start, got %+v", s)
						}
						if i > 0 && (s.vari != "caught" || s.at <= prev || s.at < 1 || s.at >= target) {
							t.Fatalf("line %d shows at %+v after %d (goal %d)", i+1, s, prev, target)
						}
						prev = s.at
					}
				})
			}
		}
	}
}

// A survive game (hazards only) spreads its story over the seconds to
// survive with a chapter clock.
func TestSurviveStoryIsSpreadOverTime(t *testing.T) {
	r := &recipe.Recipe{Recipe: "1", Title: "Storm", Hero: recipe.Actor{Name: "boat"},
		Hazards: []recipe.Actor{{Name: "wave"}}, Goal: 60,
		Story: []string{"The storm rolls in.", "Waves grow taller.", "The lighthouse blinks!", "Calm water ahead."}}
	_, res := compileChecked(t, r, recipe.Options{GameID: "storm"})
	var clock *gameir.Rule
	for i := range res.IR.Rules {
		if res.IR.Rules[i].ID == "story-clock" {
			clock = &res.IR.Rules[i]
		}
	}
	if clock == nil || clock.When.Event != "timer_elapsed" || clock.When.Value == nil || *clock.When.Value != 15 {
		t.Fatalf("want a 15 second story clock, got %+v", clock)
	}
	shows := storyShows(t, res.IR)
	for i, line := range r.Story {
		s, ok := shows[line]
		if !ok {
			t.Fatalf("line %q is never shown", line)
		}
		if i > 0 && (s.vari != "chapter" || s.at != i) {
			t.Fatalf("line %d shows at %+v", i+1, s)
		}
	}
}

// Story never changes how the game plays: the same recipe with and
// without a story has the same entities, physics and objective.
func TestStoryNeverChangesPlay(t *testing.T) {
	base := &recipe.Recipe{Recipe: "1", Title: "Snack", Hero: recipe.Actor{Name: "cat"},
		Goodies: []recipe.Actor{{Name: "fish"}}, Hazards: []recipe.Actor{{Name: "vacuum"}}, Goal: 12}
	told := *base
	told.Story = []string{"Mochi wakes up hungry.", "The vacuum roars!", "Fish bowl in sight."}
	_, a := compileChecked(t, base, recipe.Options{GameID: "g"})
	_, b := compileChecked(t, &told, recipe.Options{GameID: "g"})
	same := func(x, y any) bool {
		xa, _ := json.Marshal(x)
		ya, _ := json.Marshal(y)
		return string(xa) == string(ya)
	}
	if !same(a.IR.Scenes, b.IR.Scenes) || !same(a.IR.Experience, b.IR.Experience) {
		t.Fatal("a story changed the scene or the experience block")
	}
}

func TestCheckReportsStoryProblems(t *testing.T) {
	r := &recipe.Recipe{Recipe: "1", Title: "T", Hero: recipe.Actor{Name: "h"}, Goodies: []recipe.Actor{{Name: "g"}},
		Story: []string{"a", " ", "c", "d", "e", "f", "g"}}
	got := strings.Join(r.Check(), "; ")
	for _, want := range []string{"at most 6 story lines", "story[1] is empty"} {
		if !strings.Contains(got, want) {
			t.Errorf("Check() = %q, want it to mention %q", got, want)
		}
	}
	long := &recipe.Recipe{Recipe: "1", Title: "T", Hero: recipe.Actor{Name: "h"}, Goodies: []recipe.Actor{{Name: "g"}},
		Story: []string{strings.Repeat("long ", 60)}}
	_, res := compileChecked(t, long, recipe.Options{GameID: "g"})
	for text := range storyShows(t, res.IR) {
		if len(text) > recipe.MaxStoryLine {
			t.Fatalf("story line kept %d bytes, want at most %d", len(text), recipe.MaxStoryLine)
		}
	}
}
