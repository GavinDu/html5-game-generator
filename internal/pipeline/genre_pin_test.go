package pipeline

import (
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// A creator's genre and style picks win over whatever SPEC wrote, and
// choices that no longer fit the pinned genre fall back to its defaults.
func TestPinGenreAndStyle(t *testing.T) {
	doc := &model.DesignDoc{Recipe: &recipe.Recipe{Genre: "falling", Controls: "drag", Style: "pixel"}}
	pinGenreAndStyle(doc, "tap", "")
	if r := doc.Recipe; r.Genre != "tap" || r.Controls != "" || r.Style != "" {
		t.Fatalf("pinned tap: %+v", r)
	}

	doc = &model.DesignDoc{Recipe: &recipe.Recipe{Genre: "falling", Style: "pixel"}}
	pinGenreAndStyle(doc, "", "sticker")
	if r := doc.Recipe; r.Genre != "falling" || r.Style != "sticker" {
		t.Fatalf("pinned style: %+v", r)
	}

	doc = &model.DesignDoc{Recipe: &recipe.Recipe{Controls: "tap", Style: "neon"}}
	pinGenreAndStyle(doc, "", "")
	if r := doc.Recipe; r.Controls != "tap" || r.Style != "neon" {
		t.Fatalf("no picks must leave the recipe alone: %+v", r)
	}
	pinGenreAndStyle(nil, "tap", "neon") // no design, no panic
}
