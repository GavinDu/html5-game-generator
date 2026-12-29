package media

import (
	"image"
	"image/color"
	"testing"
)

func disc(w, h int, r float64) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if dx, dy := float64(x-w/2), float64(y-h/2); dx*dx+dy*dy < r*r {
				img.Set(x, y, color.NRGBA{200, 120, 40, 255})
			}
		}
	}
	return img
}

func TestAFaceIsDrawnWhereThereIsRoom(t *testing.T) {
	cup := disc(240, 240, 90)
	after := withFace(cup)
	if after == cup {
		t.Fatal("no face")
	}
	before := cup
	if after.Bounds() != before.Bounds() {
		t.Fatal(after.Bounds())
	}
	changed := 0
	for y := 0; y < 240; y++ {
		for x := 0; x < 240; x++ {
			_, _, _, a := before.At(x, y).RGBA()
			_, _, _, b := after.At(x, y).RGBA()
			if a == 0 && b != 0 {
				t.Fatalf("the face spills over the edge at %d,%d", x, y)
			}
			if before.At(x, y) != after.At(x, y) {
				changed++
			}
		}
	}
	if changed < 500 {
		t.Errorf("only %d pixels changed", changed)
	}
	thin := disc(240, 240, 14)
	if withFace(thin) != thin {
		t.Error("a face was drawn on something too small for one")
	}
}
