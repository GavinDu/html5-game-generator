package comic

import (
	"strings"
	"testing"

	"doodlequest/internal/model"
)

func photos(n int, captions ...string) []Picture {
	out := make([]Picture, n)
	for i := range out {
		out[i] = Picture{ID: "asset_" + string(rune('1'+i)), Kind: KindPhoto}
		if i < len(captions) && captions[i] != "" {
			out[i].Label, out[i].Words = captions[i], true
		}
	}
	return out
}

func lines(texts ...string) []model.StoryLine {
	out := make([]model.StoryLine, len(texts))
	for i, t := range texts {
		from := FromCreator
		if strings.HasPrefix(t, "Help") {
			from = FromAI
		}
		out[i] = model.StoryLine{Text: t, From: from}
	}
	return out
}

func shape(panels []model.ComicPanel) string {
	var b strings.Builder
	for _, p := range panels {
		b.WriteString("[" + p.Picture + "|" + p.Text + "|" + p.From + "]")
	}
	return b.String()
}

func TestSuggestLaysOutEverythingTheCreatorGave(t *testing.T) {
	hero := photos(3)
	hero[1].Hero = true
	art := []Picture{{ID: "art:el_1", Kind: KindArt}, {ID: "art:el_2", Kind: KindArt}}
	for name, c := range map[string]struct {
		photos, art []Picture
		lines       []model.StoryLine
		want        string
	}{
		"hero is the cover, lines follow in order": {hero, nil, lines("One.", "Two."),
			"[asset_2||][asset_1|One.|creator][asset_3|Two.|creator]"},
		"one line each": {photos(2), nil, lines("One.", "Help."),
			"[asset_1|One.|creator][asset_2|Help.|ai]"},
		"few lines spread, captions longer than a name fill": {photos(4, "Mochi", "", "her bowl", "the end"), nil, lines("One."),
			"[asset_1||][asset_2|One.|creator][asset_3|her bowl|creator][asset_4|the end|creator]"},
		"more lines than pictures use the game's art": {photos(1), art, lines("One.", "Two.", "Three."),
			"[asset_1|One.|creator][art:el_1|Two.|creator][art:el_2|Three.|creator]"},
		"no pictures":     {nil, art, lines("Help."), "[art:el_1|Help.|ai]"},
		"nothing but art": {nil, art, nil, "[art:el_1||]"},
		"words alone":     {nil, nil, lines("One.", "Two."), "[|One.|creator][|Two.|creator]"},
		"nothing":         {nil, nil, nil, ""},
	} {
		if got := shape(Suggest(c.photos, c.art, c.lines)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
	full := photos(9, "a", "b", "c", "d", "e", "f", "g", "h", "i")
	if got := Suggest(full, art, lines("1", "2", "3", "4", "5", "6")); len(got) != 9 {
		t.Fatalf("a full kit keeps every picture: %s", shape(got))
	}
}

// Every suggestion must be something Build accepts as it is.
func TestSuggestionsCanBeSentUnchanged(t *testing.T) {
	art := []Picture{{ID: "art:el_1", Kind: KindArt}}
	for n := 0; n <= 9; n++ {
		for l := 0; l <= 6; l++ {
			story := lines([]string{"Help a", "b", "c", "I am d!", "e", "f"}[:l]...)
			ph := photos(n, strings.Repeat("long caption ", 20))
			panels := Suggest(ph, art, story)
			c, problem := Build(panels, "", append(ph, art...), story, nil)
			if problem != "" || len(c.Panels) != len(panels) {
				t.Fatalf("%d pictures, %d lines: %q", n, l, problem)
			}
			told := 0
			for _, p := range panels {
				for _, s := range story {
					if p.Text == s.Text {
						told++
					}
				}
			}
			if told != l {
				t.Fatalf("%d pictures, %d lines: only %d told: %s", n, l, told, shape(panels))
			}
		}
	}
}

func TestBuildDecidesWhoWroteEachLine(t *testing.T) {
	story := lines("Help Pip home.", "Pip is small.")
	c, problem := Build([]model.ComicPanel{
		{Picture: "asset_1", Text: " help  Pip home. ", From: FromCreator},
		{Picture: "asset_1", Text: "Pip is small.", From: FromAI},
		{Text: "Help Pip get home!", From: FromAI, Speech: true},
		{Picture: "asset_1", Speech: true, From: FromAI},
	}, "  For my\nbrother. ", photos(1), story, nil)
	if problem != "" {
		t.Fatal(problem)
	}
	want := "[asset_1|help Pip home.|ai][asset_1|Pip is small.|creator][|Help Pip get home!|creator][asset_1||]"
	if got := shape(c.Panels); got != want || c.Why != "For my brother." || c.Panels[3].Speech || !c.Panels[2].Speech {
		t.Fatalf("got %s why %q", got, c.Why)
	}
}

func TestBuildRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		panels []model.ComicPanel
		why    string
	}{
		"nothing":            {nil, "because"},
		"an empty panel":     {[]model.ComicPanel{{}}, ""},
		"an unknown picture": {[]model.ComicPanel{{Picture: "../source/drawing.jpg"}}, ""},
		"too long a line":    {[]model.ComicPanel{{Text: strings.Repeat("a", MaxText+1)}}, ""},
		"too long a why":     {[]model.ComicPanel{{Text: "a"}}, strings.Repeat("a", MaxWhy+1)},
		"too many panels":    {make([]model.ComicPanel, MaxPanels+1), ""},
		"a refused word":     {[]model.ComicPanel{{Text: "badword"}}, ""},
		"a refused why":      {[]model.ComicPanel{{Text: "a"}}, "badword"},
	} {
		if _, problem := Build(c.panels, c.why, photos(1), nil, func(s string) bool { return s == "badword" }); problem == "" {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestFromGameUsesOnlyWhatIsShown(t *testing.T) {
	art := []Picture{{ID: "art:hero"}, {ID: "art:fish"}}
	unknown := []model.StoryLine{{Text: "I am hungry!"}, {Text: "Almost there."}}
	got := FromGame(true, "a cat", art, unknown, nil)
	if shape(got) != "[poster|a cat|creator][art:hero|I am hungry!|][art:fish|Almost there.|]" || !got[1].Speech {
		t.Fatal(shape(got))
	}
	if got := FromGame(true, "", nil, nil, nil); shape(got) != "[poster||]" {
		t.Fatal(shape(got))
	}
	if got := FromGame(false, "", nil, nil, nil); len(got) != 0 {
		t.Fatal(shape(got))
	}
	if got := FromGame(true, "", art, lines("a", "b", "c", "d", "e", "f"), nil); len(got) != maxGamePanels {
		t.Fatal(shape(got))
	}
}

// A game with no story still has something to turn to: its cast, each once.
func TestFromGameShowsTheCastWhenThereIsLittleStory(t *testing.T) {
	art := []Picture{{ID: "art:hero"}, {ID: "art:fish"}, {ID: "art:rock"}}
	if got := FromGame(true, "a cat", art, nil, nil); shape(got) != "[poster|a cat|creator][art:hero||][art:fish||]" {
		t.Fatal(shape(got))
	}
	if got := FromGame(true, "", art, lines("Hi."), nil); shape(got) != "[poster||][art:hero|Hi.|creator][art:fish||]" {
		t.Fatal(shape(got))
	}
	if got := FromGame(false, "", art[:1], nil, nil); shape(got) != "[art:hero||]" {
		t.Fatal(shape(got))
	}
}

// A shipped game's own story comes as it was laid out.
func TestFromGameKeepsAShippedStory(t *testing.T) {
	art := []Picture{{ID: "art:hero"}}
	told := []model.ComicPanel{{Picture: "art:kitten", Text: "Oh no.", From: FromAI}, {Picture: "art:hero", Text: "Hooray.", From: FromAI}}
	if got := FromGame(true, "", art, lines("Other."), told); shape(got) != "[poster||][art:kitten|Oh no.|ai][art:hero|Hooray.|ai]" {
		t.Fatal(shape(got))
	}
}

func TestIsSpeech(t *testing.T) {
	for text, want := range map[string]bool{"I am here!": true, "“Wait!” she said": true, "I'm small": true,
		"It is late.": false, "Ivy runs.": false, "": false, "Mochi and I run.": false} {
		if IsSpeech(text) != want {
			t.Errorf("%q", text)
		}
	}
}

func TestDefaultTellsTheIdeaThenTheStory(t *testing.T) {
	art := []Picture{{ID: "art:el_1", Kind: KindArt}, {ID: "art:el_2", Kind: KindArt}}
	for name, c := range map[string]struct {
		photos []Picture
		lines  []model.StoryLine
		idea   string
		want   string
	}{
		"the idea is on the cover": {photos(3), lines("One.", "Help."), "My idea",
			"[asset_1|My idea|creator][asset_2|One.|creator][asset_3|Help.|ai]"},
		"one picture still tells it all": {photos(1), lines("One.", "Help."), "My idea",
			"[asset_1|My idea|creator][art:el_1|One.|creator][art:el_2|Help.|ai]"},
		"said once":          {photos(2), lines("My  idea", "Two."), "my idea", "[asset_1|my idea|creator][asset_2|Two.|creator][art:el_1||]"},
		"no idea":            {photos(1), lines("One."), "", "[asset_1|One.|creator][art:el_1||][art:el_2||]"},
		"no pictures at all": {nil, lines("One."), "My idea", ""},
	} {
		if got := shape(Default(c.photos, art, c.lines, c.idea)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
	// Whatever a creator gave, Build takes it as it is.
	known := append(photos(10), art...)
	for n := 1; n <= 10; n++ {
		for l := 0; l <= 6; l++ {
			story := lines([]string{"Help a", "b", "c", "I am d!", "e", "f"}[:l]...)
			panels := Default(photos(n), art, story, strings.Repeat("a long idea ", 23))
			if c, problem := Build(panels, "", known, story, nil); problem != "" || c.Panels[0].Text == "" {
				t.Fatalf("%d pictures, %d lines: %s", n, l, problem)
			}
		}
	}
}
