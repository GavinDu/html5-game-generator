package pipeline

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/model"
	"doodlequest/internal/store"
	"doodlequest/internal/templates"
)

// countingFiller stands in for a model and counts how often it is asked.
type countingFiller struct {
	calls atomic.Int32
	fill  func(ctx context.Context, req creative.GapRequest) (*creative.GapFill, error)
}

func (f *countingFiller) FillGaps(ctx context.Context, req creative.GapRequest) (*creative.GapFill, *model.LLMUsage, error) {
	f.calls.Add(1)
	fill, err := f.fill(ctx, req)
	return fill, &model.LLMUsage{Provider: "fake", Model: "m1", TokensIn: 900, TokensOut: 150, CostUSD: 0.005}, err
}

type gapCase struct {
	name     string
	elements []model.Element
	intent   string
	opts     StartOptions
	source   bool
	want     int32 // model calls
}

func gapCases(st store.Store) []gapCase {
	idea := "a cat who catches fish and dodges crabs"
	pick, _, _ := templates.Resolve(templates.Pick{Play: "whack", Pack: "ocean", Hero: "more/robot", Level: "tricky"}, "")
	pack, _ := templates.LookupPack(pick.Pack)
	_, kit := kitGame(st, "gapkit-source")
	unnamed := &ContentInput{}
	for _, a := range kit.Assets {
		if a.Source != "" {
			unnamed.Assets = append(unnamed.Assets, ContentPiece{Source: a.Source})
		}
	}
	return []gapCase{
		{"answers only", pack.Elements(pick), "", StartOptions{Template: pick, ReadyMade: true, Genre: "tap"}, false, 0},
		{"a typed idea", creative.IdeaElements(idea), idea, StartOptions{}, false, 1},
		{"a drawing", drawnElements(), "", StartOptions{}, true, 1},
		{"pictures nobody named", nil, "", StartOptions{Content: unnamed}, false, 1},
	}
}

func runGapCase(t *testing.T, st store.Store, r *Runner, id string, c gapCase) *model.Job {
	t.Helper()
	game := &model.Game{ID: id, OwnerID: "creator", Status: model.GameGenerating, Elements: c.elements, Intent: c.intent}
	st.CreateGame(game)
	if c.source {
		st.PutArtifact(id, SourceArtifact, paperDrawing(), "image/png")
	}
	if c.opts.Content != nil {
		for _, a := range c.opts.Content.Assets {
			if data, ct, ok := st.GetArtifact("gapkit-source", a.Source); ok && a.Source != "" {
				st.PutArtifact(id, a.Source, data, ct)
			}
		}
	}
	c.opts.AutoConfirm = true
	job := r.CreateAndStartWith(game, c.elements, c.intent, nil, c.opts)
	return waitPipelineStatus(t, st, job.ID, model.JobDone)
}

// A game asks a model at most once, and never when answers settle it. A
// model that is down, slow, silent or wrong costs the creator nothing: the
// game is the one the rules made.
func TestAModelIsAskedOnceAndNeverNeeded(t *testing.T) {
	fills := map[string]func(ctx context.Context, req creative.GapRequest) (*creative.GapFill, error){
		"good": func(_ context.Context, req creative.GapRequest) (*creative.GapFill, error) {
			names := map[string]string{}
			for _, th := range req.Things {
				names[th.ID] = "wise " + th.Role
			}
			return &creative.GapFill{Names: names, Title: "Filled", Opening: "Once upon a time."}, nil
		},
		"down": func(context.Context, creative.GapRequest) (*creative.GapFill, error) {
			return nil, errors.New("HTTP 529")
		},
		"slow": func(ctx context.Context, _ creative.GapRequest) (*creative.GapFill, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		"empty": func(context.Context, creative.GapRequest) (*creative.GapFill, error) { return nil, nil },
		"wrong": func(_ context.Context, req creative.GapRequest) (*creative.GapFill, error) {
			boxes := map[string][4]float64{}
			for _, th := range req.Things {
				boxes[th.ID] = [4]float64{0.9, 0.9, 0.1, 0.1}
			}
			return &creative.GapFill{Title: strings.Repeat("long ", 400), Boxes: boxes, Scene: "castle", Mood: "loud"}, nil
		},
	}
	for name, fill := range fills {
		t.Run(name, func(t *testing.T) {
			st := store.NewMemoryStore()
			for i, c := range gapCases(st) {
				filler := &countingFiller{fill: fill}
				r := NewRunner(st)
				r.ConfigureGapFiller("fake", filler, 50*time.Millisecond)
				job := runGapCase(t, st, r, "gapgame"+string(rune('a'+i)), c)
				if job.Status != model.JobDone {
					t.Fatalf("%s: %s", c.name, job.Error)
				}
				if got := filler.calls.Load(); got != c.want {
					t.Errorf("%s: %d model calls, want %d", c.name, got, c.want)
				}
				if spec := job.Stages[0]; c.want == 1 && (spec.Provider != "fake:m1" || spec.CostUSD != 0.005) || c.want == 0 && spec.CostUSD != 0 {
					t.Errorf("%s: usage %+v", c.name, spec)
				}
				if title := job.DesignDoc.Title; name == "good" && c.want == 1 && title != "Filled" {
					t.Errorf("%s: title %q", c.name, title)
				}
			}
		})
	}
}

// What a creator only names is drawn with the ready-made art; what they
// drew never is.
func TestNamedThingsGetReadyMadeArt(t *testing.T) {
	st := store.NewMemoryStore()
	for i, c := range gapCases(st)[1:3] {
		id := "dressed" + string(rune('a'+i))
		runGapCase(t, st, NewRunner(st), id, c)
		g, _ := st.GetGame(id)
		source := map[string]string{}
		for _, s := range g.Manifest.Assets.Sprites {
			source[s.ID] = s.Source
		}
		want := map[string]string{"a typed idea": "library", "a drawing": "user_drawing"}[c.name]
		if source["el_1"] != want || source["backdrop"] != "procedural" {
			t.Errorf("%s: %v", c.name, source)
		}
	}
}
