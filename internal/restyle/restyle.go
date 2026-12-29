// Package restyle turns a creator's own sprite (a drawing cut out of their
// photo, a photo subject, a video keyframe) into the look of the game's
// style while keeping what makes it theirs: its outline and the strokes
// inside it (eyes, mouth, stripes) that carry its meaning.
//
// Every restyler runs behind the same guard. The result is measured
// against the original (Measure) and, when it lost the outline or the
// inner strokes, the creator's sprite is used as drawn instead. A restyle
// can make a game look better; it can never make a kid's drawing
// unrecognisable.
//
// What is real today: the Procedural restyler (drawn, sticker, pixel,
// neon), the fidelity measure and the guard, all deterministic and run in
// ART for every sprite. What is a seam only: Model, which hands the sprite,
// its outline map and its label to an image model and locks the answer to
// the original silhouette. No model is wired; without one it reports
// ErrNoModel and the guard keeps the procedural look.
package restyle

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
)

// Input is one sprite to restyle.
type Input struct {
	// Sprite is the creator's sprite with a transparent background.
	Sprite image.Image
	// Style is a recipe style ID: drawn, sticker, pixel, cozy or neon.
	Style string
	// Label is what the sprite is ("kitten", "star"): the meaning a model
	// restyler must keep. Procedural restylers keep meaning by keeping
	// the strokes and do not read it.
	Label string
	// Photo says the sprite is a photo and not a drawing: it keeps its own
	// shading in every look.
	Photo bool
}

// Restyler draws a sprite in a style. pad is how many transparent pixels
// the result added on each side (a sticker border needs room outside the
// silhouette); the result is (w+2*pad) x (h+2*pad).
type Restyler interface {
	Name() string
	Restyle(ctx context.Context, in Input) (out *image.NRGBA, pad int, err error)
}

// Output is a guarded restyle.
type Output struct {
	Image    *image.NRGBA
	Pad      int
	Restyler string
	Fidelity Fidelity
	// FellBack is true when the restyle failed or lost the outline, so
	// Image is the creator's sprite as drawn; Reason says why.
	FellBack bool
	Reason   string
}

// ErrNoModel is returned by Model when no image model is configured.
var ErrNoModel = errors.New("restyle: no image model configured")

// Apply restyles in.Sprite with r, measures the result against the
// original and falls back to the original when the fidelity check fails.
// It never returns an error: the worst case is the sprite as drawn.
func Apply(ctx context.Context, r Restyler, in Input) Output {
	orig := toNRGBA(in.Sprite)
	tol := ToleranceFor(in.Style, orig.Bounds())
	out, pad, err := r.Restyle(ctx, in)
	if err != nil {
		return Output{Image: orig, Restyler: r.Name(), FellBack: true, Reason: err.Error()}
	}
	f := Measure(orig, out, pad, tol)
	if ok, why := f.Passes(tol); !ok {
		return Output{Image: orig, Restyler: r.Name(), Fidelity: f, FellBack: true, Reason: why}
	}
	return Output{Image: out, Pad: pad, Restyler: r.Name(), Fidelity: f}
}

// Chain tries restylers in order and keeps the first result that passes
// the guard, so a model restyler can sit in front of the procedural one.
// When every restyler fails, the last attempt's fallback (the sprite as
// drawn) is returned.
func Chain(ctx context.Context, in Input, rs ...Restyler) Output {
	var last Output
	for _, r := range rs {
		last = Apply(ctx, r, in)
		if !last.FellBack {
			return last
		}
	}
	return last
}

// Tolerance is how far a style may move the outline and strokes.
type Tolerance struct {
	// Allowance is how many pixels outside the silhouette the style may
	// paint (a sticker's border); further out is spill.
	Allowance int
	// EdgeRadius is how far a stroke may move and still count as kept.
	EdgeRadius    int
	MinCoverage   float64
	MaxSpill      float64
	MinEdgeRecall float64
}

// ToleranceFor returns the guard's tolerance for a style on a sprite of
// this size. Coarser styles (pixel) may move edges by a block.
func ToleranceFor(style string, b image.Rectangle) Tolerance {
	t := Tolerance{EdgeRadius: 3, MinCoverage: 0.95, MaxSpill: 0.02, MinEdgeRecall: 0.7}
	switch style {
	case "sticker":
		t.Allowance = stickerBorder(b)
	case "pixel":
		blk := pixelBlock(b)
		t.Allowance, t.EdgeRadius = blk, blk
		t.MinCoverage, t.MinEdgeRecall = 0.88, 0.5
	case "neon":
		t.Allowance = 1
	}
	return t
}

// Fidelity says how much of the original's outline and strokes the
// restyled sprite kept.
type Fidelity struct {
	// Coverage is the share of the original silhouette still opaque.
	Coverage float64 `json:"coverage"`
	// Spill is opaque area outside the silhouette (grown by the style's
	// allowance), as a share of the silhouette's area.
	Spill float64 `json:"spill"`
	// EdgeRecall is the share of the original's inner strokes (eyes, a
	// mouth, stripes: edges inside the silhouette, not the outline itself)
	// with an edge near the same place in the result. Coverage and Spill
	// already hold the outline.
	EdgeRecall float64 `json:"edge_recall"`
}

// Passes reports whether f is within t, with the first reason it is not.
func (f Fidelity) Passes(t Tolerance) (bool, string) {
	switch {
	case f.Coverage < t.MinCoverage:
		return false, fmt.Sprintf("restyle lost the outline: coverage %.2f < %.2f", f.Coverage, t.MinCoverage)
	case f.Spill > t.MaxSpill:
		return false, fmt.Sprintf("restyle painted outside the outline: spill %.3f > %.3f", f.Spill, t.MaxSpill)
	case f.EdgeRecall < t.MinEdgeRecall:
		return false, fmt.Sprintf("restyle lost inner strokes: edge recall %.2f < %.2f", f.EdgeRecall, t.MinEdgeRecall)
	}
	return true, ""
}

// Measure compares a restyled sprite (offset by pad) with its original.
func Measure(orig, out *image.NRGBA, pad int, t Tolerance) Fidelity {
	ob := orig.Bounds()
	w, h := ob.Dx(), ob.Dy()
	if w == 0 || h == 0 || out == nil {
		return Fidelity{}
	}
	mask := opaqueMask(orig)
	// The silhouette grown by the style's allowance, in the result's
	// (padded) frame, so a sticker border in the padding is allowed.
	obb := out.Bounds()
	dw, dh := obb.Dx(), obb.Dy()
	placed := make([]bool, dw*dh)
	for i, in := range solidSilhouette(mask, w, h) {
		x, y := i%w+pad, i/w+pad
		if in && x < dw && y < dh {
			placed[y*dw+x] = true
		}
	}
	grown := dilate(placed, dw, dh, t.Allowance)
	area, kept := 0, 0
	for i, in := range mask {
		if in {
			area++
			if opaqueAt(out, i%w+pad, i/w+pad) {
				kept++
			}
		}
	}
	if area == 0 {
		return Fidelity{Coverage: 1, EdgeRecall: 1}
	}
	spill := 0
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			if opaqueAt(out, x, y) && !grown[y*dw+x] {
				spill++
			}
		}
	}
	srcEdges := innerStrokes(orig, mask)
	dstEdges := edges(out)
	total, hit := 0, 0
	for i, e := range srcEdges {
		if !e {
			continue
		}
		total++
		x, y := i%w+pad, i/w+pad
	near:
		for dy := -t.EdgeRadius; dy <= t.EdgeRadius; dy++ {
			for dx := -t.EdgeRadius; dx <= t.EdgeRadius; dx++ {
				nx, ny := x+dx, y+dy
				if nx >= 0 && ny >= 0 && nx < dw && ny < dh && dstEdges[ny*dw+nx] {
					hit++
					break near
				}
			}
		}
	}
	recall := 1.0
	if total > 0 {
		recall = float64(hit) / float64(total)
	}
	return Fidelity{
		Coverage:   float64(kept) / float64(area),
		Spill:      float64(spill) / float64(area),
		EdgeRecall: recall,
	}
}

// LockToSilhouette clears every pixel of a restyled sprite outside the
// original's silhouette grown by allowance, and resizes it to the
// original's frame (plus pad) first. It is how a model's answer is held
// to the creator's outline whatever the model drew.
func LockToSilhouette(orig *image.NRGBA, styled image.Image, pad, allowance int) *image.NRGBA {
	ob := orig.Bounds()
	w, h := ob.Dx(), ob.Dy()
	out := resizeNearest(styled, w+2*pad, h+2*pad)
	grown := dilate(opaqueMask(orig), w, h, allowance)
	for y := 0; y < h+2*pad; y++ {
		for x := 0; x < w+2*pad; x++ {
			ox, oy := x-pad, y-pad
			if ox < 0 || oy < 0 || ox >= w || oy >= h || !grown[oy*w+ox] {
				out.SetNRGBA(x, y, color.NRGBA{})
			}
		}
	}
	return out
}

// --- pixel helpers ------------------------------------------------------

const alphaOpaque = 128

func toNRGBA(img image.Image) *image.NRGBA {
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return out
}

func opaqueAt(img *image.NRGBA, x, y int) bool {
	b := img.Bounds()
	x, y = x+b.Min.X, y+b.Min.Y
	if x < b.Min.X || y < b.Min.Y || x >= b.Max.X || y >= b.Max.Y {
		return false
	}
	return img.NRGBAAt(x, y).A >= alphaOpaque
}

func opaqueMask(img *image.NRGBA) []bool {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	m := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m[y*w+x] = opaqueAt(img, x, y)
		}
	}
	return m
}

// dilate grows a mask by r pixels (square neighbourhood).
func dilate(m []bool, w, h, r int) []bool {
	if r <= 0 {
		return append([]bool(nil), m...)
	}
	// Separable: rows then columns.
	tmp := make([]bool, len(m))
	for y := 0; y < h; y++ {
		last := -1 << 30
		for x := 0; x < w; x++ {
			if m[y*w+x] {
				last = x
			}
			if x-last <= r {
				tmp[y*w+x] = true
			}
		}
		last = 1 << 30
		for x := w - 1; x >= 0; x-- {
			if m[y*w+x] {
				last = x
			}
			if last-x <= r {
				tmp[y*w+x] = true
			}
		}
	}
	out := make([]bool, len(m))
	for x := 0; x < w; x++ {
		last := -1 << 30
		for y := 0; y < h; y++ {
			if tmp[y*w+x] {
				last = y
			}
			if y-last <= r {
				out[y*w+x] = true
			}
		}
		last = 1 << 30
		for y := h - 1; y >= 0; y-- {
			if tmp[y*w+x] {
				last = y
			}
			if last-y <= r {
				out[y*w+x] = true
			}
		}
	}
	return out
}

// innerStrokes marks the drawing's structural edges well inside the
// silhouette (clear of the outline), which is where its features are.
func innerStrokes(img *image.NRGBA, mask []bool) []bool {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	solid := solidSilhouette(mask, w, h)
	inside := make([]bool, len(mask))
	for i, in := range solid {
		inside[i] = !in
	}
	outside := dilate(inside, w, h, 2+blurRadius(b))
	all := lumaEdges(img)
	for i := range all {
		all[i] = all[i] && !outside[i] && solid[i]
	}
	return all
}

// solidSilhouette fills the small gaps inside a drawing's silhouette
// (crayon texture, specks of paper showing through) so they count as
// inside, and seals the outline over gaps narrower than a couple of
// pixels. Large enclosed holes, like the middle of a ring, stay holes:
// they are part of the shape.
func solidSilhouette(raw []bool, w, h int) []bool {
	// Close first (grow, then shrink back) so crayon gaps that reach the
	// edge of the paint are sealed before holes are filled.
	r := max(1, max(w, h)/90)
	grown := dilate(raw, w, h, r)
	inv := make([]bool, len(grown))
	for i, g := range grown {
		inv[i] = !g
	}
	shrunk := dilate(inv, w, h, r)
	mask := make([]bool, len(raw))
	for i := range raw {
		mask[i] = raw[i] || !shrunk[i]
	}
	out := append([]bool(nil), mask...)
	area := 0
	for _, in := range mask {
		if in {
			area++
		}
	}
	limit := max(16, area/200)
	seen := make([]bool, len(mask))
	var stack, comp []int
	for start := range mask {
		if mask[start] || seen[start] {
			continue
		}
		comp, stack = comp[:0], append(stack[:0], start)
		seen[start] = true
		border := false
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			comp = append(comp, i)
			x, y := i%w, i/w
			if x == 0 || y == 0 || x == w-1 || y == h-1 {
				border = true
			}
			for _, n := range [4]int{i - 1, i + 1, i - w, i + w} {
				if n < 0 || n >= len(mask) || mask[n] || seen[n] {
					continue
				}
				if (n == i-1 && x == 0) || (n == i+1 && x == w-1) {
					continue
				}
				seen[n] = true
				stack = append(stack, n)
			}
		}
		if !border && len(comp) <= limit {
			for _, i := range comp {
				out[i] = true
			}
		}
	}
	return out
}

// luma composites a pixel over white and returns its luminance 0..255, so
// a sprite's outline is an edge against the page it sits on.
func luma(c color.NRGBA) float64 {
	a := float64(c.A) / 255
	r := float64(c.R)*a + 255*(1-a)
	g := float64(c.G)*a + 255*(1-a)
	b := float64(c.B)*a + 255*(1-a)
	return 0.299*r + 0.587*g + 0.114*b
}

// blurRadius is the smoothing applied before finding structure, so crayon
// texture and paper grain do not count as strokes but eyes, a mouth and
// the boundaries between coloured parts do.
func blurRadius(b image.Rectangle) int { return max(1, max(b.Dx(), b.Dy())/90) }

// edges marks structural edges: a jump in smoothed luminance (a stroke,
// a boundary between coloured parts) or the silhouette's own outline,
// whatever colour the page behind it is.
func edges(img *image.NRGBA) []bool { return featureEdges(img, true) }

// lumaEdges marks structural luminance edges only.
func lumaEdges(img *image.NRGBA) []bool { return featureEdges(img, false) }

// featureEdges finds edges on a cleaned-up copy of the sprite: small gaps
// in the silhouette (paper showing through crayon) take the luminance of
// the paint around them and the result is smoothed, so texture is not
// mistaken for a feature.
func featureEdges(img *image.NRGBA, withOutline bool) []bool {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	mask := opaqueMask(img)
	solid := solidSilhouette(mask, w, h)
	l := make([]float64, w*h)
	wt := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if mask[i] {
				l[i], wt[i] = luma(img.NRGBAAt(b.Min.X+x, b.Min.Y+y)), 1
			}
		}
	}
	r := max(1, max(w, h)/150)
	lb, wb := boxBlur(l, w, h, 3*r), boxBlur(wt, w, h, 3*r)
	for i := range l {
		switch {
		case !solid[i]:
			l[i] = 255 // the page
		case !mask[i] && wb[i] > 0:
			l[i] = lb[i] / wb[i]
		case !mask[i]:
			l[i] = 255
		}
	}
	l = boxBlur(l, w, h, r)
	a := make([]float64, w*h)
	for i, in := range solid {
		if in {
			a[i] = 255
		}
	}
	sobel := func(ch []float64, x, y int) float64 {
		at := func(x, y int) float64 {
			x = max(0, min(w-1, x))
			y = max(0, min(h-1, y))
			return ch[y*w+x]
		}
		gx := -at(x-1, y-1) - 2*at(x-1, y) - at(x-1, y+1) + at(x+1, y-1) + 2*at(x+1, y) + at(x+1, y+1)
		gy := -at(x-1, y-1) - 2*at(x, y-1) - at(x+1, y-1) + at(x-1, y+1) + 2*at(x, y+1) + at(x+1, y+1)
		return gx*gx + gy*gy
	}
	const strong = 45.0 // Sobel units after light smoothing: a clear stroke or colour boundary
	out := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			out[y*w+x] = sobel(l, x, y) > strong*strong*4 || (withOutline && sobel(a, x, y) > 80*80*4)
		}
	}
	return out
}

// boxBlur averages each value with its (2r+1)^2 neighbourhood.
func boxBlur(v []float64, w, h, r int) []float64 {
	if r <= 0 {
		return v
	}
	tmp := make([]float64, len(v))
	for y := 0; y < h; y++ {
		sum, n := 0.0, 0
		for x := -r; x < w+r; x++ {
			if x+r < w && x+r >= 0 {
				sum += v[y*w+x+r]
				n++
			}
			if x-r-1 >= 0 && x-r-1 < w {
				sum -= v[y*w+x-r-1]
				n--
			}
			if x >= 0 && x < w {
				tmp[y*w+x] = sum / float64(n)
			}
		}
	}
	out := make([]float64, len(v))
	for x := 0; x < w; x++ {
		sum, n := 0.0, 0
		for y := -r; y < h+r; y++ {
			if y+r < h && y+r >= 0 {
				sum += tmp[(y+r)*w+x]
				n++
			}
			if y-r-1 >= 0 && y-r-1 < h {
				sum -= tmp[(y-r-1)*w+x]
				n--
			}
			if y >= 0 && y < h {
				out[y*w+x] = sum / float64(n)
			}
		}
	}
	return out
}

func resizeNearest(img image.Image, w, h int) *image.NRGBA {
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	if b.Dx() == 0 || b.Dy() == 0 {
		return out
	}
	for y := 0; y < h; y++ {
		sy := b.Min.Y + y*b.Dy()/h
		for x := 0; x < w; x++ {
			sx := b.Min.X + x*b.Dx()/w
			out.Set(x, y, img.At(sx, sy))
		}
	}
	return out
}
