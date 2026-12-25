package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/gameir"
	"doodlequest/internal/model"
	"doodlequest/internal/playlab"
	"doodlequest/internal/recipe"
	"doodlequest/internal/store"
)

type fakeDesigner struct {
	asked  []creative.DesignRequest
	design func(ctx context.Context, req creative.DesignRequest) ([]creative.DesignOffer, error)
}

func (f *fakeDesigner) Design(ctx context.Context, req creative.DesignRequest) ([]creative.DesignOffer, *model.LLMUsage, error) {
	f.asked = append(f.asked, req)
	o, err := f.design(ctx, req)
	return o, &model.LLMUsage{Provider: "fake", Model: "d1", TokensIn: 10, TokensOut: 20}, err
}

// titled scores a game by its title, so a test decides which is best.
func titled(scores map[string]float64) func(context.Context, []*gameir.Document) ([]playlab.Report, error) {
	return func(_ context.Context, games []*gameir.Document) ([]playlab.Report, error) {
		out := make([]playlab.Report, len(games))
		for i, g := range games {
			out[i] = playlab.Report{Score: 50, Notes: []string{"make it livelier"}}
			if s, ok := scores[g.Game.Title]; ok {
				out[i].Score = s
			}
		}
		return out, nil
	}
}

func offered(req creative.DesignRequest, title string, seed int64) creative.DesignOffer {
	for ; ; seed++ {
		o := creative.DrawLevel(req, seed)
		o.Twist, o.Words = title, creative.GapFill{Title: title}
		if len(req.Check(o)) == 0 {
			return o
		}
	}
}

const catIdea = "a cat who catches fish and dodges crabs"

func TestTheBestDesignIsKept(t *testing.T) {
	st := store.NewMemoryStore()
	r := NewRunner(st)
	d := &fakeDesigner{design: func(_ context.Context, req creative.DesignRequest) ([]creative.DesignOffer, error) {
		if req.Before != nil {
			return []creative.DesignOffer{offered(req, "Round Two", 50)}, nil
		}
		return []creative.DesignOffer{offered(req, "Plain", 1), offered(req, "Lovely", 20)}, nil
	}}
	r.ConfigureDesigner("fake", d, DesignOptions{Count: 2, Rounds: 2, Play: titled(map[string]float64{"Plain": 60, "Lovely": 90, "Round Two": 70})})
	job := runGapCase(t, st, r, "best", gapCase{elements: creative.IdeaElements(catIdea), intent: catIdea})
	if job.Status != model.JobDone || job.DesignDoc.Title != "Lovely" || len(job.DesignDoc.Recipe.Acts) < recipe.MinActs {
		t.Fatalf("%s %q %q", job.Status, job.Error, job.DesignDoc.Title)
	}
	if len(d.asked) != 2 || d.asked[1].Before.Twist != "Lovely" || d.asked[1].Notes[0] != "make it livelier" {
		t.Errorf("the second request was not about the best so far: %d requests", len(d.asked))
	}
	if spec := job.Stages[0]; spec.TokensOut != 40 {
		t.Errorf("usage of both requests is not recorded: %+v", spec)
	}
}

// A designer that is down, slow, wrong or silly costs the creator nothing,
// and neither does a lab that fails.
func TestADesignerIsNeverNeeded(t *testing.T) {
	designs := map[string]func(ctx context.Context, req creative.DesignRequest) ([]creative.DesignOffer, error){
		"down": func(context.Context, creative.DesignRequest) ([]creative.DesignOffer, error) {
			return nil, errors.New("503")
		},
		"slow": func(ctx context.Context, _ creative.DesignRequest) ([]creative.DesignOffer, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		"empty": func(context.Context, creative.DesignRequest) ([]creative.DesignOffer, error) { return nil, nil },
		"wrong": func(context.Context, creative.DesignRequest) ([]creative.DesignOffer, error) {
			return []creative.DesignOffer{
				{Acts: []recipe.Act{{Speed: "warp", Rows: []string{"xxxxx"}}}},
				{Words: creative.GapFill{Title: strings.Repeat("long ", 300)}, Trail: []string{"nowhere"}, Style: "none", Level: "impossible", Acts: []recipe.Act{{}, {}, {}, {}, {}}},
			}, nil
		},
	}
	labs := map[string]func(context.Context, []*gameir.Document) ([]playlab.Report, error){
		"no lab":     nil,
		"broken lab": func(context.Context, []*gameir.Document) ([]playlab.Report, error) { return nil, errors.New("no node") },
	}
	for name, design := range designs {
		for lab, play := range labs {
			st := store.NewMemoryStore()
			r := NewRunner(st)
			r.ConfigureDesigner("fake", &fakeDesigner{design: design}, DesignOptions{Count: 2, Drawn: 2, Timeout: 100 * time.Millisecond, Play: play})
			for i, c := range gapCases(st) {
				if job := runGapCase(t, st, r, "dg"+string(rune('a'+i)), c); job.Status != model.JobDone {
					t.Errorf("%s, %s, %s: %s", name, lab, c.name, job.Error)
				}
			}
		}
	}
}

// What the creator answered is not for a designer to change.
func TestAnswersWinOverDesigns(t *testing.T) {
	st := store.NewMemoryStore()
	r := NewRunner(st)
	d := &fakeDesigner{design: func(_ context.Context, req creative.DesignRequest) ([]creative.DesignOffer, error) {
		o := offered(req, "Theirs", 1)
		o.Style, o.Level = "neon", "tricky"
		o.Words.Names = map[string]string{"el_1": "dragon"}
		o.Words.WinText = "You killed them all"
		return []creative.DesignOffer{o}, nil
	}}
	r.ConfigureDesigner("fake", d, DesignOptions{Count: 1, Play: titled(map[string]float64{"Theirs": 90})})
	c := gapCases(st)[0] // picks alone, "tricky", a robot
	c.opts.Style = "cozy"
	job := runGapCase(t, st, r, "answers", c)
	rec := job.DesignDoc.Recipe
	if rec.Style != "cozy" || !strings.Contains(strings.ToLower(rec.Hero.Name), "robot") {
		t.Errorf("style %q, hero %q", rec.Style, rec.Hero.Name)
	}
	if strings.Contains(rec.WinText, "killed") {
		t.Errorf("unkind words were kept: %q", rec.WinText)
	}
	if len(rec.Acts) == 0 {
		t.Error("the level was open and the designer's was not used")
	}
}

// Without any model the rules draw levels themselves, when somebody can play
// them.
func TestLevelsWithoutAModel(t *testing.T) {
	st := store.NewMemoryStore()
	r := NewRunner(st)
	played := 0
	r.ConfigureDesigner("", nil, DesignOptions{Drawn: 3, Play: func(_ context.Context, games []*gameir.Document) ([]playlab.Report, error) {
		out := make([]playlab.Report, len(games))
		for i := range out {
			out[i].Score = float64(50 + i)
		}
		played += len(games)
		return out, nil
	}})
	job := runGapCase(t, st, r, "drawn", gapCase{elements: creative.IdeaElements(catIdea), intent: catIdea})
	if played != 4 || len(job.DesignDoc.Recipe.Acts) == 0 {
		t.Errorf("%d games played, %d acts", played, len(job.DesignDoc.Recipe.Acts))
	}
	if job.Stages[0].CostUSD != 0 || job.Stages[0].TokensIn != 0 {
		t.Errorf("a model was used: %+v", job.Stages[0])
	}
}

// The best of many may only have been lucky, so the first few are played
// again by others.
func TestALuckyDesignIsNotKept(t *testing.T) {
	st := store.NewMemoryStore()
	r := NewRunner(st)
	d := &fakeDesigner{design: func(_ context.Context, req creative.DesignRequest) ([]creative.DesignOffer, error) {
		return []creative.DesignOffer{offered(req, "Lucky", 1), offered(req, "Steady", 20)}, nil
	}}
	r.ConfigureDesigner("fake", d, DesignOptions{Count: 2,
		Play:  titled(map[string]float64{"Lucky": 95, "Steady": 85}),
		Again: titled(map[string]float64{"Lucky": 40, "Steady": 84})})
	job := runGapCase(t, st, r, "lucky", gapCase{elements: creative.IdeaElements(catIdea), intent: catIdea})
	if job.DesignDoc.Title != "Steady" {
		t.Errorf("kept %q", job.DesignDoc.Title)
	}
}
