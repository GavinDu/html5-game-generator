package restyle

import (
	"image"
	"image/color"
	"math"
)

// Looks for photos. A drawing is a few flat colors inside strokes, and
// redrawing it that way keeps it. A photo is not: reduced to six tones a
// motorcycle is a dark lump. So a photo keeps its own shading in every look,
// and only its colors, its grain and its edge change.

// LooksLikePhoto tells a photo from a drawing by how many colors it has. A
// heavily textured crayon drawing has as many, and keeps its texture then.
func LooksLikePhoto(img image.Image) bool {
	p := toNRGBA(img)
	seen := map[[3]uint8]int{}
	n := 0
	for i := 0; i < len(p.Pix); i += 4 {
		if p.Pix[i+3] >= 200 {
			seen[[3]uint8{p.Pix[i] >> 4, p.Pix[i+1] >> 4, p.Pix[i+2] >> 4}]++
			n++
		}
	}
	colors := 0
	for _, c := range seen {
		if c*2000 >= n {
			colors++
		}
	}
	return colors >= 60
}

// photoLook draws a photo in a style. pad is as in Restyler.
func photoLook(src *image.NRGBA, style string) (out *image.NRGBA, pad int, ok bool) {
	switch style {
	case "sticker":
		pad = stickerBorder(src.Bounds())
		return photoSticker(src, pad), pad, true
	case "pixel":
		return photoPixels(src, pixelBlock(src.Bounds())), 0, true
	case "neon":
		return photoNeon(src), 0, true
	}
	return nil, 0, false // cozy suits photos as it is
}

// photoSticker makes the colors a little livelier and adds the white edge.
func photoSticker(src *image.NRGBA, pad int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	pw, ph := w+2*pad, h+2*pad
	mask := make([]bool, pw*ph)
	for i, on := range opaqueMask(src) {
		mask[(i/w+pad)*pw+i%w+pad] = on
	}
	out := image.NewNRGBA(image.Rect(0, 0, pw, ph))
	for i, on := range dilate(mask, pw, ph, pad) {
		if on {
			out.SetNRGBA(i%pw, i/pw, color.NRGBA{255, 255, 255, 255})
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			if c.A == 0 {
				continue
			}
			hh, s, v := toHSV(c)
			top := fromHSV(hh, math.Min(1, s*1.18), math.Min(1, v*1.06+0.02))
			a := float64(c.A) / 255
			under := out.NRGBAAt(x+pad, y+pad)
			if under.A == 0 {
				top.A = c.A
				out.SetNRGBA(x+pad, y+pad, top)
				continue
			}
			mix := func(p, q uint8) uint8 { return uint8(math.Round(float64(p)*a + float64(q)*(1-a))) }
			out.SetNRGBA(x+pad, y+pad, color.NRGBA{mix(top.R, under.R), mix(top.G, under.G), mix(top.B, under.B), 255})
		}
	}
	return out
}

// photoPixels draws a photo in squares, each the mean of what it covers in
// steps of brightness, with more contrast than the photo has so that shapes
// still read. It uses smaller squares than a drawing needs.
func photoPixels(src *image.NRGBA, blk int) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	blk = max(2, blk*3/4)
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	step := func(v float64) uint8 {
		v = 128 + (v-128)*1.18
		return uint8(math.Round(math.Max(0, math.Min(255, math.Round(v/17)*17))))
	}
	for by := 0; by < h; by += blk {
		for bx := 0; bx < w; bx += blk {
			var r, g, bl, a, n float64
			for y := by; y < min(by+blk, h); y++ {
				for x := bx; x < min(bx+blk, w); x++ {
					c := src.NRGBAAt(b.Min.X+x, b.Min.Y+y)
					al := float64(c.A)
					r, g, bl, a, n = r+float64(c.R)*al, g+float64(c.G)*al, bl+float64(c.B)*al, a+al, n+1
				}
			}
			if a < n*255*0.4 {
				continue
			}
			fill(out, bx, by, blk, w, h, color.NRGBA{step(r / a), step(g / a), step(bl / a), 255})
		}
	}
	return out
}

// photoNeon is the photo at night: dark and violet, its highlights lit, with
// a bright tube around it.
func photoNeon(src *image.NRGBA) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	mask := opaqueMask(src)
	glow := dilate(mask, w, h, 2)
	tube := fromHSV(0.5, 0.75, 1)
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i, on := range mask {
		x, y := i%w, i/w
		c := src.NRGBAAt(b.Min.X+x, b.Min.Y+y)
		if !on {
			if glow[i] {
				g := tube
				g.A = 90
				out.SetNRGBA(x, y, g)
			}
			continue
		}
		edge := false
		for d := 1; d <= 2 && !edge; d++ {
			edge = x < d || y < d || x >= w-d || y >= h-d || !mask[i-d] || !mask[i+d] || !mask[i-d*w] || !mask[i+d*w]
		}
		if edge {
			out.SetNRGBA(x, y, tube)
			continue
		}
		hh, s, v := toHSV(c)
		lit := fromHSV(hh, math.Min(1, s*1.35+0.08), math.Min(1, 0.1+v*0.86))
		l := v * v
		night := color.NRGBA{38, 18, 84, 255}
		mix := func(p, q uint8, t float64) uint8 { return uint8(math.Round(float64(p)*(1-t) + float64(q)*t)) }
		t := 0.35 + 0.65*l
		out.SetNRGBA(x, y, color.NRGBA{mix(night.R, lit.R, t), mix(night.G, lit.G, t), mix(night.B, lit.B, t), 255})
	}
	return out
}
