package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// StormCloudPNG paints a 64x48 grey rain cloud with a frown and two
// raindrops: a hazard that reads as "this washes the colors out" at a
// glance, for games whose source drawing had nothing to avoid.
func StormCloudPNG() []byte {
	const W, H = 64, 48
	img := image.NewNRGBA(image.Rect(0, 0, W, H))
	body := color.NRGBA{112, 120, 138, 255}
	shade := color.NRGBA{78, 84, 100, 255}
	for _, c := range [][3]int{{20, 22, 13}, {34, 16, 16}, {47, 24, 12}, {32, 26, 15}} {
		fillCircle(img, c[0], c[1], c[2], body)
	}
	// Darker underside so the cloud reads as heavy with rain.
	for y := 30; y < 38; y++ {
		for x := 8; x < 58; x++ {
			if img.NRGBAAt(x, y).A > 0 {
				img.SetNRGBA(x, y, shade)
			}
		}
	}
	eye := color.NRGBA{30, 32, 40, 255}
	fillCircle(img, 25, 22, 2, eye)
	fillCircle(img, 39, 22, 2, eye)
	for x := 26; x <= 38; x++ { // frown
		dx := float64(x-32) / 6
		y := 31 - int(math.Round(2.5*(1-dx*dx)))
		img.SetNRGBA(x, y, eye)
		img.SetNRGBA(x, y+1, eye)
	}
	drop := color.NRGBA{90, 160, 230, 255}
	for _, d := range [][2]int{{18, 42}, {44, 43}} {
		fillCircle(img, d[0], d[1], 3, drop)
		for k := 1; k <= 3; k++ {
			img.SetNRGBA(d[0], d[1]-3-k, drop)
		}
	}
	return encode(img)
}

// IciclePNG paints a 32x64 icicle pointing down, pale blue with a white
// highlight, so it shows against a dark night sky.
func IciclePNG() []byte {
	const W, H = 32, 64
	img := image.NewNRGBA(image.Rect(0, 0, W, H))
	ice := color.NRGBA{170, 220, 250, 255}
	edge := color.NRGBA{90, 160, 215, 255}
	shine := color.NRGBA{255, 255, 255, 255}
	for y := 0; y < H; y++ {
		half := 14 * (1 - float64(y)/float64(H-2))
		if half < 0.5 {
			continue
		}
		for x := 0; x < W; x++ {
			d := math.Abs(float64(x) + 0.5 - 16)
			switch {
			case d <= half-1.5:
				img.SetNRGBA(x, y, ice)
			case d <= half:
				img.SetNRGBA(x, y, edge)
			}
		}
		if hx := 16 - int(half*0.45); y > 2 && y < H-14 {
			img.SetNRGBA(hx, y, shine)
		}
	}
	// Frosty cap across the top.
	for x := 1; x < W-1; x++ {
		for y := 0; y < 4; y++ {
			img.SetNRGBA(x, y, shine)
		}
	}
	return encode(img)
}

func encode(img image.Image) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// PathPNG paints a 360x56 escape track, three pixels for each of those: a pale
// road with dashes running right to an open exit door. A runner moves along it
// as a goal fills, so an escape game shows how far ahead the hero has got.
func PathPNG() []byte {
	const W, H = 360.0, 56.0
	p := newPainter(W, H, 3)
	box := func(x0, y0, x1, y1 float64) shape { return polygon(x0, y0, x1, y0, x1, y1, x0, y1) }
	p.fill(box(4, 30, W-44, 48), color.NRGBA{80, 72, 64, 255})
	p.fill(box(4, 31, W-44, 47), color.NRGBA{120, 110, 98, 255})
	for x := 14.0; x < W-54; x += 22 {
		p.fill(box(x, 38, x+10, 40), color.NRGBA{250, 240, 200, 255})
	}
	// Exit: a door frame with the door swung open onto light.
	p.fill(box(W-40, 2, W-4, 50), color.NRGBA{110, 70, 40, 255})
	p.fill(box(W-24, 6, W-8, 50), color.NRGBA{255, 236, 150, 255})
	p.fill(box(W-36, 6, W-24, 50), color.NRGBA{160, 105, 60, 255})
	p.fill(circle(W-27, 28, 2.4), color.NRGBA{240, 200, 60, 255})
	return p.png()
}
