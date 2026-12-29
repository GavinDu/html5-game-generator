package media

// Cutout turns regions of a creator's uploaded drawing or photo into game
// sprites: crop the element's box, remove the paper/background colour that
// touches the crop border, trim, and scale to a bounded transparent PNG.
// Standard library only; no image generation is involved, so the sprite is
// the creator's own artwork.

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"sort"
	"strings"
)

const (
	// MaxSourcePixels bounds decoded upload size before any allocation of
	// the full raster (a 12 MP phone photo is ~12e6).
	MaxSourcePixels = 40_000_000
	// ReadMaxEdge is the long edge a source is read at: what is in it, and
	// where, is found as well as in a larger one, and much faster.
	ReadMaxEdge = 1024
	// SourceMaxEdge is the long edge of the stored source copy, which a comic
	// shows: sharp across an iPhone.
	SourceMaxEdge = 1600
	// PlaceMaxEdge is the long edge kept of a picture that becomes the place
	// behind play. A screen shows only an upright strip of a wide photo, so
	// it takes this many pixels to fill one.
	PlaceMaxEdge = 2560
	// SpriteMaxEdge is the long edge of a generated sprite: sharp up to 135
	// of a game's own pixels on the largest iPad (rules.ScreenDensity).
	SpriteMaxEdge = 384
)

// DecodeDataURL decodes a base64 data URL ("data:image/jpeg;base64,...")
// into an image, rejecting unsupported formats and oversized rasters
// before the full decode.
func DecodeDataURL(dataURL string) (image.Image, error) {
	const marker = ";base64,"
	i := strings.Index(dataURL, marker)
	if !strings.HasPrefix(dataURL, "data:") || i < 0 {
		return nil, fmt.Errorf("image must be a base64 data URL")
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[i+len(marker):])
	if err != nil {
		return nil, fmt.Errorf("image data URL: %w", err)
	}
	return DecodeBounded(raw)
}

// DecodeBounded decodes JPEG or PNG bytes after checking the declared
// dimensions against MaxSourcePixels.
func DecodeBounded(raw []byte) (image.Image, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("unsupported or corrupt image (JPEG or PNG required): %w", err)
	}
	if format != "jpeg" && format != "png" {
		return nil, fmt.Errorf("unsupported image format %q (JPEG or PNG required)", format)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxSourcePixels {
		return nil, fmt.Errorf("image is %dx%d; maximum is %d pixels", cfg.Width, cfg.Height, MaxSourcePixels)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	return img, nil
}

// Downscale returns img scaled so its long edge is at most maxEdge, using
// box filtering (area averaging). Images already small enough are copied
// into RGBA unchanged.
func Downscale(img image.Image, maxEdge int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	scale := 1.0
	if long := max(w, h); long > maxEdge {
		scale = float64(maxEdge) / float64(long)
	}
	nw, nh := max(1, int(math.Round(float64(w)*scale))), max(1, int(math.Round(float64(h)*scale)))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	if nw == w && nh == h {
		draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
		return dst
	}
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	for y := 0; y < nh; y++ {
		y0, y1 := y*h/nh, max((y+1)*h/nh, y*h/nh+1)
		for x := 0; x < nw; x++ {
			x0, x1 := x*w/nw, max((x+1)*w/nw, x*w/nw+1)
			var r, g, bl, a, n uint32
			for sy := y0; sy < y1; sy++ {
				off := sy*src.Stride + x0*4
				for sx := x0; sx < x1; sx++ {
					r += uint32(src.Pix[off])
					g += uint32(src.Pix[off+1])
					bl += uint32(src.Pix[off+2])
					a += uint32(src.Pix[off+3])
					off += 4
					n++
				}
			}
			o := y*dst.Stride + x*4
			dst.Pix[o], dst.Pix[o+1], dst.Pix[o+2], dst.Pix[o+3] = uint8(r/n), uint8(g/n), uint8(bl/n), uint8(a/n)
		}
	}
	return dst
}

// CutoutMaxEdge is the long edge kept of a picture that arrives already cut
// out: a third more than its sprite needs, for what is drawn on to it.
const CutoutMaxEdge = 512

// IsCutout reports a picture whose subject was already cut out before it
// was sent: at least a twelfth of it is see-through. A subject that fills its
// photo touches most of the picture's edge and is a cut-out all the same.
func IsCutout(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok && o.Opaque() {
		return false
	}
	b := img.Bounds()
	step := max(1, max(b.Dx(), b.Dy())/200)
	clear, n := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			_, _, _, a := img.At(x, y).RGBA()
			n++
			if a < 0x4000 {
				clear++
			}
		}
	}
	return clear*12 >= n
}

// OnWhite puts a cut-out picture on white, for whoever reads only JPEG.
func OnWhite(img image.Image) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Over)
	return out
}

// EncodeJPEG encodes img as JPEG at the given quality.
func EncodeJPEG(img image.Image, quality int) []byte {
	// With nothing to see through both kinds hold the same bytes, and the
	// encoder reads one of them many times faster.
	if p, ok := img.(*image.NRGBA); ok && p.Opaque() {
		img = &image.RGBA{Pix: p.Pix, Stride: p.Stride, Rect: p.Rect}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality})
	return buf.Bytes()
}

// Cutout crops box (normalized [x0, y0, x1, y1] in 0..1 of the source) out
// of src, removes the background connected to the crop border, trims to the
// remaining artwork and returns a transparent PNG whose long edge is at most
// SpriteMaxEdge. It fails when the box is degenerate or nothing remains.
func Cutout(src image.Image, box [4]float64) ([]byte, error) {
	r, err := boxIn(src, box)
	if err != nil {
		return nil, err
	}
	crop := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(crop, crop.Bounds(), src, r.Min, draw.Src)

	// A subject that came cut out keeps its own outline: looking for a
	// background again would eat into anything pale.
	if !IsCutout(src) {
		removeBorderBackground(crop)
	}
	trimmed, ok := trimTransparent(crop)
	if !ok {
		return nil, fmt.Errorf("no artwork left in box %v after background removal", box)
	}
	sprite := Downscale(trimmed, SpriteMaxEdge)
	var buf bytes.Buffer
	if err := png.Encode(&buf, sprite); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// boxIn is a normalized box in a picture's own pixels.
func boxIn(src image.Image, box [4]float64) (image.Rectangle, error) {
	b := src.Bounds()
	for _, v := range box {
		if math.IsNaN(v) || v < 0 || v > 1 {
			return image.Rectangle{}, fmt.Errorf("box %v must be normalized to 0..1", box)
		}
	}
	x0 := b.Min.X + int(math.Floor(box[0]*float64(b.Dx())))
	y0 := b.Min.Y + int(math.Floor(box[1]*float64(b.Dy())))
	x1 := b.Min.X + int(math.Ceil(box[2]*float64(b.Dx())))
	y1 := b.Min.Y + int(math.Ceil(box[3]*float64(b.Dy())))
	if x1-x0 < 8 || y1-y0 < 8 {
		return image.Rectangle{}, fmt.Errorf("box %v is too small to cut out", box)
	}
	return image.Rect(x0, y0, x1, y1), nil
}

// boxed crops a picture that came cut out to a box.
func boxed(src image.Image, box [4]float64) (*image.NRGBA, error) {
	r, err := boxIn(src, box)
	if err != nil {
		return nil, err
	}
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), src, r.Min, draw.Src)
	return out, nil
}

// removeBorderBackground estimates the background colour from the crop's
// border pixels (median per channel) and flood-fills from the border,
// clearing pixels close to that colour. Enclosed regions of the same
// colour (e.g. the white of an eye) are kept because they are not
// connected to the border.
func removeBorderBackground(img *image.RGBA) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	bg := borderMedian(img)
	// Paper photographed under real light varies; scale tolerance with how
	// noisy the border is, within sane bounds.
	tol := 48.0 + borderSpread(img, bg)
	if tol > 110 {
		tol = 110
	}
	near := func(i int) bool {
		p := img.Pix[i : i+4]
		dr, dg, db := float64(p[0])-float64(bg.R), float64(p[1])-float64(bg.G), float64(p[2])-float64(bg.B)
		return math.Sqrt(dr*dr+dg*dg+db*db) <= tol
	}
	seen := make([]bool, w*h)
	stack := make([]int, 0, 2*(w+h))
	push := func(x, y int) {
		k := y*w + x
		if seen[k] {
			return
		}
		seen[k] = true
		if near(y*img.Stride + x*4) {
			stack = append(stack, k)
		}
	}
	for x := 0; x < w; x++ {
		push(x, 0)
		push(x, h-1)
	}
	for y := 0; y < h; y++ {
		push(0, y)
		push(w-1, y)
	}
	for len(stack) > 0 {
		k := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		x, y := k%w, k/w
		img.Pix[y*img.Stride+x*4+3] = 0
		if x > 0 {
			push(x-1, y)
		}
		if x < w-1 {
			push(x+1, y)
		}
		if y > 0 {
			push(x, y-1)
		}
		if y < h-1 {
			push(x, y+1)
		}
	}
}

func borderPixels(img *image.RGBA) []color.RGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	out := make([]color.RGBA, 0, 2*(w+h))
	at := func(x, y int) color.RGBA {
		i := y*img.Stride + x*4
		return color.RGBA{img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]}
	}
	for x := 0; x < w; x++ {
		out = append(out, at(x, 0), at(x, h-1))
	}
	for y := 1; y < h-1; y++ {
		out = append(out, at(0, y), at(w-1, y))
	}
	return out
}

func borderMedian(img *image.RGBA) color.RGBA {
	px := borderPixels(img)
	ch := func(get func(color.RGBA) uint8) uint8 {
		v := make([]int, len(px))
		for i, p := range px {
			v[i] = int(get(p))
		}
		sort.Ints(v)
		return uint8(v[len(v)/2])
	}
	return color.RGBA{
		ch(func(c color.RGBA) uint8 { return c.R }),
		ch(func(c color.RGBA) uint8 { return c.G }),
		ch(func(c color.RGBA) uint8 { return c.B }),
		255,
	}
}

// borderSpread is the median colour distance of border pixels from bg.
func borderSpread(img *image.RGBA, bg color.RGBA) float64 {
	px := borderPixels(img)
	d := make([]float64, len(px))
	for i, p := range px {
		dr, dg, db := float64(p.R)-float64(bg.R), float64(p.G)-float64(bg.G), float64(p.B)-float64(bg.B)
		d[i] = math.Sqrt(dr*dr + dg*dg + db*db)
	}
	sort.Float64s(d)
	return d[len(d)/2]
}

// trimTransparent crops img to the bounding box of non-transparent pixels
// plus a small margin. ok is false when fewer than 1% of pixels remain.
func trimTransparent(img *image.RGBA) (*image.RGBA, bool) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	minX, minY, maxX, maxY, n := w, h, -1, -1, 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if img.Pix[y*img.Stride+x*4+3] == 0 {
				continue
			}
			n++
			minX, minY = min(minX, x), min(minY, y)
			maxX, maxY = max(maxX, x), max(maxY, y)
		}
	}
	if n*100 < w*h || maxX < 0 {
		return nil, false
	}
	const pad = 2
	r := image.Rect(max(0, minX-pad), max(0, minY-pad), min(w, maxX+1+pad), min(h, maxY+1+pad))
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
	return out, true
}

// Blob is one connected drawn region found by FindBlobs.
type Blob struct {
	Box   [4]float64 // normalized [x0, y0, x1, y1]
	Area  float64    // fraction of the image
	Color color.RGBA // mean colour of the region
}

// FindBlobs finds up to maxBlobs drawn regions in a photo of a drawing:
// remove the background connected to the image border, then take 8-connected
// components of what remains, largest first. Regions under 0.4% of the image
// (specks, noise) are ignored. Boxes are padded slightly so cutouts keep
// their outline.
func FindBlobs(src image.Image, maxBlobs int) []Blob {
	img := Downscale(src, 256)
	removeBorderBackground(img)
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	// Pencil drawings are thin strokes: dilate the drawn mask so strokes
	// that belong to one figure join into one region before labelling.
	raw := make([]bool, w*h)
	for k := range raw {
		raw[k] = img.Pix[(k/w)*img.Stride+(k%w)*4+3] != 0
	}
	const reach = 3
	mask := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if !raw[y*w+x] {
				continue
			}
			for dy := -reach; dy <= reach; dy++ {
				for dx := -reach; dx <= reach; dx++ {
					if nx, ny := x+dx, y+dy; nx >= 0 && ny >= 0 && nx < w && ny < h {
						mask[ny*w+nx] = true
					}
				}
			}
		}
	}
	label := make([]int32, w*h)
	var blobs []Blob
	next := int32(0)
	stack := make([]int, 0, 1024)
	for start := 0; start < w*h; start++ {
		if label[start] != 0 || !mask[start] {
			continue
		}
		next++
		label[start] = next
		stack = append(stack[:0], start)
		minX, minY, maxX, maxY, n, area := w, h, -1, -1, 0, 0
		var r, g, b int
		for len(stack) > 0 {
			k := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x, y := k%w, k/w
			if raw[k] {
				o := y*img.Stride + x*4
				r, g, b, n = r+int(img.Pix[o]), g+int(img.Pix[o+1]), b+int(img.Pix[o+2]), n+1
				minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
			}
			area++
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := x+dx, y+dy
					if nx < 0 || ny < 0 || nx >= w || ny >= h {
						continue
					}
					nk := ny*w + nx
					if label[nk] == 0 && mask[nk] {
						label[nk] = next
						stack = append(stack, nk)
					}
				}
			}
		}
		// Extent (dilated area) decides significance; colour and box come
		// from the real strokes only.
		if n == 0 || float64(area)/float64(w*h) < 0.004 {
			continue
		}
		pad := 0.02
		blobs = append(blobs, Blob{
			Box: [4]float64{
				math.Max(0, float64(minX)/float64(w)-pad), math.Max(0, float64(minY)/float64(h)-pad),
				math.Min(1, float64(maxX+1)/float64(w)+pad), math.Min(1, float64(maxY+1)/float64(h)+pad),
			},
			Area:  float64(area) / float64(w*h),
			Color: color.RGBA{uint8(r / n), uint8(g / n), uint8(b / n), 255},
		})
	}
	sort.SliceStable(blobs, func(i, j int) bool { return blobs[i].Area > blobs[j].Area })
	if len(blobs) > maxBlobs {
		blobs = blobs[:maxBlobs]
	}
	return blobs
}

// ColorName names a colour coarsely (for labels when no model is used).
func ColorName(c color.RGBA) string {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l, d := (mx+mn)/2, mx-mn
	switch {
	case d < 0.12 && l < 0.2:
		return "black"
	case d < 0.12 && l > 0.85:
		return "white"
	case d < 0.12:
		return "gray"
	}
	var hue float64
	switch mx {
	case r:
		hue = math.Mod((g-b)/d, 6)
	case g:
		hue = (b-r)/d + 2
	default:
		hue = (r-g)/d + 4
	}
	hue *= 60
	if hue < 0 {
		hue += 360
	}
	switch {
	case hue < 15 || hue >= 345:
		if l > 0.7 {
			return "pink"
		}
		return "red"
	case hue < 40:
		if l < 0.45 {
			return "brown"
		}
		return "orange"
	case hue < 70:
		return "yellow"
	case hue < 170:
		return "green"
	case hue < 260:
		return "blue"
	case hue < 300:
		return "purple"
	default:
		return "pink"
	}
}

// AverageColor is the mean color of what is solid in a picture.
func AverageColor(img image.Image) color.RGBA {
	b := img.Bounds()
	step := max(1, max(b.Dx(), b.Dy())/100)
	var r, g, bl, n uint32
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A < 128 {
				continue
			}
			r, g, bl, n = r+uint32(c.R), g+uint32(c.G), bl+uint32(c.B), n+1
		}
	}
	if n == 0 {
		return color.RGBA{128, 128, 128, 255}
	}
	return color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255}
}

// Pixels returns a picture as straight-alpha pixels starting at 0, 0. It is
// the picture itself where it is that already.
func Pixels(img image.Image) *image.NRGBA {
	if p, ok := img.(*image.NRGBA); ok && p.Rect.Min == (image.Point{}) {
		return p
	}
	return toNRGBA(img)
}
