package pipeline

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"

	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/store"
	"doodlequest/internal/templates"
)

// croppedFigure is a see-through cut-out of somebody 300 pixels tall, of whom
// a photo showed only the part in keep.
func croppedFigure(keep image.Rectangle, tint color.NRGBA) []byte {
	p := image.NewNRGBA(image.Rect(0, 0, 200, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 200; x++ {
			dx := math.Abs(float64(x) - 100)
			if math.Hypot(dx, float64(y-55)) < 36 || (y > 85 && y < 200 && dx < 48) || (y >= 200 && y < 280 && dx > 6 && dx < 40) {
				g := uint8((x*7 + y*13) % 40)
				p.SetNRGBA(x, y, color.NRGBA{tint.R - g, tint.G - g/2, tint.B, 255})
			}
		}
	}
	cut := image.NewNRGBA(image.Rect(0, 0, keep.Dx(), keep.Dy()))
	for y := 0; y < keep.Dy(); y++ {
		for x := 0; x < keep.Dx(); x++ {
			cut.SetNRGBA(x, y, p.NRGBAAt(x+keep.Min.X, y+keep.Min.Y))
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, cut)
	return b.Bytes()
}

// The promise to whoever makes a game from their photos: nobody in it is half
// cut off. Every way to play and every look is made from pictures that a photo
// cut below, on a side and nearly everywhere, and every sprite made from them
// ends inside its own square with nothing straight at its edge.
func TestNoGameShowsHalfOfSomebody(t *testing.T) {
	for i, play := range templates.Plays {
		genre, _, _ := recipe.LookupMechanic(play)
		style := genre.Styles[i%len(genre.Styles)]
		if play == "grow" {
			style = "" // played as another genre, with other looks
		}
		// One after another: a slow test machine doesn't get through ten at
		// once in the time that a job has here.
		t.Run(play+" "+style, func(t *testing.T) {
			st := store.NewMemoryStore()
			id := fmt.Sprintf("wholegame%d", i)
			game := &model.Game{ID: id, OwnerID: "creator", Status: model.GameGenerating}
			st.CreateGame(game)
			in := &ContentInput{Title: "Everybody whole"}
			for k, c := range []struct {
				name, role, figure string
				keep               image.Rectangle
			}{
				{"Sam", "hero", media.PersonChest, image.Rect(0, 0, 200, 140)},
				{"dog", "", "", image.Rect(0, 0, 200, 170)},
				{"cat", "", "", image.Rect(90, 0, 200, 300)},
				{"bunny", "", "", image.Rect(60, 60, 130, 180)},
			} {
				src := ContentSourceArtifact(ContentSourceRef(k))
				st.PutArtifact(id, src, croppedFigure(c.keep, color.NRGBA{uint8(200 - 30*k), uint8(90 + 40*k), 150, 255}), "image/png")
				in.Assets = append(in.Assets, ContentPiece{Caption: c.name, Role: c.role, Figure: c.figure, Source: src})
			}
			job := NewRunner(st).CreateAndStartWith(game, nil, in.Title, nil, StartOptions{AutoConfirm: true, Content: in, Style: style,
				Template: templates.Pick{Play: play}})
			doc := waitPipelineStatus(t, st, job.ID, model.JobDone).DesignDoc
			seen := map[string]bool{}
			for _, ref := range planArt(doc, id) {
				for _, e := range doc.Elements {
					if e.ID != ref.ElementID || !strings.HasPrefix(e.SourceRef, "asset_") {
						continue
					}
					data, _, ok := st.GetArtifact(id, ref.URI)
					if !ok {
						t.Fatalf("%s has no sprite", e.Label)
					}
					img, err := png.Decode(bytes.NewReader(data))
					if err != nil {
						t.Fatal(err)
					}
					b := img.Bounds()
					if b.Dx() != b.Dy() {
						t.Errorf("%s is %v: the player would squash it", e.Label, b)
					}
					if media.CutOff(img) {
						t.Errorf("%s is cut off", e.Label)
					}
					// The bunny's cut-out has no see-through part at all: to the
					// game it is a photo, and a comic shows it as one.
					if _, _, ok := st.GetArtifact(id, ContentWholeArtifact(e.SourceRef)); !ok && e.Label != "bunny" {
						t.Errorf("%s: no finished picture for a comic", e.Label)
					}
					seen[e.SourceRef] = true
				}
			}
			if len(seen) != 4 {
				t.Errorf("%d of 4 pictures are in the game", len(seen))
			}
		})
	}
}
