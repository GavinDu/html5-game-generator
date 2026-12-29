package pipeline

// Recipe remixes. A published game keeps the recipe its Game IR was
// compiled from (model.Game.Recipe). A remix of such a game starts from
// that recipe, applies the creator's changes (genre, style, pace, goal,
// lives, risk, controls) and runs the same recipe path a new game runs:
// the oracle, a compile, the experience checks. So a remix can change how
// the game plays, not only how it looks, and can never publish a game a
// new recipe could not.
//
// Art is reused from the parent's published package, never from its
// private source drawing: a sprite the parent published is copied (and
// restyled when the remix picks another style); only a sprite the parent
// never had (a new progress picture, say) is drawn procedurally.

import (
	"fmt"
	"hash/fnv"
	"strings"
	"unicode/utf8"

	"doodlequest/internal/creative"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/templates"
)

// remixTitleRunes is the recipe title limit.
const remixTitleRunes = 60

// RemixRecipe returns the parent's recipe with a remix's changes applied.
// genre and style are the creator's picks (empty keeps the parent's).
// The parent recipe is not changed. The result may not pass Check; call
// RemixRecipeProblems to find out.
func RemixRecipe(parent *recipe.Recipe, parentTitle, genre, style string, ch *model.RecipeChanges) *recipe.Recipe {
	r := parent.Clone()
	if r == nil {
		return nil
	}
	title := strings.TrimSpace(parentTitle)
	if title == "" {
		title = r.Title
	}
	if !strings.HasPrefix(title, "Remix: ") {
		title = "Remix: " + title
	}
	r.Title = clipRunes(title, remixTitleRunes)
	genreChanged := genre != "" && genre != recipeGenre(parent)
	doc := &model.DesignDoc{Recipe: r}
	pinGenreAndStyle(doc, genre, style)
	if recipe.StyleOf(r) != recipe.StyleOf(parent) {
		// The parent's background was chosen for its own look.
		r.Sky = ""
	}
	if ch != nil {
		if ch.Pace != "" {
			r.Pace = ch.Pace
		}
		if ch.Goal != 0 {
			r.Goal = ch.Goal
		}
		if ch.Lives != 0 {
			r.Lives = ch.Lives
		}
		if ch.Risk != "" {
			r.Risk = ch.Risk
		}
		if ch.Controls != "" {
			r.Controls = ch.Controls
		}
	}
	if genreChanged {
		// The parent's words describe its old way to play; the genre's
		// defaults describe the new one.
		r.Hint = ""
		r.Pitch = ""
		if r.Genre != recipe.DefaultGenre {
			// Only falling games have a progress picture.
			r.Progress = ""
		}
		// A journey is only for an adventure, and starts where its scene does.
		r.Trail = nil
		r.FillTrail()
		// Nor does a level drawn for one way to play fit another.
		redrawLevel(r)
	}
	if ch != nil && ch.Goal != 0 {
		r.Goal = ch.Goal
		if len(r.Acts) > 0 && len(r.Check()) > 0 {
			r.Acts = nil // too short a round for a drawn level
		}
	}
	return r
}

// redrawLevel gives a recipe a level for its new way to play, the same one
// every time.
func redrawLevel(r *recipe.Recipe) {
	r.Acts = nil
	if r.Mechanic() != "survive" {
		r.Goal = min(r.Goal, recipe.MaxCatchGoal)
	}
	seed := fnv.New64a()
	seed.Write([]byte(r.Title + r.Genre))
	creative.OwnLevel(&model.DesignDoc{Recipe: r}, creative.SpecRequest{Genre: r.Genre, Style: r.Style}, int64(seed.Sum64()>>8))
}

// RemixRecipeProblems reports why a remix recipe cannot become a game,
// worded for the creator. Empty means it compiles to a valid, balanced
// game.
func RemixRecipeProblems(r *recipe.Recipe, elements []model.Element, gameID string) []string {
	if r == nil {
		return []string{"the parent game has no recipe"}
	}
	return DesignProblems(&model.DesignDoc{Recipe: r, Elements: elements}, gameID)
}

// remixRecipeDesign is the SPEC result of a recipe remix: no model call.
func remixRecipeDesign(parent *model.Game, opts StartOptions) *model.DesignDoc {
	r := RemixRecipe(parent.Recipe, parent.Title, opts.Genre, opts.Style, opts.RecipeChanges)
	mood := "adventurous"
	if parent.Manifest != nil && parent.Manifest.Assets.Music.Mood != "" {
		mood = parent.Manifest.Assets.Music.Mood
	}
	doc := &model.DesignDoc{
		Elements:  append([]model.Element(nil), parent.Elements...),
		MusicMood: mood,
		Recipe:    r,
	}
	describeRemix(doc, parent)
	return doc
}

// describeRemix restates the design's display fields from its recipe; a
// recipe with no pitch gets one that names the parent.
func describeRemix(doc *model.DesignDoc, parent *model.Game) {
	if doc.Recipe != nil && strings.TrimSpace(doc.Recipe.Pitch) == "" {
		doc.Recipe.Pitch = clipRunes(fmt.Sprintf("A remix of %s.", strings.TrimSpace(parent.Title)), 200)
	}
	creative.Describe(doc)
}

// isRecipeRemix reports whether a remix runs the recipe path: the parent
// kept its recipe and the design still carries one.
func isRecipeRemix(parent *model.Game, doc *model.DesignDoc) bool {
	return parent != nil && parent.Recipe != nil && doc != nil && doc.Recipe != nil
}

// renderRemixArt writes every sprite a recipe remix's plan needs. A sprite
// the parent published is copied, and restyled when the remix's style is
// not the parent's; anything else is drawn procedurally. cut receives the
// sprites the parent took from its creator's drawing, so the remix's
// manifest keeps crediting them as user art.
func (r *Runner) renderRemixArt(gameID string, parent *model.Game, doc *model.DesignDoc, cut map[string]bool, out artFiles) {
	style := recipe.StyleOf(doc.Recipe)
	parentStyle := recipe.StyleOf(parent.Recipe)
	drawn := map[string]bool{}
	if parent.Manifest != nil {
		for _, s := range parent.Manifest.Assets.Sprites {
			if s.Source == "user_drawing" {
				drawn[s.ID] = true
			}
		}
	}
	refs := map[string]string{}
	for _, e := range doc.Elements {
		refs[e.ID] = e.SourceRef
	}
	for _, ref := range planArt(doc, gameID) {
		if data, ok := templates.SpriteFor(refs[ref.ElementID], style); ok {
			out.put(ref.URI, data, "image/png")
			continue
		}
		if ref.Procedure == "backdrop" || ref.Procedure == "stock" {
			// Drawn for the remix's own look, never restyled.
			r.renderProceduralSprite(gameID, ref, style, out)
			continue
		}
		if data, ct, ok := r.store.GetArtifact(parent.ID, ref.URI); ok {
			if ref.Procedure == "photo" && style != parentStyle {
				if img, err := media.DecodeBounded(data); err == nil {
					data = media.PhotoScene(img, style)
				}
			}
			character := ref.Procedure != "photo" && ref.Procedure != "band" && ref.Procedure != "arch" && ref.Procedure != "path"
			if character && style != parentStyle {
				data = r.restyleSprite(data, style, ref.Alt, gameID, drawn[ref.AssetID])
			}
			out.put(ref.URI, data, ct)
			if drawn[ref.AssetID] {
				cut[ref.AssetID] = true
			}
			continue
		}
		r.renderProceduralSprite(gameID, ref, style, out)
	}
}

func recipeGenre(r *recipe.Recipe) string {
	if r == nil || r.Genre == "" {
		return "falling"
	}
	return r.Genre
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n]))
}
