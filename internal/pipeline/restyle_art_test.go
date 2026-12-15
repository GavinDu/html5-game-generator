package pipeline

import (
	"bytes"
	"image/png"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/store"
)

// publishWithStyle runs a recipe game through every stage with the
// creator's genre and style picks and returns its stored sprites.
func publishWithStyle(t *testing.T, id, genre, style string) map[string][]byte {
	t.Helper()
	st := store.NewMemoryStore()
	game := &model.Game{ID: id, OwnerID: "creator", Status: model.GameGenerating, Elements: drawnElements()}
	st.CreateGame(game)
	st.PutArtifact(game.ID, SourceArtifact, paperDrawing(), "image/png")
	r := NewRunner(st)
	r.ConfigureCreative("fake", nil, &scriptedSpecifier{designs: []*model.DesignDoc{goodDodger()}})
	job := r.CreateAndStartWith(game, game.Elements, "bear game", nil, StartOptions{AutoConfirm: true, Genre: genre, Style: style})
	done := waitPipelineStatus(t, st, job.ID, model.JobDone)
	if got := recipe.StyleOf(done.DesignDoc.Recipe); got != style {
		t.Fatalf("published style %q, want %q", got, style)
	}
	out := map[string][]byte{}
	for _, ref := range planArt(done.DesignDoc, game.ID) {
		data, _, ok := st.GetArtifact(game.ID, ref.URI)
		if !ok {
			t.Fatalf("sprite %s missing", ref.URI)
		}
		out[ref.URI] = data
	}
	return out
}

// The creator's style reaches ART: in a sticker game every sprite gets
// its die-cut border, while a drawn game keeps the sprites byte for byte.
func TestStylePickRestylesEverySprite(t *testing.T) {
	drawn := publishWithStyle(t, "stylegame1", "falling", "drawn")
	sticker := publishWithStyle(t, "stylegame2", "falling", "sticker")
	if len(drawn) == 0 || len(drawn) != len(sticker) {
		t.Fatalf("sprites: drawn %d, sticker %d", len(drawn), len(sticker))
	}
	for uri, plain := range drawn {
		styled := sticker[uri]
		if bytes.Equal(plain, styled) {
			t.Errorf("%s was not restyled", uri)
			continue
		}
		a, err1 := png.DecodeConfig(bytes.NewReader(plain))
		b, err2 := png.DecodeConfig(bytes.NewReader(styled))
		if err1 != nil || err2 != nil || b.Width <= a.Width || b.Height <= a.Height {
			t.Errorf("%s: sticker %dx%d should be the drawn %dx%d plus its border", uri, b.Width, b.Height, a.Width, a.Height)
		}
	}
}

func TestRestyleSpriteKeepsBytesOnDrawnOrBadInput(t *testing.T) {
	if got := restyleSprite([]byte("not a png"), "neon", "x", "g"); string(got) != "not a png" {
		t.Fatal("undecodable sprite must be kept as is")
	}
	if got := restyleSprite([]byte("as drawn"), "drawn", "x", "g"); string(got) != "as drawn" {
		t.Fatal("drawn must keep the bytes")
	}
}
