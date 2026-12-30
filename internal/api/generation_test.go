package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"strings"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/recipe"
	"doodlequest/internal/store"
)

// fakeCreative is a model provider double: it "sees" a bear and a heart at
// fixed boxes and writes a catch recipe.
type fakeCreative struct{ analyzeErr error }

func (f fakeCreative) Analyze(_ context.Context, jpeg []byte, _ []string) (*creative.Analysis, *model.LLMUsage, error) {
	if f.analyzeErr != nil {
		return nil, &model.LLMUsage{Provider: "fake"}, f.analyzeErr
	}
	if len(jpeg) == 0 {
		return nil, nil, errors.New("no image sent to the analyzer")
	}
	bear, heart := [4]float64{0, 0.05, 0.5, 0.95}, [4]float64{0.55, 0.2, 0.95, 0.8}
	return &creative.Analysis{Intent: "Bear catches hearts", Elements: []model.Element{
		{ID: "el_1", Label: "bear", Kind: "character", Box: &bear},
		{ID: "el_2", Label: "heart", Kind: "prop", Box: &heart},
	}}, &model.LLMUsage{Provider: "fake", Model: "m", TokensIn: 1200, TokensOut: 300, CostUSD: 0.011}, nil
}

func (fakeCreative) Specify(_ context.Context, req creative.SpecRequest) (*model.DesignDoc, *model.LLMUsage, error) {
	return &model.DesignDoc{
		MusicMood: "calm", Elements: req.Elements,
		Recipe: &recipe.Recipe{
			Recipe: recipe.Version, Title: "Bear's Heart Rain", Pitch: "Hearts fall; the bear catches them.",
			Hero: recipe.Actor{Name: "bear", Sprite: "el_1"}, Goodies: []recipe.Actor{{Name: "heart", Sprite: "el_2"}}, Goal: 10,
		},
	}, &model.LLMUsage{Provider: "fake", Model: "m", TokensIn: 800, TokensOut: 400, CostUSD: 0.01}, nil
}

func newGenServer(c fakeCreative) *Server {
	if os.Getenv("DQ_ALLOW_INSECURE_USER_ID") == "" {
		_ = os.Setenv("DQ_ALLOW_INSECURE_USER_ID", "true")
	}
	st := store.NewMemoryStore()
	r := pipeline.NewRunner(st)
	r.ConfigureCreative("fake", c, c)
	return New(st, r)
}

func drawingDataURL() string {
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 600; x++ {
			c := color.RGBA{248, 244, 232, 255}
			if (x-150)*(x-150)+(y-200)*(y-200) < 90*90 {
				c = color.RGBA{150, 90, 40, 255}
			}
			if (x-450)*(x-450)+(y-200)*(y-200) < 50*50 {
				c = color.RGBA{235, 80, 140, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// Photo in -> analysed elements -> iOS-shaped create (no boxes) -> recipe
// design -> confirm -> published package whose hero and collectible are
// cut from the creator's drawing.
func TestPhotoToPlayableGameUsesCreatorDrawing(t *testing.T) {
	srv := newGenServer(fakeCreative{})
	rec := do(t, srv, "POST", "/v1/ingest", map[string]any{"images": []map[string]string{{"data_url": drawingDataURL()}}}, "kid-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("ingest %d %s", rec.Code, rec.Body.String())
	}
	var ing model.IngestResult
	decode(t, rec, &ing)
	if !ing.HasSource || ing.Usage == nil || ing.Usage.TokensIn != 1200 || ing.Elements[0].Box == nil {
		t.Fatalf("ingest result: %+v", ing)
	}

	// iOS sends elements back without boxes; the server restores them.
	stripped := []map[string]string{{"id": "el_1", "label": "bear", "kind": "character"}, {"id": "el_2", "label": "heart", "kind": "prop"}}
	rec = do(t, srv, "POST", "/v1/games", map[string]any{"ingest_id": ing.IngestID, "elements": stripped, "intent": "x"}, "kid-1")
	if rec.Code != http.StatusAccepted && rec.Code != http.StatusOK {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Game model.Game `json:"game"`
		Job  model.Job  `json:"job"`
	}
	decode(t, rec, &created)
	job := waitJob(t, srv, created.Job.ID, model.JobAwaitingConfirm)
	if job.DesignDoc == nil || job.DesignDoc.Recipe == nil || job.DesignDoc.Recipe.Mechanic() != "catch" {
		t.Fatalf("design: %+v (%s)", job.DesignDoc, job.Error)
	}
	// The iOS app shows only the display fields; they restate the recipe.
	if d := job.DesignDoc; d.Title != "Bear's Heart Rain" || d.WinCondition != fmt.Sprintf("Catch %d hearts", d.Recipe.Goal) || d.Mechanics == "" {
		t.Fatalf("display fields: %+v", d)
	}
	if rec = do(t, srv, "POST", "/v1/games/"+created.Game.ID+"/confirm", map[string]any{}, "kid-1"); rec.Code >= 300 {
		t.Fatalf("confirm %d %s", rec.Code, rec.Body.String())
	}
	if job = waitJob(t, srv, created.Job.ID, model.JobDone); job.Status != model.JobDone {
		t.Fatalf("job failed: %s", job.Error)
	}

	rec = do(t, srv, "GET", "/v1/games/"+created.Game.ID+"/package", nil, "kid-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("package %d %s", rec.Code, rec.Body.String())
	}
	var pkg struct {
		IR struct {
			Assets []struct{ ID, Source string } `json:"assets"`
		} `json:"ir"`
	}
	decode(t, rec, &pkg)
	fromDrawing := 0
	for _, a := range pkg.IR.Assets {
		if a.Source == "user_drawing" && !strings.HasSuffix(a.ID, "-prize") { // a prize is one of them, on a halo
			fromDrawing++
		}
	}
	if fromDrawing != 2 {
		t.Fatalf("hero + collectible should be cut from the drawing: %+v", pkg.IR.Assets)
	}
	// The source drawing itself is never deliverable.
	for _, p := range []string{"/assets/source", "/bundle/sprites/drawing.jpg"} {
		if rec = do(t, srv, "GET", "/v1/games/"+created.Game.ID+p, nil, "kid-1"); rec.Code == http.StatusOK {
			t.Fatalf("source drawing leaked via %s", p)
		}
	}
}

func TestIngestErrorsAreActionable(t *testing.T) {
	srv := newGenServer(fakeCreative{analyzeErr: errors.New("upstream 529")})
	rec := do(t, srv, "POST", "/v1/ingest", map[string]any{"images": []map[string]string{{"data_url": drawingDataURL()}}}, "kid-1")
	if rec.Code != http.StatusBadGateway || bytes.Contains(rec.Body.Bytes(), []byte("529")) {
		t.Fatalf("provider failure should be a 502 without upstream detail: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, srv, "POST", "/v1/ingest", map[string]any{"images": []map[string]string{{"data_url": "data:image/webp;base64,UklGRg=="}}}, "kid-1")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad image should be 400: %d %s", rec.Code, rec.Body.String())
	}
}
