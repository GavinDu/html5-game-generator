package llm

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/model"
)

// A game made from creator content sends the gist as creator_content:
// pinned roles as "keep", roles read from words as "suggest", the story
// beats and title, and the system prompt tells the model to keep them.
func TestSpecifySendsCreatorContent(t *testing.T) {
	var req map[string]any
	srv := fakeAPI(t, dodgeRecipeJSON, "end_turn", &req, nil)
	defer srv.Close()
	els := []model.Element{{ID: "el_1", Label: "Mochi", SourceRef: "asset_1"}, {ID: "el_2", Label: "vacuum"}}
	gist := &model.Gist{
		Title: "Mochi's Breakfast", Story: []string{"Mochi wakes up hungry.", "The vacuum roars!"},
		Mood: "playful", MoodFrom: "creator",
		Subjects: []model.GistSubject{
			{ElementID: "el_1", Picture: true, Name: "Mochi", NameFrom: "creator", Role: "hero", RoleFrom: "creator"},
			{ElementID: "el_2", Name: "vacuum", NameFrom: "words", Role: "hazard", RoleFrom: "words"},
		},
	}
	if _, _, err := client(srv.URL).Specify(context.Background(), creative.SpecRequest{Elements: els, Gist: gist}); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(req["messages"])
	msg := string(raw)
	for _, want := range []string{"creator_content", "keep hero", "suggest hazard", "Mochi wakes up hungry.", "Mochi's Breakfast", "story_beats"} {
		if !strings.Contains(msg, want) && !strings.Contains(msg, strings.ReplaceAll(want, "'", "\\u0027")) {
			t.Errorf("spec prompt is missing %q: %s", want, msg)
		}
	}
	system, _ := json.Marshal(req["system"])
	if !strings.Contains(string(system), "word for word") || !strings.Contains(string(system), "never change it") {
		t.Fatal("system prompt must tell the model to keep the creator's beats and pinned roles")
	}
}

// Without creator content the payload is unchanged.
func TestSpecifyWithoutContentSendsNoCreatorContent(t *testing.T) {
	var req map[string]any
	srv := fakeAPI(t, dodgeRecipeJSON, "end_turn", &req, nil)
	defer srv.Close()
	if _, _, err := client(srv.URL).Specify(context.Background(), creative.SpecRequest{Elements: []model.Element{{ID: "el_1", Label: "cat"}}}); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(req["messages"])
	if strings.Contains(string(raw), "creator_content") {
		t.Fatal("a game without content must not send creator_content")
	}
}
