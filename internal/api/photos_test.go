package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"doodlequest/internal/creative"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/templates"
)

func placeDataURL(top, low color.RGBA) string {
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			c := top
			if y > 260+(x%80)/4 {
				c = low
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, nil)
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// fullKit is as many pictures as a kit takes, with the last ones places.
func fullKit(places int, role func(i int) string) []map[string]any {
	var assets []map[string]any
	for i := 0; i < creative.MaxContentImages; i++ {
		a := map[string]any{"caption": fmt.Sprintf("thing %c", 'A'+i)}
		if i >= creative.MaxContentImages-places {
			a["image"], a["role"] = map[string]string{"data_url": placeDataURL(color.RGBA{90, 170, 230, 255}, color.RGBA{230, 200, 140, 255})}, "place"
		} else {
			a["image"] = map[string]string{"data_url": blobDataURL(color.RGBA{uint8(40 + 20*i), 90, uint8(220 - 20*i), 255})}
			if r := role(i); r != "" {
				a["role"] = r
			}
		}
		assets = append(assets, a)
	}
	return assets
}

func makeKit(t *testing.T, srv *Server, body map[string]any) (*model.Game, *model.Job) {
	t.Helper()
	body["auto_confirm"] = true
	rec := do(t, srv, "POST", "/v1/games", body, "kid-1")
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
	game, _ := srv.store.GetGame(created.Game.ID)
	return game, job
}

// A full kit makes a game in every way to play, and every picture is in it,
// with roles left open or all chosen.
func TestEveryPictureOfAFullKitIsInTheGame(t *testing.T) {
	srv := newHeuristicServer()
	open := func(int) string { return "" }
	chosen := func(i int) string {
		return []string{"hero", "goodie", "goodie", "hazard", "goodie", "hazard", "goodie", "friend", "friend", "scenery"}[i]
	}
	for _, play := range templates.Plays {
		for name, kit := range map[string][]map[string]any{
			"open": fullKit(0, open), "open with places": fullKit(2, open), "chosen": fullKit(0, chosen),
			"short trail": fullKit(4, open),
		} {
			t.Run(play+"/"+name, func(t *testing.T) {
				t.Parallel()
				pick := map[string]any{"play": play, "pack": "garden"}
				if name == "short trail" {
					pick["trail"] = []string{"meadow", "moon"}
				}
				game, job := makeKit(t, srv, map[string]any{"content": map[string]any{"assets": kit}, "template": pick})
				shown := map[string]bool{}
				for _, e := range game.GameIR.Scenes[0].Entities {
					shown[e.AssetID] = true
				}
				shown[game.GameIR.Scenes[0].BackgroundAssetID] = true
				for _, s := range job.DesignDoc.Gist.Subjects {
					if !shown[s.ElementID] {
						t.Errorf("%s (%s) is not in the game", s.Name, s.Role)
					}
				}
			})
		}
	}
}

// A picture of a place is the scene behind play, softened and cut to the
// screen, and the next one follows as the goal fills. The picture itself is
// never served, and a remix in another look keeps the place.
func TestAPictureOfAPlaceIsTheScene(t *testing.T) {
	srv := newHeuristicServer()
	beach := placeDataURL(color.RGBA{90, 170, 230, 255}, color.RGBA{230, 200, 140, 255})
	game, _ := makeKit(t, srv, map[string]any{"style": "sticker", "template": map[string]any{"play": "catch"}, "content": map[string]any{"assets": []map[string]any{
		{"image": map[string]string{"data_url": blobDataURL(color.RGBA{200, 90, 40, 255})}, "caption": "my cat Mochi"},
		{"image": map[string]string{"data_url": beach}, "caption": "our beach", "role": "place"},
		{"image": map[string]string{"data_url": placeDataURL(color.RGBA{20, 20, 60, 255}, color.RGBA{60, 40, 90, 255})}, "role": "place"},
	}}})
	r := game.Recipe
	if len(r.Photos) != 2 || r.Hero.Name != "Mochi" {
		t.Fatalf("recipe %+v", r)
	}
	scene := game.GameIR.Scenes[0]
	if scene.BackgroundAssetID != r.Photos[0] {
		t.Fatalf("background %q, want %q", scene.BackgroundAssetID, r.Photos[0])
	}
	data, ct, ok := srv.store.GetArtifact(game.ID, "sprites/"+r.Photos[0]+".jpg")
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if !ok || ct != "image/jpeg" || err != nil || cfg.Width != 1092 || cfg.Height != 2363 { // a screenful, sharp on every iPhone and iPad
		t.Fatalf("scene %s %dx%d %v", ct, cfg.Width, cfg.Height, err)
	}
	turned := false
	for _, rule := range game.GameIR.Rules {
		turned = turned || rule.ID == "to-photo-2" && rule.Actions[0].Target == "photo-2"
	}
	if !turned {
		t.Error("the second place never shows")
	}
	if rec := do(t, srv, "GET", "/v1/games/"+game.ID+"/package", nil, "kid-1"); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "source/") {
		t.Fatalf("package %d", rec.Code)
	}

	rec := do(t, srv, "POST", "/v1/games", map[string]any{"parent_game_id": game.ID, "style": "pixel", "auto_confirm": true}, "kid-1")
	var made struct {
		Game model.Game `json:"game"`
		Job  model.Job  `json:"job"`
	}
	decode(t, rec, &made)
	if job := waitJob(t, srv, made.Job.ID, model.JobDone); job.Status != model.JobDone {
		t.Fatalf("remix %s: %s", job.Status, job.Error)
	}
	if again, _, ok := srv.store.GetArtifact(made.Game.ID, "sprites/"+r.Photos[0]+".jpg"); !ok || bytes.Equal(again, data) {
		t.Error("the remix should show the place in its own look")
	}
}

// With no hero among the pictures, the one picked from the cast plays.
func TestAPickedHeroPlaysWithTheCreatorsPictures(t *testing.T) {
	srv := newHeuristicServer()
	game, _ := makeKit(t, srv, map[string]any{
		"template": map[string]any{"play": "dodge", "pack": "ocean", "hero": "more/robot"},
		"content": map[string]any{"assets": []map[string]any{
			{"image": map[string]string{"data_url": blobDataURL(color.RGBA{200, 90, 40, 255})}, "caption": "pie", "role": "goodie"}}}})
	if r := game.Recipe; r.Hero.Sprite != "art_more_robot" || r.Goodies[0].Name != "pie" || r.Hazards[0].Sprite != "art_ocean_jellyfish" {
		t.Fatalf("cast %+v", r)
	}
}

type fixedLeanings []Leaning

func (f fixedLeanings) Leanings(_ context.Context, userID string) []Leaning {
	if userID == "" {
		return f[:1]
	}
	return f
}

// The questions and their art load before anyone signs in, and leanings
// are checked before they reach a client.
func TestTemplatesArePublicAndCarryLeanings(t *testing.T) {
	for _, path := range []string{"/v1/templates", "/v1/templates/art/drawn/space/rocket.png"} {
		if requiresUserAuth(httptest.NewRequest("GET", path, nil)) {
			t.Errorf("%s needs a sign-in, but a picture view sends none", path)
		}
		if !requiresUserAuth(httptest.NewRequest("POST", path, nil)) {
			t.Errorf("POST %s should need a sign-in", path)
		}
	}
	srv := newHeuristicServer()
	read := func() (v templatesView) {
		rec := do(t, srv, "GET", "/v1/templates", nil, "kid-1")
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := read()
	if v.Leanings != nil || v.Limits.Pictures != creative.MaxContentImages || v.Limits.Goodies != recipe.MaxGoodies {
		t.Fatalf("limits %+v leanings %v", v.Limits, v.Leanings)
	}
	srv.SetLeaningSource(fixedLeanings{
		{"play", "quest", 0.6, "You like adventures"}, {"play", "chess", 1, ""}, {"mood", "calm", 1, ""},
		{"pack", "ocean", 7, strings.Repeat("x", 61)}, {"pack", "snow", -1, ""},
	})
	want := []Leaning{{"play", "quest", 0.6, "You like adventures"}, {"pack", "ocean", 1, ""}}
	if got := read().Leanings; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("leanings %v, want %v", got, want)
	}
}

// Every world and every piece of the cast can be recommended from words.
func TestAnswersCarryTheWordsTheyGoWith(t *testing.T) {
	for _, q := range templates.Questions() {
		if q.ID != "pack" && q.ID != "hero" && q.ID != "catch" && q.ID != "dodge" && q.ID != "trail" {
			continue
		}
		for _, a := range q.Choices {
			if len(a.Words) == 0 {
				t.Errorf("%s %s has no words", q.ID, a.ID)
			}
		}
	}
}

// A subject the phone already cut out keeps its own outline, however pale
// it is: a white cat on nothing is still a whole white cat.
func TestACutOutPictureKeepsItsPaleSubject(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 600, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 600; x++ {
			if (x-300)*(x-300)+(y-300)*(y-300) < 200*200 {
				img.SetNRGBA(x, y, color.NRGBA{250, 250, 248, 255})
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	srv := newHeuristicServer()
	game, _ := makeKit(t, srv, map[string]any{"content": map[string]any{"assets": []map[string]any{
		{"image": map[string]string{"data_url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())}, "caption": "Snowy", "role": "hero"},
	}}})
	data, _, _ := srv.store.GetArtifact(game.ID, "sprites/"+game.Recipe.Hero.Sprite+".png")
	sprite, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := sprite.Bounds()
	if _, _, _, a := sprite.At(b.Dx()/2, b.Dy()/2).RGBA(); a == 0 {
		t.Error("the cat has a hole in it")
	}
	if _, _, _, a := sprite.At(0, 0).RGBA(); a != 0 {
		t.Error("the corner should be see-through")
	}
}
