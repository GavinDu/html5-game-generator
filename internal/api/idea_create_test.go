package api

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

// One-screen Create: an idea typed with no picture and no model configured
// becomes a playable game whose hero, goodie and hazard are the creator's
// own words.
func TestIdeaOnlyCreateMakesPlayableGameWithoutModel(t *testing.T) {
	if os.Getenv("DQ_ALLOW_INSECURE_USER_ID") == "" {
		_ = os.Setenv("DQ_ALLOW_INSECURE_USER_ID", "true")
	}
	st := store.NewMemoryStore()
	srv := New(st, pipeline.NewRunner(st)) // default runner: stub, no model

	rec := do(t, srv, "POST", "/v1/games", map[string]any{
		"intent": "A cat who catches fish and dodges crabs", "auto_confirm": true,
	}, "kid-1")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Game model.Game `json:"game"`
		Job  model.Job  `json:"job"`
	}
	decode(t, rec, &created)
	job := waitJob(t, srv, created.Job.ID, model.JobDone)
	if job.Status != model.JobDone {
		t.Fatalf("job %s: %s", job.Status, job.Error)
	}
	r := job.DesignDoc.Recipe
	if r == nil || r.Hero.Name != "cat" || len(r.Goodies) != 1 || r.Goodies[0].Name != "fish" ||
		len(r.Hazards) != 1 || r.Hazards[0].Name != "crabs" {
		t.Fatalf("recipe roles: %+v", r)
	}
	game, _ := st.GetGame(created.Game.ID)
	if game.Status != model.GameReady || game.GameIR == nil || game.Intent != "A cat who catches fish and dodges crabs" {
		t.Fatalf("game: status %s ir %v intent %q", game.Status, game.GameIR != nil, game.Intent)
	}
	if rec = do(t, srv, "GET", "/v1/games/"+created.Game.ID+"/package", nil, "kid-1"); rec.Code != http.StatusOK {
		t.Fatalf("package %d %s", rec.Code, rec.Body.String())
	}
}

func TestIdeaOnlyCreateRejectsEmptyAndOverlongIdeas(t *testing.T) {
	srv := newGenServer(fakeCreative{})
	if rec := do(t, srv, "POST", "/v1/games", map[string]any{"intent": "   "}, "kid-1"); rec.Code != http.StatusBadRequest {
		t.Fatalf("blank idea: %d %s", rec.Code, rec.Body.String())
	}
	long := strings.Repeat("a", 281)
	rec := do(t, srv, "POST", "/v1/games", map[string]any{"intent": long}, "kid-1")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "idea_too_long") {
		t.Fatalf("long idea: %d %s", rec.Code, rec.Body.String())
	}
}

// Publishing an idea game keeps the idea line the creator chose and draws
// a poster from the game's first frame, with no model or upload.
func TestPublishCarriesIdeaLineAndDrawsPoster(t *testing.T) {
	if os.Getenv("DQ_ALLOW_INSECURE_USER_ID") == "" {
		_ = os.Setenv("DQ_ALLOW_INSECURE_USER_ID", "true")
	}
	st := store.NewMemoryStore()
	srv := New(st, pipeline.NewRunner(st))
	rec := do(t, srv, "POST", "/v1/games", map[string]any{"intent": "a penguin who collects snowflakes and dodges icicles", "auto_confirm": true}, "kid-1")
	var created struct {
		Game model.Game `json:"game"`
		Job  model.Job  `json:"job"`
	}
	decode(t, rec, &created)
	if job := waitJob(t, srv, created.Job.ID, model.JobDone); job.Status != model.JobDone {
		t.Fatalf("job: %s", job.Error)
	}
	rec = do(t, srv, "POST", "/v1/games/"+created.Game.ID+"/publish", map[string]any{
		"caption": "my first one", "idea": "  a penguin who collects\nsnowflakes and dodges icicles ",
	}, "kid-1")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("publish %d %s", rec.Code, rec.Body.String())
	}
	g, _ := st.GetGame(created.Game.ID)
	if g.Idea != "a penguin who collects snowflakes and dodges icicles" {
		t.Fatalf("idea line: %q", g.Idea)
	}
	p := g.Preview
	if p == nil || p.Status != "failed" || p.PosterURL == "" || p.Aspect < 0.4 || p.Aspect > 0.5 || len(p.DominantColor) != 7 {
		t.Fatalf("preview: %+v", p)
	}
	data, ct, ok := st.GetArtifact(g.ID, previewArtifactKey(1, "poster.jpg"))
	if !ok || ct != "image/jpeg" || !validPreviewBytes("poster.jpg", data) {
		t.Fatalf("poster artifact ok=%v ct=%s", ok, ct)
	}
	cards, err := srv.buildFeedCards(context.Background(), []*model.Game{g}, "kid-2", nil)
	if err != nil || len(cards) != 1 {
		t.Fatalf("cards %v %v", cards, err)
	}
	if cards[0].Idea != g.Idea {
		t.Fatalf("card idea %q", cards[0].Idea)
	}
	if cards[0].Preview.PosterURL == "" {
		t.Fatalf("card preview: %+v", cards[0].Preview)
	}
}

func TestPublishIdeaLineIsOptionalBoundedAndScreened(t *testing.T) {
	if os.Getenv("DQ_ALLOW_INSECURE_USER_ID") == "" {
		_ = os.Setenv("DQ_ALLOW_INSECURE_USER_ID", "true")
	}
	st := store.NewMemoryStore()
	srv := New(st, pipeline.NewRunner(st))
	make := func() string {
		rec := do(t, srv, "POST", "/v1/games", map[string]any{"intent": "a frog who catches flies", "auto_confirm": true}, "kid-1")
		var created struct {
			Game model.Game `json:"game"`
			Job  model.Job  `json:"job"`
		}
		decode(t, rec, &created)
		waitJob(t, srv, created.Job.ID, model.JobDone)
		return created.Game.ID
	}
	// Left out: the private intent is not published as the idea line.
	id := make()
	if rec := do(t, srv, "POST", "/v1/games/"+id+"/publish", map[string]any{"caption": "hi"}, "kid-1"); rec.Code != http.StatusAccepted {
		t.Fatalf("publish %d %s", rec.Code, rec.Body.String())
	}
	if g, _ := st.GetGame(id); g.Idea != "" {
		t.Fatalf("idea published without the creator choosing it: %q", g.Idea)
	}
	id = make()
	rec := do(t, srv, "POST", "/v1/games/"+id+"/publish", map[string]any{"idea": strings.Repeat("x", 281)}, "kid-1")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("long idea %d", rec.Code)
	}
	g, _ := st.GetGame(id)
	g.Idea = "don't tell your parents"
	if flags := screenPublication(g); len(flags) == 0 {
		t.Fatal("idea line is not screened")
	}
}
