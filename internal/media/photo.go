package media

import (
	"image"
	"image/color"
	"math"
)

// PhotoScene turns a creator's picture of a place into the scene behind
// play: cut to the screen's shape, with as many pixels as the screen has,
// quieter in its colors so the things on top of it stay easy to see, and
// tinted the way the look tints a painted scene. It returns a JPEG.

// fewPixels is how many pixels of its own a photo has for one of the scene's
// below which it is shown as a painting: enlarged, it would only be blurred.
const fewPixels = 0.55

// PhotoScene makes the scene for a style ("" and "drawn" keep the photo's
// own colors). It returns nil for a picture with no area.
func PhotoScene(src image.Image, style string) []byte { return photoScene(src, style, false) }

// PaintedScene is PhotoScene for a photo that is out of focus, however many
// pixels it has.
func PaintedScene(src image.Image, style string) []byte { return photoScene(src, style, true) }

func photoScene(src image.Image, style string, painted bool) []byte {
	b := src.Bounds()
	if b.Dx() < 1 || b.Dy() < 1 {
		return nil
	}
	w, h, block := int(math.Round(sceneW*SceneScale)), int(math.Round(sceneH*SceneScale)), 1
	if style == "pixel" {
		block = sceneBlock
		w, h = int(sceneW/SceneSquare), int(math.Ceil(sceneH/SceneSquare))
	}
	// Close to the size it is drawn at, so every pixel is the mean of what
	// it covers and not one speck of it.
	own := math.Min(float64(b.Dx())/float64(w), float64(b.Dy())/float64(h))
	small := src
	if own > 1 {
		small = Downscale(src, int(math.Ceil(float64(max(b.Dx(), b.Dy()))/own)))
	}
	scene := toNRGBA(cover(Downscale(small, max(small.Bounds().Dx(), small.Bounds().Dy())), w, h))
	if block == 1 && (painted || own < fewPixels) {
		scene = Painted(scene, min(11, max(4, int(math.Round(2.2/math.Min(1, own))))))
	}
	// Quieter than the things in front of it: less contrast, around its own
	// middle tone, so a bright photo stays bright and a dark one dark.
	var sum [3]float64
	for i := 0; i < len(scene.Pix); i += 4 {
		for c := 0; c < 3; c++ {
			sum[c] += float64(scene.Pix[i+c])
		}
	}
	n := float64(len(scene.Pix) / 4)
	mean := [3]float64{sum[0] / n, sum[1] / n, sum[2] / n}
	night := hexColor(styleBase["neon"])
	level := func(v float64) uint8 { return uint8(math.Round(math.Max(0, math.Min(255, v)))) }
	var quiet [3][256]float64
	var done [3][256]uint8
	for c := range quiet {
		for i := range quiet[c] {
			v := mean[c] + (float64(i)-mean[c])*0.72
			if style == "sticker" {
				v += (255 - v) * 0.35
			}
			quiet[c][i], done[c][i] = v, level(v)
		}
	}
	for i := 0; i < len(scene.Pix); i += 4 {
		p := scene.Pix[i : i+3 : i+3]
		if style != "cozy" && style != "neon" {
			p[0], p[1], p[2] = done[0][p[0]], done[1][p[1]], done[2][p[2]]
			continue
		}
		v := [3]float64{quiet[0][p[0]], quiet[1][p[1]], quiet[2][p[2]]}
		switch style {
		case "cozy":
			warm := cozyTone(color.NRGBA{uint8(math.Max(0, v[0])), uint8(math.Max(0, v[1])), uint8(math.Max(0, v[2])), 255})
			v = [3]float64{float64(warm.R), float64(warm.G), float64(warm.B)}
		case "neon":
			// Night falls on it: its light shows as violet.
			l := (0.3*v[0] + 0.59*v[1] + 0.11*v[2]) / 255
			v = [3]float64{float64(night.R) + 118*l, float64(night.G) + 60*l, float64(night.B) + 150*l}
		}
		for c := range v {
			p[c] = level(v[c])
		}
	}
	if block > 1 {
		big := image.NewNRGBA(image.Rect(0, 0, w*block, int(math.Round(sceneH/SceneSquare*sceneBlock))))
		for y := 0; y < big.Rect.Dy(); y++ {
			for x := 0; x < w*block; x++ {
				big.SetNRGBA(x, y, scene.NRGBAAt(x/block, y/block))
			}
		}
		scene = big
	}
	return EncodeJPEG(scene, 82)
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
