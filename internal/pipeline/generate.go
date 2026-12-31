package pipeline

import (
	"bytes"
	"context"
	"fmt"
	"hash/fnv"
	"image"
	"image/png"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/restyle"
	"doodlequest/internal/store"
	"doodlequest/internal/templates"
	"doodlequest/internal/validator"
)

// readTimeout bounds reading one picture.
const readTimeout = time.Minute

// DefaultGapTimeout bounds the one model call a game may make. A creator
// waits for it, so it is short: past it the game ships as the rules
// designed it.
const DefaultGapTimeout = 20 * time.Second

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

// design makes the game's design. The specifier's rules write it and the
// creator's answers are pinned on it, so it is a playable game before
// anything else happens; then the gap filler, when there is one, is asked
// once for what the creator left open. A filled design is used only if it
// passes the same checks. With a designer (ConfigureDesigner) the best of
// several designs is used instead, picks alone included.
func (r *Runner) design(specifier creative.Specifier, gameID string, req creative.SpecRequest, readyMade bool, record func(*model.LLMUsage)) (*model.DesignDoc, error) {
	doc, err := r.rulesDesign(gameID, specifier, req, record)
	if err != nil {
		return doc, err
	}
	filled := doc
	if r.designer != nil || r.gapFiller == nil && r.designs.Drawn > 0 && r.designs.Play != nil {
		if best := r.designBest(gameID, doc, req, record); best != nil {
			return best, nil
		}
	} else if !readyMade {
		filled = r.fillGaps(gameID, doc, req, record)
	}
	var problems []string
	for _, d := range []*model.DesignDoc{filled, doc} {
		fairLevel(d, req, gameID)
		dressCast(d)
		creative.Describe(d)
		if problems = append(DesignProblems(d, gameID), creative.GistProblems(d)...); len(problems) == 0 {
			return d, nil
		}
		if d != doc {
			log.Printf("spec: %s: gap filling not used: %s", gameID, strings.Join(problems, "; "))
		}
	}
	return doc, fmt.Errorf("design is invalid: %s", strings.Join(problems, "; "))
}

// fillGaps asks the gap filler, once, for what the creator left open, and
// returns the design with its answer applied. With no filler, nothing open,
// an error or no answer in time it returns the design as it is.
func (r *Runner) fillGaps(gameID string, doc *model.DesignDoc, req creative.SpecRequest, record func(*model.LLMUsage)) *model.DesignDoc {
	if r.gapFiller == nil {
		return doc
	}
	gaps, open := r.findGaps(gameID, doc, req)
	if !open {
		return doc
	}
	timeout := r.gapTimeout
	if timeout <= 0 {
		timeout = DefaultGapTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	fill, usage, err := r.gapFiller.FillGaps(ctx, gaps)
	record(usage)
	if err != nil {
		log.Printf("spec: %s: gap filling skipped: %v", gameID, err)
		return doc
	}
	return creative.ApplyGapFill(doc, gaps, fill)
}

// rulesDesign is the game the rules make, with the creator's answers pinned
// on it.
func (r *Runner) rulesDesign(gameID string, specifier creative.Specifier, req creative.SpecRequest, record func(*model.LLMUsage)) (*model.DesignDoc, error) {
	doc, usage, err := specifier.Specify(context.Background(), req)
	record(usage)
	if err != nil {
		return doc, fmt.Errorf("design generation failed: %w", err)
	}
	doc.Elements = req.Elements
	pinGenreAndStyle(doc, req.Genre, req.Style)
	// The creator's gist is the server's, never the specifier's, and what
	// it pins is applied whatever the specifier wrote.
	doc.Gist = req.Gist
	creative.PinGist(doc)
	creative.PinPlay(doc, req.Play, req.Spare)
	creative.PinFeel(doc, req.Feel)
	if doc.Recipe != nil {
		if req.Title != "" {
			doc.Recipe.Title = req.Title
		}
		if req.Scene != "" {
			doc.Recipe.Scene = req.Scene
		}
	}
	creative.PinAdventure(doc, req)
	creative.PinJourney(doc, req.Journey, req.Feel.Length)
	seed := fnv.New64a()
	seed.Write([]byte(gameID))
	creative.OwnLevel(doc, req, int64(seed.Sum64()>>8))
	return doc, nil
}

// findGaps marks what the creator left open, with their pictures.
func (r *Runner) findGaps(gameID string, doc *model.DesignDoc, req creative.SpecRequest) (creative.GapRequest, bool) {
	return creative.FindGaps(doc, req, func(ref string) []byte {
		raw, ct, _ := r.store.GetArtifact(gameID, sourceArtifactFor(ref))
		if ct == "image/png" { // a picture that came cut out
			img, err := media.DecodeBounded(raw)
			if err != nil {
				return nil
			}
			return media.EncodeJPEG(media.OnWhite(img), 85)
		}
		return raw
	})
}

// dressCast gives what a creator only named its ready-made art, when the
// cast has it: "a cat who catches fish" plays with the drawn cat and fish.
// What they drew or photographed is never replaced.
func dressCast(doc *model.DesignDoc) {
	if doc == nil || doc.Recipe == nil {
		return
	}
	els := append([]model.Element(nil), doc.Elements...)
	at := map[string]int{}
	for i, e := range els {
		at[e.ID] = i
	}
	used := map[string]bool{}
	dress := func(a *recipe.Actor) {
		art, ok := templates.ArtFor(a.Name)
		if !ok {
			return
		}
		if i, ok := at[a.Sprite]; ok {
			if els[i].Box == nil && els[i].SourceRef == "" {
				els[i].SourceRef = art.Element(a.Name).SourceRef
			}
			return
		}
		if e := art.Element(a.Name); a.Sprite == "" && !used[e.ID] {
			if _, taken := at[e.ID]; taken {
				return
			}
			used[e.ID] = true
			a.Sprite = e.ID
			els = append(els, e)
		}
	}
	dress(&doc.Recipe.Hero)
	for i := range doc.Recipe.Goodies {
		dress(&doc.Recipe.Goodies[i])
	}
	for i := range doc.Recipe.Hazards {
		dress(&doc.Recipe.Hazards[i])
	}
	for _, k := range doc.Recipe.Keepers() {
		dress(k)
	}
	doc.Elements = els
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

// artFiles is what ART makes for one game, stored together at the end.
type artFiles map[string]store.Artifact

func (f artFiles) put(name string, data []byte, contentType string) {
	f[name] = store.Artifact{Data: data, ContentType: contentType}
}

// putSounds adds a game's music and sound effects.
func (f artFiles) putSounds(doc *model.DesignDoc, gameID string) {
	f.put("audio/theme.wav", media.MusicWAV(doc.MusicMood), "audio/wav")
	for _, id := range plannedSounds(doc, gameID) {
		f.put(recipe.SoundURI(id), media.SFXWAV(id), "audio/wav")
	}
}

// renderPlannedArt writes every sprite of the design's plan. A sprite whose
// element has a bounding box is cut out of the creator's stored drawing;
// anything that cannot be cut falls back to procedural art, so ART never
// fails on a bad box. cut receives the asset IDs taken from the drawing.
// Every sprite is then drawn in the recipe's style (restyled), keeping its
// outline and strokes; a sprite the style would lose stays as drawn.
func (r *Runner) renderPlannedArt(gameID string, doc *model.DesignDoc, cut map[string]bool, out artFiles) {
	style := recipe.StyleOf(doc.Recipe)
	sources := map[string]image.Image{}
	// open decodes a stored picture once, at most so large.
	open := func(path string, edge int) image.Image {
		key := fmt.Sprint(path, edge)
		if img, ok := sources[key]; ok {
			return img
		}
		var img image.Image
		if raw, _, ok := r.store.GetArtifact(gameID, path); ok {
			if decoded, err := media.DecodeBounded(raw); err == nil {
				img = decoded
				if b := img.Bounds(); max(b.Dx(), b.Dy()) > edge {
					img = media.Downscale(img, edge)
				}
			}
		}
		sources[key] = img
		return img
	}
	// A thing is cut out of the size it was found in; a place takes all there
	// is.
	source := func(ref spriteRef, from string) image.Image {
		if ref.Procedure != "photo" {
			return open(sourceArtifactFor(from), media.ReadMaxEdge)
		}
		if contentRefPattern.MatchString(from) {
			if img := open(ContentPlaceArtifact(from), media.PlaceMaxEdge); img != nil {
				return img
			}
		}
		return open(sourceArtifactFor(from), media.PlaceMaxEdge)
	}
	boxes := map[string]*[4]float64{}
	refs := map[string]string{}
	finish := map[string]media.Finish{}
	for _, e := range doc.Elements {
		finish[e.ID] = media.Finish{Person: e.Figure, Name: e.Label, Scene: doc.Recipe.Scene, Face: e.Face && e.ID == doc.Recipe.Hero.Sprite}
		boxes[e.ID] = e.Box
		refs[e.ID] = e.SourceRef
	}
	art := r.easel(gameID, style, doc, out)
	var places sync.WaitGroup
	var placed sync.Mutex
	scenes := artFiles{}
	defer func() {
		places.Wait()
		maps.Copy(out, scenes)
	}()
	// A place is the most work, and nothing waits for it: it is painted while
	// the rest is drawn.
	place := func(uri, contentType string, paint func() []byte) {
		places.Go(func() {
			data := paint()
			placed.Lock()
			defer placed.Unlock()
			scenes.put(uri, data, contentType)
		})
	}
	for _, ref := range planArt(doc, gameID) {
		if art.readyMade(ref, refs[ref.ElementID]) {
			// Ready-made art comes in every style already.
			continue
		}
		if ref.Procedure == "prize" {
			art.prize(ref)
			cut[ref.AssetID] = cut[ref.Of]
			continue
		}
		if ref.Procedure == "backdrop" && media.HasBackdrop(ref.Kind, style) {
			place(ref.URI, "image/png", func() []byte { data, _ := media.BackdropPNG(ref.Kind, style); return data })
			continue
		}
		var src image.Image
		if ref.ElementID != "" && boxes[ref.ElementID] != nil {
			// A kit picture's element is cut from its own picture; every
			// other element from the one source drawing.
			src = source(ref, refs[ref.ElementID])
		}
		if src != nil && ref.Procedure == "photo" {
			place(ref.URI, "image/jpeg", func() []byte { return media.PhotoScene(src, style) })
			cut[ref.AssetID] = true
			continue
		} else if src != nil {
			// Whatever the photo cut off is finished here: no game shows half
			// of somebody.
			if data, how, err := media.WholeSprite(src, *boxes[ref.ElementID], finish[ref.ElementID]); err == nil {
				if from := refs[ref.ElementID]; how != media.FinishedWhole && contentRefPattern.MatchString(from) {
					if whole := media.WholePicture(src, finish[ref.ElementID]); whole != nil {
						out.put(ContentWholeArtifact(from), whole, "image/png")
					}
				}
				photo := media.IsCutout(src) || media.IsPhoto(src)
				art.sprite(ref, data, photo)
				cut[ref.AssetID] = true
				continue
			}
		}
		art.procedural(ref)
	}
}

// procedural draws one planned sprite with no source art.
func (e *easel) procedural(ref spriteRef) {
	style, out := e.style, e.out
	// Progress bands and backdrops are platform art, not the creator's
	// characters: bands keep their colors, and a scene is painted in every
	// style already.
	switch ref.Procedure {
	case "stock":
		// Ready-made art by name; a place that asks for something nobody
		// drew yet still gets a character.
		if art, ok := templates.ArtFor(ref.Alt); ok {
			if data, ok := templates.SpriteAcross(art.Dir, art.ID, style, e.across(ref.AssetID)); ok {
				drawn, _ := templates.Sprite(art.Dir, art.ID, "drawn")
				e.stock(ref, data, drawn)
				return
			}
		}
	case "band":
		out.put(ref.URI, media.RainbowBandPNG(ref.Band), "image/png")
		return
	case "arch":
		out.put(ref.URI, media.RainbowArchPNG(), "image/png")
		return
	case "path":
		out.put(ref.URI, media.PathPNG(), "image/png")
		return
	case "backdrop":
		if data, ok := media.BackdropPNG(ref.Kind, style); ok {
			out.put(ref.URI, data, "image/png")
		}
		return
	case "photo":
		// The picture is gone (it cannot be read any more): the painted
		// scene it stood in for.
		data, ok := media.BackdropPNG(ref.Kind, style)
		if !ok {
			data, _ = media.BackdropPNG("sky", style)
		}
		if img, err := png.Decode(bytes.NewReader(data)); err == nil {
			out.put(ref.URI, media.EncodeJPEG(img, 85), "image/jpeg")
		}
		return
	}
	data := media.CharacterPNG(ref.Alt, ref.Kind)
	if ref.Procedure == "bonus" {
		data = media.BonusPNG(ref.Kind)
	}
	e.sprite(ref, data, false)
}

// restyleSprite draws one sprite PNG in a style. "drawn" (every genre's
// default) returns the bytes untouched; any failure returns them as well,
// so restyling can never cost a game its art. A photo keeps its shading, and
// across is restyle.Input.Across.
func (r *Runner) restyleSprite(data []byte, style, label, gameID string, photo bool, across int) []byte {
	if style == "" || style == "drawn" {
		return data
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	ctx := context.Background()
	in := restyle.Input{Sprite: img, Style: style, Label: label, Photo: photo && restyle.LooksLikePhoto(img), Across: float64(across)}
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
