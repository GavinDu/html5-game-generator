package media

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	"bytes"
)

// scene is a made-up photo's subject, cut out: whatever paint says is there,
// with a grain like a photo's. It is cropped the way a photo's edge crops.
func subject(w, h int, paint func(x, y float64) (color.NRGBA, bool)) *image.NRGBA {
	p := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c, on := paint(float64(x)+0.5, float64(y)+0.5)
			if !on {
				continue
			}
			g := int(18 * math.Sin(float64(x)*0.9) * math.Cos(float64(y)*0.7))
			shift := func(v uint8) uint8 { return uint8(max(0, min(255, int(v)+g))) }
			p.SetNRGBA(x, y, color.NRGBA{shift(c.R), shift(c.G), shift(c.B), 255})
		}
	}
	return p
}

func crop(p *image.NRGBA, r image.Rectangle) *image.NRGBA {
	return toNRGBA(p.SubImage(r))
}

// standing is somebody with a head, a shirt, two arms and two legs, 200 by
// 420, with a margin around them.
func standing() *image.NRGBA {
	skin, shirt, jeans, shoe := color.NRGBA{224, 172, 140, 255}, color.NRGBA{60, 150, 90, 255}, color.NRGBA{50, 70, 130, 255}, color.NRGBA{30, 30, 30, 255}
	return subject(200, 420, func(x, y float64) (color.NRGBA, bool) {
		dx := math.Abs(x - 100)
		switch {
		case math.Hypot((x-100)/30, (y-50)/38) < 1:
			return skin, true
		case y > 82 && y < 100 && dx < 14:
			return skin, true
		case y >= 95 && y < 230 && dx < 38+math.Min(10, (y-95)/3):
			return shirt, true
		case y >= 100 && y < 220 && dx > 52 && dx < 72:
			return shirt, true
		case y >= 230 && y < 385 && dx > 5 && dx < 40:
			return jeans, true
		case y >= 385 && y < 405 && dx > 3 && dx < 48:
			return shoe, true
		}
		return color.NRGBA{}, false
	})
}

func flowerPicture() *image.NRGBA {
	return subject(300, 300, func(x, y float64) (color.NRGBA, bool) {
		dx, dy := x-150, y-150
		r, a := math.Hypot(dx, dy), math.Atan2(dy, dx)
		if r > 120+4*math.Sin(a*14) {
			return color.NRGBA{}, false
		}
		return color.NRGBA{230, uint8(110 + r*0.7), uint8(60 + 20*math.Sin(a*14)), 255}, true
	})
}

func butterflyPicture() *image.NRGBA {
	return subject(400, 260, func(x, y float64) (color.NRGBA, bool) {
		dx, dy := math.Abs(x-200), y-130
		if dx < 9 && math.Abs(dy) < 90 {
			return color.NRGBA{40, 30, 30, 255}, true
		}
		if math.Hypot((dx-95)/88, (dy+30-dx*0.1)/70) < 1 || math.Hypot((dx-70)/60, (dy-60)/50) < 1 {
			if math.Mod(dx+dy*0.6+400, 46) < 14 {
				return color.NRGBA{250, 240, 220, 255}, true
			}
			return color.NRGBA{uint8(200 - dx*0.6), 90, 40, 255}, true
		}
		return color.NRGBA{}, false
	})
}

// dogPicture is wide, uneven and not the same on both sides.
func dogPicture() *image.NRGBA {
	coat := color.NRGBA{180, 120, 70, 255}
	return subject(360, 260, func(x, y float64) (color.NRGBA, bool) {
		in := math.Hypot((x-170)/110, (y-130)/48) < 1 || math.Hypot((x-285)/42, (y-80)/40) < 1 ||
			(y > 130 && y < 240 && (math.Abs(x-90) < 15 || math.Abs(x-125) < 14 || math.Abs(x-215) < 15 || math.Abs(x-250) < 14)) ||
			(y > 14 && y < 60 && math.Abs(x-262) < (y-10)*0.4) || math.Hypot(x-55, y-90) < 26
		return coat, in
	})
}

func decoded(t *testing.T, data []byte) *image.NRGBA {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return toNRGBA(img)
}

func TestNothingFromAPhotoStaysCutOff(t *testing.T) {
	man, flower, bug, dog := standing(), flowerPicture(), butterflyPicture(), dogPicture()
	for _, c := range []struct {
		name string
		p    *image.NRGBA
		f    Finish
		how  string
	}{
		{"a whole person", man, Finish{}, FinishedWhole},
		{"a whole dog", dog, Finish{}, FinishedWhole},
		{"a whole flower", flower, Finish{}, FinishedWhole},
		{"a whole butterfly", bug, Finish{}, FinishedWhole},
		{"a head", crop(man, image.Rect(50, 0, 150, 84)), Finish{Person: PersonHead}, FinishedFigure},
		{"head and chest", crop(man, image.Rect(0, 0, 200, 150)), Finish{Person: PersonChest}, FinishedFigure},
		{"down to the waist", crop(man, image.Rect(0, 0, 200, 226)), Finish{Person: PersonWaist}, FinishedFigure},
		{"down to the knees", crop(man, image.Rect(0, 0, 200, 320)), Finish{Person: PersonKnees}, FinishedFigure},
		{"half of a person, sideways", crop(man, image.Rect(96, 0, 200, 420)), Finish{Person: PersonWaist}, FinishedBadge},
		{"a flower without its left", crop(flower, image.Rect(100, 0, 300, 300)), Finish{}, FinishedMended},
		{"a flower without its corner", crop(flower, image.Rect(0, 0, 250, 250)), Finish{}, FinishedMended},
		{"a butterfly without a wing's end", crop(bug, image.Rect(0, 0, 290, 260)), Finish{}, FinishedMended},
		{"a butterfly without its left end", crop(bug, image.Rect(110, 0, 400, 260)), Finish{}, FinishedMended},
		{"a dog without legs", crop(dog, image.Rect(0, 0, 360, 165)), Finish{Scene: "beach"}, FinishedRide},
		{"the front of a dog", crop(dog, image.Rect(150, 0, 360, 260)), Finish{}, FinishedBadge},
		{"the middle of a dog", crop(dog, image.Rect(90, 0, 250, 160)), Finish{}, FinishedBadge},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantCut := c.how != FinishedWhole
			if got := cutsOf(c.p); got.any() != wantCut {
				t.Fatalf("the picture itself: cut off at %+v", got)
			}
			if done, how := finish(c.p, c.f); cutsOf(done).any() {
				t.Errorf("still cut off, finished as %s: %+v", how, cutsOf(done))
			}
			data, how, err := WholeSprite(c.p, [4]float64{0, 0, 1, 1}, c.f)
			if err != nil {
				t.Fatal(err)
			}
			if how != c.how {
				t.Errorf("finished as %s, want %s", how, c.how)
			}
			got := decoded(t, data)
			if x0, y0, x1, y1 := solidBox(got); x0 < 1 || y0 < 1 || x1 >= got.Bounds().Dx() || y1 >= got.Bounds().Dy() {
				t.Error("it touches the edge of its own sprite")
			}
			if b := got.Bounds(); b.Dx() != b.Dy() || b.Dx() > SpriteMaxEdge {
				t.Errorf("a sprite of %v: the player squashes what is not square", b)
			}
		})
	}
}

// What is mended looks like the picture before it was cropped.
func TestAMendedPictureIsCloseToTheRealOne(t *testing.T) {
	flower := flowerPicture()
	got, how := finish(crop(flower, image.Rect(90, 0, 300, 300)), Finish{})
	if how != FinishedMended {
		t.Fatal(how)
	}
	want := roomy(trimmed(flower))
	w, h := want.Bounds().Dx(), want.Bounds().Dy()
	gw, gh := got.Bounds().Dx(), got.Bounds().Dy()
	if math.Abs(float64(gw)/float64(gh)-float64(w)/float64(h)) > 0.08 {
		t.Fatalf("%dx%d, want the shape of %dx%d", gw, gh, w, h)
	}
	off, n := 0.0, 0
	for y := 0; y < h; y += 3 {
		for x := 0; x < w/4; x += 3 { // the part that was missing
			a := want.NRGBAAt(x, y)
			b := sample(got, float64(x)*float64(gw)/float64(w), float64(y)*float64(gh)/float64(h))
			if a.A < 250 || b.A < 250 {
				continue
			}
			off += math.Abs(float64(a.R)-float64(b.R)) + math.Abs(float64(a.G)-float64(b.G)) + math.Abs(float64(a.B)-float64(b.B))
			n += 3
		}
	}
	if n < 1000 || off/float64(n) > 30 {
		t.Errorf("%.0f levels off on average over %d", off/float64(max(1, n)), n)
	}
}

// Nobody is drawn in the color of their skin: where a photo shows none of
// their clothes, they get some.
func TestADrawnBodyWearsClothes(t *testing.T) {
	skin := color.NRGBA{224, 172, 140, 255}
	bare := subject(200, 160, func(x, y float64) (color.NRGBA, bool) {
		return skin, math.Hypot((x-100)/34, (y-55)/42) < 1 || (y > 95 && math.Abs(x-100) < 20+(y-95)*0.9)
	})
	for _, person := range []string{PersonHead, PersonChest, PersonWaist, PersonKnees} {
		got, how := finish(bare, Finish{Person: person})
		if how != FinishedFigure {
			t.Fatal(person, how)
		}
		h := got.Bounds().Dy()
		photo := int(float64(h) * 0.62)
		if person == PersonKnees {
			photo = int(float64(h) * 0.86)
		}
		skins, n := 0, 0
		for y := photo; y < h; y++ {
			for x := 0; x < got.Bounds().Dx(); x++ {
				if c := got.NRGBAAt(x, y); c.A > 250 {
					n++
					if near(c, skin, 45) {
						skins++
					}
				}
			}
		}
		if n == 0 || skins*50 > n {
			t.Errorf("%s: %d of %d drawn pixels have the color of skin", person, skins, n)
		}
	}
}

func TestAPhotoNobodyCutOutBecomesABadge(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			photo.SetRGBA(x, y, color.RGBA{uint8(x / 3), uint8(120 + 100*math.Sin(float64(x*y)/9000)), uint8(y / 2), 255})
		}
	}
	if !IsPhoto(photo) {
		t.Fatal("not seen as a photo")
	}
	data, how, err := WholeSprite(photo, [4]float64{0, 0, 1, 1}, Finish{})
	if err != nil || how != FinishedBadge {
		t.Fatal(how, err)
	}
	if cutsOf(decoded(t, data)).any() {
		t.Error("the badge is cut off")
	}
	// A drawing keeps being cut out of its paper, in even light and in a
	// shadow.
	paper := drawing(800, 600)
	if IsPhoto(paper) {
		t.Error("a drawing on paper is no photo")
	}
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			c := paper.RGBAAt(x, y)
			k := 1 - 0.4*float64(x)/800
			paper.SetRGBA(x, y, color.RGBA{uint8(float64(c.R) * k), uint8(float64(c.G) * k), uint8(float64(c.B) * k), 255})
		}
	}
	if IsPhoto(paper) {
		t.Error("a drawing in a shadow is no photo")
	}
}

// Half of a second flower at the photo's edge is not part of the first.
func TestScrapsAtTheEdgeAreLeftOut(t *testing.T) {
	flower := flowerPicture()
	both := image.NewNRGBA(image.Rect(0, 0, 300, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 300; x++ {
			c := flower.NRGBAAt(x, y)
			if y > 300 {
				c = flower.NRGBAAt((x-60)*2, (y-300)*2)
			}
			both.SetNRGBA(x, y, c)
		}
	}
	got, how := finish(both, Finish{})
	if how != FinishedWhole {
		t.Error(how)
	}
	if w, h := got.Bounds().Dx(), got.Bounds().Dy(); math.Abs(float64(w-h)) > 6 {
		t.Errorf("%dx%d: more than the one flower", w, h)
	}
}
