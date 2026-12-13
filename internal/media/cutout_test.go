package media

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// drawing returns an off-white "paper" with a red filled circle (a drawn
// character) whose centre has a white "eye" enclosed by red.
func drawing(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	cx, cy, r := w/4, h/2, w/8
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{245, 240, 228, 255} // paper
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= r*r {
				c = color.RGBA{220, 30, 40, 255}
				if dx*dx+dy*dy <= (r/4)*(r/4) {
					c = color.RGBA{250, 250, 250, 255} // enclosed eye
				}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func TestCutoutRemovesPaperKeepsEnclosedHighlights(t *testing.T) {
	src := drawing(800, 600)
	out, err := Cutout(src, [4]float64{0, 0, 0.5, 1})
	if err != nil {
		t.Fatal(err)
	}
	sprite, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	b := sprite.Bounds()
	if b.Dx() > SpriteMaxEdge || b.Dy() > SpriteMaxEdge {
		t.Fatalf("sprite %v exceeds %d", b, SpriteMaxEdge)
	}
	// Trimmed to the circle: roughly square.
	if ratio := float64(b.Dx()) / float64(b.Dy()); ratio < 0.9 || ratio > 1.1 {
		t.Fatalf("sprite not trimmed to the artwork: %v", b)
	}
	_, _, _, cornerA := sprite.At(b.Min.X, b.Min.Y).RGBA()
	if cornerA != 0 {
		t.Fatal("paper corner should be transparent")
	}
	cr, _, _, centreA := sprite.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
	if centreA == 0 || cr < 0xE000 {
		t.Fatal("enclosed white highlight must survive background removal")
	}
}

func TestCutoutRejectsBadBoxes(t *testing.T) {
	src := drawing(200, 200)
	for _, box := range [][4]float64{{0, 0, 0.01, 0.01}, {-0.1, 0, 0.5, 0.5}, {0.6, 0.6, 1, 1}} {
		if _, err := Cutout(src, box); err == nil {
			t.Errorf("box %v: expected error", box)
		}
	}
}

func TestDecodeDataURLBoundsAndFormats(t *testing.T) {
	var buf bytes.Buffer
	_ = png.Encode(&buf, drawing(64, 48))
	img, err := DecodeDataURL("data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()))
	if err != nil || img.Bounds().Dx() != 64 {
		t.Fatalf("decode: %v %v", img, err)
	}
	for _, bad := range []string{"https://x/y.png", "data:image/png;base64,!!!", "data:text/plain;base64,aGVsbG8="} {
		if _, err := DecodeDataURL(bad); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
}

func TestDownscaleBoundsLongEdge(t *testing.T) {
	out := Downscale(drawing(3000, 1500), SourceMaxEdge)
	if out.Bounds().Dx() != SourceMaxEdge || out.Bounds().Dy() != SourceMaxEdge/2 {
		t.Fatalf("got %v", out.Bounds())
	}
}
