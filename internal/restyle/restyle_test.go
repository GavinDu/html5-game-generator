package restyle

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// kidSprites loads the real kid-drawn sprites shipped in the inventory.
func kidSprites(t *testing.T) map[string]*image.NRGBA {
	t.Helper()
	paths, err := filepath.Glob("../../inventory/*/assets/*.png.b64")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no inventory sprites: %v", err)
	}
	out := map[string]*image.NRGBA{}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		img, err := png.Decode(bytes.NewReader(dec))
		if err != nil {
			continue // not every asset is a sprite
		}
		n := toNRGBA(img)
		area := 0
		for _, on := range opaqueMask(n) {
			if on {
				area++
			}
		}
		if area < 400 || strings.HasPrefix(filepath.Base(p), "bg") {
			continue // tiny particles have no outline worth keeping; backgrounds are not restyled
		}
		out[filepath.Base(filepath.Dir(filepath.Dir(p)))+"/"+filepath.Base(p)] = n
	}
	if len(out) < 8 {
		t.Fatalf("only %d usable sprites", len(out))
	}
	return out
}

// Every procedural style keeps the outline and the inner strokes of the
// real kid drawings it restyles. A heavily textured crayon drawing may be
// one the guard refuses for a style (it then plays as drawn), but the
// guard must accept nearly all of them, and every clean drawing.
func TestProceduralStylesKeepOutlineAndStrokes(t *testing.T) {
	sprites := kidSprites(t)
	for _, style := range []string{"drawn", "sticker", "pixel", "neon"} {
		passed := 0
		for name, sp := range sprites {
			out := Apply(context.Background(), Procedural{}, Input{Sprite: sp, Style: style, Label: name})
			if out.FellBack {
				t.Logf("%s in %s plays as drawn: %s", name, style, out.Reason)
				if style == "drawn" || strings.Contains(name, "penguin") || strings.Contains(name, "star") {
					t.Errorf("%s in %s must not fall back: %s", name, style, out.Reason)
				}
				if !bytes.Equal(out.Image.Pix, sp.Pix) {
					t.Errorf("%s in %s: a fallback must be the sprite as drawn", name, style)
				}
				continue
			}
			passed++
			b := sp.Bounds()
			if got := out.Image.Bounds(); got.Dx() != b.Dx()+2*out.Pad || got.Dy() != b.Dy()+2*out.Pad {
				t.Errorf("%s in %s: size %v, want %dx%d plus pad %d", name, style, got, b.Dx(), b.Dy(), out.Pad)
			}
			if style == "drawn" && !bytes.Equal(out.Image.Pix, sp.Pix) {
				t.Errorf("%s: drawn must be the sprite as drawn", name)
			}
			if style != "drawn" && bytes.Equal(out.Image.Pix, sp.Pix) {
				t.Errorf("%s in %s changed nothing", name, style)
			}
		}
		if passed*10 < len(sprites)*8 {
			t.Errorf("%s restyled only %d of %d drawings", style, passed, len(sprites))
		}
	}
}

func TestProceduralIsDeterministic(t *testing.T) {
	for _, sp := range kidSprites(t) {
		for _, style := range []string{"sticker", "pixel", "neon"} {
			a := Apply(context.Background(), Procedural{}, Input{Sprite: sp, Style: style})
			b := Apply(context.Background(), Procedural{}, Input{Sprite: sp, Style: style})
			if !bytes.Equal(a.Image.Pix, b.Image.Pix) {
				t.Fatalf("%s is not deterministic", style)
			}
		}
		return
	}
}

// broken is a restyler that ruins the sprite in a chosen way.
type broken struct{ how string }

func (b broken) Name() string { return "broken-" + b.how }

func (b broken) Restyle(_ context.Context, in Input) (*image.NRGBA, int, error) {
	src := toNRGBA(in.Sprite)
	out := image.NewNRGBA(src.Bounds())
	bb := src.Bounds()
	for y := 0; y < bb.Dy(); y++ {
		for x := 0; x < bb.Dx(); x++ {
			c := src.NRGBAAt(x, y)
			switch b.how {
			case "blob": // fills the whole frame: outline gone
				out.SetNRGBA(x, y, color.NRGBA{200, 120, 40, 255})
			case "shrink": // keeps only the middle: outline gone
				if x > bb.Dx()/3 && x < 2*bb.Dx()/3 && c.A >= alphaOpaque {
					out.SetNRGBA(x, y, c)
				}
			case "flat": // keeps the silhouette but paints over every stroke
				if c.A >= alphaOpaque {
					out.SetNRGBA(x, y, color.NRGBA{240, 200, 120, 255})
				}
			}
		}
	}
	return out, 0, nil
}

// The guard catches a restyle that loses the outline or the strokes and
// gives the creator's sprite back as drawn.
func TestGuardFallsBackWhenOutlineOrStrokesAreLost(t *testing.T) {
	var sp *image.NRGBA
	for name, s := range kidSprites(t) {
		if strings.Contains(name, "bear") {
			sp = s
		}
	}
	if sp == nil {
		t.Fatal("bear sprite missing")
	}
	for how, want := range map[string]string{"blob": "outside the outline", "shrink": "lost the outline", "flat": "lost inner strokes"} {
		out := Apply(context.Background(), broken{how}, Input{Sprite: sp, Style: "sticker"})
		if !out.FellBack || !strings.Contains(out.Reason, want) {
			t.Errorf("%s: fellBack=%v reason=%q (%+v)", how, out.FellBack, out.Reason, out.Fidelity)
		}
		if !bytes.Equal(out.Image.Pix, sp.Pix) {
			t.Errorf("%s: fallback must be the sprite as drawn", how)
		}
	}
}

// fakeEditor stands in for an image model.
type fakeEditor struct {
	draw func(src *image.NRGBA) image.Image
	err  error
}

func (f fakeEditor) Edit(_ context.Context, sprite, control image.Image, prompt string) (image.Image, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.draw(sprite.(*image.NRGBA)), nil
}

// With no model, the chain keeps the procedural look; a model that
// redraws faithfully is used; a model that paints outside the lines is
// locked to the silhouette; a model that drops the features is refused.
func TestModelSeamAndChain(t *testing.T) {
	var sp *image.NRGBA
	for name, s := range kidSprites(t) {
		if strings.Contains(name, "bear") {
			sp = s
		}
	}
	in := Input{Sprite: sp, Style: "neon", Label: "bear"}

	if out := Chain(context.Background(), in, Model{}, Procedural{}); out.FellBack || out.Restyler != "procedural" {
		t.Fatalf("no model: %+v", out)
	}
	if _, _, err := (Model{}).Restyle(context.Background(), in); !errors.Is(err, ErrNoModel) {
		t.Fatalf("err = %v", err)
	}

	faithful := fakeEditor{draw: func(src *image.NRGBA) image.Image { return neon(study(src)) }}
	if out := Chain(context.Background(), in, Model{Editor: faithful}, Procedural{}); out.FellBack || out.Restyler != "model" {
		t.Fatalf("faithful model: %+v", out)
	}

	// A model answer that also paints a frame-filling background: the lock
	// clears everything outside the silhouette, so no spill reaches the game.
	messy := fakeEditor{draw: func(src *image.NRGBA) image.Image {
		n := neon(study(src))
		for i := 3; i < len(n.Pix); i += 4 {
			if n.Pix[i] < alphaOpaque {
				n.Pix[i-3], n.Pix[i-2], n.Pix[i-1], n.Pix[i] = 30, 30, 30, 255
			}
		}
		return n
	}}
	out := Apply(context.Background(), Model{Editor: messy}, in)
	if out.FellBack || out.Fidelity.Spill > 0 {
		t.Fatalf("messy model must be locked to the outline: %+v", out)
	}

	blank := fakeEditor{draw: func(src *image.NRGBA) image.Image {
		return image.NewUniform(color.NRGBA{250, 250, 250, 255})
	}}
	if out := Chain(context.Background(), in, Model{Editor: blank}, Procedural{}); out.Restyler != "procedural" || out.FellBack {
		t.Fatalf("a model that drops the features must give way to procedural: %+v", out)
	}

	if out := Apply(context.Background(), Model{Editor: fakeEditor{err: errors.New("timeout")}}, in); !out.FellBack {
		t.Fatalf("model error must fall back: %+v", out)
	}
}

func TestPromptNamesStyleAndMeaning(t *testing.T) {
	p := Prompt(Input{Style: "pixel", Label: "kitten"})
	for _, want := range []string{"kitten", "pixel art", "same outline"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt %q misses %q", p, want)
		}
	}
}
