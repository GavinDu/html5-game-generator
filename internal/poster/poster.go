// Package poster draws a still for a game's feed card from its Game IR:
// the entry scene a moment after it starts, with the game's own sprites.
// It runs on the server at publish with no browser, no video encoder and
// no model, so every published game gets a poster at no cost. A preview
// clip (or a model-made poster) can still replace it later.
package poster

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // sprite assets are PNG
	"math"
	"sort"
	"strconv"
	"strings"

	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
)

const (
	// DefaultBackground is the colour the web runtime clears to when a
	// scene names none, so the poster matches the first frame.
	DefaultBackground = "#16204a"
	// AdvanceSeconds moves things that fall or fly in from off screen far
	// enough that the poster shows play, not an empty sky.
	AdvanceSeconds = 1.6
	// Density is how many pixels a poster has for one of the game's own: a
	// feed card fills the screen, so as many as the largest iPhone shows.
	Density = 2.7
	// MaxEdge bounds the poster's long side (the preview limit is 4096), and
	// maxPixels all of it: a journey's map is several screens.
	MaxEdge   = 3400
	maxPixels = 3_000_000
	// maxAssetBytes skips an asset too large to be a sprite.
	maxAssetBytes = 8 << 20
	jpegQuality   = 85
)

// AssetLoader returns the stored bytes for an asset URI of the game.
type AssetLoader func(uri string) ([]byte, bool)

// Result is an encoded poster and the facts the preview record needs.
type Result struct {
	JPEG          []byte
	Width, Height int
	// Aspect is width / height, as the preview record stores it.
	Aspect float64
	// DominantColor is the poster's average colour as #RRGGBB.
	DominantColor string
}

// Render draws the entry scene of doc. Sprites that cannot be loaded are
// drawn as the runtime's coloured placeholders; text is left out.
func Render(doc *gameir.Document, load AssetLoader) (*Result, error) {
	if doc == nil || len(doc.Scenes) == 0 {
		return nil, errors.New("poster needs a Game IR with a scene")
	}
	scene := doc.Scenes[0]
	for _, s := range doc.Scenes {
		if s.ID == doc.Game.EntryScene {
			scene = s
			break
		}
	}
	worldW, worldH := 390.0, 844.0
	if strings.EqualFold(doc.Game.Orientation, "landscape") {
		worldW, worldH = 844, 390
	}
	if len(scene.WorldSize) == 2 && scene.WorldSize[0] >= 1 && scene.WorldSize[1] >= 1 {
		worldW, worldH = scene.WorldSize[0], scene.WorldSize[1]
	}
	scale := math.Min(Density, math.Min(MaxEdge/math.Max(worldW, worldH), math.Sqrt(maxPixels/(worldW*worldH))))
	w, h := int(math.Round(worldW*scale)), int(math.Round(worldH*scale))
	if w < 1 || h < 1 {
		return nil, errors.New("poster scene has no size")
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, w, h))

	assets := map[string]gameir.Asset{}
	for _, a := range doc.Assets {
		assets[a.ID] = a
	}
	decoded := map[string]image.Image{}
	sprite := func(id string) image.Image {
		if img, ok := decoded[id]; ok {
			return img
		}
		var img image.Image
		if a, ok := assets[id]; ok && a.Kind == "image" && load != nil {
			if data, ok := load(a.URI); ok && len(data) > 0 && len(data) <= maxAssetBytes {
				if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width <= 4096 && cfg.Height <= 4096 {
					img, _, _ = image.Decode(bytes.NewReader(data))
				}
			}
		}
		decoded[id] = img
		return img
	}

	// Background: the scene colour as a soft top-to-bottom gradient, then
	// any background picture, covering the world in its own shape, and layers
	// stretched over it, as the runtime does.
	bg := parseColor(scene.BackgroundColor, parseColor(DefaultBackground, color.NRGBA{22, 32, 74, 255}))
	for y := 0; y < h; y++ {
		t := float64(y) / float64(h)
		c := mix(lighten(bg, 0.10), darken(bg, 0.18), t)
		for x := 0; x < w; x++ {
			canvas.SetNRGBA(x, y, c)
		}
	}
	full := image.Rect(0, 0, w, h)
	if img := sprite(scene.BackgroundAssetID); img != nil {
		drawScaled(canvas, img, coverRect(img.Bounds(), full), 1, false, false)
	}
	layers := append([]gameir.Layer(nil), scene.Layers...)
	sort.SliceStable(layers, func(i, j int) bool { return layers[i].ZIndex < layers[j].ZIndex })
	for _, l := range layers {
		if img := sprite(l.AssetID); img != nil {
			alpha := 1.0
			if l.Alpha != nil {
				alpha = clamp01(*l.Alpha)
			}
			drawScaled(canvas, img, full, alpha, false, false)
		}
	}

	entities := append([]gameir.Entity(nil), scene.Entities...)
	sort.SliceStable(entities, func(i, j int) bool { return entities[i].ZIndex < entities[j].ZIndex })
	for _, e := range entities {
		r := e.Render
		if r != nil && ((r.Visible != nil && !*r.Visible) || r.Text != nil || r.Particles != nil) {
			continue
		}
		if len(e.Position) < 2 {
			continue
		}
		x, y := e.Position[0], e.Position[1]
		if p := e.Physics; p != nil && p.Body != "fixed" && p.Body != "static" && len(p.InitialVelocity) == 2 {
			x += p.InitialVelocity[0] * AdvanceSeconds
			y += p.InitialVelocity[1] * AdvanceSeconds
		}
		ew, eh := 48.0, 48.0
		img := sprite(e.AssetID)
		if img != nil && len(e.Size) < 2 {
			b := img.Bounds()
			ew, eh = float64(b.Dx()), float64(b.Dy())
		}
		if len(e.Size) == 2 {
			ew, eh = math.Max(8, e.Size[0]), math.Max(8, e.Size[1])
			if img != nil {
				ew, eh = pictureSize(img.Bounds(), ew, eh, e.Kind)
			}
		}
		ax, ay, alpha := 0.5, 0.5, 1.0
		flipX, flipY := false, false
		if r != nil {
			if len(r.Anchor) == 2 {
				ax, ay = r.Anchor[0], r.Anchor[1]
			}
			if len(r.Scale) == 2 {
				ew, eh = ew*math.Abs(r.Scale[0]), eh*math.Abs(r.Scale[1])
				flipX, flipY = r.Scale[0] < 0, r.Scale[1] < 0
			}
			if r.Alpha != nil {
				alpha = clamp01(*r.Alpha)
			}
			flipX, flipY = flipX != r.FlipX, flipY != r.FlipY
		}
		left, top := (x-ew*ax)*scale, (y-eh*ay)*scale
		rect := image.Rect(int(math.Round(left)), int(math.Round(top)),
			int(math.Round(left+ew*scale)), int(math.Round(top+eh*scale)))
		if !rect.Overlaps(full) || rect.Dx() < 1 || rect.Dy() < 1 {
			continue
		}
		switch {
		case img != nil:
			drawScaled(canvas, img, rect, alpha, flipX, flipY)
		case r != nil && r.Shape != nil:
			fill := parseColor(r.Shape.Fill, kindColor(e.Kind))
			if r.Shape.Type == "circle" || r.Shape.Type == "ellipse" {
				fillEllipse(canvas, rect, fill, alpha)
			} else {
				radius := 0.0
				if r.Shape.CornerRadius != nil {
					radius = *r.Shape.CornerRadius * scale
				}
				fillRoundRect(canvas, rect, radius, fill, alpha)
			}
		default:
			radius := 10.0
			if e.Kind == "pickup" {
				radius = 20
			}
			fillRoundRect(canvas, rect, radius*scale, kindColor(e.Kind), alpha)
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, fmt.Errorf("encode poster: %w", err)
	}
	return &Result{
		JPEG: buf.Bytes(), Width: w, Height: h,
		Aspect:        math.Round(float64(w)/float64(h)*1000) / 1000,
		DominantColor: averageColor(canvas),
	}, nil
}

func kindColor(kind string) color.NRGBA {
	switch kind {
	case "player":
		return color.NRGBA{0x22, 0xd3, 0xee, 255}
	case "pickup":
		return color.NRGBA{0xec, 0x48, 0x99, 255}
	case "enemy":
		return color.NRGBA{0xef, 0x44, 0x44, 255}
	case "text":
		return color.NRGBA{0xff, 0xff, 0xff, 255}
	default:
		return color.NRGBA{0xf9, 0x73, 0x16, 255}
	}
}

// parseColor reads #RGB, #RRGGBB or #RRGGBBAA as the runtime does.
func parseColor(s string, fallback color.NRGBA) color.NRGBA {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") {
		return fallback
	}
	hex := s[1:]
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 && len(hex) != 8 {
		return fallback
	}
	v, err := strconv.ParseUint(hex[:6], 16, 32)
	if err != nil {
		return fallback
	}
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

func mix(a, b color.NRGBA, t float64) color.NRGBA {
	l := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*t)) }
	return color.NRGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 255}
}

func lighten(c color.NRGBA, t float64) color.NRGBA { return mix(c, color.NRGBA{255, 255, 255, 255}, t) }
func darken(c color.NRGBA, t float64) color.NRGBA  { return mix(c, color.NRGBA{0, 0, 0, 255}, t) }

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// blend lays c over the canvas pixel at (x, y) with coverage a (0..1).
func blend(dst *image.NRGBA, x, y int, c color.NRGBA, a float64) {
	if a <= 0 || !(image.Point{x, y}.In(dst.Rect)) {
		return
	}
	i := dst.PixOffset(x, y)
	p := dst.Pix[i : i+4 : i+4]
	a = clamp01(a * float64(c.A) / 255)
	p[0] = uint8(math.Round(float64(p[0])*(1-a) + float64(c.R)*a))
	p[1] = uint8(math.Round(float64(p[1])*(1-a) + float64(c.G)*a))
	p[2] = uint8(math.Round(float64(p[2])*(1-a) + float64(c.B)*a))
	p[3] = 255
}

// pictureSize is the size a picture is drawn at in a w by h place: a character
// or a thing keeps its own shape, a ground or a sign fills its place. It is
// pictureSize of the player (web/runtime-picture.mjs), and both are held to
// the same table by their tests.
func pictureSize(b image.Rectangle, w, h float64, kind string) (float64, float64) {
	pw, ph := float64(b.Dx()), float64(b.Dy())
	switch kind {
	case "player", "pickup", "enemy", "obstacle":
	default:
		return w, h
	}
	if place := w / h; pw < 1 || ph < 1 || place > 2 || place < 0.5 || math.Abs(pw/ph/place-1) <= 0.02 {
		return w, h
	}
	k := math.Min(math.Sqrt(w*h/(pw*ph)), 1.25*math.Min(w/pw, h/ph))
	return pw * k, ph * k
}

// coverRect is where a picture of a place goes to cover full in its own shape.
func coverRect(b, full image.Rectangle) image.Rectangle {
	pw, ph, w, h := float64(b.Dx()), float64(b.Dy()), float64(full.Dx()), float64(full.Dy())
	if pw < 1 || ph < 1 || math.Abs(pw/ph/(w/h)-1) <= 0.02 {
		return full
	}
	k := math.Max(w/pw, h/ph)
	x, y := int(math.Round((w-pw*k)/2)), int(math.Round((h-ph*k)/2))
	return image.Rect(x, y, x+int(math.Round(pw*k)), y+int(math.Round(ph*k)))
}

// drawScaled stretches src over rect with bilinear sampling, after shrinking
// one with many more pixels than rect to near its size, so that every pixel
// counts.
func drawScaled(dst *image.NRGBA, src image.Image, rect image.Rectangle, alpha float64, flipX, flipY bool) {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw < 1 || sh < 1 {
		return
	}
	// Read pixels straight from memory: a painted scene has over a million.
	img, ok := src.(*image.NRGBA)
	if !ok {
		img = image.NewNRGBA(image.Rect(0, 0, sw, sh))
		draw.Draw(img, img.Bounds(), src, sb.Min, draw.Src)
		sb = img.Bounds()
	}
	if k := math.Max(float64(rect.Dx())/float64(sw), float64(rect.Dy())/float64(sh)); k < 0.7 && max(sw, sh) <= 1024 {
		img = media.Shrink(media.Pixels(img), max(1, int(math.Ceil(k*float64(max(sw, sh))))))
		sb = img.Bounds()
		sw, sh = sb.Dx(), sb.Dy()
	}
	at := func(x, y int) color.NRGBA {
		x = max(0, min(sw-1, x))
		y = max(0, min(sh-1, y))
		p := img.Pix[img.PixOffset(sb.Min.X+x, sb.Min.Y+y):]
		return color.NRGBA{p[0], p[1], p[2], p[3]}
	}
	clip := rect.Intersect(dst.Rect)
	for y := clip.Min.Y; y < clip.Max.Y; y++ {
		v := (float64(y-rect.Min.Y)+0.5)/float64(rect.Dy())*float64(sh) - 0.5
		if flipY {
			v = float64(sh-1) - v
		}
		y0 := int(math.Floor(v))
		fy := v - float64(y0)
		for x := clip.Min.X; x < clip.Max.X; x++ {
			u := (float64(x-rect.Min.X)+0.5)/float64(rect.Dx())*float64(sw) - 0.5
			if flipX {
				u = float64(sw-1) - u
			}
			x0 := int(math.Floor(u))
			fx := u - float64(x0)
			c00, c10, c01, c11 := at(x0, y0), at(x0+1, y0), at(x0, y0+1), at(x0+1, y0+1)
			var r, g, b, a float64
			for _, s := range []struct {
				c color.NRGBA
				w float64
			}{{c00, (1 - fx) * (1 - fy)}, {c10, fx * (1 - fy)}, {c01, (1 - fx) * fy}, {c11, fx * fy}} {
				wa := s.w * float64(s.c.A)
				r += float64(s.c.R) * wa
				g += float64(s.c.G) * wa
				b += float64(s.c.B) * wa
				a += wa
			}
			if a <= 0 {
				continue
			}
			blend(dst, x, y, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), 255}, alpha*a/255)
		}
	}
}

func fillRoundRect(dst *image.NRGBA, rect image.Rectangle, radius float64, c color.NRGBA, alpha float64) {
	radius = math.Min(radius, math.Min(float64(rect.Dx()), float64(rect.Dy()))/2)
	clip := rect.Intersect(dst.Rect)
	for y := clip.Min.Y; y < clip.Max.Y; y++ {
		for x := clip.Min.X; x < clip.Max.X; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			cx := math.Max(float64(rect.Min.X)+radius, math.Min(px, float64(rect.Max.X)-radius))
			cy := math.Max(float64(rect.Min.Y)+radius, math.Min(py, float64(rect.Max.Y)-radius))
			d := math.Hypot(px-cx, py-cy)
			blend(dst, x, y, c, alpha*clamp01(radius-d+0.5+boolF(radius == 0)))
		}
	}
}

func fillEllipse(dst *image.NRGBA, rect image.Rectangle, c color.NRGBA, alpha float64) {
	rx, ry := float64(rect.Dx())/2, float64(rect.Dy())/2
	cx, cy := float64(rect.Min.X)+rx, float64(rect.Min.Y)+ry
	clip := rect.Intersect(dst.Rect)
	for y := clip.Min.Y; y < clip.Max.Y; y++ {
		for x := clip.Min.X; x < clip.Max.X; x++ {
			dx, dy := (float64(x)+0.5-cx)/rx, (float64(y)+0.5-cy)/ry
			d := (math.Sqrt(dx*dx+dy*dy) - 1) * math.Min(rx, ry)
			blend(dst, x, y, c, alpha*clamp01(0.5-d))
		}
	}
}

func boolF(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func averageColor(img *image.NRGBA) string {
	var r, g, b, n uint64
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y += 4 {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x += 4 {
			i := img.PixOffset(x, y)
			r += uint64(img.Pix[i])
			g += uint64(img.Pix[i+1])
			b += uint64(img.Pix[i+2])
			n++
		}
	}
	if n == 0 {
		return "#000000"
	}
	return fmt.Sprintf("#%02X%02X%02X", r/n, g/n, b/n)
}
