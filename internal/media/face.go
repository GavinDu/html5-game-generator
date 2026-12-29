package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// A photo of a thing can be the hero of a game: a cup, a motorcycle, a
// flower. A small drawn face turns the thing itself into somebody, so nobody
// has to be made up to play in its place. The face is drawn on top, over the
// widest solid part, and nothing else of the picture changes.

const (
	// minFace is the smallest radius, in pixels of the sprite, that a face
	// can still be read at.
	minFace = 26.0
	// faceShare is how much of the widest round part the face takes.
	faceShare = 0.78
	maxFace   = 74.0
)

// FacePNG draws a face on a sprite with a see-through background. It returns
// the sprite as it was when there is no part wide enough for one, or when it
// can't be read.
func FacePNG(sprite []byte) []byte {
	src, err := png.Decode(bytes.NewReader(sprite))
	if err != nil {
		return sprite
	}
	x, y, r := roomiest(src)
	r = math.Min(r*faceShare, maxFace)
	if r < minFace {
		return sprite
	}
	b := src.Bounds()
	p := newPainter(float64(b.Dx()), float64(b.Dy()), 1)
	for py := 0; py < b.Dy(); py++ {
		for px := 0; px < b.Dx(); px++ {
			p.img.Set(px, py, src.At(b.Min.X+px, b.Min.Y+py))
		}
	}
	ink, white, blush := color.NRGBA{38, 32, 48, 255}, color.NRGBA{255, 255, 255, 255}, color.NRGBA{255, 122, 140, 150}
	for _, side := range []float64{-1, 1} {
		ex, ey := x+side*r*0.42, y-r*0.16
		p.fill(ellipse(ex, ey, r*0.33, r*0.38), ink)
		p.fill(ellipse(ex, ey, r*0.27, r*0.32), white)
		p.fill(ellipse(ex+r*0.03, ey+r*0.05, r*0.165, r*0.2), ink)
		p.fill(circle(ex-r*0.04, ey-r*0.05, r*0.07), white)
		p.fill(ellipse(x+side*r*0.78, y+r*0.36, r*0.17, r*0.1), blush)
	}
	// The smile: the lower part of a ring, white behind ink so it shows on
	// anything.
	smile := func(w float64) shape {
		cy, rad := y+r*0.2, r*0.34
		var pts, back []float64
		for i := 0; i <= 14; i++ {
			a := math.Pi*0.12 + float64(i)/14*math.Pi*0.76
			pts = append(pts, x+(rad+w/2)*math.Cos(a), cy+(rad+w/2)*math.Sin(a))
			back = append([]float64{x + (rad-w/2)*math.Cos(a), cy + (rad-w/2)*math.Sin(a)}, back...)
		}
		ends := math.Pi * 0.12
		return union(polygon(append(pts, back...)...), circle(x+rad*math.Cos(ends), cy+rad*math.Sin(ends), w/2),
			circle(x-rad*math.Cos(ends), cy+rad*math.Sin(ends), w/2))
	}
	p.fill(smile(r*0.2), white)
	p.fill(smile(r*0.11), ink)
	return p.png()
}

// roomiest is the middle and the radius of the largest circle that fits on
// the solid part of a picture, a little above the middle where it can choose.
func roomiest(img image.Image) (x, y, r float64) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return 0, 0, 0
	}
	// Two passes over the distance to the nearest see-through pixel. The
	// picture's own edge counts as one.
	d := make([]float64, (w+2)*(h+2))
	at := func(px, py int) int { return (py+1)*(w+2) + px + 1 }
	for py := 0; py < h; py++ {
		for px := 0; px < w; px++ {
			if _, _, _, a := img.At(b.Min.X+px, b.Min.Y+py).RGBA(); a > 0x7fff {
				d[at(px, py)] = math.Inf(1)
			}
		}
	}
	near := func(i, j int, step float64) { d[i] = math.Min(d[i], d[j]+step) }
	for py := 0; py < h; py++ {
		for px := 0; px < w; px++ {
			i := at(px, py)
			near(i, i-1, 1)
			near(i, i-w-2, 1)
			near(i, i-w-3, math.Sqrt2)
			near(i, i-w-1, math.Sqrt2)
		}
	}
	best := -1.0
	for py := h - 1; py >= 0; py-- {
		for px := w - 1; px >= 0; px-- {
			i := at(px, py)
			near(i, i+1, 1)
			near(i, i+w+2, 1)
			near(i, i+w+3, math.Sqrt2)
			near(i, i+w+1, math.Sqrt2)
			// A face low down or far to a side looks lost.
			off := math.Abs(float64(px)/float64(w)-0.5)*0.35 + math.Max(0, float64(py)/float64(h)-0.55)*0.5
			if worth := d[i] * (1 - off); d[i] > 0 && worth > best {
				best, x, y, r = worth, float64(px)+0.5, float64(py)+0.5, d[i]
			}
		}
	}
	return x, y, r
}
