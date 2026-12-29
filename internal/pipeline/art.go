package pipeline

import (
	"bytes"
	"image"
	"image/png"
	"math"

	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/rules"
	"doodlequest/internal/templates"
)

// easel draws one game's sprites at the size and in the squares the game
// shows them, and remembers them for the prizes made from them.
type easel struct {
	r      *Runner
	gameID string
	style  string
	out    artFiles
	// shown is how large each picture is at its largest, in the game's own
	// pixels.
	shown map[string]float64
	plain map[string]plainArt
}

// plainArt is a sprite before the game's look was put on it.
type plainArt struct {
	img   *image.NRGBA
	photo bool
}

func (r *Runner) easel(gameID, style string, doc *model.DesignDoc, out artFiles) *easel {
	e := &easel{r: r, gameID: gameID, style: style, out: out, shown: map[string]float64{}, plain: map[string]plainArt{}}
	if res, err := compileDesign(doc, gameID, nil); err == nil {
		e.shown = shownSizes(res.IR)
	}
	return e
}

// shownSizes is how large each picture of a game is shown, by asset ID.
func shownSizes(ir *gameir.Document) map[string]float64 {
	out := map[string]float64{}
	for _, scene := range ir.Scenes {
		for _, e := range scene.Entities {
			if e.AssetID == "" || len(e.Size) != 2 {
				continue
			}
			size := math.Max(e.Size[0], e.Size[1])
			if e.Render != nil && len(e.Render.Scale) == 2 {
				size *= math.Max(math.Abs(e.Render.Scale[0]), math.Abs(e.Render.Scale[1]))
			}
			out[e.AssetID] = math.Max(out[e.AssetID], size)
		}
	}
	return out
}

// across is how many squares the pixel look makes of a picture, so that every
// picture of the game has squares of one size.
func (e *easel) across(asset string) int {
	return int(math.Round(e.shown[asset] / rules.SquareSize))
}

// sprite fits a picture to the size it is shown at, draws it in the game's
// look and keeps it.
func (e *easel) sprite(ref spriteRef, data []byte, photo bool) {
	if img, err := png.Decode(bytes.NewReader(data)); err == nil {
		fit := media.ForScreen(media.Pixels(img), e.shown[ref.AssetID])
		e.plain[ref.AssetID] = plainArt{fit, photo}
		data = media.PNG(fit)
	}
	e.out.put(ref.URI, e.r.restyleSprite(data, e.style, ref.Alt, e.gameID, photo, e.across(ref.AssetID)), "image/png")
}

// stock keeps a ready-made picture.
func (e *easel) stock(ref spriteRef, data, drawn []byte) {
	e.out.put(ref.URI, data, "image/png")
	if e.style != "pixel" {
		return // only a prize made of squares is drawn from it
	}
	if img, err := png.Decode(bytes.NewReader(drawn)); err == nil {
		e.plain[ref.AssetID] = plainArt{media.Pixels(img), false}
	}
}

// readyMade is an element's ready-made art, when it is that.
func (e *easel) readyMade(ref spriteRef, sourceRef string) bool {
	data, ok := templates.SpriteForAcross(sourceRef, e.style, e.across(ref.AssetID))
	if ok {
		drawn, _ := templates.SpriteFor(sourceRef, "drawn")
		e.stock(ref, data, drawn)
	}
	return ok
}

// prize draws a thing on its halo, from the picture of the thing.
func (e *easel) prize(ref spriteRef) {
	if e.style == "pixel" {
		// Halo and thing are made of the same squares, so the thing is taken
		// from before it had any.
		if p, ok := e.plain[ref.Of]; ok {
			data := media.PNG(media.Prize(p.img, "drawn"))
			e.out.put(ref.URI, e.r.restyleSprite(data, e.style, ref.Alt, e.gameID, p.photo, e.across(ref.AssetID)), "image/png")
			return
		}
	}
	thing, ok := e.out["sprites/"+ref.Of+".png"]
	if !ok {
		return
	}
	img, err := png.Decode(bytes.NewReader(thing.Data))
	if err != nil {
		e.out.put(ref.URI, thing.Data, "image/png")
		return
	}
	e.out.put(ref.URI, media.PNG(media.Prize(media.Pixels(img), e.style)), "image/png")
}
