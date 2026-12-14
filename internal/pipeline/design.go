package pipeline

// Glue between a confirmed design and the game recipe compiler
// (internal/recipe). The model never writes IR; it writes a small recipe
// that recipe.Compile lowers to Game IR 1.2, so a design that passes
// DesignProblems always compiles to a valid, balanced game.

import (
	"fmt"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// spriteRef is one image the ART stage writes.
type spriteRef struct {
	AssetID   string
	URI       string
	Alt       string
	ElementID string // source element to cut out ("" = procedural)
	Procedure string // star | label (procedural renderer when not cut out)
}

// sceneryFor picks up to recipe.MaxScenery drawn elements that play no
// role in the recipe (backgrounds excluded), in drawing order, so every
// character the creator drew still appears in the game.
func sceneryFor(doc *model.DesignDoc) []recipe.Actor {
	r := doc.Recipe
	used := map[string]bool{r.Hero.Sprite: true}
	for _, a := range r.Goodies {
		used[a.Sprite] = true
	}
	for _, a := range r.Hazards {
		used[a.Sprite] = true
	}
	var out []recipe.Actor
	for _, e := range doc.Elements {
		if len(out) == recipe.MaxScenery {
			break
		}
		if used[e.ID] || e.Kind == "background" || !recipe.ValidSpriteID(e.ID) {
			continue
		}
		used[e.ID] = true
		out = append(out, recipe.Actor{Name: e.Label, Sprite: e.ID})
	}
	return out
}

// compileDesign compiles a recipe design. drawn lists asset IDs whose bytes
// were cut out of the creator's drawing (recorded as user_drawing).
func compileDesign(doc *model.DesignDoc, gameID string, drawn map[string]bool) (*recipe.Result, error) {
	if doc == nil || doc.Recipe == nil {
		return nil, fmt.Errorf("design has no recipe")
	}
	return recipe.Compile(doc.Recipe, recipe.Options{GameID: gameID, Drawn: drawn, Scenery: sceneryFor(doc)})
}

// planArt lists every sprite a design's game references, so ART, CODEGEN
// and PUBLISH cannot disagree. Recipe designs take the list from a dry
// compile (recipe sprite IDs are element IDs, so a drawn sprite is cut out
// of the element of the same ID); legacy designs keep the historical
// layout (el_1..el_4 and a star).
func planArt(doc *model.DesignDoc, gameID string) []spriteRef {
	if doc.Recipe == nil {
		return legacyArt(doc)
	}
	res, err := compileDesign(doc, gameID, nil)
	if err != nil {
		return nil
	}
	out := make([]spriteRef, 0, len(res.Sprites))
	for _, s := range res.Sprites {
		ref := spriteRef{AssetID: s.AssetID, URI: "sprites/" + s.AssetID + ".png", Alt: s.Name, Procedure: "label"}
		if s.FromDrawing {
			ref.ElementID = s.AssetID
		} else if s.Role == "goodie" {
			ref.Procedure = "star"
		}
		out = append(out, ref)
	}
	return out
}

func legacyArt(doc *model.DesignDoc) []spriteRef {
	var out []spriteRef
	for i, e := range doc.Elements {
		if i >= 4 {
			break
		}
		sid := fmt.Sprintf("el_%d", i+1)
		out = append(out, spriteRef{AssetID: sid, URI: "sprites/" + sid + ".png", Alt: e.Label, ElementID: e.ID, Procedure: "label"})
	}
	if len(doc.Elements) == 0 {
		out = append(out, spriteRef{AssetID: "player", URI: "sprites/el_1.png", Alt: "friendly player", Procedure: "label"})
	}
	return append(out, spriteRef{AssetID: "star", URI: "sprites/star.png", Alt: "collectible star", Procedure: "star"})
}
