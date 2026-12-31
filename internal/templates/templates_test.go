package templates

import (
	"bytes"
	"context"
	"image/png"
	"strings"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/recipe"
)

// Every way to play the recipe knows is offered exactly once, with the
// words a creator reads.
func TestPlaysAreTheRecipeMechanics(t *testing.T) {
	offered := map[string]bool{}
	for _, id := range Plays {
		_, m, ok := recipe.LookupMechanic(id)
		if !ok || offered[id] || m.Name == "" || m.Blurb == "" {
			t.Errorf("play %q is unknown, repeated or has no words: %+v", id, m)
		}
		offered[id] = true
	}
	for _, g := range recipe.Genres() {
		for _, m := range g.Mechanics {
			if !offered[m.ID] {
				t.Errorf("mechanic %s of %s is not offered", m.ID, g.ID)
			}
		}
	}
}

// Every world plays every way in every look: the design has no problems,
// compiles to the mechanic that was picked, and uses only the pack's art.
func TestEveryPackPlaysEveryWayInEveryStyle(t *testing.T) {
	titles := map[string]string{}
	for _, p := range Packs() {
		for _, play := range Plays {
			g, _, _ := recipe.LookupMechanic(play)
			for _, style := range append([]string{""}, g.Styles...) {
				els := p.Elements(Pick{Play: play})
				doc, usage, err := Specifier{Pick{Pack: p.ID, Play: play}}.Specify(context.Background(), creative.SpecRequest{Elements: els, Style: style})
				if err != nil || usage.CostUSD != 0 {
					t.Fatalf("%s/%s/%s: %v %+v", p.ID, play, style, err, usage)
				}
				if problems := creative.ValidateDesign(doc); len(problems) > 0 {
					t.Fatalf("%s/%s/%s: %v", p.ID, play, style, problems)
				}
				if got := doc.Recipe.Mechanic(); got != play {
					t.Fatalf("%s/%s plays %s", p.ID, play, got)
				}
				for _, e := range els {
					if _, ok := SpriteFor(e.SourceRef, style); !ok || !IsArt(e.SourceRef) {
						t.Fatalf("%s has no art", e.ID)
					}
				}
				title := doc.Recipe.Title
				if was, dup := titles[title]; title == "" || (dup && was != p.ID+play) {
					t.Fatalf("%s/%s: title %q is empty or repeated", p.ID, play, title)
				}
				titles[title] = p.ID + play
			}
		}
	}
}

// The art is square, bounded and survives every style without falling
// back, so a look a creator picks is the look they get.
func TestArtIsReadyInEveryStyle(t *testing.T) {
	for _, p := range Packs() {
		t.Run(p.ID, func(t *testing.T) {
			t.Parallel()
			for _, it := range p.Items() {
				dir, id, _ := strings.Cut(p.Ref(it), "/")
				drawn, _ := Sprite(dir, id, "")
				for _, st := range recipe.Styles() {
					data, ok := Sprite(dir, id, st.ID)
					cfg, err := png.DecodeConfig(bytes.NewReader(data))
					if !ok || err != nil || cfg.Width < 380 || cfg.Width > 420 || cfg.Height != cfg.Width || len(data) > 96<<10 {
						t.Errorf("%s/%s in %s: %+v %d bytes %v", p.ID, it.ID, st.ID, cfg, len(data), err)
					}
					// A style that lost the art's features returns it as drawn.
					if st.ID != "drawn" && bytes.Equal(data, drawn) {
						t.Errorf("%s/%s falls back in %s", p.ID, it.ID, st.ID)
					}
				}
			}
		})
	}
	for _, bad := range [][3]string{{"space", "nope", ""}, {"nope", "star", ""}, {"space", "../ocean/shell", ""}, {"space", "star", "oil"}} {
		if _, ok := Sprite(bad[0], bad[1], bad[2]); ok {
			t.Errorf("%v should not be served", bad)
		}
	}
}

func TestResolveFillsAndRefuses(t *testing.T) {
	for _, c := range []struct {
		pick        Pick
		genre       string
		play, build string
		bad         bool
	}{
		{Pick{}, "", "", "", false},
		{Pick{}, "tap", "", "tap", false},
		{Pick{Pack: "ocean"}, "", "quest", "adventure", false},
		{Pick{Pack: "ocean"}, "tap", "pop", "tap", false},
		{Pick{Play: "whack"}, "", "whack", "tap", false},
		{Pick{Play: "whack"}, "falling", "", "", true},
		{Pick{Play: "runner"}, "", "", "", true},
		{Pick{Pack: "castle"}, "", "", "", true},
		{Pick{Title: "This title goes on for far longer than any phone could ever show it"}, "", "", "", true},
	} {
		got, genre, problem := Resolve(c.pick, c.genre)
		if (problem != "") != c.bad {
			t.Errorf("%+v: problem %q", c.pick, problem)
		}
		if !c.bad && (got.Play != c.play || genre != c.build) {
			t.Errorf("%+v in %q: play %q genre %q", c.pick, c.genre, got.Play, genre)
		}
	}
}
