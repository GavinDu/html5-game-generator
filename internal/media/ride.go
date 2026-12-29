package media

import (
	"image"
	"image/draw"
	"math"
)

// A pet or a thing that a photo cuts off below sits in something drawn, so
// the cut is out of sight: a basket on grass, a boat at sea, a car in town.

// ride draws what a subject sits in. back is painted behind the photo and
// front over its lower edge. x is the middle, y the top of the rim and w how
// wide the opening is.
type ride struct {
	wide  float64 // the whole ride, compared with the opening
	tall  float64 // from the rim down, compared with the opening
	low   bool    // stays low under something wide
	back  func(p *painter, x, y, w, line float64)
	front func(p *painter, x, y, w, line float64)
}

// rideFor picks a ride for the place a game plays in. Something with wheels,
// and a building, comes in a cloud instead: nobody puts a car in a basket.
func rideFor(f Finish) ride {
	if hasWord(f.Name, "car", "motorcycle", "motorbike", "bike", "bicycle", "truck", "bus", "train", "tractor", "van", "taxi", "jeep",
		"scooter", "airplane", "plane", "helicopter", "rocket", "ship", "boat", "sailboat", "submarine", "canoe", "kayak",
		"house", "building", "castle", "tower", "lighthouse", "windmill", "bridge", "tree") {
		return cloudRide
	}
	switch f.Scene {
	case "ocean", "beach":
		return boatRide
	case "city":
		return carRide
	case "space", "sky", "snow":
		return cloudRide
	}
	return basketRide
}

// carry seats a cut-out in the ride.
func (r ride) carry(p *image.NRGBA, cut span) *image.NRGBA {
	w, h := float64(p.Bounds().Dx()), float64(p.Bounds().Dy())
	line := math.Max(2.5, math.Max(w, h)/80)
	open := math.Max(float64(cut.len())*1.06, w*0.45)
	if r.low {
		// It spreads under a wide thing and hides little of it.
		r.tall = math.Min(r.tall, h*0.45/open)
	}
	mid := float64(cut.from+cut.to) / 2
	// A wide thing needs no deep basket.
	tall := math.Min(open*r.tall, h*0.62)
	over := math.Min(tall*0.32, h*0.16) // how far the rim covers the photo
	side := math.Max(0, math.Max(open*r.wide/2-mid, mid+open*r.wide/2-w)) + 3*line
	c := newPainter(w+2*side, h-over+tall*1.25+4*line, 1)
	x, y := mid+side, h-over
	r.back(c, x, y, open, line)
	draw.Draw(c.img, image.Rect(int(side), 0, int(side)+int(w), int(h)), p, image.Point{}, draw.Over)
	// The photo's own lower corners stay behind the ride's front.
	r.front(c, x, y, open, line)
	return trimmed(rimmed(c.img))
}

var basketRide = ride{
	wide: 1.3, tall: 0.5,
	back: func(p *painter, x, y, w, line float64) {
		p.outlined(ellipse(x, y, w*0.6, w*0.09), hexColor("#8a5a33"), line)
	},
	front: func(p *painter, x, y, w, line float64) {
		h := w * 0.5
		body := union(polygon(x-w*0.6, y, x+w*0.6, y, x+w*0.47, y+h, x-w*0.47, y+h), ellipse(x, y+h, w*0.47, w*0.1))
		p.fill(body, hexColor("#d79a55"))
		// Woven: rows of short strokes, every other row shifted.
		rows := 4
		for r := 0; r < rows; r++ {
			t := (float64(r) + 0.7) / float64(rows)
			half := w * (0.6 - 0.13*t)
			for i := 0; i < 6; i++ {
				shift := 0.0
				if r%2 == 1 {
					shift = 0.5
				}
				a := x - half + 2*half*(float64(i)+shift+0.12)/6
				b := math.Min(a+2*half*0.76/6, x+half-line)
				if a < b {
					p.line(w*0.045, hexColor("#b87838"), a, y+h*t, b, y+h*t)
				}
			}
		}
		p.stroke(body, line, ink)
		rim := union(polygon(x-w*0.62, y-w*0.02, x+w*0.62, y-w*0.02, x+w*0.62, y+w*0.08, x-w*0.62, y+w*0.08),
			union(circle(x-w*0.62, y+w*0.03, w*0.05), circle(x+w*0.62, y+w*0.03, w*0.05)))
		p.outlined(rim, hexColor("#efbd7c"), line)
	},
}

var boatRide = ride{
	wide: 1.75, tall: 0.46,
	back: func(p *painter, x, y, w, line float64) {
		p.outlined(ellipse(x, y+w*0.02, w*0.7, w*0.07), hexColor("#7b4a3a"), line)
	},
	front: func(p *painter, x, y, w, line float64) {
		h := w * 0.42
		hull := union(polygon(x-w*0.84, y-w*0.06, x-w*0.6, y+w*0.03, x+w*0.6, y+w*0.03, x+w*0.84, y-w*0.06, x+w*0.54, y+h, x-w*0.54, y+h),
			ellipse(x, y+h, w*0.54, w*0.11))
		p.outlined(hull, hexColor("#e4573d"), line)
		p.fill(polygon(x-w*0.735, y+w*0.1, x+w*0.735, y+w*0.1, x+w*0.675, y+w*0.19, x-w*0.675, y+w*0.19), hexColor("#fff6e6"))
		for _, dx := range []float64{-0.3, 0, 0.3} {
			p.outlined(circle(x+dx*w, y+w*0.3, w*0.05), hexColor("#8fd8f2"), line*0.8)
		}
	},
}

var carRide = ride{
	wide: 1.9, tall: 0.5,
	back: func(p *painter, x, y, w, line float64) {
		p.outlined(ellipse(x, y+w*0.02, w*0.62, w*0.08), hexColor("#5b2f52"), line)
	},
	front: func(p *painter, x, y, w, line float64) {
		body := union(polygon(x-w*0.8, y+w*0.02, x+w*0.62, y+w*0.02, x+w*0.9, y+w*0.12, x+w*0.92, y+w*0.36, x-w*0.86, y+w*0.36),
			union(circle(x-w*0.78, y+w*0.12, w*0.1), circle(x+w*0.86, y+w*0.24, w*0.1)))
		p.outlined(body, hexColor("#ffb52e"), line)
		p.fill(polygon(x-w*0.8, y+w*0.24, x+w*0.88, y+w*0.24, x+w*0.88, y+w*0.29, x-w*0.8, y+w*0.29), hexColor("#ff8a2a"))
		p.outlined(circle(x+w*0.84, y+w*0.18, w*0.055), hexColor("#fffbe0"), line*0.8)
		for _, dx := range []float64{-0.5, 0.52} {
			p.outlined(circle(x+dx*w, y+w*0.38, w*0.16), hexColor("#3a3346"), line)
			p.outlined(circle(x+dx*w, y+w*0.38, w*0.07), hexColor("#e9e4f2"), line*0.8)
		}
	},
}

var cloudRide = ride{
	wide: 1.45, tall: 0.36, low: true,
	back: func(p *painter, x, y, w, line float64) {},
	front: func(p *painter, x, y, w, line float64) {
		// Puffs side by side, as many as it takes, a second row below them.
		tall := p.h - 4*line - y
		r := math.Min(w*0.15, tall*0.5)
		n := max(4, int(math.Round(w*1.2/(r*1.35))))
		var s shape
		for i := 0; i <= n; i++ {
			t := float64(i)/float64(n)*2 - 1
			size := r * (0.92 + 0.16*float64(i%2)) * (1 - 0.25*t*t*t*t)
			b := circle(x+t*w*0.6, y+r*(0.75+0.2*t*t), size)
			if i == 0 {
				s = b
			} else {
				s = union(s, b)
			}
			if i > 0 && i < n {
				s = union(s, circle(x+t*w*0.52, y+r*1.35, size*0.85))
			}
		}
		p.outlined(s, hexColor("#ffffff"), line)
	},
}
