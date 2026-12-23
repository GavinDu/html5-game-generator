package pipeline

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"log"
	"slices"
	"strings"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/restyle"
	"doodlequest/internal/templates"
	"doodlequest/internal/validator"
)

// specTimeout bounds one SPEC model call.
const specTimeout = 3 * time.Minute

// DesignProblems is the generation oracle for a design: recipe and design
// validation, then a dry-run recipe compile checked by the structural Game
// IR validator and every static experience check. Empty means the design
// is known to compile into a valid, balanced game. Every new game needs a
// recipe; a remix copies its parent's IR and is not checked here.
func DesignProblems(doc *model.DesignDoc, gameID string) []string {
	if p := creative.ValidateDesign(doc); len(p) > 0 {
		return p
	}
	if doc.Recipe == nil {
		return []string{"design has no game recipe"}
	}
	res, err := compileDesign(doc, gameID, nil)
	if err != nil {
		return []string{err.Error()}
	}
	ir := res.IR
	if err := gameir.Validate(ir); err != nil {
		return []string{"compiled Game IR is invalid: " + err.Error()}
	}
	return validator.ExperienceProblems(ir)
}

// specifyWithRevisions asks the specifier for a design and, while the
// oracle reports problems, asks it to revise (at most MaxSpecRevisions
// times). The creator only ever confirms a design that compiles.
func (r *Runner) specifyWithRevisions(specifier creative.Specifier, gameID string, req creative.SpecRequest, record func(*model.LLMUsage)) (*model.DesignDoc, error) {
	var doc *model.DesignDoc
	var problems []string
	for attempt := 0; attempt <= MaxSpecRevisions; attempt++ {
		if attempt > 0 {
			req.Previous, req.Problems = doc, problems
		}
		ctx, cancel := context.WithTimeout(context.Background(), specTimeout)
		next, usage, err := specifier.Specify(ctx, req)
		cancel()
		record(usage)
		if err != nil {
			return doc, fmt.Errorf("design generation failed: %w", err)
		}
		// Elements are the analysed source; a model must not rewrite them.
		// The display fields always restate the recipe.
		next.Elements = req.Elements
		pinGenreAndStyle(next, req.Genre, req.Style)
		// The creator's gist is the server's, never the specifier's, and
		// what it pins is applied whatever the specifier wrote.
		next.Gist = req.Gist
		creative.PinGist(next)
		creative.PinPlay(next, req.Play, req.Spare)
		if req.Title != "" && next.Recipe != nil {
			next.Recipe.Title = req.Title
		}
		creative.Describe(next)
		doc = next
		problems = append(DesignProblems(doc, gameID), creative.GistProblems(doc)...)
		if len(problems) == 0 {
			return doc, nil
		}
	}
	return doc, fmt.Errorf("design still invalid after %d revisions: %s", MaxSpecRevisions, strings.Join(problems, "; "))
}

// pinGenreAndStyle applies the creator's genre and style picks to a
// design's recipe whatever the specifier wrote, so the creator always gets
// the way to play and the look they chose. A style the specifier chose
// that does not suit the pinned genre is cleared to the genre's default,
// and so are controls the pinned genre does not accept.
func pinGenreAndStyle(doc *model.DesignDoc, genre, style string) {
	if doc == nil || doc.Recipe == nil || (genre == "" && style == "") {
		return
	}
	r := doc.Recipe
	if genre != "" {
		r.Genre = genre
	}
	g, ok := recipe.LookupGenre(r.Genre)
	if !ok {
		return
	}
	if r.Controls != "" && !slices.Contains(g.Controls, r.Controls) {
		r.Controls = ""
	}
	if style != "" {
		r.Style = style
	} else if r.Style != "" && !g.Suits(r.Style) {
		r.Style = ""
	}
}

// renderPlannedArt writes every sprite of the design's plan. A sprite whose
// element has a bounding box is cut out of the creator's stored drawing;
// anything that cannot be cut falls back to procedural art, so ART never
// fails on a bad box. cut receives the asset IDs taken from the drawing.
// Every sprite is then drawn in the recipe's style (restyled), keeping its
// outline and strokes; a sprite the style would lose stays as drawn.
func (r *Runner) renderPlannedArt(gameID string, doc *model.DesignDoc, cut map[string]bool) {
	style := recipe.StyleOf(doc.Recipe)
	sources := map[string]image.Image{}
	source := func(path string) image.Image {
		if img, ok := sources[path]; ok {
			return img
		}
		var img image.Image
		if raw, _, ok := r.store.GetArtifact(gameID, path); ok {
			if decoded, err := media.DecodeBounded(raw); err == nil {
				img = decoded
			}
		}
		sources[path] = img
		return img
	}
	boxes := map[string]*[4]float64{}
	refs := map[string]string{}
	for _, e := range doc.Elements {
		boxes[e.ID] = e.Box
		refs[e.ID] = e.SourceRef
	}
	for _, ref := range planArt(doc, gameID) {
		if data, ok := templates.SpriteFor(refs[ref.ElementID], style); ok {
			// Ready-made art comes in every style already.
			r.store.PutArtifact(gameID, ref.URI, data, "image/png")
			continue
		}
		var src image.Image
		if ref.ElementID != "" && boxes[ref.ElementID] != nil {
			// A kit picture's element is cut from its own picture; every
			// other element from the one source drawing.
			src = source(sourceArtifactFor(refs[ref.ElementID]))
		}
		if src != nil {
			if data, err := media.Cutout(src, *boxes[ref.ElementID]); err == nil {
				r.store.PutArtifact(gameID, ref.URI, r.restyleSprite(data, style, ref.Alt, gameID), "image/png")
				cut[ref.AssetID] = true
				continue
			}
		}
		r.renderProceduralSprite(gameID, ref, style)
	}
}

// renderProceduralSprite draws one planned sprite with no source art.
func (r *Runner) renderProceduralSprite(gameID string, ref spriteRef, style string) {
	// Progress bands are platform art, not the creator's characters: they
	// keep their colors in every style.
	switch ref.Procedure {
	case "band":
		r.store.PutArtifact(gameID, ref.URI, media.RainbowBandPNG(ref.Band), "image/png")
		return
	case "arch":
		r.store.PutArtifact(gameID, ref.URI, media.RainbowArchPNG(), "image/png")
		return
	case "path":
		r.store.PutArtifact(gameID, ref.URI, media.PathPNG(), "image/png")
		return
	}
	data := media.SpritePNG(ref.Alt)
	if ref.Procedure == "star" {
		data = media.StarPNG()
	}
	r.store.PutArtifact(gameID, ref.URI, r.restyleSprite(data, style, ref.Alt, gameID), "image/png")
}

// restyleSprite draws one sprite PNG in a style. "drawn" (every genre's
// default) returns the bytes untouched; any failure returns them as well,
// so restyling can never cost a game its art.
func (r *Runner) restyleSprite(data []byte, style, label, gameID string) []byte {
	if style == "" || style == "drawn" {
		return data
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	ctx := context.Background()
	in := restyle.Input{Sprite: img, Style: style, Label: label}
	var out restyle.Output
	if r.restyleEditor != nil {
		timeout := r.restyleTimeout
		if timeout <= 0 {
			timeout = restyle.DefaultEditTimeout
		}
		mctx, cancel := context.WithTimeout(ctx, timeout)
		out = restyle.Apply(mctx, restyle.Model{Editor: r.restyleEditor}, in)
		cancel()
		if out.FellBack {
			log.Printf("art: %s sprite %q: model restyle not used in %s style: %s", gameID, label, style, out.Reason)
		}
	}
	if r.restyleEditor == nil || out.FellBack {
		out = restyle.Apply(ctx, restyle.Procedural{}, in)
	}
	if out.FellBack {
		log.Printf("art: %s sprite %q stays as drawn in %s style: %s", gameID, label, style, out.Reason)
		return data
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out.Image); err != nil {
		return data
	}
	return buf.Bytes()
}
