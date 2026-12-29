package media

import (
	"image"
	"image/color"
	"math"
)

// A round badge is how a picture looks finished when nothing else fits: a
// face that fills the photo, a thing cut off on several sides, or a photo
// that nothing could be cut out of. The badge's rim is the picture's edge, so
// there is no cut to see.

const badgeSize = 2 * SpriteMaxEdge

// badge draws a disc with a rim and paints the inside with what at says.
func badge(at func(u, v float64) color.NRGBA, tint color.NRGBA) *image.NRGBA {
	s := float64(badgeSize)
	p := newPainter(s, s, 1)
	r := s/2 - 4
	p.fill(circle(s/2, s/2, r), color.NRGBA{255, 255, 255, 255})
	p.fill(circle(s/2, s/2, r*0.945), tint)
	in := circle(s/2, s/2, r*0.865)
	for y := 0; y < badgeSize; y++ {
		for x := 0; x < badgeSize; x++ {
			if a := p.edge(in.dist(float64(x)+0.5, float64(y)+0.5)); a > 0 {
				p.over(x, y, at((float64(x)+0.5-s/2)/(r*0.865), (float64(y)+0.5-s/2)/(r*0.865)), a)
			}
		}
	}
	return p.img
}

// photoBadge shows a whole photo, cropped to its middle, inside a badge.
func photoBadge(src image.Image, box [4]float64) *image.NRGBA {
	b := src.Bounds()
	x0, y0 := box[0]*float64(b.Dx()), box[1]*float64(b.Dy())
	w, h := (box[2]-box[0])*float64(b.Dx()), (box[3]-box[1])*float64(b.Dy())
	r := math.Min(w, h) / 2
	cx, cy := x0+w/2, y0+h/2
	if h > w {
		// Whoever is in a tall photo is usually above its middle.
		cy = y0 + r + (h-2*r)*0.4
	}
	p := toNRGBA(OnWhite(src))
	return badge(func(u, v float64) color.NRGBA { return sample(p, cx+u*r, cy+v*r) }, badgeTint(AverageColor(p)))
}

// cutBadge shows a cut-out inside a badge, placed so that the photo's edges
// fall on the rim or outside it.
func cutBadge(p *image.NRGBA, e edges) *image.NRGBA {
	w, h := float64(p.Bounds().Dx()), float64(p.Bounds().Dy())
	// The subject should fill the badge, so it is about as large as the
	// shorter side; a side the photo cut may not show inside it.
	r := (0.7*math.Min(w, h) + 0.3*math.Max(w, h)) * 0.54
	if w < h && e.left.len()+e.right.len() > 0 {
		r = math.Min(r, w*0.5)
	}
	if e.left.len() > 0 && e.right.len() > 0 {
		r = math.Min(r, w/2)
	}
	if e.top.len() > 0 && e.bottom.len() > 0 {
		r = math.Min(r, h/2)
	}
	place := func(size, want float64, low, high bool) float64 {
		if low {
			want = math.Max(want, r)
		}
		if high {
			want = math.Min(want, size-r)
		}
		return want
	}
	// A face is in the upper part of whoever has one.
	x0, y0, x1, y1 := solidBox(p)
	cx := place(w, float64(x0+x1)/2, e.left.len() > 0, e.right.len() > 0)
	cy := place(h, math.Min(float64(y0+y1)/2, float64(y0)+r*0.93), e.top.len() > 0, e.bottom.len() > 0)
	tint := badgeTint(AverageColor(p))
	paper := mixColor(tint, color.NRGBA{255, 255, 255, 255}, 0.72)
	return badge(func(u, v float64) color.NRGBA {
		c := sample(p, cx+u*r, cy+v*r)
		a := float64(c.A) / 255
		c.A = 255
		return mixColor(paper, c, a)
	}, tint)
}

// badgeTint is a lively color that goes with a picture and stands out from
// it: across the color circle, a little to the warm side.
func badgeTint(c color.RGBA) color.NRGBA {
	r, g, b := float64(c.R), float64(c.G), float64(c.B)
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	if mx-mn < 18 {
		return hexColor("#ff8a3d")
	}
	switch {
	case mx == r && g >= b: // reds to yellows, most photos of living things
		return hexColor("#2fb5a8")
	case mx == r:
		return hexColor("#4aa3e0")
	case mx == g:
		return hexColor("#ff7a59")
	}
	return hexColor("#ffb52e")
}

// sample reads a picture between its pixels; outside it is see-through.
func sample(p *image.NRGBA, x, y float64) color.NRGBA {
	x, y = x-0.5, y-0.5
	ix, iy := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-float64(ix), y-float64(iy)
	var sum [4]float64
	b := p.Bounds()
	for _, q := range [4]struct {
		x, y int
		k    float64
	}{{ix, iy, (1 - fx) * (1 - fy)}, {ix + 1, iy, fx * (1 - fy)}, {ix, iy + 1, (1 - fx) * fy}, {ix + 1, iy + 1, fx * fy}} {
		// Half a pixel past the edge is still the edge.
		if q.x < -1 || q.y < -1 || q.x > b.Dx() || q.y > b.Dy() {
			continue
		}
		c := p.NRGBAAt(max(0, min(b.Dx()-1, q.x)), max(0, min(b.Dy()-1, q.y)))
		a := float64(c.A) * q.k
		sum[0], sum[1], sum[2], sum[3] = sum[0]+float64(c.R)*a, sum[1]+float64(c.G)*a, sum[2]+float64(c.B)*a, sum[3]+a
	}
	if sum[3] <= 0 {
		return color.NRGBA{}
	}
	return color.NRGBA{uint8(sum[0] / sum[3]), uint8(sum[1] / sum[3]), uint8(sum[2] / sum[3]), uint8(math.Round(sum[3]))}
}
