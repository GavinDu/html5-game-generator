package media

import (
	"hash/fnv"
	"image/color"
	"math"
)

// Characters for things a creator named that nobody has drawn: "my friend
// Zog", "the wobbles". They share the ready-made art's ink outline and
// friendly face, and the name picks the shape and the color, so the same
// word always looks the same.

const (
	characterSize = 240.0
	inkWidth      = 8.0
	// characterScale draws them at the size of every other sprite.
	characterScale = SpriteMaxEdge / characterSize
)

var ink = hexColor("#2b2140")

// CharacterPNG draws something with this name in a role: a hero with ears,
// a treasure, or a grumpy hazard.
func CharacterPNG(name, role string) []byte {
	h := fnv.New32a()
	h.Write([]byte(name))
	sum := h.Sum32()
	p := newPainter(characterSize, characterSize, characterScale)
	switch role {
	case "goodie":
		drawTreasure(p, sum)
	case "hazard":
		drawGrump(p, sum)
	default:
		drawFriend(p, sum)
	}
	return p.png()
}

// inked fills a shape and outlines it.
func (p *painter) inked(s shape, c color.NRGBA) {
	p.fill(s, c)
	p.stroke(s, inkWidth, ink)
}

func (p *painter) eyes(x1, x2, y, r float64) {
	for _, x := range []float64{x1, x2} {
		p.fill(circle(x, y, r), ink)
		p.fill(circle(x+r*0.35, y-r*0.35, r*0.36), color.NRGBA{255, 255, 255, 255})
	}
}

// line draws a round-ended stroke through points given as x, y pairs.
func (p *painter) line(w float64, c color.NRGBA, pts ...float64) {
	s := shape{x0: math.Inf(1), y0: math.Inf(1), x1: math.Inf(-1), y1: math.Inf(-1)}
	for i := 0; i < len(pts); i += 2 {
		s.x0, s.x1 = math.Min(s.x0, pts[i]), math.Max(s.x1, pts[i])
		s.y0, s.y1 = math.Min(s.y0, pts[i+1]), math.Max(s.y1, pts[i+1])
	}
	s.dist = func(x, y float64) float64 {
		best := math.Inf(1)
		for i := 0; i+3 < len(pts); i += 2 {
			ex, ey, wx, wy := pts[i+2]-pts[i], pts[i+3]-pts[i+1], x-pts[i], y-pts[i+1]
			t := clampF((wx*ex+wy*ey)/(ex*ex+ey*ey), 0, 1)
			best = math.Min(best, math.Hypot(wx-ex*t, wy-ey*t))
		}
		return best - w/2
	}
	p.cover(s, w/2, c, p.edge, nil)
}

// arc draws a smile (bend > 0) or a frown.
func (p *painter) arc(x, y, half, bend float64) {
	var pts []float64
	for i := -6.0; i <= 6; i++ {
		t := i / 6
		pts = append(pts, x+half*t, y+bend*(1-t*t))
	}
	p.line(6, ink, pts...)
}

func (p *painter) cheeks(x1, x2, y float64) {
	for _, x := range []float64{x1, x2} {
		p.fill(circle(x, y, 12), alpha(hexColor("#ff8fa3"), 0.65))
	}
}

func hueOf(sum uint32) float64 { return float64(sum%360) / 360 }

func drawFriend(p *painter, sum uint32) {
	hue := hueOf(sum)
	body, dark, light := hsv(hue, 0.5, 0.97), hsv(hue, 0.6, 0.8), hsv(hue, 0.16, 1)
	switch (sum / 360) % 4 {
	case 0: // round ears
		for _, x := range []float64{58, 182} {
			p.inked(circle(x, 62, 28), body)
			p.fill(circle(x, 64, 12), light)
		}
	case 1: // pointed ears
		p.inked(polygon(44, 108, 40, 28, 104, 66), body)
		p.inked(polygon(196, 108, 200, 28, 136, 66), body)
	case 2: // feelers
		p.line(inkWidth, ink, 92, 60, 74, 24)
		p.line(inkWidth, ink, 148, 60, 166, 24)
		p.inked(circle(74, 22, 13), dark)
		p.inked(circle(166, 22, 13), dark)
	default: // a tuft
		p.inked(polygon(88, 64, 80, 22, 108, 40, 120, 12, 132, 40, 160, 22, 152, 64), dark)
	}
	p.inked(ellipse(120, 134, 88, 84), body)
	p.fill(ellipse(120, 178, 50, 30), light)
	p.eyes(86, 154, 122, 11)
	p.arc(120, 148, 16, 12)
	p.cheeks(60, 180, 150)
}

func drawTreasure(p *painter, sum uint32) {
	hue := hueOf(sum)
	body, dark, light := hsv(hue, 0.52, 1), hsv(hue, 0.6, 0.82), hsv(hue, 0.18, 1)
	switch (sum / 360) % 3 {
	case 0: // a wrapped present
		p.inked(polygon(40, 92, 200, 92, 200, 214, 40, 214), body)
		p.inked(polygon(28, 66, 212, 66, 212, 104, 28, 104), light)
		p.inked(polygon(104, 66, 136, 66, 136, 214, 104, 214), dark)
		p.inked(ellipse(88, 46, 32, 20), dark)
		p.inked(ellipse(152, 46, 32, 20), dark)
		p.inked(circle(120, 54, 13), dark)
		return
	case 1: // a shiny ball
		p.inked(circle(120, 120, 92), body)
		p.fill(ellipse(84, 78, 24, 15), alpha(color.NRGBA{255, 255, 255, 255}, 0.7))
	default: // a drop
		p.inked(union(circle(120, 146, 72), polygon(120, 18, 60, 108, 72, 150, 168, 150, 180, 108)), body)
		p.fill(ellipse(88, 146, 12, 22), alpha(color.NRGBA{255, 255, 255, 255}, 0.6))
	}
	p.eyes(94, 146, 130, 9)
	p.arc(120, 146, 11, 10)
	p.cheeks(74, 166, 150)
}

func drawGrump(p *painter, sum uint32) {
	body := hsv(0.6+0.55*hueOf(sum), 0.5, 0.82) // blue through violet to red
	var pts []float64
	spikes := 9 + (sum/360)%4
	for i := uint32(0); i < 2*spikes; i++ {
		r := 104.0
		if i%2 == 1 {
			r = 78
		}
		a := math.Pi * float64(i) / float64(spikes)
		pts = append(pts, 120+r*math.Sin(a), 122-r*math.Cos(a))
	}
	p.inked(polygon(pts...), body)
	p.eyes(90, 150, 118, 11)
	p.line(7, ink, 72, 88, 104, 102)
	p.line(7, ink, 168, 88, 136, 102)
	p.arc(120, 158, 18, -11)
}

// BonusPNG draws a surprise: the golden star, or the heart that gives a
// life back.
func BonusPNG(kind string) []byte {
	p := newPainter(characterSize, characterSize, characterScale)
	if kind == "heart" {
		s := union(circle(82, 92, 48), circle(158, 92, 48), polygon(44, 118, 82, 60, 158, 60, 196, 118, 120, 202))
		p.glow(s, 34, hexColor("#ffd0dc"))
		p.inked(s, hexColor("#ff4f74"))
		p.fill(ellipse(74, 80, 15, 11), alpha(color.NRGBA{255, 255, 255, 255}, 0.8))
		p.fill(polygon(110, 86, 130, 86, 130, 154, 110, 154), color.NRGBA{255, 255, 255, 255})
		p.fill(polygon(86, 110, 154, 110, 154, 130, 86, 130), color.NRGBA{255, 255, 255, 255})
		return p.png()
	}
	var pts []float64
	for i := 0.0; i < 10; i++ {
		r := 88.0
		if int(i)%2 == 1 {
			r = 46
		}
		a := math.Pi * i / 5
		pts = append(pts, 120+r*math.Sin(a), 124-r*math.Cos(a))
	}
	s := polygon(pts...)
	p.glow(s, 34, hexColor("#fff0a0"))
	p.inked(s, hexColor("#ffc21f"))
	p.eyes(102, 138, 118, 8)
	p.arc(120, 134, 11, 9)
	p.fill(ellipse(96, 92, 7, 14), alpha(color.NRGBA{255, 255, 255, 255}, 0.7))
	return p.png()
}
