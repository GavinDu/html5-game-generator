package media

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"sort"
	"strings"
)

// Whatever is taken out of a photo has to look finished in a game. A photo
// often ends in the middle of somebody: at the waist, through a wheel, across
// a slice of fruit. This file finds where a cut-out was ended by the photo's
// own edge, and picks the way to finish it:
//
//  1. a small nick is rounded off (mend.go);
//  2. something round, or the same on both sides, gets its missing part back
//     from the part that shows (mend.go);
//  3. a person gets a drawn body below the photo (figure.go);
//  4. anything cut off below sits in something drawn that hides the cut
//     (ride.go);
//  5. what is left becomes a round badge, and so does a photo nothing could
//     be cut out of (badge.go).
//
// No step makes up a photo-like part of a person.

// Finish says what is known about a picture when it is finished.
type Finish struct {
	// Person says how much of a person the photo shows before it cuts them
	// off: PersonHead, PersonChest, PersonWaist or PersonKnees. Empty for
	// anything else.
	Person string
	// Name is what the game calls it ("motorcycle").
	Name string
	// Face draws a small face on it: a thing that plays the hero.
	Face bool
	// Scene is the place it plays in (Scenes), which picks what it rides in.
	Scene string
}

// How much of a person shows (Finish.Person).
const (
	PersonHead  = "head"
	PersonChest = "chest"
	PersonWaist = "waist"
	PersonKnees = "knees"
)

// PersonCuts are the values of Finish.Person.
var PersonCuts = []string{PersonHead, PersonChest, PersonWaist, PersonKnees}

// The ways a picture was finished, for logs and tests.
const (
	FinishedWhole  = "whole"  // nothing was missing
	FinishedMended = "mended" // rounded off, or completed from what shows
	FinishedFigure = "figure" // a drawn body
	FinishedRide   = "ride"   // sits in something drawn
	FinishedBadge  = "badge"  // a round badge
)

// solid is the alpha from which a pixel counts as part of a subject.
const solid = 128

// WholeSprite is Cutout for a game: the sprite is finished, whatever the
// photo cut off, and stands on a square canvas, because the player draws
// every picture in a square and would squash a wide one. how says what was
// done.
func WholeSprite(src image.Image, box [4]float64, f Finish) (sprite []byte, how string, err error) {
	if !IsCutout(src) && IsPhoto(src) {
		// Telling a subject from its background takes a model, which the
		// phone has and this server doesn't. Wiping colors away, which works
		// for a drawing on paper, leaves shreds of a photo.
		return encodeSprite(photoBadge(src, box)), FinishedBadge, nil
	}
	if IsCutout(src) {
		// Cropped at its full size, so the margin that tells a whole subject
		// from a cut-off one is still there.
		cut, err := boxed(src, box)
		if err != nil {
			return nil, "", err
		}
		if x0, _, x1, _ := solidBox(cut); x1 <= x0 {
			return nil, "", fmt.Errorf("nothing in box %v", box)
		}
		cut, how = finish(trimmed(cut), f)
		if e := cutsOf(cut); e.any() {
			// The check behind the promise: whatever the steps above missed.
			cut, how = cutBadge(cut, e), FinishedBadge
		}
		return encodeSprite(square(cut)), how, nil
	}
	// What a drawing shows is all there is: a rainbow drawn to the edge of the
	// paper is not cut off.
	data, err := Cutout(src, box)
	if err != nil {
		return nil, "", err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	cut := toNRGBA(img)
	if f.Face {
		cut = withFace(cut)
	}
	return encodeSprite(square(cut)), FinishedWhole, nil
}

// WholePicture is a cut-out finished as WholeSprite does it, at the size it
// came in, for showing outside a game. It returns nil when nothing was cut off
// and the picture can be shown as it is.
func WholePicture(src image.Image, f Finish) []byte {
	if !IsCutout(src) {
		return nil
	}
	f.Face = false
	cut, how := finish(trimmed(toNRGBA(src)), f)
	if how == FinishedWhole {
		return nil
	}
	if e := cutsOf(cut); e.any() {
		cut = cutBadge(cut, e)
	}
	return encode(shrink(cut, CutoutMaxEdge))
}

// finish completes a cut-out whose photo ended before it did.
func finish(p *image.NRGBA, f Finish) (*image.NRGBA, string) {
	p = mainPart(p)
	faced := func(p *image.NRGBA) *image.NRGBA {
		if f.Face {
			return withFace(p)
		}
		return p
	}
	if !cutsOf(p).any() {
		return faced(p), FinishedWhole
	}
	p = roomy(p)
	cuts := cutsOf(p)
	how := FinishedMended
	if f.Person == "" {
		if both, ok := completeMirror(p, cuts); ok {
			return faced(both), how
		}
		if round, ok := completeRound(p, cuts); ok {
			return faced(round), how
		}
	}
	small := cuts
	if f.Person != "" {
		small.bottom = span{} // a neck is narrow, and still needs a body
	}
	p, cuts = roundOff(p, small)
	if !cuts.any() {
		return faced(p), how
	}
	if cuts.onlyBottom() {
		if f.Person != "" {
			if body, ok := drawnBody(p, cuts.bottom, f.Person); ok {
				return body, FinishedFigure
			}
		}
		return rideFor(f).carry(faced(p), cuts.bottom), FinishedRide
	}
	return cutBadge(p, cuts), FinishedBadge
}

// span is a stretch of pixels along an edge, and how much of the subject's
// own size that is.
type span struct {
	from, to int
	share    float64
}

func (s span) len() int { return s.to - s.from }

// edges are the stretches where a photo's edge cut a subject off.
type edges struct{ top, right, bottom, left span }

func (e edges) any() bool { return e.top.len()+e.right.len()+e.bottom.len()+e.left.len() > 0 }
func (e edges) onlyBottom() bool {
	return e.bottom.len() > 0 && e.top.len()+e.right.len()+e.left.len() == 0
}

const (
	// cutShare is the shortest cut worth finishing, as a share of the
	// subject's size along that edge.
	cutShare = 0.05
	// straightness tells a cut from a round thing that only touches the
	// edge: a little way in, a round thing is much wider.
	straightness = 0.5
)

// cutsOf finds where a cut-out was ended by its picture's edge. A phone keeps
// a margin around a subject wherever the photo has one, so solid pixels on
// the very edge mean that the photo ended there.
func cutsOf(p *image.NRGBA) edges {
	b := p.Bounds()
	w, h := b.Dx(), b.Dy()
	at := func(x, y int) bool { return p.Pix[y*p.Stride+x*4+3] >= solid }
	x0, y0, x1, y1 := solidBox(p)
	if x1 <= x0 || y1 <= y0 {
		return edges{}
	}
	// line reads the row or column `in` pixels from an edge.
	find := func(length, size int, on func(i, in int) bool) span {
		deep := max(4, size/22)
		row := func(in int) (best span, total int) {
			start := -1
			for i := 0; i <= length; i++ {
				if i < length && (on(i, in) || (in == 0 && on(i, 1))) {
					if start < 0 {
						start = i
					}
					total++
					continue
				}
				if start >= 0 && i-start > best.len() {
					best = span{from: start, to: i}
				}
				start = -1
			}
			return best, total
		}
		edge, total := row(0)
		if edge.len() == 0 {
			return span{}
		}
		_, inside := row(deep)
		if float64(total) < cutShare*float64(size) || float64(total) < straightness*float64(inside) {
			return span{}
		}
		// All of it counts: two legs are two stretches of one cut.
		first, last := length, 0
		for i := 0; i < length; i++ {
			if on(i, 0) || on(i, 1) {
				first, last = min(first, i), max(last, i+1)
			}
		}
		return span{from: first, to: last, share: float64(total) / float64(size)}
	}
	sw, sh := x1-x0, y1-y0
	return edges{
		top:    find(w, sw, func(i, in int) bool { return in < h && at(i, in) }),
		bottom: find(w, sw, func(i, in int) bool { return in < h && at(i, h-1-in) }),
		left:   find(h, sh, func(i, in int) bool { return in < w && at(in, i) }),
		right:  find(h, sh, func(i, in int) bool { return in < w && at(w-1-in, i) }),
	}
}

// CutOff reports a picture that ends in a straight cut at its own edge: what
// a photo leaves behind, and what no picture in a game may have.
func CutOff(img image.Image) bool { return cutsOf(toNRGBA(img)).any() }

// solidBox is the box around the solid pixels.
func solidBox(p *image.NRGBA) (x0, y0, x1, y1 int) {
	b := p.Bounds()
	x0, y0 = b.Dx(), b.Dy()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			if p.Pix[y*p.Stride+x*4+3] >= solid {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x+1), max(y1, y+1)
			}
		}
	}
	return x0, y0, x1, y1
}

// mainPart keeps the subject and drops the scraps around it: specks, and a
// smaller second thing that the photo's edge cut off (half a flower under a
// whole one). It never drops a part that is whole and of any size.
func mainPart(p *image.NRGBA) *image.NRGBA {
	b := p.Bounds()
	w, h := b.Dx(), b.Dy()
	label := make([]int32, w*h)
	type part struct {
		n    int
		edge bool
	}
	parts := []part{{}}
	var stack []int
	for start := range label {
		if label[start] != 0 || p.Pix[(start/w)*p.Stride+(start%w)*4+3] < solid {
			continue
		}
		id := int32(len(parts))
		parts = append(parts, part{})
		label[start] = id
		stack = append(stack[:0], start)
		for len(stack) > 0 {
			k := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := k%w, k/w
			parts[id].n++
			if x == 0 || y == 0 || x == w-1 || y == h-1 {
				parts[id].edge = true
			}
			for _, d := range [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
				nx, ny := x+d[0], y+d[1]
				if nx < 0 || ny < 0 || nx >= w || ny >= h {
					continue
				}
				if j := ny*w + nx; label[j] == 0 && p.Pix[ny*p.Stride+nx*4+3] >= solid {
					label[j] = id
					stack = append(stack, j)
				}
			}
		}
	}
	most := 0
	for _, q := range parts {
		most = max(most, q.n)
	}
	drop := false
	keep := make([]bool, len(parts))
	for i, q := range parts {
		keep[i] = i > 0 && (q.n == most || (!q.edge && q.n*50 >= most) || q.n*2 >= most)
		drop = drop || (i > 0 && !keep[i])
	}
	if !drop {
		return p
	}
	out := image.NewNRGBA(b)
	copy(out.Pix, p.Pix)
	for k, id := range label {
		if id != 0 && !keep[id] {
			out.Pix[(k/w)*out.Stride+(k%w)*4+3] = 0
		}
	}
	// The faint rim of a dropped part goes with it.
	for k, id := range label {
		i := (k/w)*out.Stride + (k%w)*4 + 3
		if id == 0 && out.Pix[i] > 0 {
			near := false
			for dy := -2; dy <= 2 && !near; dy++ {
				for dx := -2; dx <= 2 && !near; dx++ {
					x, y := k%w+dx, k/w+dy
					near = x >= 0 && y >= 0 && x < w && y < h && keep[label[y*w+x]]
				}
			}
			if !near {
				out.Pix[i] = 0
			}
		}
	}
	return trimmed(out)
}

// trimmed crops to the solid part, keeping a margin of a few pixels where
// there is one. An edge the photo cut stays the picture's edge.
func trimmed(p *image.NRGBA) *image.NRGBA {
	const pad = 3
	b := p.Bounds()
	x0, y0, x1, y1 := solidBox(p)
	if x1 <= x0 || y1 <= y0 {
		return p
	}
	r := image.Rect(max(0, x0-pad), max(0, y0-pad), min(b.Dx(), x1+pad), min(b.Dy(), y1+pad))
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), p, r.Min, draw.Src)
	return out
}

// grown puts a picture on a larger see-through canvas.
func grown(p *image.NRGBA, left, top, right, bottom int) *image.NRGBA {
	b := p.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx()+left+right, b.Dy()+top+bottom))
	draw.Draw(out, image.Rect(left, top, left+b.Dx(), top+b.Dy()), p, b.Min, draw.Src)
	return out
}

// square centers a picture on a see-through square a little larger, so that
// nothing touches the edge of its own sprite.
func square(p *image.NRGBA) *image.NRGBA {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	side := max(w, h)*103/100 + 4
	return grown(p, (side-w)/2, (side-h)/2, side-w-(side-w)/2, side-h-(side-h)/2)
}

// roomy enlarges a small picture, so what is drawn for it has smooth lines.
func roomy(p *image.NRGBA) *image.NRGBA {
	const least = 400
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	k := float64(least) / float64(max(w, h))
	if k <= 1 {
		return p
	}
	out := image.NewNRGBA(image.Rect(0, 0, int(math.Round(float64(w)*k)), int(math.Round(float64(h)*k))))
	for y := 0; y < out.Bounds().Dy(); y++ {
		for x := 0; x < out.Bounds().Dx(); x++ {
			out.SetNRGBA(x, y, sample(p, (float64(x)+0.5)/k, (float64(y)+0.5)/k))
		}
	}
	return out
}

// encodeSprite scales a finished picture to a sprite's size.
func encodeSprite(p *image.NRGBA) []byte {
	return encode(shrink(p, SpriteMaxEdge))
}

// shrink averages by area with alpha as weight, so nothing see-through
// darkens an outline.
func shrink(p *image.NRGBA, edge int) *image.NRGBA {
	b := p.Bounds()
	w, h := b.Dx(), b.Dy()
	if max(w, h) <= edge {
		return p
	}
	k := float64(edge) / float64(max(w, h))
	nw, nh := max(1, int(math.Round(float64(w)*k))), max(1, int(math.Round(float64(h)*k)))
	out := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := y*h/nh, max((y+1)*h/nh, y*h/nh+1)
		for x := 0; x < nw; x++ {
			x0, x1 := x*w/nw, max((x+1)*w/nw, x*w/nw+1)
			var r, g, bl, a, n int
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					i := sy*p.Stride + sx*4
					al := int(p.Pix[i+3])
					r, g, bl, a, n = r+int(p.Pix[i])*al, g+int(p.Pix[i+1])*al, bl+int(p.Pix[i+2])*al, a+al, n+1
				}
			}
			if a > 0 {
				out.SetNRGBA(x, y, color.NRGBA{uint8(r / a), uint8(g / a), uint8(bl / a), uint8(a / n)})
			}
		}
	}
	return out
}

func toNRGBA(img image.Image) *image.NRGBA {
	b := img.Bounds()
	if p, ok := img.(*image.NRGBA); ok && b.Min == (image.Point{}) {
		return p
	}
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return out
}

// IsPhoto reports a picture of the world rather than a drawing on paper or a
// thing on a plain background. A drawing's edge is one color, however it was
// lit; a photo's is not, or wiping that color away eats into what is there.
func IsPhoto(img image.Image) bool { return busyEdge(img) > plainBorder }

// busyEdge is how far most of a picture's edge is from the edge's own usual
// color.
func busyEdge(img image.Image) float64 {
	small := Downscale(img, 200)
	bg := borderMedian(small)
	border := borderPixels(small)
	d := make([]float64, len(border))
	for i, p := range border {
		// Compared by color more than by light: paper has shadows on it.
		dr, dg, db := float64(p.R)-float64(bg.R), float64(p.G)-float64(bg.G), float64(p.B)-float64(bg.B)
		l := (dr + dg + db) / 3
		d[i] = math.Sqrt((dr-l)*(dr-l)+(dg-l)*(dg-l)+(db-l)*(db-l)) + math.Abs(l)*0.4
	}
	sort.Float64s(d)
	return d[len(d)*85/100]
}

// plainBorder is how far most of a plain background's edge may be from its
// own color.
const plainBorder = 30.0

// hasWord reports whether any of the words is in a name.
func hasWord(name string, words ...string) bool {
	for _, w := range strings.Fields(strings.ToLower(name)) {
		for _, x := range words {
			if w == x || w == x+"s" {
				return true
			}
		}
	}
	return false
}

// ValidPersonCut reports a value a client may send.
func ValidPersonCut(s string) error {
	if s == "" {
		return nil
	}
	for _, c := range PersonCuts {
		if s == c {
			return nil
		}
	}
	return fmt.Errorf("figure must be one of %s", strings.Join(PersonCuts, ", "))
}
