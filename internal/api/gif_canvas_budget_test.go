package api

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"net/http"
	"testing"

	"doodlequest/internal/gameir"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

// Real sparse-offset GIF frames, not synthetic or truncated LZW payloads.
func encodeSparseCanvasGIF(t *testing.T, side, frames int) []byte {
	t.Helper()
	palette := color.Palette{color.Black, color.White}
	anim := &gif.GIF{
		Config: image.Config{ColorModel: palette, Width: side, Height: side},
		Image:  make([]*image.Paletted, frames),
		Delay:  make([]int, frames),
	}
	for i := range anim.Image {
		anim.Image[i] = image.NewPaletted(image.Rect(1, 1, 2, 2), palette)
		anim.Delay[i] = 2
	}
	var out bytes.Buffer
	if err := gif.EncodeAll(&out, anim); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestGIFCompositedCanvasBudgetExactAndOver(t *testing.T) {
	exact := encodeSparseCanvasGIF(t, 1000, 64)
	over := encodeSparseCanvasGIF(t, 1000, 65)
	if n, err := gifFrameMetadataPixels(over); err != nil || n != 65 {
		t.Fatalf("old rectangle accounting should admit 65 pixels: %d %v", n, err)
	}
	if n, err := gifCompositedCanvasPixels(exact); err != nil || n != maxGIFDecodedFramePixels {
		t.Fatalf("exact canvas limit must pass: %d %v", n, err)
	}
	for _, mime := range []string{"image/gif", ""} {
		if cost, err := rasterPackageDecodedCost(mime, exact); err != nil || cost != maxGIFDecodedFramePixels {
			t.Fatalf("package must charge full canvas: %d %v", cost, err)
		}
		if _, err := rasterHeaderPixels(mime, over); err == nil {
			t.Fatal("production gate accepted sparse canvas bomb")
		}
	}
	if err := gifLZWFrameBudget(over); err == nil {
		t.Fatal("LZW gate did not reject over-budget canvas")
	}
	half := encodeSparseCanvasGIF(t, 1000, 33)
	cost, err := rasterPackageDecodedCost("image/gif", half)
	if err != nil || cost != 33_000_000 || packageDecodedRasterCostAllows(cost, cost) {
		t.Fatalf("two sparse animations must exceed package ceiling: %d %v", cost, err)
	}
}

func TestPublishedSparseCanvasGIFAdmission(t *testing.T) {
	st := store.NewMemoryStore()
	srv := New(st, pipeline.NewRunner(st))
	game := seedReadyGame(st, "gif-sparse-canvas-game")
	game.ModerationStatus = "approved"
	const uri = "assets/sparse-canvas.gif"
	game.GameIR.Assets = append(game.GameIR.Assets, gameir.Asset{
		ID: "sparse-canvas", Kind: "image", URI: uri, MIMEType: "image/gif",
	})
	st.UpdateGame(game)
	paths := []string{
		"/v1/games/gif-sparse-canvas-game/package",
		"/v1/games/gif-sparse-canvas-game/assets/sparse-canvas",
	}
	st.PutArtifact(game.ID, uri, encodeSparseCanvasGIF(t, 2048, 15), "image/gif")
	for _, path := range paths {
		if resp := getAs(t, srv, path, ""); resp.Code != http.StatusOK {
			t.Fatalf("bounded sparse GIF rejected: %s HTTP %d %s", path, resp.Code, resp.Body.String())
		}
	}
	st.PutArtifact(game.ID, uri, encodeSparseCanvasGIF(t, 2048, 16), "image/gif")
	for _, path := range paths {
		resp := getAs(t, srv, path, "")
		if resp.Code != http.StatusUnprocessableEntity || resp.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("over-budget sparse GIF not rejected: %s HTTP %d cache=%q", path, resp.Code, resp.Header().Get("Cache-Control"))
		}
	}
}
