// Package media generates bundle assets with the standard library only.
// The stub sprite painter stands in for the style-preserving AI polish
// stage: same interface (label in -> transparent PNG out), real model later.
package media

import (
	"bytes"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
)

// SpritePNG paints a simple cute creature on a transparent background,
// tinted by a hash of the element label so each element is distinct.
func SpritePNG(label string) []byte {
	const S = 96
	img := image.NewNRGBA(image.Rect(0, 0, S, S))

	h := fnv.New32a()
	h.Write([]byte(label))
	hue := float64(h.Sum32()%360) / 360.0
	body := hsv(hue, 0.65, 0.95)
	dark := hsv(hue, 0.7, 0.75)
	light := hsv(hue, 0.35, 1.0)

	// Body and head.
	fillCircle(img, 48, 58, 30, body)
	fillCircle(img, 48, 30, 19, body)
	// Belly patch.
	fillCircle(img, 48, 62, 17, light)
	// Spikes along the back.
	for i := 0; i < 3; i++ {
		fillCircle(img, 22+8*i, 34-8*i, 6, dark)
	}
	// Eyes.
	fillCircle(img, 41, 28, 6, color.NRGBA{255, 255, 255, 255})
	fillCircle(img, 55, 28, 6, color.NRGBA{255, 255, 255, 255})
	fillCircle(img, 42, 29, 3, color.NRGBA{20, 20, 30, 255})
	fillCircle(img, 56, 29, 3, color.NRGBA{20, 20, 30, 255})
	// Smile.
	for x := 40; x <= 56; x++ {
		y := 38 + int(3*math.Sin(float64(x-40)/16*math.Pi))
		img.SetNRGBA(x, y, color.NRGBA{40, 20, 20, 255})
		img.SetNRGBA(x, y+1, color.NRGBA{40, 20, 20, 255})
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// StarPNG paints the collectible star used by the stub game template.
func StarPNG() []byte {
	const S = 48
	img := image.NewNRGBA(image.Rect(0, 0, S, S))
	gold := color.NRGBA{255, 205, 60, 255}
	cx, cy := 24.0, 24.0
	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			r := math.Hypot(dx, dy)
			a := math.Atan2(dy, dx)
			// 5-point star radius function.
			edge := 20 * (0.72 + 0.28*math.Abs(math.Cos(2.5*a+math.Pi/2)))
			if r <= edge {
				img.SetNRGBA(x, y, gold)
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// HeartPNG paints a 48x48 heart in the given color — the pink and blue
// hearts floating around Bobo in the kid's drawing.
func HeartPNG(c color.NRGBA) []byte {
	const S = 48
	img := image.NewNRGBA(image.Rect(0, 0, S, S))
	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			fx, fy := float64(x)/S, float64(y)/S
			// Heart implicit curve: (x^2+y^2-1)^3 - x^2*y^3 < 0
			px, py := (fx-0.5)*2.4, -(fy-0.52)*2.4
			a := px*px + py*py - 1
			if a*a*a-px*px*py*py*py < 0 {
				img.SetNRGBA(x, y, c)
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// RainbowBandPNG paints one of the six rainbow bands as a transparent PNG.
// Band 0 is the outermost (red), band 5 the innermost (purple); together
// they form the arch from the drawing and are revealed one at a time.
func RainbowBandPNG(band int) []byte {
	if band < 0 || band > 5 {
		band = 0
	}
	return rainbows[band]()
}

// rainbows are the six bands and the whole arch. They are the same in every
// game, so each is painted once.
var rainbows = [7]func() []byte{}

func init() {
	for i := range rainbows {
		bands := []int{i}
		if i == 6 {
			bands = []int{0, 1, 2, 3, 4, 5}
		}
		rainbows[i] = sync.OnceValue(func() []byte { return rainbowPNG(bands) })
	}
}

// RainbowArchPNG paints all six bands at once: the whole arch in one
// image, shown faintly behind play as the outline of what the player is
// building, so a game needs one large sprite on screen instead of six.
func RainbowArchPNG() []byte { return rainbows[6]() }

func rainbowPNG(bands []int) []byte {
	p := newPainter(380, 230, ScreenDensity)
	cols := []color.NRGBA{
		{231, 76, 60, 255},  // red
		{230, 126, 34, 255}, // orange
		{241, 196, 15, 255}, // yellow
		{46, 204, 113, 255}, // green
		{52, 152, 219, 255}, // blue
		{155, 89, 182, 255}, // purple
	}
	const cx, cy, width = 190.0, 218.0, 168.0 / 6
	for _, band := range bands {
		mid := 168.0 - width*float64(band) - width/2
		p.fill(shape{dist: func(x, y float64) float64 {
			// The upper half of a ring.
			return math.Max(math.Abs(math.Hypot(x-cx, y-cy)-mid)-width/2, y-cy)
		}, x0: cx - mid - width/2, y0: cy - mid - width/2, x1: cx + mid + width/2, y1: cy}, cols[band])
	}
	return p.png()
}

func fillCircle(img *image.NRGBA, cx, cy, r int, c color.NRGBA) {
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= r*r {
				if image.Pt(x, y).In(img.Bounds()) {
					img.SetNRGBA(x, y, c)
				}
			}
		}
	}
}

func hsv(h, s, v float64) color.NRGBA {
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h*6, 2)-1))
	m := v - c
	var r, g, b float64
	switch {
	case h < 1.0/6:
		r, g, b = c, x, 0
	case h < 2.0/6:
		r, g, b = x, c, 0
	case h < 3.0/6:
		r, g, b = 0, c, x
	case h < 4.0/6:
		r, g, b = 0, x, c
	case h < 5.0/6:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return color.NRGBA{
		uint8((r + m) * 255), uint8((g + m) * 255), uint8((b + m) * 255), 255,
	}
}
