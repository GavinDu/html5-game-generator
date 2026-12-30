package templates

import (
	"bytes"
	"context"
	"embed"
	"image/png"
	"strconv"
	"strings"
	"sync"

	"doodlequest/internal/recipe"
	"doodlequest/internal/restyle"
)

// art holds each item's drawing (.svg) and the pictures games use, both
// rendered from it by tools/template-art/render.py: .png as drawn and
// .neon.png as glowing tubes.
//
//go:embed art/*/*.png
var art embed.FS

// refPrefix marks an element whose sprite is ready-made art.
const refPrefix = "template:"

// IsArt reports whether an element's SourceRef names ready-made art.
func IsArt(sourceRef string) bool { return strings.HasPrefix(sourceRef, refPrefix) }

// SpriteFor returns the PNG of an element that came from a pack, drawn in
// a style. ok is false for any other element.
func SpriteFor(sourceRef, style string) ([]byte, bool) { return SpriteForAcross(sourceRef, style, 0) }

// SpriteForAcross is SpriteFor in so many squares (SpriteAcross).
func SpriteForAcross(sourceRef, style string, across int) ([]byte, bool) {
	ref, found := strings.CutPrefix(sourceRef, refPrefix)
	pack, item, two := strings.Cut(ref, "/")
	if !found || !two {
		return nil, false
	}
	return SpriteAcross(pack, item, style, across)
}

var styled sync.Map // "style/pack/item" -> []byte

// Sprite returns one item's PNG in a style ("" and "drawn" are the art as
// drawn). Styles are drawn procedurally, never by a paid model, so what a
// creator sees while picking is exactly what their game shows. Only items
// of the catalog are drawn, so the cache is bounded by packs times styles.
func Sprite(pack, item, style string) ([]byte, bool) { return SpriteAcross(pack, item, style, 0) }

// SpriteAcross is Sprite with the pixel look made of so many squares from
// side to side (restyle.Input.Across).
func SpriteAcross(pack, item, style string, across int) ([]byte, bool) {
	if style != "pixel" {
		across = 0
	}
	if _, known := byRef[pack+"/"+item]; !known {
		return nil, false
	}
	data, err := art.ReadFile("art/" + pack + "/" + item + ".png")
	if err != nil {
		return nil, false
	}
	if style == "" || style == "drawn" {
		return data, true
	}
	if _, ok := recipe.LookupStyle(style); !ok {
		return nil, false
	}
	across = max(0, min(across, 96)) // which also bounds the cache
	key := style + strconv.Itoa(across) + "/" + pack + "/" + item
	if v, ok := styled.Load(key); ok {
		return v.([]byte), true
	}
	if out, err := art.ReadFile("art/" + pack + "/" + item + "." + style + ".png"); err == nil {
		data = out
	} else if out, ok := draw(data, style, item, across); ok {
		data = out
	}
	styled.Store(key, data)
	return data, true
}

// draw restyles one item. ok is false when the style would lose the art's
// features, and the art is then used as drawn.
func draw(data []byte, style, label string, across int) ([]byte, bool) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	out := restyle.Apply(context.Background(), restyle.Procedural{}, restyle.Input{Sprite: img, Style: style, Label: label, Across: float64(across)})
	if out.FellBack {
		return nil, false
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out.Image); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}
