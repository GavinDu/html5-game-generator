package creative

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

func box() *[4]float64 { b := [4]float64{0.1, 0.1, 0.6, 0.6}; return &b }

// mochiKit is a creator's kit: a photo of their cat, a drawing of a fish
// bowl, a note, two story beats and a title.
func mochiKit() ([]AnalysedAsset, []string) {
	assets := []AnalysedAsset{
		{Caption: "my cat Mochi", Picture: true, Elements: []model.Element{
			{Label: "gray cat", Kind: "character", Box: box(), SourceRef: "asset_1", Description: "a gray cat sitting"},
			{Label: "sofa", Kind: "background", Box: box(), SourceRef: "asset_1"},
			{Label: "yarn ball", Kind: "prop", Box: box(), SourceRef: "asset_1"},
		}},
		{Caption: "her fish bowl", Picture: true, Elements: []model.Element{
			{Label: "fish bowl", Kind: "prop", Box: box(), SourceRef: "asset_2"},
		}},
		{Text: "Mochi loves fish but is scared of the vacuum cleaner."},
	}
	story := []string{"Mochi wakes up hungry.", "The vacuum roars to life!", "Breakfast at last."}
	return assets, story
}

func TestCaptionNameKeepsTheCreatorsName(t *testing.T) {
	for in, want := range map[string]string{
		"my cat Mochi":           "Mochi",
		"Mochi the cat":          "Mochi",
		"our dog Sir Barksalot.": "Sir Barksalot",
		"Grandpa's old truck":    "Grandpa's old truck",
		"this is a dragon":       "dragon",
		"  a red balloon! ":      "red balloon",
		"":                       "",
	} {
		if got := captionName(in); got != want {
			t.Errorf("captionName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRoleCuesReadWhatIsWantedAndWhatIsFeared(t *testing.T) {
	got := roleCues("Mochi loves fish but is scared of the vacuum cleaner, and hides from thunder.")
	want := []cueHit{{"fish", "goodie"}, {"vacuum cleaner", "hazard"}, {"thunder", "hazard"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("roleCues = %+v, want %+v", got, want)
	}
	if hits := roleCues("She loves it and is afraid of them"); len(hits) != 0 {
		t.Fatalf("pronouns are not subjects: %+v", hits)
	}
}

func TestExtractGistKeepsNamesRolesStoryAndMood(t *testing.T) {
	assets, story := mochiKit()
	assets[1].Role = "goodie"
	g := ExtractGist(assets, story, " Mochi's  Breakfast ", "", "a cozy morning")
	if g.Title != "Mochi's Breakfast" || !reflect.DeepEqual(g.Story, story) {
		t.Fatalf("title/story not kept: %q %q", g.Title, g.Story)
	}
	if g.Mood != "calm" || g.MoodFrom != "inferred" {
		t.Fatalf("mood = %q from %q, want calm inferred from 'cozy'", g.Mood, g.MoodFrom)
	}
	byName := map[string]model.GistSubject{}
	for _, s := range g.Subjects {
		byName[s.Name] = s
	}
	mochi, bowl := byName["Mochi"], byName["fish bowl"]
	if !mochi.Picture || mochi.NameFrom != "creator" || mochi.Role != "" {
		t.Fatalf("Mochi: %+v", mochi)
	}
	if !bowl.Picture || bowl.Role != "goodie" || bowl.RoleFrom != "creator" {
		t.Fatalf("fish bowl keeps the creator's role: %+v", bowl)
	}
	vacuum := byName["vacuum cleaner"]
	if vacuum.Picture || vacuum.Role != "hazard" || vacuum.RoleFrom != "words" {
		t.Fatalf("the note's vacuum is a hazard read from words: %+v", vacuum)
	}
	if _, dup := byName["fish"]; dup {
		t.Fatal("'loves fish' must hint the fish bowl's role, not add a second fish")
	}
}

func TestCreatorMoodWinsAndPinnedNoteNamesASubject(t *testing.T) {
	assets := []AnalysedAsset{{Text: "the thunderstorm", Role: "hazard"}}
	g := ExtractGist(assets, nil, "", "spooky", "a cozy game")
	if g.Mood != "spooky" || g.MoodFrom != "creator" {
		t.Fatalf("creator mood must win: %+v", g)
	}
	if len(g.Subjects) != 1 || g.Subjects[0].Name != "thunderstorm" || g.Subjects[0].RoleFrom != "creator" {
		t.Fatalf("a note with a role names one subject: %+v", g.Subjects)
	}
}

func contentDesign(t *testing.T, assets []AnalysedAsset, story []string, title, genre string) (*model.DesignDoc, *model.Gist) {
	t.Helper()
	g := ExtractGist(assets, story, title, "", "")
	els, subj := ContentElements(assets, WordSubjects(g))
	BindGist(g, els, subj)
	doc, _, err := Heuristic{}.Specify(context.Background(), SpecRequest{Elements: els, Gist: g, Genre: genre})
	if err != nil {
		t.Fatal(err)
	}
	return doc, g
}

func TestContentElementsPutSubjectsFirstAndBindTheGist(t *testing.T) {
	assets, story := mochiKit()
	g := ExtractGist(assets, story, "", "", "")
	els, subj := ContentElements(assets, WordSubjects(g))
	ids := []string{}
	for _, e := range els {
		ids = append(ids, e.ID+":"+e.Label)
	}
	want := "el_1:gray cat el_2:fish bowl el_3:vacuum cleaner el_4:sofa el_5:yarn ball"
	if strings.Join(ids, " ") != want {
		t.Fatalf("elements = %s, want %s", strings.Join(ids, " "), want)
	}
	if subj[0] != "el_1" || subj[1] != "el_2" || subj[2] != "" {
		t.Fatalf("subject elements = %v", subj)
	}
	BindGist(g, els, subj)
	for _, s := range g.Subjects {
		if s.ElementID == "" {
			t.Fatalf("subject %q is unbound", s.Name)
		}
	}
	if els[2].Box != nil || els[2].SourceRef != "" {
		t.Fatal("a subject named only in words is drawn for the creator, not cut from a picture")
	}
}

// The no-model provider builds a game around the kit: Mochi is the hero
// (the drawn character), the fish bowl is what Mochi catches, the vacuum
// from the note is the hazard, every beat is told in order after an
// opening line, and the design passes the gist check and compiles.
func TestHeuristicMakesAGameFromTheKit(t *testing.T) {
	assets, story := mochiKit()
	doc, _ := contentDesign(t, assets, story, "Mochi's Breakfast", "")
	r := doc.Recipe
	if r.Hero.Name != "Mochi" || r.Hero.Sprite != "el_1" {
		t.Fatalf("hero = %+v", r.Hero)
	}
	if len(r.Goodies) != 1 || r.Goodies[0].Sprite != "el_2" || len(r.Hazards) != 1 || r.Hazards[0].Name != "vacuum cleaner" || r.Hazards[0].Sprite != "el_3" {
		t.Fatalf("roles: goodies %+v hazards %+v", r.Goodies, r.Hazards)
	}
	if r.Title != "Mochi's Breakfast" {
		t.Fatalf("title = %q", r.Title)
	}
	if !keepsBeats(r.Story, story) || len(r.Story) != len(story)+1 {
		t.Fatalf("story = %q", r.Story)
	}
	if doc.Story[0].From != "ai" || doc.Story[1].From != "creator" || doc.Story[3].Text != "Breakfast at last." {
		t.Fatalf("story provenance = %+v", doc.Story)
	}
	if p := GistProblems(doc); len(p) > 0 {
		t.Fatalf("gist problems: %v", p)
	}
	if p := ValidateDesign(doc); len(p) > 0 {
		t.Fatalf("design problems: %v", p)
	}
	if _, err := recipe.Compile(r, recipe.Options{GameID: "mochi"}); err != nil {
		t.Fatal(err)
	}
}

// Gaps are filled: a kit with only a hero picture and no story still
// becomes a game with something to catch and a short story.
func TestHeuristicFillsTheGaps(t *testing.T) {
	assets := []AnalysedAsset{{Caption: "Rex", Picture: true, Elements: []model.Element{{Label: "dog", Kind: "character", Box: box(), SourceRef: "asset_1"}}}}
	doc, _ := contentDesign(t, assets, nil, "", "tap")
	r := doc.Recipe
	if r.Hero.Name != "Rex" || len(r.Goodies) == 0 || r.Genre != "tap" || len(r.Story) < 2 {
		t.Fatalf("recipe = %+v", r)
	}
	if p := append(ValidateDesign(doc), GistProblems(doc)...); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
}

// Whatever a specifier writes, PinGist restores what the creator pinned:
// title, mood, roles, names and beats.
func TestPinGistRestoresWhatTheCreatorPinned(t *testing.T) {
	g := &model.Gist{
		Title: "Mochi's Breakfast", Mood: "spooky", MoodFrom: "creator",
		Story: []string{"Mochi wakes up hungry.", "The vacuum roars!"},
		Subjects: []model.GistSubject{
			{ElementID: "el_1", Picture: true, Name: "Mochi", NameFrom: "creator", Role: "hero", RoleFrom: "creator"},
			{ElementID: "el_2", Picture: true, Name: "fish bowl", NameFrom: "picture", Role: "goodie", RoleFrom: "creator"},
			{ElementID: "el_3", Picture: true, Name: "Rex", NameFrom: "creator"},
		},
	}
	els := []model.Element{{ID: "el_1", Label: "Mochi"}, {ID: "el_2", Label: "fish bowl"}, {ID: "el_3", Label: "Rex"}}
	// The "model" swapped the hero, renamed Rex and dropped a beat.
	doc := &model.DesignDoc{Elements: els, MusicMood: "calm", Gist: g, Recipe: &recipe.Recipe{
		Recipe: "1", Title: "Cat Chaos", Hero: recipe.Actor{Name: "bowl", Sprite: "el_2"},
		Goodies: []recipe.Actor{{Name: "cat", Sprite: "el_1"}}, Hazards: []recipe.Actor{{Name: "doggo", Sprite: "el_3"}},
		Story: []string{"It is morning.", "The vacuum roars!", "Phew."},
	}}
	if p := GistProblems(doc); len(p) < 4 {
		t.Fatalf("want the swapped roles, title, mood, name and beats reported, got %v", p)
	}
	PinGist(doc)
	r := doc.Recipe
	if r.Title != "Mochi's Breakfast" || doc.MusicMood != "spooky" || r.Hero.Sprite != "el_1" || r.Hero.Name != "Mochi" {
		t.Fatalf("after pin: %+v mood %q", r, doc.MusicMood)
	}
	if len(r.Goodies) != 1 || r.Goodies[0].Sprite != "el_2" || r.Hazards[0].Name != "Rex" {
		t.Fatalf("roles after pin: %+v %+v", r.Goodies, r.Hazards)
	}
	want := []string{"It is morning.", "Mochi wakes up hungry.", "The vacuum roars!", "Phew."}
	if !reflect.DeepEqual(r.Story, want) {
		t.Fatalf("story after pin = %q, want %q", r.Story, want)
	}
	if p := GistProblems(doc); len(p) > 0 {
		t.Fatalf("pinned design still loses the gist: %v", p)
	}
}

// A picture the design leaves out of the game is reported: a row of scenery
// fits, the pictures after it need a role.
func TestGistProblemsReportAPictureLeftOut(t *testing.T) {
	g := &model.Gist{}
	var els []model.Element
	for i := 0; i < recipe.MaxScenery+3; i++ {
		id, name := fmt.Sprintf("el_%d", i+1), fmt.Sprintf("p%d", i+1)
		els = append(els, model.Element{ID: id, Label: name, Kind: "prop"})
		g.Subjects = append(g.Subjects, model.GistSubject{ElementID: id, Picture: true, Name: name, NameFrom: "picture"})
	}
	doc := &model.DesignDoc{Elements: els, Gist: g, Recipe: &recipe.Recipe{Recipe: "1", Title: "T",
		Hero: recipe.Actor{Name: "p1", Sprite: "el_1"}, Goodies: []recipe.Actor{{Name: "star"}}}}
	p := GistProblems(doc)
	if len(p) != 2 || !strings.Contains(p[0], "p9 (sprite el_9)") || !strings.Contains(p[1], "p10 (sprite el_10)") {
		t.Fatalf("want the two pictures past the scenery slots reported, got %v", p)
	}
}

func TestWithBeatsCapsTheStoryAndKeepsEveryBeat(t *testing.T) {
	beats := []string{"b1", "b2", "b3", "b4", "b5"}
	got := withBeats([]string{"open", "b1", "x", "b2", "y", "b3", "b4", "b5", "z"}, beats)
	if len(got) != recipe.MaxStory || !keepsBeats(got, beats) || got[0] != "open" {
		t.Fatalf("withBeats = %q", got)
	}
}
