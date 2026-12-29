package api

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

type madeGame struct {
	Game model.Game `json:"game"`
	Job  model.Job  `json:"job"`
}

// makeWith sends one create request and waits for its game to finish.
func makeWith(t *testing.T, srv *Server, body map[string]any, user string) *model.Game {
	t.Helper()
	body["auto_confirm"] = true
	rec := do(t, srv, "POST", "/v1/games", body, user)
	want(t, rec, http.StatusAccepted)
	var made madeGame
	decode(t, rec, &made)
	if job := waitJob(t, srv, made.Job.ID, model.JobDone); job.Status != model.JobDone {
		t.Fatalf("job %s: %s", job.Status, job.Error)
	}
	g, ok := srv.store.GetGame(made.Game.ID)
	if !ok {
		t.Fatal("game is gone")
	}
	return g
}

// One request makes the game, its comic and the post. The comic holds the
// creator's pictures, captions, story and the idea they posted, and none of
// what they kept to themselves.
func TestOneRequestPostsTheGameWithItsComic(t *testing.T) {
	srv := comicServer(t)
	g := makeWith(t, srv, map[string]any{"intent": "PRIVATE-IDEA for my shy cousin", "content": mochiContent(),
		"post": map[string]any{"idea": "A cat who wants\n breakfast", "allow_remixes": true}}, "kid-1")
	if g.Visibility != model.VisibilityPublic || g.PublishedAt == nil || g.PublishedVersion != 1 || g.ModerationStatus != "approved" ||
		g.PostWhenReady != nil || !g.RemixAllowed || g.Idea != "A cat who wants breakfast" || len(g.Topics) == 0 {
		t.Fatalf("posted game: %+v", g)
	}
	c := feedComicOf(t, srv, g.ID)
	if c.Source != "author" || len(c.Panels) < 3 || c.Panels[0].Kind != "photo" || c.Panels[0].Text != "A cat who wants breakfast" ||
		c.Panels[0].From != "creator" || c.Why != "" {
		t.Fatalf("comic: %+v", c)
	}
	photos, lines := 0, ""
	for _, p := range c.Panels {
		lines += p.Text + "\n"
		if p.Kind == "photo" {
			photos++
		}
		if p.ImageURL != "" {
			want(t, as(t, srv, "GET", p.ImageURL, nil, "", false), http.StatusOK)
		}
	}
	if photos != 2 || !strings.Contains(lines, "Mochi wakes up hungry.") || !strings.Contains(lines, "Breakfast at last.") {
		t.Fatalf("%d photos, lines:\n%s", photos, lines)
	}
	for _, path := range []string{"/v1/feed", "/v1/games/" + g.ID, "/v1/games/" + g.ID + "/comic", "/v1/games/" + g.ID + "/post", "/v1/users/kid-1"} {
		body := as(t, srv, "GET", path, nil, "viewer", false).Body.String()
		for _, private := range []string{"PRIVATE-IDEA", "scared of the vacuum", "post_when_ready", "request_id"} {
			if strings.Contains(body, private) {
				t.Errorf("%s shows %q", path, private)
			}
		}
	}
	// Publishing it once more posts nothing twice.
	want(t, as(t, srv, "POST", "/v1/games/"+g.ID+"/publish", map[string]any{"default_comic": true}, "kid-1", false), http.StatusConflict)
}

// A picture that came through /v1/ingest, as the web app sends it, is in the
// comic too, and a game with no picture tells its story with its own art.
func TestEveryKindOfNewGameGetsAStory(t *testing.T) {
	srv := comicServer(t)
	typed := makeWith(t, srv, map[string]any{"intent": "A cat who catches fish and dodges crabs",
		"post": map[string]any{"idea": "A cat who catches fish and dodges crabs"}}, "kid-1")
	c := feedComicOf(t, srv, typed.ID)
	if typed.Comic != nil || c.Source != "game" || len(c.Panels) < 3 || c.Panels[0].Text != typed.Idea {
		t.Fatalf("typed idea: %+v", c)
	}
	picked := makeWith(t, srv, map[string]any{"template": map[string]any{"pack": "space", "play": "catch"}, "post": map[string]any{}}, "kid-1")
	if c := feedComicOf(t, srv, picked.ID); len(c.Panels) < 3 {
		t.Fatalf("ready-made world: %+v", c)
	}
}

func TestAGameStaysPrivateUnlessItWasAskedToPost(t *testing.T) {
	srv := comicServer(t)
	id := makeKitGame(t, srv)
	if n := srv.PostReadyGames(); n != 0 {
		t.Fatalf("a restart posted %d private games", n)
	}
	g, _ := srv.store.GetGame(id)
	if g.Visibility != model.VisibilityPrivate || g.PublishedAt != nil || g.Comic != nil {
		t.Fatalf("private game: %+v", g)
	}
	want(t, as(t, srv, "GET", "/v1/games/"+id, nil, "viewer", false), http.StatusNotFound)

	// Its creator posts it later, in one request, with the same comic.
	rec := as(t, srv, "POST", "/v1/games/"+id+"/publish", map[string]any{"default_comic": true}, "kid-1", false)
	want(t, rec, http.StatusAccepted)
	if c := feedComicOf(t, srv, id); c.Source != "author" || c.Panels[0].Kind != "photo" {
		t.Fatalf("comic: %+v", c)
	}

	// Taken down, it is gone for everyone else, pictures and all, and stays
	// so through a restart; put back, it is the same post.
	pic := feedComicOf(t, srv, id).Panels[0].ImageURL
	want(t, as(t, srv, "POST", "/v1/games/"+id+"/visibility", map[string]any{"visibility": "private"}, "kid-1", false), http.StatusOK)
	want(t, as(t, srv, "GET", pic, nil, "viewer", false), http.StatusNotFound)
	want(t, as(t, srv, "GET", "/v1/games/"+id, nil, "viewer", false), http.StatusNotFound)
	if srv.PostReadyGames() != 0 {
		t.Fatal("a game that was taken down came back by itself")
	}
	want(t, as(t, srv, "POST", "/v1/games/"+id+"/visibility", map[string]any{"visibility": "public"}, "kid-1", false), http.StatusOK)
	want(t, as(t, srv, "GET", pic, nil, "viewer", false), http.StatusOK)
}

func TestAPostWhoseWordsNeedALookWaits(t *testing.T) {
	srv := comicServer(t)
	g := makeWith(t, srv, map[string]any{"content": mochiContent(), "post": map[string]any{"idea": "Meet me in secret"}}, "kid-1")
	if g.ModerationStatus != "pending" || g.Comic == nil || g.Comic.Status != "pending" {
		t.Fatalf("status %q, comic %+v", g.ModerationStatus, g.Comic)
	}
	want(t, as(t, srv, "GET", "/v1/games/"+g.ID, nil, "viewer", false), http.StatusNotFound)
	if len(srv.reports) != 1 {
		t.Fatalf("%d reports", len(srv.reports))
	}
}

func TestAFailedGameIsNeverPosted(t *testing.T) {
	srv := comicServer(t)
	srv.runner.ConfigureBrowserGate(nil, true) // every game fails its check
	rec := do(t, srv, "POST", "/v1/games", map[string]any{"intent": "A cat", "auto_confirm": true, "post": map[string]any{}}, "kid-1")
	var made madeGame
	decode(t, rec, &made)
	if job := waitJob(t, srv, made.Job.ID, model.JobFailed); job.Status != model.JobFailed {
		t.Fatalf("job %s", job.Status)
	}
	if srv.PostReadyGames() != 0 {
		t.Fatal("a failed game was posted")
	}
	g, _ := srv.store.GetGame(made.Game.ID)
	if g.PublishedAt != nil || g.Visibility != model.VisibilityPrivate {
		t.Fatalf("failed game: %+v", g)
	}
}

// The server stopped after the game was ready and before it was posted.
func TestARestartFinishesThePost(t *testing.T) {
	srv := comicServer(t)
	id := makeKitGame(t, srv)
	g, _ := srv.store.GetGame(id)
	g.PostWhenReady = &model.PostPlan{Idea: "Breakfast!"}
	srv.store.UpdateGame(g)
	again := New(srv.store, pipeline.NewRunner(srv.store))
	if n := again.PostReadyGames(); n != 1 {
		t.Fatalf("posted %d", n)
	}
	if again.PostReadyGames() != 0 {
		t.Fatal("posted twice")
	}
	if c := feedComicOf(t, again, id); c.Panels[0].Text != "Breakfast!" {
		t.Fatalf("comic: %+v", c)
	}
}

func TestADeletedAccountPostsNothing(t *testing.T) {
	srv := comicServer(t)
	id := makeKitGame(t, srv)
	g, _ := srv.store.GetGame(id)
	g.PostWhenReady = &model.PostPlan{}
	srv.store.UpdateGame(g)
	srv.deletedSubjects["kid-1"] = true
	if n := srv.PostReadyGames(); n != 0 {
		t.Fatalf("posted %d", n)
	}
}

// A repeated tap, or a retry after a lost answer, is the same request.
func TestARepeatedRequestMakesOneGame(t *testing.T) {
	srv := comicServer(t)
	body := func() map[string]any {
		return map[string]any{"intent": "A cat who catches fish", "auto_confirm": true, "request_id": "tap-1", "post": map[string]any{}}
	}
	ids := make([]string, 6)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := do(t, srv, "POST", "/v1/games", body(), "kid-1")
			var made madeGame
			decode(t, rec, &made)
			ids[i] = made.Game.ID
			waitJob(t, srv, made.Job.ID, model.JobDone)
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("one tap made several games: %v", ids)
		}
	}
	if other := makeWith(t, srv, body(), "kid-2"); other.ID == ids[0] {
		t.Fatal("another creator got the first one's game")
	}
	long := body()
	long["request_id"] = strings.Repeat("x", 65)
	want(t, do(t, srv, "POST", "/v1/games", long, "kid-1"), http.StatusBadRequest)
}

func TestPostWordsAreCheckedBeforeAGameIsMade(t *testing.T) {
	srv := comicServer(t)
	before := len(srv.store.ListGames())
	for name, plan := range map[string]map[string]any{
		"idea":    {"idea": strings.Repeat("x", 281)},
		"caption": {"caption": strings.Repeat("x", 1001)},
		"topic":   {"topics": []string{strings.Repeat("x", 41)}},
	} {
		rec := do(t, srv, "POST", "/v1/games", map[string]any{"intent": "A cat", "post": plan}, "kid-1")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if _, problem := postPlan(&model.CreateGameRequest{Post: &model.PostPlan{}}, ""); problem == nil || problem.status != http.StatusUnauthorized {
		t.Errorf("nobody signed in: %+v", problem)
	}
	if after := len(srv.store.ListGames()); after != before {
		t.Fatalf("%d games were made", after-before)
	}
}

func TestARemixIsPostedWithItsOriginal(t *testing.T) {
	srv := comicServer(t)
	parent := makeWith(t, srv, map[string]any{"intent": "A cat who catches fish", "post": map[string]any{"allow_remixes": true}}, "kid-1")
	child := makeWith(t, srv, map[string]any{"parent_game_id": parent.ID, "post": map[string]any{}}, "kid-2")
	if child.PublishedAt == nil || child.RemixParentID != parent.ID {
		t.Fatalf("remix: %+v", child)
	}
	if c := feedComicOf(t, srv, child.ID); len(c.Panels) < 3 {
		t.Fatalf("remix comic: %+v", c)
	}
}

func TestEditingAPost(t *testing.T) {
	srv := comicServer(t)
	g := makeWith(t, srv, map[string]any{"content": mochiContent(), "post": map[string]any{"idea": "Breakfast!", "allow_remixes": true}}, "kid-1")
	path := "/v1/games/" + g.ID + "/post"
	want(t, as(t, srv, "PUT", path, map[string]any{"caption": "hi"}, "viewer", false), http.StatusNotFound)
	want(t, as(t, srv, "PUT", path, map[string]any{"caption": strings.Repeat("x", 1001)}, "kid-1", false), http.StatusBadRequest)
	want(t, as(t, srv, "PUT", path, map[string]any{"caption": "For Rae", "topics": []string{"#Cats"}, "allow_remixes": false}, "kid-1", false), http.StatusOK)
	after, _ := srv.store.GetGame(g.ID)
	if after.Caption != "For Rae" || after.Idea != "Breakfast!" || len(after.Topics) != 1 || after.Topics[0] != "Cats" || after.RemixAllowed ||
		after.ModerationStatus != "approved" || !after.PublishedAt.Equal(*g.PublishedAt) || after.PublishedVersion != 1 || after.Comic == nil {
		t.Fatalf("edited: %+v", after)
	}
	// New words go through the same list as the first ones.
	want(t, as(t, srv, "PUT", path, map[string]any{"caption": "keep this between us"}, "kid-1", false), http.StatusOK)
	after, _ = srv.store.GetGame(g.ID)
	if after.ModerationStatus != "pending" || len(srv.reports) != 1 {
		t.Fatalf("status %q, %d reports", after.ModerationStatus, len(srv.reports))
	}
	// Clean words don't lift the check.
	want(t, as(t, srv, "PUT", path, map[string]any{"caption": "sorry"}, "kid-1", false), http.StatusOK)
	if after, _ = srv.store.GetGame(g.ID); after.ModerationStatus != "pending" {
		t.Fatalf("status %q", after.ModerationStatus)
	}
	private := makeKitGame(t, srv)
	want(t, as(t, srv, "PUT", "/v1/games/"+private+"/post", map[string]any{"caption": "hi"}, "kid-1", false), http.StatusConflict)
}

type refusingScanner struct{}

func (refusingScanner) ScanPreview(_ context.Context, _ string, _ int, asset string, _ []byte) (PreviewScanResult, error) {
	if strings.HasPrefix(asset, "comic/") {
		return PreviewScanResult{Status: "failed"}, nil
	}
	return PreviewScanResult{Status: "passed"}, nil
}

// A picture that can't be shown costs the comic its pictures, not the post.
func TestAPictureThatCannotBeShownLeavesTheGamesOwnComic(t *testing.T) {
	srv := comicServer(t)
	srv.previewScanner = refusingScanner{}
	g := makeWith(t, srv, map[string]any{"content": mochiContent(), "post": map[string]any{}}, "kid-1")
	if g.PublishedAt == nil || g.Comic != nil {
		t.Fatalf("post: %v, comic %+v", g.PublishedAt, g.Comic)
	}
	if c := feedComicOf(t, srv, g.ID); c.Source != "game" || len(c.Panels) < 3 {
		t.Fatalf("comic: %+v", c)
	}
}

func TestPostingNeverStopsTheServer(t *testing.T) {
	st := store.NewMemoryStore()
	srv := New(st, pipeline.NewRunner(st))
	now := time.Now()
	st.CreateGame(&model.Game{ID: "odd", OwnerID: "kid-1", Status: model.GameReady, CreatedAt: now, PostWhenReady: &model.PostPlan{}})
	srv.previewScanner = panickingScanner{}
	srv.postWhenReady("odd")
	srv.postWhenReady("missing")
}

type panickingScanner struct{}

func (panickingScanner) ScanPreview(context.Context, string, int, string, []byte) (PreviewScanResult, error) {
	panic("scanner")
}
