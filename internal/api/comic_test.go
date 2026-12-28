package api

import (
	"context"
	"encoding/json"
	"image/color"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"doodlequest/internal/inventory"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

const reviewToken = "review-token"

// as sends one request with no moderation token unless asked to.
func as(t *testing.T, srv *Server, method, path string, body any, user string, reviewer bool) *httptest.ResponseRecorder {
	t.Helper()
	raw := ""
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		raw = string(b)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(raw))
	if user != "" {
		req.Header.Set("X-User-ID", user)
	}
	if reviewer {
		req.Header.Set("X-Moderation-Token", reviewToken)
	}
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	return rec
}

func comicServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("DQ_SOCIAL_STATE_FILE", filepath.Join(dir, "social-state.json"))
	t.Setenv("DQ_SOCIAL_EVENTS_FILE", filepath.Join(dir, "social-events.jsonl"))
	t.Setenv("DQ_MODERATION_AUDIT_FILE", filepath.Join(dir, "audit.jsonl"))
	t.Setenv("DQ_MODERATION_TOKEN", reviewToken)
	return newHeuristicServer()
}

// makeKitGame makes a game from two pictures, a private note and a story.
func makeKitGame(t *testing.T, srv *Server) string {
	t.Helper()
	rec := do(t, srv, "POST", "/v1/games", map[string]any{
		"intent": "PRIVATE-IDEA for my shy cousin", "content": mochiContent(), "auto_confirm": true}, "kid-1")
	var created struct {
		Game model.Game `json:"game"`
		Job  model.Job  `json:"job"`
	}
	decode(t, rec, &created)
	if job := waitJob(t, srv, created.Job.ID, model.JobDone); job.Status != model.JobDone {
		t.Fatalf("job %s: %s", job.Status, job.Error)
	}
	return created.Game.ID
}

func feedComicOf(t *testing.T, srv *Server, id string) *comicView {
	t.Helper()
	rec := as(t, srv, "GET", "/v1/feed", nil, "viewer", false)
	var feed struct {
		Cards []struct {
			GameID string     `json:"game_id"`
			Comic  *comicView `json:"comic"`
		} `json:"cards"`
	}
	decode(t, rec, &feed)
	for _, c := range feed.Cards {
		if c.GameID == id {
			return c.Comic
		}
	}
	t.Fatalf("game %s is not in the feed: %s", id, rec.Body.String())
	return nil
}

func want(t *testing.T, rec *httptest.ResponseRecorder, code int) {
	t.Helper()
	if rec.Code != code {
		t.Fatalf("got %d, want %d: %s", rec.Code, code, rec.Body.String())
	}
}

func TestComicShowsOnlyWhatItsCreatorChose(t *testing.T) {
	srv := comicServer(t)
	id := makeKitGame(t, srv)
	path := "/v1/games/" + id

	// The draft lays out both pictures and the story, for its owner alone.
	want(t, as(t, srv, "GET", path+"/comic/draft", nil, "viewer", false), http.StatusNotFound)
	rec := as(t, srv, "GET", path+"/comic/draft", nil, "kid-1", false)
	want(t, rec, http.StatusOK)
	var draft struct {
		Panels   []comicPanelView   `json:"panels"`
		Pictures []comicPictureView `json:"pictures"`
	}
	decode(t, rec, &draft)
	if len(draft.Panels) != 4 || draft.Panels[0].Picture != "asset_1" || draft.Panels[1].Picture != "asset_2" ||
		draft.Panels[0].From != "ai" || draft.Panels[1].From != "creator" || draft.Panels[2].Kind != "art" {
		t.Fatalf("draft panels: %+v", draft.Panels)
	}
	if len(draft.Pictures) < 2 || draft.Pictures[1].Picture != "asset_2" || draft.Pictures[1].Aspect != 1 {
		t.Fatalf("draft pictures: %+v", draft.Pictures)
	}
	want(t, as(t, srv, "GET", draft.Panels[0].ImageURL, nil, "kid-1", false), http.StatusOK)
	want(t, as(t, srv, "GET", draft.Panels[0].ImageURL, nil, "viewer", false), http.StatusNotFound)
	want(t, as(t, srv, "GET", draft.Panels[0].ImageURL, nil, "", false), http.StatusNotFound)

	// Post it with one of the two pictures.
	comic := map[string]any{"why": "For my little brother, who is scared of vacuums.", "panels": []map[string]any{
		{"picture": "asset_2", "text": "Mochi wakes up hungry.", "from": "ai"},
		{"picture": draft.Panels[2].Picture, "text": "I hear a roar!", "speech": true}}}
	rec = as(t, srv, "POST", path+"/publish", map[string]any{"caption": "Enjoy!", "comic": comic}, "kid-1", false)
	want(t, rec, http.StatusAccepted)

	// It is public with the post, with no review in between.
	pic := path + "/comic/1/asset_2"
	c := feedComicOf(t, srv, id)
	if c.Source != "author" || len(c.Panels) != 2 || c.Why == "" || c.Panels[0].ImageURL != pic ||
		c.Panels[0].Kind != "photo" || c.Panels[0].Aspect != 1 || c.Panels[0].From != "creator" || !c.Panels[1].Speech || c.Panels[1].Kind != "art" {
		t.Fatalf("public comic: %+v", c)
	}
	rec = as(t, srv, "GET", pic, nil, "", false)
	want(t, rec, http.StatusOK)
	if cc := rec.Header().Get("Cache-Control"); cc != "private, no-cache" {
		t.Fatalf("an original must be asked for again each time, got %q", cc)
	}
	want(t, as(t, srv, "GET", c.Panels[1].ImageURL, nil, "", false), http.StatusOK)
	// The picture they left out stays private, by any name.
	for _, p := range []string{"/comic/1/asset_1", "/comic/draft/asset_1", "/comic/2/asset_2", "/comic/1/asset_01",
		"/comic/1/drawing", "/comic/1/..%2Fsource%2Fasset_1.jpg", "/comic/1/source%2Fasset_1.jpg"} {
		if rec = as(t, srv, "GET", path+p, nil, "viewer", false); rec.Code == http.StatusOK {
			t.Errorf("%s served a picture its creator left out", p)
		}
	}
}

// A post whose words match the screening list waits, and its comic with it.
func TestAComicWhoseWordsMatchWaits(t *testing.T) {
	srv := comicServer(t)
	id := makeKitGame(t, srv)
	path := "/v1/games/" + id
	comic := map[string]any{"why": heldCaption, "panels": []map[string]any{{"picture": "asset_2"}}}
	want(t, as(t, srv, "POST", path+"/publish", map[string]any{"caption": "Enjoy!", "comic": comic}, "kid-1", false), http.StatusAccepted)
	pic := path + "/comic/1/asset_2"
	want(t, as(t, srv, "GET", pic, nil, "viewer", false), http.StatusNotFound)
	want(t, as(t, srv, "GET", path+"/package", nil, "viewer", false), http.StatusNotFound)
	want(t, as(t, srv, "GET", pic, nil, "kid-1", false), http.StatusOK)
	want(t, as(t, srv, "GET", "/v1/moderation/comics", nil, "viewer", false), http.StatusForbidden)
	rec := as(t, srv, "GET", "/v1/moderation/comics", nil, "", true)
	want(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), pic) {
		t.Fatalf("review list: %s", rec.Body.String())
	}
	want(t, as(t, srv, "GET", pic, nil, "", true), http.StatusOK)
	want(t, as(t, srv, "POST", path+"/moderation", map[string]any{"status": "approved"}, "", true), http.StatusOK)
	want(t, as(t, srv, "GET", pic, nil, "viewer", false), http.StatusOK)
}

// Nothing a viewer can read repeats what the creator kept to themselves.
func TestPrivateWordsNeverReachAViewer(t *testing.T) {
	srv := comicServer(t)
	id := makeKitGame(t, srv)
	path := "/v1/games/" + id
	want(t, as(t, srv, "POST", path+"/publish", map[string]any{"caption": "Enjoy!", "comic": map[string]any{
		"why": "Hello", "panels": []map[string]any{{"picture": "asset_1", "text": "Hi"}}}}, "kid-1", false), http.StatusAccepted)
	g, _ := srv.store.GetGame(id)
	jobID := g.JobID
	// The changed comic waits, because its words match.
	want(t, as(t, srv, "PUT", path+"/comic", map[string]any{"why": "UNREVIEWED-WHY " + heldCaption,
		"panels": []map[string]any{{"picture": "asset_1", "text": "UNREVIEWED-TEXT"}}}, "kid-1", false), http.StatusAccepted)
	want(t, as(t, srv, "POST", path+"/save", nil, "viewer", false), http.StatusOK)

	for _, p := range []string{path, path + "/post", path + "/comic", path + "/package", "/v1/feed", "/v1/users/kid-1",
		"/v1/users/me/saved", "/v1/jobs/" + jobID} {
		rec := as(t, srv, "GET", p, nil, "viewer", false)
		want(t, rec, http.StatusOK)
		body := rec.Body.String()
		for _, secret := range []string{"PRIVATE-IDEA", "UNREVIEWED", "design_doc", "is scared of the vacuum cleaner"} {
			if strings.Contains(body, secret) {
				t.Errorf("GET %s shows %q", p, secret)
			}
		}
		if strings.Contains(body, jobID) && !strings.HasPrefix(p, "/v1/jobs/") {
			t.Errorf("GET %s names the design job", p)
		}
	}
	// Their owner still has all of it.
	rec := as(t, srv, "GET", path, nil, "kid-1", false)
	if !strings.Contains(rec.Body.String(), "PRIVATE-IDEA") || !strings.Contains(rec.Body.String(), jobID) {
		t.Error("the owner lost their own words")
	}
}

func TestAPostWithoutAComicIsToldFromTheGame(t *testing.T) {
	srv := comicServer(t)
	id := makeKitGame(t, srv)
	path := "/v1/games/" + id
	want(t, as(t, srv, "POST", path+"/publish", map[string]any{"idea": "a cat and her breakfast"}, "kid-1", false), http.StatusAccepted)
	c := feedComicOf(t, srv, id)
	if c.Source != "game" || c.Why != "" || len(c.Panels) != 5 || c.Panels[0].Kind != "poster" ||
		c.Panels[0].Text != "a cat and her breakfast" || c.Panels[1].From != "ai" || c.Panels[2].From != "creator" {
		t.Fatalf("comic from the game: %+v", c)
	}
	for _, p := range c.Panels {
		if p.Kind == "photo" || strings.Contains(p.ImageURL, "asset_") {
			t.Fatalf("an original was shown: %+v", p)
		}
		want(t, as(t, srv, "GET", p.ImageURL, nil, "viewer", false), http.StatusOK)
	}
}

func TestChangingAndRemovingAComic(t *testing.T) {
	srv := comicServer(t)
	id := makeKitGame(t, srv)
	path := "/v1/games/" + id
	panels := []map[string]any{{"picture": "asset_1", "text": "Here is Mochi."}}
	held := []map[string]any{{"picture": "asset_2", "text": heldCaption}}
	want(t, as(t, srv, "PUT", path+"/comic", map[string]any{"panels": panels}, "kid-1", false), http.StatusConflict)
	want(t, as(t, srv, "POST", path+"/publish", map[string]any{"comic": map[string]any{"panels": panels}}, "kid-1", false), http.StatusAccepted)
	want(t, as(t, srv, "GET", path+"/comic/1/asset_1", nil, "viewer", false), http.StatusOK)

	// A change whose words match is hidden, old pictures included, until its
	// own review.
	want(t, as(t, srv, "PUT", path+"/comic", map[string]any{"panels": panels}, "viewer", false), http.StatusNotFound)
	want(t, as(t, srv, "PUT", path+"/comic", map[string]any{"panels": held}, "kid-1", false), http.StatusAccepted)
	want(t, as(t, srv, "GET", path+"/comic/1/asset_1", nil, "viewer", false), http.StatusNotFound)
	if c := feedComicOf(t, srv, id); c.Source != "game" {
		t.Fatalf("an unreviewed change shows: %+v", c)
	}
	// Approving the post again does not cover a comic changed since.
	want(t, as(t, srv, "POST", path+"/moderation", map[string]any{"status": "approved"}, "", true), http.StatusOK)
	if c := feedComicOf(t, srv, id); c.Source != "game" {
		t.Fatalf("the post's review covered a changed comic: %+v", c)
	}
	review := func(revision int, status string) *httptest.ResponseRecorder {
		return as(t, srv, "POST", path+"/comic/moderation", map[string]any{"status": status, "revision": revision}, "", true)
	}
	want(t, as(t, srv, "POST", path+"/comic/moderation", map[string]any{"status": "approved", "revision": 2}, "kid-1", false), http.StatusForbidden)
	want(t, review(1, "approved"), http.StatusConflict)
	want(t, review(2, "maybe"), http.StatusBadRequest)
	want(t, review(2, "approved"), http.StatusOK)
	if c := feedComicOf(t, srv, id); c.Source != "author" || !strings.HasSuffix(c.Panels[0].ImageURL, "/comic/2/asset_2") {
		t.Fatalf("approved change: %+v", c)
	}
	// Any other change is public at once.
	want(t, as(t, srv, "PUT", path+"/comic", map[string]any{"panels": panels}, "kid-1", false), http.StatusAccepted)
	if c := feedComicOf(t, srv, id); c.Source != "author" || !strings.HasSuffix(c.Panels[0].ImageURL, "/comic/3/asset_1") {
		t.Fatalf("change: %+v", c)
	}

	want(t, as(t, srv, "DELETE", path+"/comic", nil, "viewer", false), http.StatusNotFound)
	want(t, as(t, srv, "DELETE", path+"/comic", nil, "kid-1", false), http.StatusOK)
	want(t, as(t, srv, "GET", path+"/comic/3/asset_1", nil, "viewer", false), http.StatusNotFound)
	want(t, review(3, "approved"), http.StatusNotFound)
	want(t, as(t, srv, "PUT", path+"/comic", map[string]any{"panels": panels}, "kid-1", false), http.StatusAccepted)
	want(t, review(3, "approved"), http.StatusConflict)
	want(t, review(4, "rejected"), http.StatusOK)
	if c := feedComicOf(t, srv, id); c.Source != "game" {
		t.Fatalf("a rejected comic shows: %+v", c)
	}
}

func TestABadComicPostsNothing(t *testing.T) {
	srv := comicServer(t)
	id := makeKitGame(t, srv)
	for name, c := range map[string]map[string]any{
		"unknown picture": {"panels": []map[string]any{{"picture": "asset_9"}}},
		"stored file":     {"panels": []map[string]any{{"picture": "source/asset_1.jpg"}}},
		"no panels":       {"why": "x"},
		"blocked word":    {"why": nameBlocklist[0], "panels": []map[string]any{{"text": "hi"}}},
	} {
		rec := as(t, srv, "POST", "/v1/games/"+id+"/publish", map[string]any{"comic": c}, "kid-1", false)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_comic") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if g, _ := srv.store.GetGame(id); g.PublishedAt != nil || g.Visibility != model.VisibilityPrivate {
		t.Fatal("a refused comic posted the game")
	}
}

type pickyScanner struct{ refuse string }

func (p pickyScanner) ScanPreview(_ context.Context, _ string, _ int, asset string, _ []byte) (PreviewScanResult, error) {
	if asset == p.refuse {
		return PreviewScanResult{Status: "rejected"}, nil
	}
	return PreviewScanResult{Status: "passed"}, nil
}

func TestComicPicturesGoThroughTheSafetyScan(t *testing.T) {
	srv := comicServer(t)
	id := makeKitGame(t, srv)
	post := func(picture string) *httptest.ResponseRecorder {
		return as(t, srv, "POST", "/v1/games/"+id+"/publish",
			map[string]any{"comic": map[string]any{"panels": []map[string]any{{"picture": picture}}}}, "kid-1", false)
	}
	srv.SetPreviewScanRequired(true)
	want(t, post("asset_1"), http.StatusServiceUnavailable)
	srv.SetPreviewScanner(pickyScanner{refuse: "comic/asset_1"})
	want(t, post("asset_1"), http.StatusUnprocessableEntity)
	want(t, post("asset_2"), http.StatusAccepted)
}

func TestDeletingAnAccountTakesItsComicsDown(t *testing.T) {
	srv := comicServer(t)
	id := makeKitGame(t, srv)
	want(t, as(t, srv, "POST", "/v1/games/"+id+"/publish",
		map[string]any{"comic": map[string]any{"why": "mine", "panels": []map[string]any{{"picture": "asset_1"}}}}, "kid-1", false), http.StatusAccepted)
	srv.removeOwnerComics("someone-else")
	if g, _ := srv.store.GetGame(id); len(g.Comic.Panels) != 1 {
		t.Fatal("another account's deletion took it")
	}
	srv.removeOwnerComics("kid-1")
	if g, _ := srv.store.GetGame(id); len(g.Comic.Panels) != 0 || g.Comic.Why != "" {
		t.Fatal("the comic outlived its account")
	}
}

// A single drawing (POST /v1/ingest) can be a panel too.
func TestADrawingCanBeInTheComic(t *testing.T) {
	st := store.NewMemoryStore()
	srv := New(st, pipeline.NewRunner(st))
	t.Setenv("DQ_ALLOW_INSECURE_USER_ID", "true")
	rec := do(t, srv, "POST", "/v1/ingest", map[string]any{"images": []map[string]string{{"data_url": blobDataURL(color.RGBA{200, 40, 40, 255})}}}, "kid-1")
	var ing model.IngestResult
	decode(t, rec, &ing)
	rec = do(t, srv, "POST", "/v1/games", map[string]any{"ingest_id": ing.IngestID, "auto_confirm": true}, "kid-1")
	var created struct {
		Game model.Game `json:"game"`
		Job  model.Job  `json:"job"`
	}
	decode(t, rec, &created)
	waitJob(t, srv, created.Job.ID, model.JobDone)
	rec = do(t, srv, "GET", "/v1/games/"+created.Game.ID+"/comic/draft", nil, "kid-1")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/comic/draft/drawing") {
		t.Fatalf("draft: %d %s", rec.Code, rec.Body.String())
	}
	want(t, do(t, srv, "GET", "/v1/games/"+created.Game.ID+"/comic/draft/drawing", nil, "kid-1"), http.StatusOK)
}

// Every shipped game, and one made before games kept a story, has a comic of
// at least three panels in the feed, and every picture in it can be opened.
func TestEveryGameInTheFeedHasAComicToTurn(t *testing.T) {
	srv := comicServer(t)
	if err := inventory.Load(srv.store, filepath.Join("..", "..", "inventory")); err != nil {
		t.Fatal(err)
	}
	srv.BackfillPublishPosters(context.Background())
	old := makeKitGame(t, srv)
	want(t, as(t, srv, "POST", "/v1/games/"+old+"/publish", map[string]any{"caption": "Enjoy!"}, "kid-1", false), http.StatusAccepted)
	want(t, as(t, srv, "POST", "/v1/games/"+old+"/moderation", map[string]any{"status": "approved"}, "", true), http.StatusOK)
	for _, noRecipe := range []bool{false, true} {
		g, _ := srv.store.GetGame(old)
		g.Recipe.Story = nil
		if noRecipe {
			g.Recipe = nil
		}
		srv.store.UpdateGame(g)
		for _, id := range []string{old, "sample-rainbow-bear", "escape-from-injection", "penguin-heartlight-rescue", "sample-ribbon-sky"} {
			c := feedComicOf(t, srv, id)
			if c == nil || c.Source != "game" || len(c.Panels) < 3 {
				t.Fatalf("%s: %+v", id, c)
			}
			for _, p := range c.Panels {
				if p.ImageURL == "" {
					t.Fatalf("%s: a panel with no picture: %+v", id, p)
				}
				want(t, as(t, srv, "GET", p.ImageURL, nil, "", false), http.StatusOK)
				if id != old && p.Text != "" && p.From != "ai" {
					t.Fatalf("%s: %+v", id, p)
				}
			}
		}
	}
}
