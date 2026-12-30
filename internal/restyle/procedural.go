package restyle

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
)

// Procedural restyles a sprite with fixed image operations, no model. It
// keeps the outline by construction (it only recolours pixels inside the
// silhouette, plus a sticker's border) and keeps meaning by keeping the
// creator's dark strokes as strokes.
type Procedural struct{}

func (Procedural) Name() string { return "procedural" }

func (Procedural) Restyle(_ context.Context, in Input) (*image.NRGBA, int, error) {
	if in.known == nil {
		in.known = study(toNRGBA(in.Sprite))
	}
	src, known := in.known.img, in.known
	if in.Photo {
		if out, pad, ok := photoLook(src, in); ok {
			return out, pad, nil
		}
	}
	switch in.Style {
	case "", "drawn":
		return src, 0, nil
	case "sticker":
		pad := stickerBorder(src.Bounds())
		return sticker(known, pad), pad, nil
	case "pixel":
		return pixelate(known, in.block(src.Bounds())), 0, nil
	case "neon":
		return neon(known), 0, nil
	case "cozy":
		return cozy(known), 0, nil
	}
	return nil, 0, fmt.Errorf("restyle: unknown style %q", in.Style)
}

// stickerBorder is the die-cut white border's width: thin on small sprites.
func stickerBorder(b image.Rectangle) int { return max(3, max(b.Dx(), b.Dy())/48) }

// block is the size of one big pixel: about 56 across a drawing and 75 across
// a photo, whose shapes need more, unless the input says.
func (in Input) block(b image.Rectangle) int {
	long := max(b.Dx(), b.Dy())
	if in.Across > 0 {
		return max(2, int(math.Round(float64(long)/in.Across)))
	}
	blk := max(2, long/56)
	if in.Photo {
		blk = max(2, blk*3/4)
	}
	return blk
}

// simplified is a sprite reduced to a few flat colour regions plus its
// structural lines: the shared first step of every procedural style.
type simplified struct {
	w, h    int
	mask    []bool        // opaque silhouette
	region  []int         // palette index per pixel (-1 outside)
	palette []color.NRGBA // a few colours, darkest first
	lines   []bool        // structural edges inside the silhouette
}

// simplify smooths away crayon texture and paper grain, clusters the
// sprite's colours into k flat tones (deterministic k-means) and finds the
// lines that carry its shape: strokes and boundaries between parts.
func simplify(st *studied, k int) simplified {
	src := st.img
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	sm := simplified{w: w, h: h, mask: st.solid, region: make([]int, w*h)}
	r := blurRadius(b)
	ch := [3][]float64{make([]float64, w*h), make([]float64, w*h), make([]float64, w*h)}
	wt := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			if c.A < alphaOpaque {
				continue
			}
			i := y*w + x
			ch[0][i], ch[1][i], ch[2][i], wt[i] = float64(c.R), float64(c.G), float64(c.B), 1
		}
	}
	// Blur only within the silhouette: weight by opacity, then normalise.
	wb := boxBlur(wt, w, h, r)
	for c := range ch {
		ch[c] = boxBlur(ch[c], w, h, r)
	}
	var pts [][3]float64
	var idx []int
	for i, in := range sm.mask {
		sm.region[i] = -1
		if !in {
			continue
		}
		if wb[i] == 0 {
			sm.region[i] = 0 // a filled gap far from any paint: darkest tone, set below
			continue
		}
		pts = append(pts, [3]float64{ch[0][i] / wb[i], ch[1][i] / wb[i], ch[2][i] / wb[i]})
		idx = append(idx, i)
	}
	if len(pts) == 0 {
		return sm
	}
	// Seed the centres by farthest-point picking on a sample: start at the
	// darkest pixel, then keep adding the colour farthest from every centre
	// so far. Each distinct part (orange shirt, blue jeans, skin, the whites
	// of the eyes) gets a tone of its own, and nothing is random.
	dist := func(p, q [3]float64) float64 {
		return (p[0]-q[0])*(p[0]-q[0]) + (p[1]-q[1])*(p[1]-q[1]) + (p[2]-q[2])*(p[2]-q[2])
	}
	lum := func(p [3]float64) float64 { return 0.299*p[0] + 0.587*p[1] + 0.114*p[2] }
	stride := max(1, len(pts)/4000)
	var sample [][3]float64
	for i := 0; i < len(pts); i += stride {
		sample = append(sample, pts[i])
	}
	k = min(k, len(sample))
	first := 0
	for i, p := range sample {
		if lum(p) < lum(sample[first]) {
			first = i
		}
	}
	centres := [][3]float64{sample[first]}
	near := make([]float64, len(sample))
	for i, p := range sample {
		near[i] = dist(p, centres[0])
	}
	for len(centres) < k {
		far := 0
		for i := range sample {
			if near[i] > near[far] {
				far = i
			}
		}
		if near[far] < 20*20 {
			break // the rest are shades of tones already picked
		}
		centres = append(centres, sample[far])
		for i, p := range sample {
			near[i] = math.Min(near[i], dist(p, sample[far]))
		}
	}
	k = len(centres)
	nearest := func(p [3]float64) int {
		best, bestD := 0, math.MaxFloat64
		for c, q := range centres {
			d := (p[0]-q[0])*(p[0]-q[0]) + (p[1]-q[1])*(p[1]-q[1]) + (p[2]-q[2])*(p[2]-q[2])
			if d < bestD {
				best, bestD = c, d
			}
		}
		return best
	}
	// The sample settles the tones; then every pixel takes its nearest.
	for iter := 0; iter < 8; iter++ {
		var sum = make([][4]float64, k)
		for _, p := range sample {
			best := nearest(p)
			sum[best][0] += p[0]
			sum[best][1] += p[1]
			sum[best][2] += p[2]
			sum[best][3]++
		}
		for c := range centres {
			if sum[c][3] > 0 {
				centres[c] = [3]float64{sum[c][0] / sum[c][3], sum[c][1] / sum[c][3], sum[c][2] / sum[c][3]}
			}
		}
	}
	for c := range centres {
		sm.palette = append(sm.palette, color.NRGBA{uint8(centres[c][0]), uint8(centres[c][1]), uint8(centres[c][2]), 255})
	}
	for n, i := range idx {
		sm.region[i] = nearest(pts[n])
	}
	// Lines are the structural edges, kept on their darker side only so a
	// stroke is drawn as thin as the creator drew it, not as a band.
	sm.lines = append([]bool(nil), st.lines()...)
	l := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			l[y*w+x] = luma(src.NRGBAAt(b.Min.X+x, b.Min.Y+y))
		}
	}
	fine, local := boxBlur(l, w, h, 1), boxBlur(l, w, h, 3)
	for i := range sm.lines {
		sm.lines[i] = sm.lines[i] && sm.mask[i] && fine[i] <= local[i]
	}
	return sm
}

// sticker flattens the drawing to a few bright tones, draws its strokes
// and part boundaries as bold darker lines and adds a white die-cut border
// around the silhouette.
func sticker(src *studied, pad int) *image.NRGBA {
	sm := simplify(src, 6)
	w, h := sm.w, sm.h
	pw := w + 2*pad
	out := image.NewNRGBA(image.Rect(0, 0, pw, h+2*pad))
	padded := make([]bool, pw*(h+2*pad))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			padded[(y+pad)*pw+x+pad] = sm.mask[y*w+x]
		}
	}
	for i, on := range dilate(padded, pw, h+2*pad, pad) {
		if on {
			out.Pix[i*4], out.Pix[i*4+1], out.Pix[i*4+2], out.Pix[i*4+3] = 255, 255, 255, 255
		}
	}
	bright := make([]color.NRGBA, len(sm.palette))
	dark := make([]color.NRGBA, len(sm.palette))
	for c, p := range sm.palette {
		hh, s, v := toHSV(p)
		bright[c] = fromHSV(hh, math.Min(1, s*1.3+0.1), math.Min(1, v*1.15+0.08))
		dark[c] = fromHSV(hh, math.Min(1, s+0.25), v*0.35)
	}
	for i, rg := range sm.region {
		if rg < 0 {
			continue
		}
		c := bright[rg]
		if sm.lines[i] {
			c = dark[rg]
		}
		out.SetNRGBA(i%w+pad, i/w+pad, c)
	}
	return out
}

// pixelate redraws the sprite in big square pixels in eight of its own
// colours (so a brown bear stays brown). Each block takes its most common
// flat tone; a block a line runs through takes the tone on the line that
// stands out most, so eyes and a smile survive the coarser grid. A block is opaque when a quarter of it was.
func pixelate(src *studied, blk int) *image.NRGBA {
	sm := simplify(src, 8)
	w, h := sm.w, sm.h
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	lum := func(c color.NRGBA) float64 { return 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B) }
	for by := 0; by < h; by += blk {
		for bx := 0; bx < w; bx += blk {
			n, opaque, lined := 0, 0, 0
			count := make([]int, len(sm.palette))
			lineCount := make([]int, len(sm.palette))
			for y := by; y < min(by+blk, h); y++ {
				for x := bx; x < min(bx+blk, w); x++ {
					n++
					i := y*w + x
					rg := sm.region[i]
					if rg < 0 {
						continue
					}
					opaque++
					count[rg]++
					if sm.lines[i] {
						lined++
						lineCount[rg]++
					}
				}
			}
			if opaque*4 < n {
				continue
			}
			tone := 0
			for c := range count {
				if count[c] > count[tone] {
					tone = c
				}
			}
			if lined*3 >= blk {
				// A line runs through: take the tone on the line that
				// stands out most from the block's own, light or dark.
				best, bestD := -1, 0.0
				for c, k := range lineCount {
					if d := math.Abs(lum(sm.palette[c]) - lum(sm.palette[tone])); k > 0 && d > bestD {
						best, bestD = c, d
					}
				}
				if best >= 0 && bestD > 20 {
					tone = best
				}
			}
			hh, s, v := toHSV(sm.palette[tone])
			fill(out, bx, by, blk, w, h, fromHSV(hh, math.Min(1, s*1.2), v))
		}
	}
	return out
}

func fill(img *image.NRGBA, x0, y0, blk, w, h int, c color.NRGBA) {
	for y := y0; y < min(y0+blk, h); y++ {
		for x := x0; x < min(x0+blk, w); x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

// cozy repaints the drawing in warm, chalky pastels: every colour keeps
// its hue and place, grey and black turn to warm brown, the light falls
// softly from the top left, and strokes stay as thin brown lines.
func cozy(st *studied) *image.NRGBA {
	src := st.img
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	mask, lines := st.solid, st.lines()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			if c.A == 0 {
				continue
			}
			p := CozyTone(c)
			if mask[y*w+x] {
				light := 1 + 0.1*(0.5-(float64(x)/float64(w)+float64(y)/float64(h))/2)
				if lines[y*w+x] {
					light *= 0.92
				}
				p = scaleTone(p, light)
			}
			p.A = c.A
			out.SetNRGBA(x, y, p)
		}
	}
	return out
}

// CozyTone is one colour in the cozy look: the same hue, softer and warmer,
// with darks lifted to brown so nothing is harsh.
func CozyTone(c color.NRGBA) color.NRGBA {
	hh, s, v := toHSV(c)
	soft := fromHSV(hh, s*0.8, 0.2+v*0.78)
	cream, brown := color.NRGBA{255, 226, 178, 255}, color.NRGBA{98, 58, 48, 255}
	mix := func(a, b uint8, t float64) uint8 { return uint8(math.Round(float64(a)*(1-t) + float64(b)*t)) }
	warm, dark := 0.16, math.Max(0, 1-v*1.5)
	return color.NRGBA{
		mix(mix(soft.R, cream.R, warm), brown.R, dark), mix(mix(soft.G, cream.G, warm), brown.G, dark),
		mix(mix(soft.B, cream.B, warm), brown.B, dark), c.A,
	}
}

func scaleTone(c color.NRGBA, k float64) color.NRGBA {
	up := func(v uint8) uint8 { return uint8(math.Round(math.Min(255, float64(v)*k))) }
	return color.NRGBA{up(c.R), up(c.G), up(c.B), c.A}
}

// neon turns each flat tone into a dark fill and draws the outline, the
// strokes and the part boundaries as bright tubes in that part's own hue
// (cyan for grey parts), with a soft glow just outside the outline (kept
// below the opaque threshold, so it is light, not shape).
func neon(src *studied) *image.NRGBA {
	sm := simplify(src, 6)
	w, h := sm.w, sm.h
	fillC := make([]color.NRGBA, len(sm.palette))
	tube := make([]color.NRGBA, len(sm.palette))
	for c, p := range sm.palette {
		hh, s, v := toHSV(p)
		if s < 0.15 {
			hh = 0.5
		}
		fillC[c] = fromHSV(hh, math.Min(1, s+0.3), 0.1+v*0.22)
		tube[c] = fromHSV(hh, 0.8, 1)
	}
	outline := make([]bool, len(sm.mask))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if !sm.mask[i] {
				continue
			}
			outline[i] = x == 0 || y == 0 || x == w-1 || y == h-1 ||
				!sm.mask[i-1] || !sm.mask[i+1] || !sm.mask[i-w] || !sm.mask[i+w]
		}
	}
	tubeWidth := neonTube(src.img.Bounds())
	outline = dilate(outline, w, h, tubeWidth)
	glow := dilate(sm.mask, w, h, 2*tubeWidth)
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i, rg := range sm.region {
		x, y := i%w, i/w
		switch {
		case rg >= 0 && (outline[i] || sm.lines[i]):
			out.SetNRGBA(x, y, tube[rg])
		case rg >= 0:
			out.SetNRGBA(x, y, fillC[rg])
		case sm.mask[i]:
			out.SetNRGBA(x, y, tube[0])
		case glow[i]:
			c := fromHSV(0.5, 0.8, 1)
			c.A = 90
			out.SetNRGBA(x, y, c)
		}
	}
	return out
}

// neonTube is how much is added to each side of a tube, so that it is as
// thick on the screen whatever the size of the sprite.
func neonTube(b image.Rectangle) int {
	return max(1, int(math.Round(float64(max(b.Dx(), b.Dy()))/200)))
}

func toHSV(c color.NRGBA) (h, s, v float64) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	mx := math.Max(r, math.Max(g, b))
	mn := math.Min(r, math.Min(g, b))
	v = mx
	d := mx - mn
	if mx > 0 {
		s = d / mx
	}
	if d == 0 {
		return 0, s, v
	}
	switch mx {
	case r:
		h = math.Mod((g-b)/d, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h /= 6
	if h < 0 {
		h++
	}
	return h, s, v
}

func fromHSV(h, s, v float64) color.NRGBA {
	i := math.Floor(h * 6)
	f := h*6 - i
	p, q, t := v*(1-s), v*(1-f*s), v*(1-(1-f)*s)
	var r, g, b float64
	switch int(i) % 6 {
	case 0:
		r, g, b = v, t, p
	case 1:
		r, g, b = q, v, p
	case 2:
		r, g, b = p, v, t
	case 3:
		r, g, b = p, q, v
	case 4:
		r, g, b = t, p, v
	default:
		r, g, b = v, p, q
	}
	return color.NRGBA{uint8(math.Round(r * 255)), uint8(math.Round(g * 255)), uint8(math.Round(b * 255)), 255}
}
