package pipeline

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"doodlequest/internal/media"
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
		if strings.HasPrefix(uri, "sprites/progress-") {
			// Progress bands are platform art and keep their colors.
			if !bytes.Equal(plain, styled) {
				t.Errorf("%s: progress band was restyled", uri)
			}
			continue
		}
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
	if got := NewRunner(store.NewMemoryStore()).restyleSprite([]byte("not a png"), "neon", "x", "g", false, 0); string(got) != "not a png" {
		t.Fatal("undecodable sprite must be kept as is")
	}
	if got := NewRunner(store.NewMemoryStore()).restyleSprite([]byte("as drawn"), "drawn", "x", "g", false, 0); string(got) != "as drawn" {
		t.Fatal("drawn must keep the bytes")
	}
}

// tintEditor is a stand-in image model: faithful answers keep every
// shape and shift the colours; blank answers draw nothing.
type tintEditor struct {
	blank bool
	calls *int
}

func (e tintEditor) Edit(_ context.Context, sprite, _ image.Image, _ string) (image.Image, error) {
	*e.calls++
	b := sprite.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	if e.blank {
		return out, nil
	}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := color.NRGBAModel.Convert(sprite.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			c.R = uint8(min(255, int(c.R)+30))
			out.SetNRGBA(x, y, c)
		}
	}
	return out, nil
}

// With an image model configured, ART uses its answer when the guard
// passes it, and draws the style procedurally when the model loses the
// drawing; either way every sprite is still restyled.
func TestRestyleUsesModelFirstAndProceduralWhenItFails(t *testing.T) {
	sprite := media.CharacterPNG("bear", "hero")
	plain := NewRunner(store.NewMemoryStore())
	procedural := plain.restyleSprite(sprite, "neon", "bear", "g", false, 0)
	if bytes.Equal(procedural, sprite) {
		t.Fatal("neon should restyle the bear sprite")
	}

	calls := 0
	withModel := NewRunner(store.NewMemoryStore())
	withModel.ConfigureRestyle(tintEditor{calls: &calls}, time.Second)
	modeled := withModel.restyleSprite(sprite, "neon", "bear", "g", false, 0)
	if calls != 1 {
		t.Fatalf("model called %d times", calls)
	}
	if bytes.Equal(modeled, procedural) || bytes.Equal(modeled, sprite) {
		t.Fatal("a faithful model answer should be used")
	}

	blankCalls := 0
	broken := NewRunner(store.NewMemoryStore())
	broken.ConfigureRestyle(tintEditor{blank: true, calls: &blankCalls}, time.Second)
	if got := broken.restyleSprite(sprite, "neon", "bear", "g", false, 0); !bytes.Equal(got, procedural) {
		t.Fatal("a model answer that lost the drawing should give way to the procedural style")
	}
	if blankCalls != 1 {
		t.Fatalf("blank model called %d times", blankCalls)
	}

	// Drawn never calls the model.
	if got := withModel.restyleSprite(sprite, "drawn", "bear", "g", false, 0); !bytes.Equal(got, sprite) || calls != 1 {
		t.Fatal("drawn must keep the bytes and skip the model")
	}
}
