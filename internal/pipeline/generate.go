package pipeline

import (
	"context"
	"fmt"
	"image"
	"strings"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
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
func (r *Runner) specifyWithRevisions(gameID string, req creative.SpecRequest, record func(*model.LLMUsage)) (*model.DesignDoc, error) {
	var doc *model.DesignDoc
	var problems []string
	for attempt := 0; attempt <= MaxSpecRevisions; attempt++ {
		if attempt > 0 {
			req.Previous, req.Problems = doc, problems
		}
		ctx, cancel := context.WithTimeout(context.Background(), specTimeout)
		next, usage, err := r.specifier.Specify(ctx, req)
		cancel()
		record(usage)
		if err != nil {
			return doc, fmt.Errorf("design generation failed: %w", err)
		}
		// Elements are the analysed source; a model must not rewrite them.
		// The display fields always restate the recipe.
		next.Elements = req.Elements
		creative.Describe(next)
		doc = next
		if problems = DesignProblems(doc, gameID); len(problems) == 0 {
			return doc, nil
		}
	}
	return doc, fmt.Errorf("design still invalid after %d revisions: %s", MaxSpecRevisions, strings.Join(problems, "; "))
}

// renderPlannedArt writes every sprite of the design's plan. A sprite whose
// element has a bounding box is cut out of the creator's stored drawing;
// anything that cannot be cut falls back to procedural art, so ART never
// fails on a bad box. cut receives the asset IDs taken from the drawing.
func (r *Runner) renderPlannedArt(gameID string, doc *model.DesignDoc, cut map[string]bool) {
	var src image.Image
	if raw, _, ok := r.store.GetArtifact(gameID, SourceArtifact); ok {
		if img, err := media.DecodeBounded(raw); err == nil {
			src = img
		}
	}
	boxes := map[string]*[4]float64{}
	for _, e := range doc.Elements {
		boxes[e.ID] = e.Box
	}
	for _, ref := range planArt(doc, gameID) {
		if src != nil && ref.ElementID != "" && boxes[ref.ElementID] != nil {
			if png, err := media.Cutout(src, *boxes[ref.ElementID]); err == nil {
				r.store.PutArtifact(gameID, ref.URI, png, "image/png")
				cut[ref.AssetID] = true
				continue
			}
		}
		data := media.SpritePNG(ref.Alt)
		if ref.Procedure == "star" {
			data = media.StarPNG()
		}
		r.store.PutArtifact(gameID, ref.URI, data, "image/png")
	}
}
