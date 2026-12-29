package media

import (
	"image"
	"image/color"
	"math"
	"sort"
)

// Giving a cut-off thing its missing part back from the part that shows. A
// flower, a slice of orange and a plate are round, and a butterfly is the
// same on both sides, so what is missing looks like what is there. Nothing
// here is made up: every pixel comes from the same picture.

const (
	// roundness is how far, on average, an outline may be from an ellipse.
	roundness = 0.03
	// roundShown is how much of the ellipse has to show already.
	roundShown = 0.55
	// smallCut is the longest cut that is only rounded off, as a share of the
	// subject along that edge. The top may be longer: hair cropped by a photo
	// is rounded by hair.
	smallCut    = 0.3
	smallCutTop = 0.5
)

// oval is an ellipse: x' = (p-c) turned by its angle, over its radii.
type oval struct{ cx, cy, rx, ry, cos, sin float64 }

// at is how far out a point is: 1 on the edge.
func (o oval) at(x, y float64) float64 {
	dx, dy := x-o.cx, y-o.cy
	u, v := (dx*o.cos+dy*o.sin)/o.rx, (-dx*o.sin+dy*o.cos)/o.ry
	return math.Sqrt(u*u + v*v)
}

func (o oval) box() (x0, y0, x1, y1 float64) {
	hx := math.Hypot(o.rx*o.cos, o.ry*o.sin)
	hy := math.Hypot(o.rx*o.sin, o.ry*o.cos)
	return o.cx - hx, o.cy - hy, o.cx + hx, o.cy + hy
}

// outline lists the points of a subject's own outline: solid pixels next to a
// see-through one, away from where the photo cut it.
func outline(p *image.NRGBA, e edges) [][2]float64 {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	at := func(x, y int) bool { return p.Pix[y*p.Stride+x*4+3] >= solid }
	const gap = 3
	var pts [][2]float64
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !at(x, y) ||
				(e.left.len() > 0 && x < gap) || (e.right.len() > 0 && x >= w-gap) ||
				(e.top.len() > 0 && y < gap) || (e.bottom.len() > 0 && y >= h-gap) {
				continue
			}
			if (x > 0 && !at(x-1, y)) || (x < w-1 && !at(x+1, y)) || (y > 0 && !at(x, y-1)) || (y < h-1 && !at(x, y+1)) {
				pts = append(pts, [2]float64{float64(x) + 0.5, float64(y) + 0.5})
			}
		}
	}
	return pts
}

// fitOval fits an ellipse to points by least squares. Points that lie well
// inside the first fit (a hole, a fold) are left out of the second.
func fitOval(pts [][2]float64) (oval, bool) {
	fit := func(pts [][2]float64) (oval, bool) {
		if len(pts) < 40 {
			return oval{}, false
		}
		var mx, my float64
		for _, p := range pts {
			mx, my = mx+p[0], my+p[1]
		}
		mx, my = mx/float64(len(pts)), my/float64(len(pts))
		size := 0.0
		for _, p := range pts {
			size = math.Max(size, math.Max(math.Abs(p[0]-mx), math.Abs(p[1]-my)))
		}
		if size == 0 {
			return oval{}, false
		}
		// a x² + b xy + c y² + d x + e y = 1
		var m [5][6]float64
		for _, p := range pts {
			x, y := (p[0]-mx)/size, (p[1]-my)/size
			row := [5]float64{x * x, x * y, y * y, x, y}
			for i := range row {
				for j := range row {
					m[i][j] += row[i] * row[j]
				}
				m[i][5] += row[i]
			}
		}
		for i := 0; i < 5; i++ {
			pivot := i
			for r := i + 1; r < 5; r++ {
				if math.Abs(m[r][i]) > math.Abs(m[pivot][i]) {
					pivot = r
				}
			}
			m[i], m[pivot] = m[pivot], m[i]
			if math.Abs(m[i][i]) < 1e-9 {
				return oval{}, false
			}
			for r := 0; r < 5; r++ {
				if r == i {
					continue
				}
				k := m[r][i] / m[i][i]
				for c := i; c < 6; c++ {
					m[r][c] -= k * m[i][c]
				}
			}
		}
		var v [5]float64
		for i := range v {
			v[i] = m[i][5] / m[i][i]
		}
		a, b, c, d, e := v[0], v[1], v[2], v[3], v[4]
		det := 4*a*c - b*b
		if det <= 1e-9 {
			return oval{}, false // not an ellipse
		}
		cx, cy := (b*e-2*c*d)/det, (b*d-2*a*e)/det
		f := 1 + a*cx*cx + b*cx*cy + c*cy*cy
		// Principal axes of [[a, b/2], [b/2, c]] / f.
		t := 0.5 * math.Atan2(b, a-c)
		cos, sin := math.Cos(t), math.Sin(t)
		l1 := (a*cos*cos + b*cos*sin + c*sin*sin) / f
		l2 := (a*sin*sin - b*cos*sin + c*cos*cos) / f
		if l1 <= 0 || l2 <= 0 {
			return oval{}, false
		}
		return oval{cx: cx*size + mx, cy: cy*size + my, rx: size / math.Sqrt(l1), ry: size / math.Sqrt(l2), cos: cos, sin: sin}, true
	}
	o, ok := fit(pts)
	if !ok {
		return o, false
	}
	var outer [][2]float64
	for _, p := range pts {
		if o.at(p[0], p[1]) > 0.88 {
			outer = append(outer, p)
		}
	}
	return fit(outer)
}

// completeRound gives a round thing its missing part.
func completeRound(p *image.NRGBA, e edges) (*image.NRGBA, bool) {
	pts := outline(p, e)
	o, ok := fitOval(pts)
	if !ok || math.Max(o.rx, o.ry) > 2.2*math.Min(o.rx, o.ry) {
		return nil, false
	}
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	// How well it fits, and how much of the way around it shows.
	var seen [72]bool
	off, n := 0.0, 0
	for _, q := range pts {
		t := o.at(q[0], q[1])
		if t < 0.88 {
			continue // inside: a hole or a fold
		}
		off += math.Abs(t - 1)
		n++
		if t < 1.12 {
			a := math.Atan2(q[1]-o.cy, q[0]-o.cx)
			seen[int((a+math.Pi)/(2*math.Pi)*72)%72] = true
		}
	}
	around := 0
	for _, s := range seen {
		if s {
			around++
		}
	}
	if n == 0 || off/float64(n) > roundness || float64(around) < roundShown*72 {
		return nil, false
	}
	x0, y0, x1, y1 := o.box()
	const pad = 3
	left, top := max(0, int(math.Ceil(-x0))+pad), max(0, int(math.Ceil(-y0))+pad)
	right, bottom := max(0, int(math.Ceil(x1))-w+pad), max(0, int(math.Ceil(y1))-h+pad)
	if left+right > w || top+bottom > h {
		return nil, false // more is missing than shows
	}
	// The oval has to go on where the photo ends. If it stops there, it is the
	// oval of something else in the picture.
	onEdge, goesOn := 0, 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if (x > 0 && y > 0 && x < w-1 && y < h-1) || p.Pix[y*p.Stride+x*4+3] < solid {
				continue
			}
			for _, d := range [4][2]int{{-3, 0}, {3, 0}, {0, -3}, {0, 3}} {
				if nx, ny := x+d[0], y+d[1]; nx < 0 || ny < 0 || nx >= w || ny >= h {
					onEdge++
					if o.at(float64(nx)+0.5, float64(ny)+0.5) < 1.02 {
						goesOn++
					}
					break
				}
			}
		}
	}
	if goesOn*10 < onEdge*9 {
		return nil, false
	}
	// Only what the photo's edge hid is filled in: a notch in the outline is
	// the thing's own.
	out := grown(p, left, top, right, bottom)
	inPhoto := func(x, y int) bool { return x >= left && y >= top && x < left+w && y < top+h }
	// The missing part may be the one straight across the middle, or the one
	// across either axis: whichever meets the photo best.
	ways := [][2]float64{{-1, -1}, {-1, 1}, {1, -1}}
	from := func(x, y int, s [2]float64) (color.NRGBA, bool) {
		dx, dy := float64(x-left)+0.5-o.cx, float64(y-top)+0.5-o.cy
		u, v := dx*o.cos+dy*o.sin, -dx*o.sin+dy*o.cos
		// A little further in where that is see-through as well.
		for k := 1.0; k > 0.8; k -= 0.04 {
			uu, vv := u*s[0]*k, v*s[1]*k
			sx, sy := int(math.Floor(o.cx+uu*o.cos-vv*o.sin)), int(math.Floor(o.cy+uu*o.sin+vv*o.cos))
			if sx < 0 || sy < 0 || sx >= w || sy >= h {
				continue
			}
			if c := p.NRGBAAt(sx, sy); c.A >= 250 {
				return c, true
			}
		}
		return color.NRGBA{}, false
	}
	misses := func(s [2]float64) float64 {
		sum, n := 0.0, 0
		for y := top; y < top+h; y++ {
			for x := left; x < left+w; x++ {
				atEdge := (left > pad && x == left) || (top > pad && y == top) || (right > pad && x == left+w-1) || (bottom > pad && y == top+h-1)
				if !atEdge {
					continue
				}
				a := out.NRGBAAt(x, y)
				if b, ok := from(x, y, s); ok && a.A >= 250 {
					sum += math.Abs(float64(a.R)-float64(b.R)) + math.Abs(float64(a.G)-float64(b.G)) + math.Abs(float64(a.B)-float64(b.B))
					n++
				}
			}
		}
		if n == 0 {
			return math.Inf(1)
		}
		return sum / float64(n)
	}
	sort.SliceStable(ways, func(i, j int) bool { return misses(ways[i]) < misses(ways[j]) })
	fill := func(x, y int) (color.NRGBA, bool) {
		for _, s := range ways {
			if c, ok := from(x, y, s); ok {
				return c, true
			}
		}
		return color.NRGBA{}, false
	}
	paint := func(x, y int) (color.NRGBA, float64) {
		t := o.at(float64(x-left)+0.5, float64(y-top)+0.5)
		cover := clampF((1-t)*math.Min(o.rx, o.ry)+0.5, 0, 1)
		if cover == 0 {
			return color.NRGBA{}, 0
		}
		c, ok := fill(x, y)
		if !ok {
			return color.NRGBA{}, 0
		}
		return c, cover
	}
	paintMissing(out, inPhoto, paint, math.Min(o.rx, o.ry)*0.35)
	band := int(math.Min(o.rx, o.ry) * 0.5)
	if e.left.len() > 0 {
		stitch(out, paint, image.Rect(left, top, min(left+band, left+w), top+h), 1, 0)
	}
	if e.right.len() > 0 {
		stitch(out, paint, image.Rect(max(left, left+w-band), top, left+w, top+h), -1, 0)
	}
	if e.top.len() > 0 {
		stitch(out, paint, image.Rect(left, top, left+w, min(top+band, top+h)), 0, 1)
	}
	if e.bottom.len() > 0 {
		stitch(out, paint, image.Rect(left, max(top, top+h-band), left+w, top+h), 0, -1)
	}
	if cutsOf(trimmed(out)).any() {
		return nil, false
	}
	return trimmed(out), true
}

// completeMirror gives a thing that is the same on both sides, cut off on one
// of them, its other half.
func completeMirror(p *image.NRGBA, e edges) (*image.NRGBA, bool) {
	if e.left.len() > 0 && e.right.len() == 0 {
		out, ok := completeMirror(flipped(p), edges{right: e.left, top: e.top, bottom: e.bottom})
		if !ok {
			return nil, false
		}
		return flipped(out), true
	}
	if e.right.len() == 0 || e.left.len() > 0 || e.top.len() > 0 || e.bottom.len() > 0 {
		return nil, false
	}
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	light := func(x, y int) float64 {
		i := y*p.Stride + x*4
		return 0.3*float64(p.Pix[i]) + 0.59*float64(p.Pix[i+1]) + 0.11*float64(p.Pix[i+2])
	}
	shown := 0.0
	for i := 3; i < len(p.Pix); i += 4 {
		if p.Pix[i] >= solid {
			shown++
		}
	}
	best, axis := 0.0, 0.0
	// The axis lies in the right half of what shows, since the right side is
	// the one that lost something.
	for a := float64(w) * 0.52; a < float64(w)*0.9; a += math.Max(1, float64(w)/160) {
		var both, either, n, sx, sy, sxx, syy, sxy float64
		for y := 0; y < h; y += 2 {
			for x := int(math.Ceil(a)); x < w; x += 2 {
				m := int(2*a) - x
				if m < 0 {
					break
				}
				l, r := p.Pix[y*p.Stride+m*4+3] >= solid, p.Pix[y*p.Stride+x*4+3] >= solid
				if l || r {
					either++
				}
				if l && r {
					both++
					u, v := light(m, y), light(x, y)
					n, sx, sy, sxx, syy, sxy = n+1, sx+u, sy+v, sxx+u*u, syy+v*v, sxy+u*v
				}
			}
		}
		if either < shown*0.07 || n < 50 {
			continue
		}
		spread := math.Sqrt(math.Max(1, sxx/n-sx/n*sx/n) * math.Max(1, syy/n-sy/n*sy/n))
		same := (sxy/n - sx/n*sy/n) / spread
		if both/either < 0.9 || same < 0.55 {
			continue
		}
		if s := both/either + same; s > best {
			best, axis = s, a
		}
	}
	if best == 0 {
		return nil, false
	}
	more := int(2*axis) - w + 4
	if more <= 0 {
		return nil, false
	}
	out := grown(p, 0, 0, more, 0)
	paintMissing(out, func(x, y int) bool { return x < w }, func(x, y int) (color.NRGBA, float64) {
		m := int(2*axis) - x
		if m < 0 || m >= w {
			return color.NRGBA{}, 0
		}
		c := p.NRGBAAt(m, y)
		return c, float64(c.A) / 255
	}, float64(w)*0.15)
	out = trimmed(out)
	return out, !cutsOf(out).any()
}

func flipped(p *image.NRGBA) *image.NRGBA {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			copy(out.Pix[y*out.Stride+x*4:], p.Pix[y*p.Stride+(w-1-x)*4:y*p.Stride+(w-1-x)*4+4])
		}
	}
	return out
}

// paintMissing fills what lies outside the photo and shifts its light to meet
// the photo's own at the seam, fading over reach pixels, so no line shows.
func paintMissing(out *image.NRGBA, inPhoto func(x, y int) bool, from func(x, y int) (color.NRGBA, float64), reach float64) {
	w, h := out.Bounds().Dx(), out.Bounds().Dy()
	type step struct{ d [3]float64 }
	// Along the seam: the photo's color less the fill's.
	var seam []struct {
		x, y int
		step
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if inPhoto(x, y) {
				continue
			}
			for _, d := range [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
				nx, ny := x+d[0], y+d[1]
				if nx < 0 || ny < 0 || nx >= w || ny >= h || !inPhoto(nx, ny) {
					continue
				}
				a := out.NRGBAAt(nx, ny)
				b, cover := from(x, y)
				if a.A < 250 || cover < 0.9 {
					continue
				}
				seam = append(seam, struct {
					x, y int
					step
				}{x, y, step{[3]float64{float64(a.R) - float64(b.R), float64(a.G) - float64(b.G), float64(a.B) - float64(b.B)}}})
			}
		}
	}
	stride := max(1, len(seam)/60)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if inPhoto(x, y) {
				continue
			}
			c, cover := from(x, y)
			if cover <= 0 {
				continue
			}
			// The nearest stretch of the seam decides, smoothly.
			var sum [3]float64
			var weight float64
			near := math.Inf(1)
			for i := 0; i < len(seam); i += stride {
				s := seam[i]
				dx, dy := float64(x-s.x), float64(y-s.y)
				d2 := dx*dx + dy*dy
				k := 1 / (d2*d2 + 400)
				near = math.Min(near, d2)
				weight += k
				for j := range sum {
					sum[j] += s.d[j] * k
				}
			}
			v := [3]float64{float64(c.R), float64(c.G), float64(c.B)}
			if weight > 0 {
				fade := math.Exp(-math.Sqrt(near) / math.Max(1, reach))
				for j := range v {
					v[j] = clampF(v[j]+sum[j]/weight*fade, 0, 255)
				}
			}
			out.SetNRGBA(x, y, color.NRGBA{uint8(v[0]), uint8(v[1]), uint8(v[2]), uint8(math.Round(cover * 255))})
		}
	}
}

// capped grows every stretch that touches the bottom edge into a rounded end,
// painted with what is just above it. skip is left as it is.
func capped(p *image.NRGBA, skip span) *image.NRGBA {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	at := func(x int) bool { return p.Pix[(h-1)*p.Stride+x*4+3] >= solid || p.Pix[(h-2)*p.Stride+x*4+3] >= solid }
	var runs []span
	start, longest := -1, 0
	for x := 0; x <= w; x++ {
		if x < w && at(x) {
			if start < 0 {
				start = x
			}
			continue
		}
		if start >= 0 && !(start < skip.to && x > skip.from) {
			runs = append(runs, span{from: start, to: x})
			longest = max(longest, x-start)
		}
		start = -1
	}
	deep := int(float64(longest)*0.38) + 3
	out := grown(p, 0, 0, 0, deep+2)
	for _, r := range runs {
		half := float64(r.len()) / 2
		mid := float64(r.from) + half
		tall := math.Max(2, half*0.72)
		for t := 0; t < deep+2; t++ {
			k := 1 - math.Pow((float64(t)+0.5)/tall, 2)
			if k <= 0 {
				break
			}
			wide := half * math.Sqrt(k)
			for x := r.from - 1; x <= r.to; x++ {
				cover := clampF(wide-math.Abs(float64(x)+0.5-mid)+0.5, 0, 1)
				if cover == 0 {
					continue
				}
				// Mirrored in the cut, and drawn in toward the middle.
				sx := int(mid + (float64(x)+0.5-mid)*0.94)
				sy := max(0, h-2-t)
				c := p.NRGBAAt(max(0, min(w-1, sx)), sy)
				for up := 0; c.A < 250 && up < 6 && sy > 0; up++ {
					sy = min(h-2, sy+1)
					c = p.NRGBAAt(max(0, min(w-1, sx)), sy)
				}
				if c.A < solid {
					continue
				}
				c.A = uint8(math.Round(cover * 255))
				out.SetNRGBA(x, h+t, c)
			}
		}
	}
	return out
}

// stitch hides the straight line where the photo ended. In a band along that
// edge both the photo and the fill have something to show, and the join is
// moved to where they differ least, which is mostly between two petals rather
// than across one. in points from the edge into the photo.
func stitch(out *image.NRGBA, paint func(x, y int) (color.NRGBA, float64), band image.Rectangle, inX, inY int) {
	long, deep := band.Dy(), band.Dx()
	if inX == 0 {
		long, deep = band.Dx(), band.Dy()
	}
	if long < 2 || deep < 4 {
		return
	}
	at := func(i, d int) (x, y int) {
		switch {
		case inX > 0:
			return band.Min.X + d, band.Min.Y + i
		case inX < 0:
			return band.Max.X - 1 - d, band.Min.Y + i
		case inY > 0:
			return band.Min.X + i, band.Min.Y + d
		}
		return band.Min.X + i, band.Max.Y - 1 - d
	}
	photo, fill := make([]color.NRGBA, long*deep), make([]color.NRGBA, long*deep)
	cost := make([]float64, long*deep)
	for i := 0; i < long; i++ {
		for d := 0; d < deep; d++ {
			x, y := at(i, d)
			k := i*deep + d
			photo[k] = out.NRGBAAt(x, y)
			c, cover := paint(x, y)
			c.A = uint8(math.Round(255 * cover))
			fill[k] = c
			a, b := photo[k], c
			switch {
			case a.A < solid && b.A < solid:
			case a.A < solid || b.A < solid:
				cost[k] = 400 // one of them would lose its outline here
			default:
				dr, dg, db := float64(a.R)-float64(b.R), float64(a.G)-float64(b.G), float64(a.B)-float64(b.B)
				cost[k] = math.Sqrt(dr*dr+dg*dg+db*db) + 2
			}
		}
	}
	// The cheapest way along the band, a step at a time.
	best := make([]float64, long*deep)
	from := make([]int8, long*deep)
	copy(best, cost[:deep])
	for i := 1; i < long; i++ {
		for d := 0; d < deep; d++ {
			low, step := math.Inf(1), 0
			for s := -2; s <= 2; s++ {
				if p := d + s; p >= 0 && p < deep {
					if v := best[(i-1)*deep+p] + math.Abs(float64(s))*3; v < low {
						low, step = v, s
					}
				}
			}
			best[i*deep+d], from[i*deep+d] = low+cost[i*deep+d], int8(step)
		}
	}
	d := 0
	for k := 1; k < deep; k++ {
		if best[(long-1)*deep+k] < best[(long-1)*deep+d] {
			d = k
		}
	}
	const soft = 2.5
	for i := long - 1; i >= 0; i-- {
		for k := 0; k < deep; k++ {
			t := clampF((float64(d-k)+soft)/(2*soft), 0, 1) // 1 is all fill
			a, b := photo[i*deep+k], fill[i*deep+k]
			if t == 0 || b.A == 0 {
				continue
			}
			x, y := at(i, k)
			c := mixColor(a, b, t)
			if a.A < solid {
				c = b
				c.A = uint8(float64(b.A) * t)
			}
			out.SetNRGBA(x, y, c)
		}
		d += int(from[i*deep+d])
	}
}

// roundOff gives small cuts a soft end in place of a straight one: the tip of
// an ear, a paw, the top of somebody's hair. It returns the cuts that are
// left.
func roundOff(p *image.NRGBA, e edges) (*image.NRGBA, edges) {
	// Each side is handled as a bottom edge, turned there and back.
	sides := []struct {
		s     *span
		turns int // quarter turns that bring this edge to the bottom
		most  float64
	}{{&e.bottom, 0, smallCut}, {&e.right, 1, smallCut}, {&e.top, 2, smallCutTop}, {&e.left, 3, smallCut}}
	done := false
	for _, side := range sides {
		if side.s.len() == 0 || side.s.share > side.most {
			continue
		}
		q := p
		for i := 0; i < side.turns; i++ {
			q = turned(q)
		}
		q = capped(q, span{})
		for i := 0; i < (4-side.turns)%4; i++ {
			q = turned(q)
		}
		p, done = q, true
	}
	if !done {
		return p, cutsOf(p)
	}
	p = trimmed(p)
	return p, cutsOf(p)
}

// turned rotates a picture a quarter clockwise: its right edge comes to the
// bottom.
func turned(p *image.NRGBA) *image.NRGBA {
	w, h := p.Bounds().Dx(), p.Bounds().Dy()
	out := image.NewNRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			copy(out.Pix[x*out.Stride+(h-1-y)*4:], p.Pix[y*p.Stride+x*4:y*p.Stride+x*4+4])
		}
	}
	return out
}
