package recipe

import (
	"strings"
	"testing"
)

func TestAHeroIsSpokenOfAndSpokenTo(t *testing.T) {
	for name, want := range map[string]string{"cat": "the cat", "Mochi": "Mochi", "my cat": "my cat", "gray friend": "our hero", "": "our hero", "old boat": "the old boat"} {
		if got := Spoken(name); got != want {
			t.Errorf("%q is spoken of as %q, not %q", name, want, got)
		}
	}
	for line, want := range map[string]string{
		"run, the cat! the cat runs.": "Run, cat! The cat runs.",
		"hooray for the cat!":         "Hooray for the cat!",
	} {
		if got := Voiced(line, "the cat"); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if got := Voiced("Well done, our hero!", UnnamedHero); got != "Well done, hero!" {
		t.Error(got)
	}
}

// An adventure through a creator's own picture begins there, comes back and
// says what the place is called.
func TestAnAdventureLeadsToThePlaceInThePhoto(t *testing.T) {
	r := &Recipe{Recipe: Version, Title: "Out", Genre: GenreAdventure, Hero: Actor{Name: "cat"}, Goodies: []Actor{{Name: "coin", Points: 1}},
		Scene: "snow", Photos: []string{"el_9"}, PhotoNames: []string{"tower"}}
	r.FillTrail()
	res, err := Compile(r, Options{GameID: "photo-trip"})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.IR.Experience.Objective.Label; got != "Find the way back to the tower" {
		t.Errorf("goal %q", got)
	}
	places, shown := res.IR.Scenes[0].Places, 0
	for _, e := range res.IR.Scenes[0].Entities {
		if e.AssetID == "el_9" {
			shown++
		}
	}
	if shown != 2 || places[0].Name != "The tower" || places[len(places)-1].Name != "The tower" {
		t.Errorf("the picture is shown %d times, places %+v", shown, places)
	}
	said := ""
	for _, rule := range res.IR.Rules {
		for _, a := range rule.Actions {
			if line, ok := a.Value.(string); ok && a.Type == "show_text" {
				said += line + "\n"
			}
		}
	}
	for _, want := range []string{"The cat sets out from the tower.", "There it is, the tower!", "You made it, cat!"} {
		if !strings.Contains(said, want) {
			t.Errorf("nobody says %q in:\n%s", want, said)
		}
	}
	r.Photos, r.PhotoNames = []string{"el_1", "el_2"}, []string{"", "beach"}
	if res, err = Compile(r, Options{GameID: "photo-trip"}); err != nil || res.IR.Experience.Objective.Label != "Find the way to the beach" {
		t.Errorf("%v %q", err, res.IR.Experience.Objective.Label)
	}
	r.PhotoNames = nil
	if res, _ = Compile(r, Options{GameID: "photo-trip"}); res.IR.Experience.Objective.Label != "Find the way to the photo" {
		t.Error(res.IR.Experience.Objective.Label)
	}
}
