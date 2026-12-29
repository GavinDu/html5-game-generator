package pipeline

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/store"
	"doodlequest/internal/templates"
)

// blobPicture is paper with one round blob of the given color.
func blobPicture(c color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 300, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 300; x++ {
			px := color.RGBA{246, 242, 230, 255}
			if (x-150)*(x-150)+(y-150)*(y-150) < 70*70 {
				px = c
			}
			img.SetRGBA(x, y, px)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

var (
	red  = color.RGBA{200, 40, 40, 255}
	blue = color.RGBA{40, 60, 200, 255}
)

// kitGame stores a two-picture kit on a new game and returns the input.
func kitGame(st store.Store, id string) (*model.Game, *ContentInput) {
	game := &model.Game{ID: id, OwnerID: "creator", Status: model.GameGenerating}
	st.CreateGame(game)
	in := &ContentInput{
		Assets: []ContentPiece{
			{Caption: "my cat Mochi", Role: "hero", Source: ContentSourceArtifact(ContentSourceRef(0))},
			{Caption: "her fish bowl", Source: ContentSourceArtifact(ContentSourceRef(1))},
			{Text: "Mochi is scared of the vacuum cleaner."},
		},
		Story: []string{"Mochi wakes up hungry.", "The vacuum roars to life!", "Breakfast at last."},
		Title: "Mochi's Breakfast",
	}
	st.PutArtifact(id, in.Assets[0].Source, blobPicture(red), "image/png")
	st.PutArtifact(id, in.Assets[1].Source, blobPicture(blue), "image/png")
	return game, in
}

func centerColor(t *testing.T, data []byte) color.RGBA {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	r, g, bl, a := img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(bl >> 8), uint8(a >> 8)}
}

// A kit runs end to end with the no-model provider: each picture is read
// and cut out of its own picture, the creator's names, roles, title and
// story beats reach the published game, and the gist rides on the design.
func TestContentKitBecomesAGameThatKeepsItsGist(t *testing.T) {
	st := store.NewMemoryStore()
	game, in := kitGame(st, "kitgame1")
	r := NewRunner(st)
	job := r.CreateAndStartWith(game, nil, "Mochi's Breakfast", nil, StartOptions{AutoConfirm: true, Content: in})
	done := waitPipelineStatus(t, st, job.ID, model.JobDone)

	doc := done.DesignDoc
	if doc == nil || doc.Gist == nil || doc.Recipe == nil {
		t.Fatalf("design = %+v", doc)
	}
	rec := doc.Recipe
	if rec.Title != "Mochi's Breakfast" || rec.Hero.Name != "Mochi" || rec.Hero.Sprite != "el_1" {
		t.Fatalf("recipe = %+v", rec)
	}
	if len(rec.Hazards) == 0 || rec.Hazards[0].Name != "vacuum cleaner" {
		t.Fatalf("the note's vacuum must be the hazard: %+v", rec.Hazards)
	}
	g, _ := st.GetGame(game.ID)
	if len(g.Elements) < 3 || g.Elements[0].SourceRef != "asset_1" || g.Elements[1].SourceRef != "asset_2" || g.Elements[0].Label != "Mochi" {
		t.Fatalf("game elements = %+v", g.Elements)
	}
	if g.GameIR == nil || g.Status != model.GameReady {
		t.Fatalf("game %s ir=%v", g.Status, g.GameIR != nil)
	}
	told := map[string]bool{}
	for _, rule := range g.GameIR.Rules {
		for _, a := range rule.Actions {
			if s, ok := a.Value.(string); ok && a.Type == "show_text" {
				told[s] = true
			}
		}
	}
	for _, beat := range in.Story {
		if !told[beat] {
			t.Errorf("story beat %q is not told in the game", beat)
		}
	}
	sources := map[string]string{}
	for _, a := range g.GameIR.Assets {
		sources[a.ID] = a.Source
	}
	if sources["el_1"] != "user_drawing" || sources["el_2"] != "user_drawing" {
		t.Fatalf("both pictures must be the creator's art: %v", sources)
	}
	// Each sprite is cut out of its own picture.
	hero, _, _ := st.GetArtifact(game.ID, "sprites/el_1.png")
	bowl, _, _ := st.GetArtifact(game.ID, "sprites/el_2.png")
	if c := centerColor(t, hero); c.R < 150 || c.B > 100 {
		t.Fatalf("Mochi's sprite should be cut from the red picture, center %v", c)
	}
	if c := centerColor(t, bowl); c.B < 150 || c.R > 100 {
		t.Fatalf("the fish bowl's sprite should be cut from the blue picture, center %v", c)
	}
	if done.Stages[0].Provider != "heuristic" {
		t.Fatalf("spec provider = %q", done.Stages[0].Provider)
	}
}

// A specifier that ignores the gist (swaps the pinned hero, renames it,
// drops beats and the title) still ships a game that keeps it: the
// pipeline pins what the creator gave, and the specifier is shown the gist.
func TestSpecifierCannotDropTheCreatorsGist(t *testing.T) {
	st := store.NewMemoryStore()
	game, in := kitGame(st, "kitgame2")
	careless := &model.DesignDoc{MusicMood: "playful", Recipe: &recipe.Recipe{
		Recipe: recipe.Version, Title: "Fish Frenzy", Hero: recipe.Actor{Name: "bowl", Sprite: "el_2"},
		Goodies: []recipe.Actor{{Name: "kitty", Sprite: "el_1"}}, Hazards: []recipe.Actor{{Name: "vacuum", Sprite: "el_3"}},
		Goal: 12, Lives: 3, Story: []string{"Go!"},
	}}
	spec := &scriptedSpecifier{designs: []*model.DesignDoc{careless}}
	r := NewRunner(st)
	r.ConfigureCreative("fake", nil, spec)
	job := r.CreateAndStartWith(game, nil, "", nil, StartOptions{AutoConfirm: true, Content: in})
	done := waitPipelineStatus(t, st, job.ID, model.JobDone)
	if len(spec.calls) == 0 || spec.calls[0].Gist == nil || len(spec.calls[0].Elements) < 3 {
		t.Fatalf("the specifier must be given the gist and the kit's elements: %+v", spec.calls)
	}
	rec := done.DesignDoc.Recipe
	if rec.Title != "Mochi's Breakfast" || rec.Hero.Sprite != "el_1" || rec.Hero.Name != "Mochi" {
		t.Fatalf("pinned title and hero not kept: %+v", rec)
	}
	if !slices.Equal(rec.Story, append([]string{"Go!"}, in.Story...)) {
		t.Fatalf("story = %q", rec.Story)
	}
}

// Confirming a kit design keeps the server's gist whatever the edit says.
func TestConfirmKeepsTheServersGist(t *testing.T) {
	st := store.NewMemoryStore()
	game, in := kitGame(st, "kitgame3")
	r := NewRunner(st)
	job := r.CreateAndStartWith(game, nil, "", nil, StartOptions{Content: in})
	waiting := waitPipelineStatus(t, st, job.ID, model.JobAwaitingConfirm)
	edit := *waiting.DesignDoc
	edit.Gist = &model.Gist{Title: "forged"}
	if _, err := r.Confirm(game.ID, &edit); err != nil {
		t.Fatal(err)
	}
	done := waitPipelineStatus(t, st, job.ID, model.JobDone)
	if done.DesignDoc.Gist == nil || done.DesignDoc.Gist.Title != "Mochi's Breakfast" {
		t.Fatalf("gist after confirm = %+v", done.DesignDoc.Gist)
	}
}

// A kit picture that is missing fails SPEC with a reason, not a panic.
func TestMissingKitPictureFailsSpec(t *testing.T) {
	st := store.NewMemoryStore()
	game := &model.Game{ID: "kitgame4", OwnerID: "creator", Status: model.GameGenerating}
	st.CreateGame(game)
	in := &ContentInput{Assets: []ContentPiece{{Caption: "cat", Source: ContentSourceArtifact("asset_1")}}}
	job := NewRunner(st).CreateAndStartWith(game, nil, "", nil, StartOptions{AutoConfirm: true, Content: in})
	failed := waitPipelineStatus(t, st, job.ID, model.JobFailed)
	if failed.Error == "" {
		t.Fatal("want a reason")
	}
}

func TestSourceArtifactForOnlyNamesKitPictures(t *testing.T) {
	for ref, want := range map[string]string{
		"asset_1":     "source/asset_1.jpg",
		"asset_6":     "source/asset_6.jpg",
		"":            SourceArtifact,
		"asset_0":     SourceArtifact,
		"../asset_1":  SourceArtifact,
		"asset_1/../": SourceArtifact,
		"upload-9":    SourceArtifact,
	} {
		if got := sourceArtifactFor(ref); got != want {
			t.Errorf("sourceArtifactFor(%q) = %q, want %q", ref, got, want)
		}
	}
}

// A photo of a thing plays the hero with a face drawn on it, and its story is
// told by what it is. Nothing is ever drawn on a person or an animal.
func TestAThingThatPlaysTheHeroGetsAFaceAndAStory(t *testing.T) {
	for i, c := range []struct {
		caption, kind string
		face          bool
		opening       string
	}{
		{"cup", "", true, "The cup is still warm, and treasures would be just the thing."},
		{"cup", "person", false, "One big day, one big plan: the cup is going to get all the treasures."},
		{"Mochi", "cat", false, "Mochi heard something soft land. Treasures! Everywhere!"},
		{"Grandma", "drink", false, ""},
	} {
		st := store.NewMemoryStore()
		id := fmt.Sprintf("thinggame%d", i)
		game, in := kitGame(st, id)
		in.Assets, in.Story = in.Assets[:2], nil
		in.Assets[0].Caption, in.Assets[1].Caption, in.Assets[1].Role = c.caption, "red treasure", "goodie"
		job := NewRunner(st).CreateAndStartWith(game, nil, in.Title, nil, StartOptions{AutoConfirm: true, Content: in,
			Template: templates.Pick{Play: "catch", Pack: "home", HeroKind: c.kind}})
		doc := waitPipelineStatus(t, st, job.ID, model.JobDone).DesignDoc
		if got := doc.Elements[0].Face; got != c.face {
			t.Errorf("%s (%s): face %v", c.caption, c.kind, got)
		}
		if c.opening != "" && (len(doc.Recipe.Story) != 3 || doc.Recipe.Story[0] != c.opening) {
			t.Errorf("%s (%s): %q", c.caption, c.kind, doc.Recipe.Story)
		}
		if len(doc.Recipe.Acts) == 0 {
			t.Errorf("%s: no level was drawn", c.caption)
		}
	}
}
