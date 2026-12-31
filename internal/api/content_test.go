package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"strings"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

func blobDataURL(c color.RGBA) string {
	img := image.NewRGBA(image.Rect(0, 0, 320, 320))
	for y := 0; y < 320; y++ {
		for x := 0; x < 320; x++ {
			px := color.RGBA{248, 244, 232, 255}
			if (x-160)*(x-160)+(y-160)*(y-160) < 80*80 {
				px = c
			}
			img.SetRGBA(x, y, px)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// newHeuristicServer serves with the default no-model provider.
func newHeuristicServer() *Server {
	if os.Getenv("DQ_ALLOW_INSECURE_USER_ID") == "" {
		_ = os.Setenv("DQ_ALLOW_INSECURE_USER_ID", "true")
	}
	st := store.NewMemoryStore()
	return New(st, pipeline.NewRunner(st))
}

func mochiContent() map[string]any {
	return map[string]any{
		"title": "Mochi's Breakfast",
		"assets": []map[string]any{
			{"image": map[string]string{"data_url": blobDataURL(color.RGBA{120, 120, 130, 255})}, "caption": "my cat Mochi", "role": "hero"},
			{"image": map[string]string{"data_url": blobDataURL(color.RGBA{40, 90, 210, 255})}, "caption": "her fish bowl"},
			{"text": "Mochi is scared of the vacuum cleaner."},
		},
		"story": []string{"Mochi wakes up hungry.", "The vacuum roars to life!", "Breakfast at last."},
	}
}

// One request with the creator's pictures, note and story makes a
// published game that keeps their title and beats, uses both pictures as
// the creator's art, and never serves the pictures themselves.
func TestContentKitMakesAPublishedGame(t *testing.T) {
	srv := newHeuristicServer()
	rec := do(t, srv, "POST", "/v1/games", map[string]any{"content": mochiContent(), "auto_confirm": true}, "kid-1")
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
	d := job.DesignDoc
	if d.Gist == nil || d.Title != "Mochi's Breakfast" || len(d.Story) != 4 || d.Story[1].From != "creator" || d.Story[0].From != "ai" {
		t.Fatalf("design: title %q story %+v gist %v", d.Title, d.Story, d.Gist != nil)
	}
	rec = do(t, srv, "GET", "/v1/games/"+created.Game.ID+"/package", nil, "kid-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("package %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, beat := range []string{"Mochi wakes up hungry.", "The vacuum roars to life!", "Breakfast at last."} {
		if !strings.Contains(body, beat) {
			t.Errorf("package does not tell %q", beat)
		}
	}
	var pkg struct {
		IR struct {
			Assets []struct{ ID, Source string } `json:"assets"`
		} `json:"ir"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &pkg)
	drawn := 0
	for _, a := range pkg.IR.Assets {
		if a.Source == "user_drawing" && !strings.HasSuffix(a.ID, "-prize") { // a prize is one of them, on a halo
			drawn++
		}
	}
	if drawn != 2 {
		t.Fatalf("both pictures should be the creator's art: %+v", pkg.IR.Assets)
	}
	for _, p := range []string{"/assets/source", "/assets/asset_1", "/bundle/sprites/asset_1.jpg", "/bundle/source/asset_1.jpg"} {
		if rec = do(t, srv, "GET", "/v1/games/"+created.Game.ID+p, nil, "kid-1"); rec.Code == http.StatusOK {
			t.Fatalf("a kit picture leaked via %s", p)
		}
	}
}

// A plot the app made on the phone is told word for word, and nobody says
// that the creator wrote it.
func TestAPlotFromThePhoneIsToldAsSuggested(t *testing.T) {
	srv := newHeuristicServer()
	kit := map[string]any{
		"title": "Where Is the Dog?", "mood": "adventurous", "story_from": "suggested",
		"assets": []map[string]any{
			{"image": map[string]string{"data_url": blobDataURL(color.RGBA{120, 120, 130, 255})}, "caption": "cat", "role": "hero"},
			{"image": map[string]string{"data_url": blobDataURL(color.RGBA{40, 90, 210, 255})}, "caption": "dog", "role": "friend", "at": "end"},
		},
		"story": []string{"The cat turned around, and the dog was gone!", "Fresh tracks!", "Watch out!", "There! The cat found the dog."},
	}
	rec := do(t, srv, "POST", "/v1/games", map[string]any{"content": kit, "template": map[string]any{"play": "quest", "pack": "garden"}, "auto_confirm": true}, "kid-1")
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
	d := job.DesignDoc
	if len(d.Story) != 4 || d.Title != "Where Is the Dog?" {
		t.Fatalf("title %q story %+v", d.Title, d.Story)
	}
	for _, line := range d.Story {
		if line.From != "ai" {
			t.Errorf("%q is said to be the creator's", line.Text)
		}
	}
	if end := d.Recipe.Trail[len(d.Recipe.Trail)-1].Keeper; end == nil || end.Name != "dog" {
		t.Errorf("the dog is not found at the end: %+v", d.Recipe.Trail)
	}
}

func TestContentKitInputIsChecked(t *testing.T) {
	srv := newHeuristicServer()
	note := func(text string) map[string]any { return map[string]any{"text": text} }
	pic := map[string]any{"image": map[string]string{"data_url": blobDataURL(color.RGBA{200, 40, 40, 255})}}
	place := map[string]any{"image": pic["image"], "role": "place"}
	cases := map[string]struct {
		body map[string]any
		code string
	}{
		"empty":           {map[string]any{"content": map[string]any{"assets": []any{}}}, "invalid_content"},
		"too many images": {map[string]any{"content": map[string]any{"assets": []any{pic, pic, pic, pic, pic, pic, pic, pic, pic, pic, pic}}}, "invalid_content"},
		"image and text":  {map[string]any{"content": map[string]any{"assets": []any{map[string]any{"image": map[string]string{"data_url": "data:x"}, "text": "a"}}}}, "invalid_content"},
		"link only":       {map[string]any{"content": map[string]any{"assets": []any{map[string]any{"image": map[string]string{"url": "https://example.com/a.png"}}}}}, "invalid_content"},
		"bad role":        {map[string]any{"content": map[string]any{"assets": []any{map[string]any{"text": "cat", "role": "boss"}}}}, "invalid_content"},
		"a note as place": {map[string]any{"content": map[string]any{"assets": []any{map[string]any{"text": "the beach", "role": "place"}}}}, "invalid_content"},
		"five places":     {map[string]any{"content": map[string]any{"assets": []any{place, place, place, place, place}}}, "invalid_content"},
		"two heroes":      {map[string]any{"content": map[string]any{"assets": []any{map[string]any{"text": "cat", "role": "hero"}, map[string]any{"text": "dog", "role": "hero"}}}}, "invalid_content"},
		"long beat":       {map[string]any{"content": map[string]any{"assets": []any{note("a cat")}, "story": []string{strings.Repeat("x", 121)}}}, "invalid_content"},
		"seven beats":     {map[string]any{"content": map[string]any{"assets": []any{note("a cat")}, "story": []string{"1", "2", "3", "4", "5", "6", "7"}}}, "invalid_content"},
		"bad mood":        {map[string]any{"content": map[string]any{"assets": []any{note("a cat")}, "mood": "angry"}}, "invalid_content"},
		"who wrote it":    {map[string]any{"content": map[string]any{"assets": []any{note("a cat")}, "story": []string{"One day."}, "story_from": "somebody"}}, "invalid_content"},
		"a hero at last":  {map[string]any{"content": map[string]any{"assets": []any{map[string]any{"image": pic["image"], "role": "hero", "at": "end"}}}}, "invalid_content"},
		"blocked word":    {map[string]any{"content": map[string]any{"assets": []any{note("a cat")}, "story": []string{"the nazi cat"}}}, "invalid_content"},
		"with ingest":     {map[string]any{"ingest_id": "x", "content": map[string]any{"assets": []any{note("a cat")}}}, "invalid_content"},
		"with parent":     {map[string]any{"parent_game_id": "x", "content": map[string]any{"assets": []any{note("a cat")}}}, "invalid_content"},
		"broken picture":  {map[string]any{"content": map[string]any{"assets": []any{map[string]any{"image": map[string]string{"data_url": "data:image/webp;base64,UklGRg=="}}}}}, "invalid_image"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rec := do(t, srv, "POST", "/v1/games", tc.body, "kid-1")
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.code) {
				t.Fatalf("want 400 %s, got %d %s", tc.code, rec.Code, rec.Body.String())
			}
		})
	}
	// Words that only contain a listed word are fine.
	rec := do(t, srv, "POST", "/v1/games", map[string]any{"content": map[string]any{"assets": []any{note("a peacock who loves Dickens")}}}, "kid-1")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("a harmless note was refused: %d %s", rec.Code, rec.Body.String())
	}
}

// Notes alone (no pictures) make a game too: subjects named in words are
// drawn for the creator.
func TestContentKitOfNotesOnly(t *testing.T) {
	srv := newHeuristicServer()
	body := map[string]any{"auto_confirm": true, "content": map[string]any{
		"assets": []any{map[string]any{"text": "Pip the penguin", "role": "hero"}, map[string]any{"text": "Pip loves fish and hides from seals."}},
		"story":  []string{"Pip is hungry.", "Seals ahead!"},
	}}
	rec := do(t, srv, "POST", "/v1/games", body, "kid-1")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Job model.Job `json:"job"`
	}
	decode(t, rec, &created)
	job := waitJob(t, srv, created.Job.ID, model.JobDone)
	r := job.DesignDoc.Recipe
	if job.Status != model.JobDone || r.Hero.Name != "Pip" || len(r.Goodies) == 0 || r.Goodies[0].Name != "fish" || len(r.Hazards) == 0 || r.Hazards[0].Name != "seals" {
		t.Fatalf("job %s %s recipe %+v", job.Status, job.Error, r)
	}
}
