package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// A small painter for platform art: shapes are signed distance functions
// (negative inside, in logical pixels), so every edge is smooth at any
// scale and an outline or a glow is the same shape read differently.

// shape is a signed distance function with the box it can paint in.
type shape struct {
	dist           func(x, y float64) float64
	x0, y0, x1, y1 float64
}

func circle(cx, cy, r float64) shape { return ellipse(cx, cy, r, r) }

func ellipse(cx, cy, rx, ry float64) shape {
	return shape{func(x, y float64) float64 {
		dx, dy := (x-cx)/rx, (y-cy)/ry
		k := math.Sqrt(dx*dx + dy*dy)
		if rx == ry {
			return (k - 1) * rx
		}
		// First-order distance: exact on the edge, which is all a stroke needs.
		gx, gy := dx/rx, dy/ry
		g := math.Sqrt(gx*gx + gy*gy)
		if g == 0 {
			return -math.Min(rx, ry)
		}
		return k * (k - 1) / g
	}, cx - rx, cy - ry, cx + rx, cy + ry}
}

// polygon is a closed shape through points given as x, y pairs.
func polygon(pts ...float64) shape {
	s := shape{x0: math.Inf(1), y0: math.Inf(1), x1: math.Inf(-1), y1: math.Inf(-1)}
	n := len(pts) / 2
	for i := 0; i < n; i++ {
		s.x0, s.x1 = math.Min(s.x0, pts[2*i]), math.Max(s.x1, pts[2*i])
		s.y0, s.y1 = math.Min(s.y0, pts[2*i+1]), math.Max(s.y1, pts[2*i+1])
	}
	// A scene asks for a distance a million times: each side is worked out
	// once, and one root is taken at the end.
	type side struct{ ax, ay, by, ex, ey, inv, lean float64 }
	sides := make([]side, n)
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		e := side{ax: pts[2*i], ay: pts[2*i+1], by: pts[2*j+1]}
		e.ex, e.ey = pts[2*j]-e.ax, e.by-e.ay
		if l := e.ex*e.ex + e.ey*e.ey; l > 0 {
			e.inv = 1 / l
		}
		if e.ey != 0 {
			e.lean = e.ex / e.ey
		}
		sides[i] = e
	}
	s.dist = func(x, y float64) float64 {
		best, inside := math.MaxFloat64, false
		for i := range sides {
			e := &sides[i]
			wx, wy := x-e.ax, y-e.ay
			t := (wx*e.ex + wy*e.ey) * e.inv
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
			dx, dy := wx-e.ex*t, wy-e.ey*t
			if d := dx*dx + dy*dy; d < best {
				best = d
			}
			if (e.ay > y) != (e.by > y) && wx < e.lean*wy {
				inside = !inside
			}
		}
		if inside {
			return -math.Sqrt(best)
		}
		return math.Sqrt(best)
	}
	return s
}

// ground is everything below the line y = f(x).
func ground(f func(x float64) float64, w, h float64) shape {
	// The line is read once per half pixel: a scene asks for it a million
	// times.
	const step = 0.5
	top := math.Inf(1)
	line, slant := make([]float64, int(w/step)+2), make([]float64, int(w/step)+2)
	for i := range line {
		x := float64(i) * step
		slope := f(x+0.5) - f(x-0.5)
		line[i], slant[i] = f(x), 1/math.Sqrt(1+slope*slope)
		top = math.Min(top, line[i])
	}
	return shape{func(x, y float64) float64 {
		i := clampF(x/step, 0, float64(len(line)-2))
		k := int(i)
		return (line[k] + (line[k+1]-line[k])*(i-float64(k)) - y) * slant[k]
	}, 0, top, w, h}
}

// union joins shapes into one silhouette, so an outline runs around them
// all instead of between them.
func union(ss ...shape) shape {
	out := ss[0]
	for _, s := range ss[1:] {
		out.x0, out.y0 = math.Min(out.x0, s.x0), math.Min(out.y0, s.y0)
		out.x1, out.y1 = math.Max(out.x1, s.x1), math.Max(out.y1, s.y1)
	}
	out.dist = func(x, y float64) float64 {
		d := math.Inf(1)
		for _, s := range ss {
			d = math.Min(d, s.dist(x, y))
		}
		return d
	}
	return out
}

// painter draws shapes on a canvas of w by h logical pixels at a scale.
type painter struct {
	img   *image.NRGBA
	w, h  float64
	scale float64
	hard  bool // no smoothing: whole pixels, for the pixel look
}

func newPainter(w, h, scale float64) *painter {
	return &painter{img: image.NewNRGBA(image.Rect(0, 0, int(math.Round(w*scale)), int(math.Round(h*scale)))), w: w, h: h, scale: scale}
}

// cover paints c over s, grown outward by grow, wherever amount says.
func (p *painter) cover(s shape, grow float64, c color.NRGBA, amount func(d float64) float64) {
	b := p.img.Bounds()
	x0, y0 := max(0, int((s.x0-grow)*p.scale)-1), max(0, int((s.y0-grow)*p.scale)-1)
	x1, y1 := min(b.Dx(), int((s.x1+grow)*p.scale)+2), min(b.Dy(), int((s.y1+grow)*p.scale)+2)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			a := amount(s.dist((float64(x)+0.5)/p.scale, (float64(y)+0.5)/p.scale))
			if a > 0 {
				p.over(x, y, c, a)
			}
		}
	}
}

// edge turns a distance into coverage: one device pixel of smoothing.
func (p *painter) edge(d float64) float64 {
	if p.hard {
		if d <= 0 {
			return 1
		}
		return 0
	}
	return clampF(0.5-d*p.scale, 0, 1)
}

func (p *painter) fill(s shape, c color.NRGBA) { p.cover(s, 0, c, p.edge) }

// stroke draws a line of width w centred on the shape's edge.
func (p *painter) stroke(s shape, w float64, c color.NRGBA) {
	p.cover(s, w/2, c, func(d float64) float64 { return p.edge(math.Abs(d) - w/2) })
}

// glow fades out from the shape's edge over r, inside and outside.
func (p *painter) glow(s shape, r float64, c color.NRGBA) {
	p.cover(s, r, c, func(d float64) float64 {
		t := clampF(1-math.Max(0, d)/r, 0, 1)
		return t * t
	})
}

// over blends one pixel (source over destination, straight alpha).
func (p *painter) over(x, y int, c color.NRGBA, a float64) {
	i := p.img.PixOffset(x, y)
	d := p.img.Pix[i : i+4 : i+4]
	if a >= 1 && c.A == 255 {
		d[0], d[1], d[2], d[3] = c.R, c.G, c.B, 255
		return
	}
	sa := a * float64(c.A) / 255
	da := float64(d[3]) / 255
	oa := sa + da*(1-sa)
	if oa <= 0 {
		return
	}
	mix := func(s, t uint8) uint8 {
		return uint8((float64(s)*sa+float64(t)*da*(1-sa))/oa + 0.5)
	}
	d[0], d[1], d[2], d[3] = mix(c.R, d[0]), mix(c.G, d[1]), mix(c.B, d[2]), uint8(oa*255+0.5)
}

// sky fills the canvas from the first color at the top to the last.
func (p *painter) sky(stops ...color.NRGBA) {
	b := p.img.Bounds()
	for y := 0; y < b.Dy(); y++ {
		t := float64(y) / float64(b.Dy()-1) * float64(len(stops)-1)
		i := min(int(t), len(stops)-2)
		c := mixColor(stops[i], stops[i+1], t-float64(i))
		for x := 0; x < b.Dx(); x++ {
			p.img.SetNRGBA(x, y, c)
		}
	}
}

func (p *painter) png() []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, p.img)
	return buf.Bytes()
}

// hexColor reads "#rrggbb"; it is only given constants from this package.
func hexColor(s string) color.NRGBA {
	var v [3]uint8
	for i := range v {
		for _, r := range s[1+2*i : 3+2*i] {
			v[i] <<= 4
			switch {
			case r >= 'a':
				v[i] |= uint8(r-'a') + 10
			default:
				v[i] |= uint8(r - '0')
			}
		}
	}
	return color.NRGBA{v[0], v[1], v[2], 255}
}

func alpha(c color.NRGBA, a float64) color.NRGBA {
	c.A = uint8(math.Round(255 * a))
	return c
}

func mixColor(a, b color.NRGBA, t float64) color.NRGBA {
	m := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return color.NRGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), m(a.A, b.A)}
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
