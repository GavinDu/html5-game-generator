package media

import (
	"image"
	"image/color"
	"math"
)

// PhotoScene turns a creator's picture of a place into the scene behind
// play: cut to the screen's shape, softened so the things on top of it
// stay easy to see, and tinted the way the look tints a painted scene.
// It returns a JPEG.

const (
	photoW, photoH = 585, 1266 // 1.5 times the world, soft on purpose
	photoSoftness  = 2
)

// PhotoScene makes the scene for a style ("" and "drawn" keep the photo's
// own colors). It returns nil for a picture with no area.
func PhotoScene(src image.Image, style string) []byte {
	b := src.Bounds()
	if b.Dx() < 1 || b.Dy() < 1 {
		return nil
	}
	w, h := photoW, photoH
	block := 1
	if style == "pixel" {
		// Small enough squares that a tower still looks like that tower.
		block = 9
		w, h = photoW/block, photoH/block
	}
	// Close to the size it is drawn at, so every square is the mean of what
	// it covers and not one speck of it.
	small := cover(Downscale(src, min(SourceMaxEdge, 2*h)), w, h)
	if block == 1 {
		small = soften(small, photoSoftness)
	}
	// Quieter than the things in front of it: less contrast, around its own
	// middle tone, so a bright photo stays bright and a dark one dark.
	var sum [3]float64
	for i := 0; i < len(small.Pix); i += 4 {
		for c := 0; c < 3; c++ {
			sum[c] += float64(small.Pix[i+c])
		}
	}
	n := float64(len(small.Pix) / 4)
	mean := [3]float64{sum[0] / n, sum[1] / n, sum[2] / n}
	night := hexColor(styleBase["neon"])
	for i := 0; i < len(small.Pix); i += 4 {
		var v [3]float64
		for c := range v {
			v[c] = mean[c] + (float64(small.Pix[i+c])-mean[c])*0.72
		}
		switch style {
		case "sticker":
			for c := range v {
				v[c] += (255 - v[c]) * 0.35
			}
		case "cozy":
			warm := cozyTone(color.NRGBA{uint8(math.Max(0, v[0])), uint8(math.Max(0, v[1])), uint8(math.Max(0, v[2])), 255})
			v = [3]float64{float64(warm.R), float64(warm.G), float64(warm.B)}
		case "neon":
			// Night falls on it: its light shows as violet.
			l := (0.3*v[0] + 0.59*v[1] + 0.11*v[2]) / 255
			v = [3]float64{float64(night.R) + 118*l, float64(night.G) + 60*l, float64(night.B) + 150*l}
		}
		for c := range v {
			small.Pix[i+c] = uint8(math.Round(math.Max(0, math.Min(255, v[c]))))
		}
	}
	if block > 1 {
		big := image.NewRGBA(image.Rect(0, 0, w*block, h*block))
		for y := 0; y < h*block; y++ {
			for x := 0; x < w*block; x++ {
				big.SetRGBA(x, y, small.RGBAAt(x/block, y/block))
			}
		}
		small = big
	}
	return EncodeJPEG(small, 82)
}

// cover scales a picture to fill w by h and cuts what sticks out, evenly on
// both sides.
func cover(src *image.RGBA, w, h int) *image.RGBA {
	b := src.Bounds()
	scale := math.Min(float64(b.Dx())/float64(w), float64(b.Dy())/float64(h))
	x0 := (float64(b.Dx()) - float64(w)*scale) / 2
	y0 := (float64(b.Dy()) - float64(h)*scale) / 2
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	at := func(x, y int) color.RGBA {
		return src.RGBAAt(b.Min.X+max(0, min(b.Dx()-1, x)), b.Min.Y+max(0, min(b.Dy()-1, y)))
	}
	for y := 0; y < h; y++ {
		sy := y0 + (float64(y)+0.5)*scale - 0.5
		iy := int(math.Floor(sy))
		fy := sy - float64(iy)
		for x := 0; x < w; x++ {
			sx := x0 + (float64(x)+0.5)*scale - 0.5
			ix := int(math.Floor(sx))
			fx := sx - float64(ix)
			a, b1, c, d := at(ix, iy), at(ix+1, iy), at(ix, iy+1), at(ix+1, iy+1)
			mix := func(p, q, r, s uint8) uint8 {
				top := float64(p) + (float64(q)-float64(p))*fx
				low := float64(r) + (float64(s)-float64(r))*fx
				return uint8(math.Round(top + (low-top)*fy))
			}
			out.SetRGBA(x, y, color.RGBA{mix(a.R, b1.R, c.R, d.R), mix(a.G, b1.G, c.G, d.G), mix(a.B, b1.B, c.B, d.B), 255})
		}
	}
	return out
}

// soften blurs a picture a little: a box blur of radius r, twice.
func soften(img *image.RGBA, r int) *image.RGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	pass := func(src *image.RGBA, dx, dy, along, across int) *image.RGBA {
		out := image.NewRGBA(src.Bounds())
		for j := 0; j < across; j++ {
			var sum [3]int
			get := func(i, c int) int {
				i = max(0, min(along-1, i))
				return int(src.Pix[(i*dy+j*dx)*src.Stride+(i*dx+j*dy)*4+c])
			}
			for i := -r; i <= r; i++ {
				for c := range sum {
					sum[c] += get(i, c)
				}
			}
			for i := 0; i < along; i++ {
				o := (i*dy+j*dx)*out.Stride + (i*dx+j*dy)*4
				for c := range sum {
					out.Pix[o+c] = uint8(sum[c] / (2*r + 1))
					sum[c] += get(i+r+1, c) - get(i-r, c)
				}
				out.Pix[o+3] = 255
			}
		}
		return out
	}
	for k := 0; k < 2; k++ {
		img = pass(pass(img, 1, 0, w, h), 0, 1, h, w)
	}
	return img
}
