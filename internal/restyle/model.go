package restyle

import (
	"context"
	"fmt"
	"image"
	"image/color"
)

// ImageEditor is an image model that redraws a picture under control: it
// gets the creator's sprite, a control map of its outline and strokes and
// a prompt naming the style and what the sprite is, and returns the
// redrawn picture. Candidate backends are an edge- or scribble-conditioned
// diffusion model (ControlNet-style) or an instruction image editor. None
// is wired in this repository yet.
type ImageEditor interface {
	Edit(ctx context.Context, sprite, control image.Image, prompt string) (image.Image, error)
}

// Model restyles with an image model, then locks the answer to the
// creator's silhouette so the outline can never move, whatever the model
// drew. The guard (Apply) still measures the inner strokes and falls back
// when the model lost them. With no Editor it returns ErrNoModel.
type Model struct {
	Editor ImageEditor
}

func (Model) Name() string { return "model" }

func (m Model) Restyle(ctx context.Context, in Input) (*image.NRGBA, int, error) {
	if m.Editor == nil {
		return nil, 0, ErrNoModel
	}
	src := toNRGBA(in.Sprite)
	styled, err := m.Editor.Edit(ctx, src, ControlMap(src), Prompt(in))
	if err != nil {
		return nil, 0, fmt.Errorf("restyle model: %w", err)
	}
	tol := ToleranceFor(in.Style, src.Bounds())
	return LockToSilhouette(src, styled, 0, tol.Allowance), 0, nil
}

// Prompt is what the model is asked: the style, what the sprite is, and to
// keep its shape and features.
func Prompt(in Input) string {
	what := in.Label
	if what == "" {
		what = "the character"
	}
	look := map[string]string{
		"drawn":   "as the child drew it, cleaned up",
		"sticker": "as a glossy die-cut sticker with flat bright colours",
		"pixel":   "as chunky retro pixel art",
		"neon":    "as glowing neon tubes on a dark background",
	}[in.Style]
	if look == "" {
		look = "in the " + in.Style + " style"
	}
	return fmt.Sprintf("Redraw this child's drawing of %s %s. Keep exactly the same outline, pose and features (eyes, mouth, markings); do not add or remove parts. Transparent background.", what, look)
}

// ControlMap is the outline-and-strokes picture a conditioned model draws
// over: white edges on black.
func ControlMap(src *image.NRGBA) *image.Gray {
	b := src.Bounds()
	e := edges(src)
	out := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	for i, on := range e {
		if on {
			out.SetGray(i%b.Dx(), i/b.Dx(), color.Gray{Y: 255})
		}
	}
	return out
}
