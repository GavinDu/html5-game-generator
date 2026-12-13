package pipeline

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/store"
)

// scriptedSpecifier returns its designs in order and records requests.
type scriptedSpecifier struct {
	mu      sync.Mutex
	designs []*model.DesignDoc
	calls   []creative.SpecRequest
}

func (s *scriptedSpecifier) Specify(_ context.Context, req creative.SpecRequest) (*model.DesignDoc, *model.LLMUsage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, req)
	d := *s.designs[min(len(s.calls)-1, len(s.designs)-1)]
	return &d, &model.LLMUsage{Provider: "fake", Model: "m1", TokensIn: 1000, TokensOut: 200, CostUSD: 0.01}, nil
}

// paperDrawing: off-white paper, a red bear blob on the left, a grey
// cloud blob on the right.
func paperDrawing() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			c := color.RGBA{246, 242, 230, 255}
			if (x-100)*(x-100)+(y-150)*(y-150) < 60*60 {
				c = color.RGBA{200, 40, 40, 255}
			}
			if (x-300)*(x-300)+(y-150)*(y-150) < 50*50 {
				c = color.RGBA{90, 90, 110, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func boxPtr(b [4]float64) *[4]float64 { return &b }

func kitElements() []model.Element {
	return []model.Element{
		{ID: "el_1", Label: "bear", Kind: "character", Box: boxPtr([4]float64{0, 0.1, 0.5, 0.9})},
		{ID: "el_2", Label: "rain cloud", Kind: "prop", Box: boxPtr([4]float64{0.55, 0.1, 1, 0.9})},
	}
}

func goodDodger() *model.DesignDoc {
	return &model.DesignDoc{
		Title: "Bear Beats the Rain", Plot: "The bear catches stars and dodges clouds.", Kit: "dodger",
		HeroID: "el_1", CollectibleLabel: "star", HazardID: "el_2", Target: 12,
		WinCondition: "Catch 12 stars", MusicMood: "playful", Controls: []string{"drag", "tap"},
	}
}

func newKitGame(t *testing.T, st store.Store, spec creative.Specifier) (*Runner, *model.Game, *model.Job) {
	t.Helper()
	game := &model.Game{ID: "kitgame1", OwnerID: "creator", Status: model.GameGenerating, Elements: kitElements()}
	st.CreateGame(game)
	st.PutArtifact(game.ID, SourceArtifact, paperDrawing(), "image/png")
	r := NewRunner(st)
	r.ConfigureCreative("fake", nil, spec)
	return r, game, r.CreateAndStart(game, game.Elements, "bear game", nil)
}

func TestKitGenerationEndToEndUsesCreatorArt(t *testing.T) {
	st := store.NewMemoryStore()
	bad := goodDodger()
	bad.Target, bad.HeroID = 99, "el_9" // first answer fails the oracle
	spec := &scriptedSpecifier{designs: []*model.DesignDoc{bad, goodDodger()}}
	r, game, job := newKitGame(t, st, spec)

	pending := waitPipelineStatus(t, st, job.ID, model.JobAwaitingConfirm)
	if len(spec.calls) != 2 || len(spec.calls[1].Problems) == 0 || spec.calls[1].Previous == nil {
		t.Fatalf("expected one revision carrying the oracle's problems, got %d calls", len(spec.calls))
	}
	specStage := pending.Stages[stageIdx(pending, model.StageSpec)]
	if specStage.Provider != "fake:m1" || specStage.TokensIn != 2000 || specStage.CostUSD != 0.02 {
		t.Fatalf("spec stage usage not recorded across revisions: %+v", specStage)
	}
	if pending.DesignDoc.Kit != "dodger" || pending.DesignDoc.Elements[0].Box == nil {
		t.Fatalf("design: %+v", pending.DesignDoc)
	}

	if _, err := r.Confirm(game.ID, nil); err != nil {
		t.Fatal(err)
	}
	done := waitPipelineStatus(t, st, job.ID, model.JobDone)
	if done.Status != model.JobDone {
		t.Fatalf("job: %s %s", done.Status, done.Error)
	}
	published, _ := st.GetGame(game.ID)
	if published.GameIR.Experience.Archetype != "dodger" {
		t.Fatalf("archetype %q", published.GameIR.Experience.Archetype)
	}
	src := map[string]string{}
	for _, a := range published.GameIR.Assets {
		src[a.ID] = a.Source
	}
	if src["el_1"] != "user_drawing" || src["el_2"] != "user_drawing" || src["collectible"] != "generated" {
		t.Fatalf("provenance: %v", src)
	}
	hero, _, _ := st.GetArtifact(game.ID, "sprites/el_1.png")
	sprite, err := png.Decode(bytes.NewReader(hero))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := sprite.At(0, 0).RGBA(); a != 0 {
		t.Fatal("hero sprite should be cut out with a transparent background")
	}
	var userSprites int
	for _, s := range published.Manifest.Assets.Sprites {
		if s.Source == "user_drawing" {
			userSprites++
		}
	}
	if userSprites != 2 {
		t.Fatalf("manifest should list 2 user_drawing sprites: %+v", published.Manifest.Assets.Sprites)
	}
}

func TestKitGenerationFailsAfterBoundedRevisions(t *testing.T) {
	st := store.NewMemoryStore()
	bad := goodDodger()
	bad.Kit = "platformer"
	spec := &scriptedSpecifier{designs: []*model.DesignDoc{bad}}
	_, _, job := newKitGame(t, st, spec)
	failed := waitPipelineStatus(t, st, job.ID, model.JobFailed)
	if len(spec.calls) != MaxSpecRevisions+1 {
		t.Fatalf("calls = %d, want %d", len(spec.calls), MaxSpecRevisions+1)
	}
	if !strings.Contains(failed.Error, `kit \"platformer\"`) && !strings.Contains(failed.Error, `kit "platformer"`) {
		t.Fatalf("failure should name the problem: %q", failed.Error)
	}
}

func TestConfirmedEditsThatBreakTheKitFailBeforeArt(t *testing.T) {
	st := store.NewMemoryStore()
	r, game, job := newKitGame(t, st, &scriptedSpecifier{designs: []*model.DesignDoc{goodDodger()}})
	pending := waitPipelineStatus(t, st, job.ID, model.JobAwaitingConfirm)
	edited := *pending.DesignDoc
	edited.Target = 500
	if _, err := r.Confirm(game.ID, &edited); err != nil {
		t.Fatal(err)
	}
	failed := waitPipelineStatus(t, st, job.ID, model.JobFailed)
	if !strings.Contains(failed.Error, "target 500") {
		t.Fatalf("error %q", failed.Error)
	}
	if g, _ := st.GetGame(game.ID); g.GameIR != nil {
		t.Fatal("an invalid confirmed design must never publish")
	}
}

func TestAnalyzeImageDecodesDownscalesAndRejectsBadInput(t *testing.T) {
	r := NewRunner(store.NewMemoryStore())
	big := image.NewRGBA(image.Rect(0, 0, 2400, 1200))
	var buf bytes.Buffer
	_ = png.Encode(&buf, big)
	dataURL := "data:image/png;base64," + b64(buf.Bytes())
	a, jpeg, _, err := r.AnalyzeImage(context.Background(), []model.ImageInput{{DataURL: dataURL}}, []string{"owl"})
	if err != nil || len(a.Elements) != 1 || a.Elements[0].Label != "owl" {
		t.Fatalf("stub analysis: %+v %v", a, err)
	}
	img, err := media.DecodeBounded(jpeg)
	if err != nil || img.Bounds().Dx() != media.SourceMaxEdge {
		t.Fatalf("stored source must be downscaled to %d: %v %v", media.SourceMaxEdge, img.Bounds(), err)
	}
	_, _, _, err = r.AnalyzeImage(context.Background(), []model.ImageInput{{DataURL: "data:image/gif;base64,R0lGOD"}}, nil)
	var inputErr *InputError
	if err == nil || !asInputError(err, &inputErr) {
		t.Fatalf("bad image should be an InputError, got %v", err)
	}
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func asInputError(err error, target **InputError) bool { return errors.As(err, target) }
