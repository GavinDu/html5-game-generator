package media

import (
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// What makes a picture fit the screen it is shown on: enough pixels, a shape
// of its own, no empty margin, and for a photo too small for its place a look
// that is sharp at any size. internal/rules says when each is needed.

// Trim cuts a picture's empty margin away and centers what is left on a
// see-through square a little larger, so that the size a game gives it is the
// size it has. A faint glow around it stays.
func Trim(p *image.NRGBA) *image.NRGBA {
	b := p.Bounds()
	x0, y0, x1, y1 := solidBox(p)
	if x1 <= x0 || y1 <= y0 {
		return p
	}
	side := int(math.Round(float64(max(x1-x0, y1-y0)) * 1.06))
	left, top := (x0+x1-side)/2, (y0+y1-side)/2
	out := image.NewNRGBA(image.Rect(0, 0, side, side))
	for y := max(0, -top); y < side && y+top < b.Dy(); y++ {
		for x := max(0, -left); x < side && x+left < b.Dx(); x++ {
			copy(out.Pix[y*out.Stride+x*4:][:4], p.Pix[(y+top)*p.Stride+(x+left)*4:][:4])
		}
	}
	return out
}

// Square puts a picture in the middle of a see-through square.
func Square(p *image.NRGBA) *image.NRGBA {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	if w == h {
		return p
	}
	side := max(w, h)
	return grown(p, (side-w)/2, (side-h)/2, side-w-(side-w)/2, side-h-(side-h)/2)
}

// Shrink scales a picture down to a long edge.
func Shrink(p *image.NRGBA, edge int) *image.NRGBA { return shrink(p, edge) }

// Enlarge scales a cut-out up to a long edge. Its outline comes out as sharp
// as if it had been cut at that size; what is inside stays as soft as it is
// (Painted helps with that).
func Enlarge(p *image.NRGBA, edge int) *image.NRGBA {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	k := float64(edge) / float64(max(w, h))
	if k <= 1 {
		return p
	}
	out := image.NewNRGBA(image.Rect(0, 0, int(math.Round(float64(w)*k)), int(math.Round(float64(h)*k))))
	steep := math.Max(1, k*0.8)
	ow, oh := out.Bounds().Dx(), out.Bounds().Dy()
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			c := sample(p, (float64(x)+0.5)/k, (float64(y)+0.5)/k)
			if c.A > 0 && c.A < 255 {
				c.A = uint8(255 * clampF((float64(c.A)/255-0.5)*steep+0.5, 0, 1))
			}
			out.SetNRGBA(x, y, c)
		}
	}
	return out
}

// Painted shows a picture as brush strokes of radius r: every pixel takes the
// color of the calmest of the four patches around it, so shades run together
// and the edges between them become clear lines (the filter is Kuwahara's). It
// is how a photo with too few pixels for its place looks meant, and sharp.
func Painted(p *image.NRGBA, r int) *image.NRGBA {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	if r < 1 || w < 2*r+1 || h < 2*r+1 {
		return p
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	// Sums over any rectangle from its corners: how many pixels, their colors
	// and the square of their light. One band of the picture at a time, so a
	// whole screen takes a few megabytes and not a hundred.
	const n, band = 5, 96
	paint := func(top int, sums []int64) {
		low := min(h, top+band)
		from, to := max(0, top-r), min(h, low+r)
		clear(sums[:(w+1)*n])
		for y := from; y < to; y++ {
			var row [n]int64
			at := (y - from + 1) * (w + 1) * n
			clear(sums[at : at+n])
			for x := 0; x < w; x++ {
				i := y*p.Stride + x*4
				if p.Pix[i+3] >= solid {
					cr, cg, cb := int64(p.Pix[i]), int64(p.Pix[i+1]), int64(p.Pix[i+2])
					l := (77*cr + 151*cg + 28*cb) >> 8
					row[0]++
					row[1] += cr
					row[2] += cg
					row[3] += cb
					row[4] += l * l
				}
				at += n
				up := at - (w+1)*n
				for k := range row {
					sums[at+k] = sums[up+k] + row[k]
				}
			}
		}
		corner := func(x, y int) []int64 { return sums[((y-from)*(w+1)+x)*n:][:n:n] }
		for y := top; y < low; y++ {
			for x := 0; x < w; x++ {
				i := y*p.Stride + x*4
				if p.Pix[i+3] == 0 {
					continue
				}
				best := math.MaxFloat64
				var c color.NRGBA
				for q := 0; q < 4; q++ {
					x0, y0 := x-r*(q&1), y-r*(q>>1)
					x1, y1 := min(w, x0+r+1), min(h, y0+r+1)
					x0, y0 = max(0, x0), max(0, y0)
					a, b, d, e := corner(x1, y1), corner(x0, y1), corner(x1, y0), corner(x0, y0)
					m := float64(a[0] - b[0] - d[0] + e[0])
					if m == 0 {
						continue
					}
					m = 1 / m
					cr, cg, cb := float64(a[1]-b[1]-d[1]+e[1])*m, float64(a[2]-b[2]-d[2]+e[2])*m, float64(a[3]-b[3]-d[3]+e[3])*m
					l := 0.301*cr + 0.59*cg + 0.109*cb
					if v := float64(a[4]-b[4]-d[4]+e[4])*m - l*l; v < best {
						best, c = v, color.NRGBA{uint8(cr + 0.5), uint8(cg + 0.5), uint8(cb + 0.5), 255}
					}
				}
				if best == math.MaxFloat64 {
					c = p.NRGBAAt(x, y)
				}
				c.A = p.Pix[i+3]
				o := out.Pix[y*out.Stride+x*4:][:4:4]
				o[0], o[1], o[2], o[3] = c.R, c.G, c.B, c.A
			}
		}
	}
	// Bands don't need each other, so every processor takes the next one.
	var next atomic.Int64
	var wait sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), (h+band-1)/band) {
		wait.Go(func() {
			sums := make([]int64, (w+1)*(band+2*r+2)*n)
			for top := int(next.Add(band)) - band; top < h; top = int(next.Add(band)) - band {
				paint(top, sums)
			}
		})
	}
	wait.Wait()
	return out
}

// PaintedSprite is a small cut-out enlarged and painted.
func PaintedSprite(p *image.NRGBA, edge int) *image.NRGBA {
	k := float64(edge) / float64(max(p.Bounds().Dx(), p.Bounds().Dy()))
	big := Enlarge(p, edge)
	return Painted(big, min(9, max(2, int(math.Round(k*1.5)))))
}

// Squares makes a picture of squares of side blk again, each the middle color
// of what it covers.
func Squares(p *image.NRGBA, blk int) *image.NRGBA {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	if blk < 2 {
		return p
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y += blk {
		for x := 0; x < w; x += blk {
			c := p.NRGBAAt(min(w-1, x+blk/2), min(h-1, y+blk/2))
			if c.A < 128 {
				continue
			}
			c.A = 255
			for v := y; v < min(h, y+blk); v++ {
				for u := x; u < min(w, x+blk); u++ {
					out.SetNRGBA(u, v, c)
				}
			}
		}
	}
	return out
}

// prizeShare is how much of its halo a prize fills.
const prizeShare = 0.74

// Prize puts a thing on a golden halo: the same thing, plainly worth more. A
// game shows it larger than its plain ones, and without a halo that looks like
// a mistake.
func Prize(p *image.NRGBA, style string) *image.NRGBA {
	s := float64(max(p.Bounds().Dx(), p.Bounds().Dy()))
	mid := s / 2
	out := newPainter(s, s, 1)
	rays := func(from, to float64, n int, turn float64) shape {
		var pts []float64
		for i := 0; i < 2*n; i++ {
			r := to
			if i%2 == 1 {
				r = from
			}
			a := math.Pi*float64(i)/float64(n) + turn
			pts = append(pts, mid+r*math.Sin(a), mid-r*math.Cos(a))
		}
		return polygon(pts...)
	}
	switch style {
	case "neon":
		ring := circle(mid, mid, s*0.445)
		out.fill(ring, alpha(hexColor("#ffd34f"), 0.16))
		out.stroke(ring, s*0.05, alpha(hexColor("#ffb52e"), 0.5))
		out.stroke(ring, s*0.02, hexColor("#ffe9a0"))
	default:
		out.fill(rays(s*0.4, s*0.485, 12, 0), hexColor("#ffc62e"))
		out.fill(circle(mid, mid, s*0.41), hexColor("#ffe27a"))
		out.fill(circle(mid, mid, s*0.355), hexColor("#fff6cf"))
	}
	small := shrink(p, int(s*prizeShare))
	w, h := small.Bounds().Dx(), small.Bounds().Dy()
	x0, y0 := int(mid)-w/2, int(mid)-h/2
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if c := small.NRGBAAt(x, y); c.A > 0 {
				a := float64(c.A) / 255
				c.A = 255
				out.over(x0+x, y0+y, c, a)
			}
		}
	}
	return out.img
}

// Badge puts a picture that ends in a straight cut inside a round badge.
func Badge(p *image.NRGBA) *image.NRGBA {
	if e := cutsOf(p); e.any() {
		return shrink(cutBadge(p, e), SpriteMaxEdge)
	}
	return p
}

// ScreenDensity is how many of the screen's pixels one of a game's own covers
// where that is most: 2.65 to 2.77 on the iPhones, 2.84 on the largest iPad.
const ScreenDensity = 2.84

// roomToGrow is how much larger than planned a game may still show a picture
// when it evens out sizes.
const roomToGrow = 1.3

// ForScreen gives a cut-out the pixels it needs to be shown at size (in the
// game's own pixels) without its empty margin. One that has far too few is
// painted: enlarged, a small photo is only blurred.
func ForScreen(p *image.NRGBA, size float64) *image.NRGBA {
	p = Trim(p)
	have := p.Bounds().Dx()
	need := min(CutoutMaxEdge, int(math.Ceil(size*ScreenDensity)))
	if need < 1 || have*100 >= need*95 {
		return p
	}
	edge := min(CutoutMaxEdge, int(math.Ceil(float64(need)*roomToGrow)))
	if need*100 < have*140 {
		return Enlarge(p, edge)
	}
	return PaintedSprite(p, edge)
}

// PNG encodes a picture.
func PNG(p image.Image) []byte { return encode(p) }
