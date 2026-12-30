package pipeline

// Glue between a confirmed design and the game recipe compiler
// (internal/recipe). The model never writes IR; it writes a small recipe
// that recipe.Compile lowers to Game IR 1.2, so a design that passes
// DesignProblems always compiles to a valid, balanced game.

import (
	"fmt"

	"doodlequest/internal/creative"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/templates"
)

// spriteRef is one image the ART stage writes.
type spriteRef struct {
	AssetID   string
	URI       string
	Alt       string
	ElementID string // source element to cut out ("" = procedural)
	Procedure string // character | photo | stock | bonus | backdrop | band | arch | path | prize (renderer when not cut out)
	Kind      string // the character's role, the surprise, or the scene
	Band      int    // rainbow band index for Procedure band
	Of        string // the asset a prize is made from
}

// sceneryFor picks the drawn elements shown as still scenery (see
// creative.SceneryFor).
func sceneryFor(doc *model.DesignDoc) []recipe.Actor { return creative.SceneryFor(doc) }

// compileDesign compiles a recipe design. drawn lists asset IDs whose bytes
// were cut out of the creator's drawing (recorded as user_drawing).
func compileDesign(doc *model.DesignDoc, gameID string, drawn map[string]bool) (*recipe.Result, error) {
	if doc == nil || doc.Recipe == nil {
		return nil, fmt.Errorf("design has no recipe")
	}
	return recipe.Compile(doc.Recipe, recipe.Options{GameID: gameID, Drawn: drawn, Platform: readyMadeArt(doc), Scenery: sceneryFor(doc)})
}

// readyMadeArt lists the design's elements that are ready-made template
// art, by ID (a recipe names a sprite by its element's ID).
func readyMadeArt(doc *model.DesignDoc) map[string]bool {
	out := map[string]bool{}
	for _, e := range doc.Elements {
		if templates.IsArt(e.SourceRef) {
			out[e.ID] = true
		}
	}
	return out
}

// keepReadyMadeArt puts back ready-made art that an edited design plays with
// but no longer lists: a client that shows a creator only what they drew
// sends only that back.
func keepReadyMadeArt(edited, designed *model.DesignDoc) {
	have := map[string]bool{}
	for _, e := range edited.Elements {
		have[e.ID] = true
	}
	els := append([]model.Element(nil), edited.Elements...)
	for _, e := range designed.Elements {
		if templates.IsArt(e.SourceRef) && !have[e.ID] {
			els = append(els, e)
		}
	}
	edited.Elements = els
}

// planArt lists every sprite a design's game references, so ART, CODEGEN
// and PUBLISH cannot disagree. Recipe designs take the list from a dry
// compile (recipe sprite IDs are element IDs, so a drawn sprite is cut out
// of the element of the same ID).
func planArt(doc *model.DesignDoc, gameID string) []spriteRef {
	if doc == nil || doc.Recipe == nil {
		return nil
	}
	res, err := compileDesign(doc, gameID, nil)
	if err != nil {
		return nil
	}
	out := make([]spriteRef, 0, len(res.Sprites))
	for _, s := range res.Sprites {
		ref := spriteRef{AssetID: s.AssetID, URI: s.URI(), Alt: s.Name, Procedure: "character", Kind: s.Role}
		switch {
		case s.Role == "progress":
			ref.Procedure, ref.Band = "band", s.Band
		case s.Role == "progress-arch":
			ref.Procedure = "arch"
		case s.Role == "progress-path":
			ref.Procedure = "path"
		case s.Role == "backdrop":
			ref.Procedure, ref.Kind = "backdrop", doc.Recipe.Scene
			if s.Scene != "" {
				ref.Kind = s.Scene // one of an adventure's places
			}
		case s.Role == "photo":
			ref.Procedure, ref.Kind, ref.ElementID = "photo", doc.Recipe.Scene, s.AssetID
		case s.Role == "prize":
			ref.Procedure, ref.Of = "prize", s.Of
		case s.Role == "bonus":
			ref.Procedure, ref.Kind = "bonus", doc.Recipe.Bonus
		case s.FromDrawing:
			ref.ElementID = s.AssetID
		case s.Role == "prop" || s.Role == "keeper":
			ref.Procedure = "stock"
		}
		out = append(out, ref)
	}
	return out
}

// plannedSounds lists the sound effects a design's compiled IR plays.
func plannedSounds(doc *model.DesignDoc, gameID string) []string {
	if doc == nil || doc.Recipe == nil {
		return nil
	}
	res, err := compileDesign(doc, gameID, nil)
	if err != nil {
		return nil
	}
	return res.Sounds
}
