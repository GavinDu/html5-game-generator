package media

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func pngSize(t *testing.T, name string, data []byte, w, h, limit int) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || len(data) > limit || img.Bounds().Dx() != w || h > 0 && img.Bounds().Dy() != h {
		t.Fatalf("%s: %v, %d bytes, %v", name, err, len(data), img.Bounds())
	}
	return img
}

// Every place is painted in every look, never as a flat fill, and the
// same way twice; anything else is refused.
func TestEverySceneIsPaintedInEveryLook(t *testing.T) {
	for _, scene := range append(append([]string(nil), Scenes...), Places...) {
		t.Run(scene, func(t *testing.T) {
			t.Parallel()
			seen := map[string]bool{}
			for _, style := range []string{"drawn", "sticker", "pixel", "neon"} {
				data, ok := BackdropPNG(scene, style)
				if !ok {
					t.Fatalf("%s in %s is not painted", scene, style)
				}
				// One pixel for every one of the largest screen's.
				width, height := 1092, 2363
				if style == "pixel" {
					width, height = 1040, 2252 // whole squares of 4 pixels
				}
				img := pngSize(t, scene+"/"+style, data, width, height, 900<<10)
				colors := map[[3]uint32]bool{}
				for y := 0; y < height; y += 97 {
					for x := 0; x < width; x += 31 {
						r, g, b, a := img.At(x, y).RGBA()
						if a != 0xffff {
							t.Fatalf("%s/%s is see-through at %d,%d", scene, style, x, y)
						}
						colors[[3]uint32{r, g, b}] = true
					}
				}
				if len(colors) < 8 {
					t.Errorf("%s/%s has only %d colors", scene, style, len(colors))
				}
				if again, _ := BackdropPNG(scene, style); !bytes.Equal(data, again) || seen[string(data)] {
					t.Errorf("%s/%s changes between calls or repeats another look", scene, style)
				}
				seen[string(data)] = true
				if c := SceneColor(scene, style); len(c) != 7 || c[0] != '#' {
					t.Errorf("%s/%s color %q", scene, style, c)
				}
			}
		})
	}
	for _, bad := range [][2]string{{"volcano", "drawn"}, {"", ""}, {"space", "oil"}} {
		if _, ok := BackdropPNG(bad[0], bad[1]); ok {
			t.Errorf("%v should not be painted", bad)
		}
	}
}

// Something with no art of its own still gets a character: see-through
// around it, the same for one name, different for another.
func TestCharactersAreDrawnFromTheirNames(t *testing.T) {
	for _, role := range []string{"hero", "goodie", "hazard"} {
		zog, mim := CharacterPNG("Zog", role), CharacterPNG("Mim", role)
		img := pngSize(t, role, zog, SpriteMaxEdge, SpriteMaxEdge, 96<<10)
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
			t.Errorf("%s has a filled corner", role)
		}
		if _, _, _, a := img.At(SpriteMaxEdge/2, SpriteMaxEdge/2).RGBA(); a == 0 {
			t.Errorf("%s has an empty middle", role)
		}
		if bytes.Equal(zog, mim) || !bytes.Equal(zog, CharacterPNG("Zog", role)) {
			t.Errorf("%s does not follow its name", role)
		}
	}
	for _, kind := range []string{"golden", "heart"} {
		pngSize(t, kind, BonusPNG(kind), SpriteMaxEdge, SpriteMaxEdge, 96<<10)
	}
}
