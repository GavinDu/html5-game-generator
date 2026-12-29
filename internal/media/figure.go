package media

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"sort"
)

// A photo of a person usually ends at the chest or the waist. The rest is
// drawn: a plain cartoon body in long clothes that nobody could take for a
// photo. It carries on in the color of the clothes that show, or in a color
// of its own where the photo shows none. The photo itself is not changed.

// drawnBody puts a drawn body under a person cut off at the bottom. It
// returns false when the cut is too narrow or too wide to be one body.
func drawnBody(p *image.NRGBA, cut span, person string) (*image.NRGBA, bool) {
	w, h := float64(p.Bounds().Dx()), float64(p.Bounds().Dy())
	before := p
	runs := bottomRuns(p)
	if len(runs) == 0 {
		return nil, false
	}
	main := runs[0] // the widest: a torso, not a hand beside it
	for _, r := range runs {
		if r.len() > main.len() {
			main = r
		}
	}
	x0, x1 := float64(main.from), float64(main.to)
	if person == PersonChest || person == PersonHead {
		x0, x1 = float64(cut.from), float64(cut.to)
	}
	wide, mid := x1-x0, (x0+x1)/2
	if wide < w*0.12 {
		return nil, false
	}
	if person != PersonKnees && len(runs) > 1 {
		// A hand or an elbow beside the body is only rounded off.
		p = capped(p, main)
	}
	clothes, plain := clothesColor(before, main)
	shoes, glove := hexColor("#3b3350"), hexColor("#f4efe6")
	line := math.Max(2, math.Max(w, h)/90)

	var legsTop, legsWide, legLong float64
	var below float64 // canvas needed under the photo
	switch person {
	case PersonHead:
		legsWide = w * 0.62
		legsTop, legLong = h*0.42, h*0.34
	case PersonChest:
		legsWide = wide * 0.64
		legsTop, legLong = wide*0.46, wide*0.52
	case PersonWaist:
		legsWide = wide * 0.84
		legsTop, legLong = 0, math.Max(wide*0.95, h*0.36)
	default: // knees
		legsTop, legLong = 0, h*0.17
	}
	below = legsTop + legLong + math.Max(wide, legsWide)*0.4 + 4*line
	side := math.Max(0, math.Max(wide*0.25-x0, x1+wide*0.25-w)) + 4*line
	c := newPainter(w+2*side, h+below, 1)
	x0, x1, mid = x0+side, x1+side, mid+side

	trousers := hexColor("#3f5f94")
	if near(trousers, clothes, 70) {
		trousers = hexColor("#4a4458")
	}
	leg := func(cx, top, wideTop, long float64, col color.NRGBA) {
		foot := wideTop * 0.42
		s := polygon(cx-wideTop/2, top, cx+wideTop/2, top, cx+foot, top+long, cx-foot, top+long)
		c.outlined(union(s, ellipse(cx, top+long, foot, foot*0.4)), col, line)
		c.outlined(ellipse(cx+wideTop*0.12, top+long+wideTop*0.1, wideTop*0.62, wideTop*0.3), shoes, line)
	}
	// both legs are one shape with whatever joins them, so no line crosses it.
	legs := func(top, long float64, col color.NRGBA, hip shape) {
		half := legsWide * 0.5
		foot := legsWide * 0.2
		for _, s := range []float64{-1, 1} {
			c.outlined(ellipse(mid+s*(legsWide*0.27+foot*0.3), top+long+foot*0.35, legsWide*0.29, legsWide*0.14), shoes, line)
		}
		one := func(s float64) shape {
			return polygon(mid+s*half, top, mid+s*legsWide*0.03, top, mid+s*legsWide*0.055, top+long, mid+s*legsWide*0.475, top+long)
		}
		c.outlined(union(hip, union(one(-1), one(1))), col, line)
	}
	const tuck = 4 // the drawn part starts a little above the cut
	switch person {
	case PersonKnees:
		// Each leg that shows goes on to its shoe.
		sort.Slice(runs, func(i, j int) bool { return runs[i].len() > runs[j].len() })
		if len(runs) > 2 {
			runs = runs[:2]
		}
		for _, r := range runs {
			if len(runs) == 2 && r.len()*4 < runs[0].len() {
				continue
			}
			l, m := float64(r.len()), float64(r.from+r.to)/2+side
			col, _ := clothesColor(before, r)
			if !plain {
				col = trousers
			}
			if l > w*0.3 && len(runs) == 1 {
				// Both legs, side by side.
				leg(m-l*0.25, h-tuck, l*0.5, legLong, col)
				leg(m+l*0.25, h-tuck, l*0.5, legLong, col)
				continue
			}
			leg(m, h-tuck, l, legLong, col)
		}
	case PersonWaist:
		col := trousers
		if plain && differs(before, main) {
			col = clothes // the photo shows the top of them already
		}
		// Under the hem of what the photo shows.
		top := h - math.Max(tuck, h*0.05)
		hip := polygon(mid-legsWide*0.48, top, mid+legsWide*0.48, top, mid+legsWide*0.5, h+legsWide*0.4, mid-legsWide*0.5, h+legsWide*0.4)
		legs(h+legsWide*0.1, legLong, col, hip)
	default:
		shirt := clothes
		if !plain {
			shirt = hexColor("#46a5a0")
		}
		if near(trousers, shirt, 70) {
			trousers = hexColor("#4a4458")
		}
		top, shoulder := h-tuck, wide
		if person == PersonHead {
			// Behind the head, so the chin rests on the collar.
			top, shoulder = h*0.93, w*0.92
		}
		bottom := h + legsTop
		legs(bottom, legLong, trousers, polygon(mid-legsWide*0.5, bottom-line, mid+legsWide*0.5, bottom-line, mid+legsWide*0.5, bottom+legsWide*0.22, mid-legsWide*0.5, bottom+legsWide*0.22))
		// The sleeves carry on from the photo's own sides, a little apart from
		// the body, and end in mittens.
		long := bottom - top
		shade := mixColor(shirt, ink, 0.16)
		for _, s := range []float64{-1, 1} {
			out, in := mid+s*shoulder*0.5, mid+s*shoulder*0.27
			endOut, endIn := mid+s*shoulder*0.5, mid+s*shoulder*0.35
			hand := (endOut + endIn) / 2
			c.outlined(circle(hand, top+long*0.86+shoulder*0.05, shoulder*0.085), glove, line)
			c.outlined(union(polygon(out, top, in, top, endIn, top+long*0.84, endOut, top+long*0.84), ellipse(hand, top+long*0.84, shoulder*0.08, shoulder*0.03)), shade, line)
		}
		body := union(polygon(mid-shoulder*0.4, top, mid+shoulder*0.4, top, mid+shoulder*0.335, top+long*0.45, mid+shoulder*0.35, bottom,
			mid-shoulder*0.35, bottom, mid-shoulder*0.335, top+long*0.45), ellipse(mid, bottom, shoulder*0.35, shoulder*0.06))
		c.outlined(body, shirt, line)
		if person == PersonChest {
			// No line where the photo ends: the shirt goes straight on.
			c.fill(polygon(mid-shoulder*0.39, top-line, mid+shoulder*0.39, top-line, mid+shoulder*0.375, top+line*2, mid-shoulder*0.375, top+line*2), shirt)
			for _, s := range []float64{-1, 1} {
				c.fill(polygon(mid+s*shoulder*0.495, top-line, mid+s*shoulder*0.41, top-line, mid+s*shoulder*0.405, top+line, mid+s*shoulder*0.495, top+line), shade)
			}
		}
	}
	draw.Draw(c.img, image.Rect(int(side), 0, int(side)+int(w), p.Bounds().Dy()), p, image.Point{}, draw.Over)
	return trimmed(rimmed(c.img)), true
}

// outlined fills a shape and draws a line of width w around it.
func (p *painter) outlined(s shape, c color.NRGBA, w float64) {
	p.fill(s, c)
	p.stroke(s, w, ink)
}

// bottomRuns are the solid stretches along the bottom edge.
func bottomRuns(p *image.NRGBA) []span {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	var out []span
	start := -1
	for x := 0; x <= w; x++ {
		on := x < w && (p.Pix[(h-1)*p.Stride+x*4+3] >= solid || p.Pix[(h-2)*p.Stride+x*4+3] >= solid)
		if on && start < 0 {
			start = x
		}
		if !on && start >= 0 {
			if x-start >= max(3, w/60) {
				out = append(out, span{from: start, to: x})
			}
			start = -1
		}
	}
	return out
}

// clothesColor is the usual color just above the cut, and whether it is a
// color for clothes. Skin is not: nobody is drawn in it.
func clothesColor(p *image.NRGBA, r span) (color.NRGBA, bool) {
	h := p.Bounds().Dy()
	c := usualColor(p, image.Rect(r.from, h-max(4, h/14), r.to, h))
	return c, !skinLike(c)
}

// differs reports whether the clothes change color shortly above the cut:
// the top of the trousers is in the picture.
func differs(p *image.NRGBA, r span) bool {
	h := p.Bounds().Dy()
	low := usualColor(p, image.Rect(r.from, h-max(4, h/20), r.to, h))
	high := usualColor(p, image.Rect(r.from, h-h/3, r.to, h-h/4))
	return !near(low, high, 60)
}

func usualColor(p *image.NRGBA, r image.Rectangle) color.NRGBA {
	var ch [3][]int
	r = r.Intersect(p.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if c := p.NRGBAAt(x, y); c.A >= 250 {
				ch[0], ch[1], ch[2] = append(ch[0], int(c.R)), append(ch[1], int(c.G)), append(ch[2], int(c.B))
			}
		}
	}
	if len(ch[0]) == 0 {
		return color.NRGBA{120, 120, 130, 255}
	}
	var v [3]uint8
	for i := range ch {
		sort.Ints(ch[i])
		v[i] = uint8(ch[i][len(ch[i])/2])
	}
	return color.NRGBA{v[0], v[1], v[2], 255}
}

func near(a, b color.NRGBA, d float64) bool {
	x, y, z := float64(a.R)-float64(b.R), float64(a.G)-float64(b.G), float64(a.B)-float64(b.B)
	return math.Sqrt(x*x+y*y+z*z) < d
}

// skinLike is wide on purpose: a beige shirt taken for skin only gets
// another color.
func skinLike(c color.NRGBA) bool {
	r, g, b := float64(c.R), float64(c.G), float64(c.B)
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	return r > 45 && r >= g && g >= b*0.92 && mx-mn > 14 && r-g < 95 && r-b < 150 && (r-g) > 5
}

// rimmed puts a white edge around a picture, like a sticker's: it holds the
// photo and what was drawn for it together.
func rimmed(p *image.NRGBA) *image.NRGBA {
	r := max(3, max(p.Bounds().Dx(), p.Bounds().Dy())/64)
	src := grown(p, r+2, r+2, r+2, r+2)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	// Distance to the nearest solid pixel, by two passes.
	d := make([]float64, w*h)
	for i := range d {
		if src.Pix[i*4+3] < solid {
			d[i] = math.Inf(1)
		}
	}
	pull := func(i, j int, step float64) { d[i] = math.Min(d[i], d[j]+step) }
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			i := y*w + x
			pull(i, i-1, 1)
			pull(i, i-w, 1)
			pull(i, i-w-1, math.Sqrt2)
			pull(i, i-w+1, math.Sqrt2)
		}
	}
	for y := h - 2; y > 0; y-- {
		for x := w - 2; x > 0; x-- {
			i := y*w + x
			pull(i, i+1, 1)
			pull(i, i+w, 1)
			pull(i, i+w+1, math.Sqrt2)
			pull(i, i+w-1, math.Sqrt2)
		}
	}
	out := image.NewNRGBA(src.Bounds())
	for i, v := range d {
		if a := clampF(float64(r)+0.5-v, 0, 1); a > 0 {
			out.SetNRGBA(i%w, i/w, color.NRGBA{255, 255, 255, uint8(math.Round(a * 255))})
		}
	}
	draw.Draw(out, out.Bounds(), src, image.Point{}, draw.Over)
	return out
}
