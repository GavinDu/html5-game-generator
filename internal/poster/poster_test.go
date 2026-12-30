package poster

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"testing"

	"doodlequest/internal/gameir"
)

func spritePNG(c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 20, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestRenderDrawsSpritesWhereTheyAreAMomentIn(t *testing.T) {
	red := color.NRGBA{230, 20, 20, 255}
	doc := &gameir.Document{
		Game:   gameir.Game{EntryScene: "main", Orientation: "portrait"},
		Assets: []gameir.Asset{{ID: "hero", Kind: "image", URI: "sprites/hero.png"}},
		Scenes: []gameir.Scene{{
			ID: "main", WorldSize: []float64{390, 844},
			Entities: []gameir.Entity{
				{ID: "h", Kind: "player", AssetID: "hero", Position: []float64{195, 720}, Size: []float64{80, 80}},
				// Starts above the screen and falls in.
				{ID: "g", Kind: "pickup", Position: []float64{100, -100}, Size: []float64{40, 40},
					Physics: &gameir.Physics{Body: "dynamic", InitialVelocity: []float64{0, 200}}},
			},
		}},
	}
	res, err := Render(doc, func(uri string) ([]byte, bool) {
		if uri == "sprites/hero.png" {
			return spritePNG(red), true
		}
		return nil, false
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Width != 1053 || res.Height != 2279 || res.Aspect != 0.462 {
		t.Fatalf("size %dx%d aspect %v", res.Width, res.Height, res.Aspect)
	}
	img, err := jpeg.Decode(bytes.NewReader(res.JPEG))
	if err != nil {
		t.Fatal(err)
	}
	near := func(fx, fy float64, want color.NRGBA) bool {
		r, g, b, _ := img.At(int(fx), int(fy)).RGBA()
		d := func(a uint32, b uint8) int {
			v := int(a>>8) - int(b)
			if v < 0 {
				v = -v
			}
			return v
		}
		return d(r, want.R) < 40 && d(g, want.G) < 40 && d(b, want.B) < 40
	}
	if !near(195*Density-20, 720*Density, red) {
		t.Fatal("hero sprite is not drawn at its position")
	}
	// The pickup has fallen 320 world units: centre (100, 220) in world units.
	if !near(100*Density-10, 220*Density, color.NRGBA{0xec, 0x48, 0x99, 255}) {
		t.Fatal("falling pickup is not drawn a moment in")
	}
	if len(res.DominantColor) != 7 || res.DominantColor[0] != '#' {
		t.Fatalf("dominant colour %q", res.DominantColor)
	}
}

func TestRenderRejectsEmptyDocument(t *testing.T) {
	if _, err := Render(&gameir.Document{}, nil); err == nil {
		t.Fatal("expected an error for a document with no scene")
	}
}

// The same places as the player's test (tools/playtest/runtime-picture.unit.test.mjs).
func TestPicturesKeepTheirShape(t *testing.T) {
	shape := func(w, h int) image.Rectangle { return image.Rect(0, 0, w, h) }
	for _, c := range []struct {
		pic  image.Rectangle
		w, h float64
	}{{shape(300, 170), 90, 90}, {shape(100, 200), 60, 60}, {shape(256, 256), 120, 70}} {
		for _, kind := range []string{"player", "pickup", "enemy", "obstacle"} {
			w, h := pictureSize(c.pic, c.w, c.h, kind)
			if own := float64(c.pic.Dx()) / float64(c.pic.Dy()); math.Abs(w/h-own) > 0.01 || w > 1.25*c.w+0.01 || h > 1.25*c.h+0.01 {
				t.Errorf("%v in %vx%v as %s is %.1fx%.1f", c.pic, c.w, c.h, kind, w, h)
			}
		}
	}
	for _, c := range []struct {
		pic  image.Rectangle
		w, h float64
		kind string
	}{{shape(384, 384), 80, 80, "player"}, {shape(384, 380), 80, 80, "player"}, {shape(64, 64), 390, 60, "obstacle"}, {shape(760, 300), 380, 230, "decoration"}} {
		if w, h := pictureSize(c.pic, c.w, c.h, c.kind); w != c.w || h != c.h {
			t.Errorf("%v must fill %vx%v, not %.1fx%.1f", c.pic, c.w, c.h, w, h)
		}
	}
	if got := coverRect(shape(1000, 1000), shape(390, 844)); got != image.Rect(-227, 0, 617, 844) {
		t.Errorf("a square place covers %v", got)
	}
}
