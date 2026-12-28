package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"strings"
	"testing"

	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
	"doodlequest/internal/templates"
)

func makeFrom(t *testing.T, srv *Server, st store.Store, body map[string]any) (*model.Game, *model.Job) {
	t.Helper()
	body["auto_confirm"] = true
	rec := do(t, srv, "POST", "/v1/games", body, "kid-1")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("create %v: %d %s", body, rec.Code, rec.Body.String())
	}
	var created struct {
		Game model.Game `json:"game"`
		Job  model.Job  `json:"job"`
	}
	decode(t, rec, &created)
	job := waitJob(t, srv, created.Job.ID, model.JobDone)
	if job.Status != model.JobDone {
		t.Fatalf("%v: job %s: %s", body, job.Status, job.Error)
	}
	game, _ := st.GetGame(created.Game.ID)
	return game, job
}

// The short questions, their defaults and the art behind them are one
// catalog: every option exists and every picture loads in every look.
func TestTemplatesServesTheShortQuestions(t *testing.T) {
	srv := newGenServer(fakeCreative{})
	rec := do(t, srv, "GET", "/v1/templates", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("templates %d", rec.Code)
	}
	var v templatesView
	decode(t, rec, &v)
	for _, p := range v.Packs {
		if len(p.Titles) != len(v.Plays) {
			t.Errorf("%s has %d names for %d ways to play", p.ID, len(p.Titles), len(v.Plays))
		}
		if rec := do(t, srv, "GET", strings.ReplaceAll(p.Backdrop, "{style}", "neon"), nil, ""); rec.Code != http.StatusOK {
			t.Errorf("%s has no painted scene: %d", p.ID, rec.Code)
		}
	}
	steps := map[string]bool{}
	for _, q := range v.Questions {
		steps[q.Step] = true
		if q.Prompt == "" || q.Max < 1 || len(q.Choices) < 2 || len(q.Options) != len(q.Choices) {
			t.Errorf("question %+v", q)
		}
		known := q.Default == "" && q.Step == "cast"
		for i, c := range q.Choices {
			known = known || c.ID == q.Default
			if q.Options[i] != c.ID || c.Name == "" {
				t.Errorf("%s offers %+v", q.ID, c)
			}
			if c.Art != "" {
				if rec := do(t, srv, "GET", strings.ReplaceAll(c.Art, "{style}", "drawn"), nil, ""); rec.Code != http.StatusOK {
					t.Errorf("%s/%s has no picture: %d", q.ID, c.ID, rec.Code)
				}
			}
		}
		if !known {
			t.Errorf("%s: default %q is not one of its answers", q.ID, q.Default)
		}
	}
	if len(v.Questions) != 12 || len(steps) != 5 {
		t.Fatalf("%d questions on %d pages", len(v.Questions), len(steps))
	}
	art := v.Packs[0].Hero.Art
	for _, s := range v.Styles {
		rec := do(t, srv, "GET", strings.ReplaceAll(art, "{style}", s.ID), nil, "")
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || rec.Body.Len() == 0 {
			t.Errorf("art in %s: %d", s.ID, rec.Code)
		}
	}
	for _, path := range []string{"/v1/templates/art/oil/space/star.png", "/v1/templates/art/drawn/space/star", "/v1/templates/art/drawn/castle/star.png"} {
		if rec := do(t, srv, "GET", path, nil, ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}

// Picks alone make a playable game with no model, and the pictures shown
// while picking are the ones in the game.
func TestPicksAloneMakeAGame(t *testing.T) {
	st := store.NewMemoryStore()
	newGenServer(fakeCreative{}) // sets the development identity
	srv := New(st, pipeline.NewRunner(st))
	game, job := makeFrom(t, srv, st, map[string]any{"template": map[string]any{"play": "whack", "pack": "spooky"}, "style": "neon"})
	r := game.Recipe
	if r.Mechanic() != "whack" || r.Style != "neon" || r.Title != "Treats, Not Bats" || r.Hero.Name != "little ghost" {
		t.Fatalf("recipe: %+v", r)
	}
	for _, stage := range job.Stages {
		if stage.CostUSD != 0 || stage.TokensIn != 0 {
			t.Errorf("stage %s called a model: %+v", stage.Name, stage)
		}
	}
	shown := do(t, srv, "GET", "/v1/templates/art/neon/spooky/ghost.png", nil, "").Body.Bytes()
	inGame, _, ok := st.GetArtifact(game.ID, "sprites/art_spooky_ghost.png")
	if !ok || !bytes.Equal(shown, inGame) {
		t.Error("the game's hero is not the picture the creator saw")
	}
	for _, s := range game.Manifest.Assets.Sprites {
		if strings.HasPrefix(s.ID, "art_") != (s.Source == "library") {
			t.Errorf("sprite %s is recorded as %s", s.ID, s.Source)
		}
	}
	for _, a := range game.GameIR.Assets {
		if strings.HasPrefix(a.ID, "art_") && a.Source != "platform" {
			t.Errorf("asset %s is recorded as %s", a.ID, a.Source)
		}
	}

	// A world alone plays the default way; a name is the creator's own.
	game, _ = makeFrom(t, srv, st, map[string]any{"template": map[string]any{"pack": "ocean", "title": "  Sheldon's   Swim "}})
	if game.Recipe.Mechanic() != "dodge" || game.Title != "Sheldon's Swim" {
		t.Fatalf("%s / %q", game.Recipe.Mechanic(), game.Title)
	}

	// Every other question reaches the game too.
	mixed, _ := makeFrom(t, srv, st, map[string]any{"style": "sticker", "template": map[string]any{"play": "catch", "pack": "snow",
		"hero": "more/robot", "catch": []string{"more/coin", "more/gem"}, "level": "tricky", "length": "quick", "surprise": "none", "progress": "path"}})
	if r := mixed.Recipe; r.Hero.Sprite != "art_more_robot" || len(r.Goodies) != 2 || r.Pace != "fast" || r.Goal != 8 || r.Bonus != "" ||
		r.Progress != "path" || r.Scene != "snow" || mixed.Title == "" {
		t.Fatalf("answers: %+v", r)
	}
	shown = do(t, srv, "GET", "/v1/templates/art/sticker/snow/backdrop.png", nil, "").Body.Bytes()
	if inGame, _, _ := st.GetArtifact(mixed.ID, "sprites/backdrop.png"); len(shown) == 0 || !bytes.Equal(shown, inGame) {
		t.Error("the game does not happen in the place the creator saw")
	}

	// It remixes like any other game, and a new look redraws its art.
	remix, _ := makeFrom(t, srv, st, map[string]any{"parent_game_id": game.ID, "genre": "tap", "style": "neon"})
	if remix.Recipe.Mechanic() != "whack" || remix.Recipe.Sky != "" {
		t.Fatalf("remix: %+v", remix.Recipe)
	}
	want := do(t, srv, "GET", "/v1/templates/art/neon/ocean/turtle.png", nil, "").Body.Bytes()
	if got, _, _ := st.GetArtifact(remix.ID, "sprites/art_ocean_turtle.png"); !bytes.Equal(got, want) {
		t.Error("the remix did not redraw the hero in its look")
	}
}

// Whatever a creator brings, every way to play makes a game that plays
// that way, keeps what they brought, and fills only what is missing.
func TestEveryWayToPlayWorksWithTheCreatorsOwnContent(t *testing.T) {
	st := store.NewMemoryStore()
	newGenServer(fakeCreative{})
	srv := New(st, pipeline.NewRunner(st))
	kit := func(pictures int) map[string]any {
		var assets []map[string]any
		for i := 0; i < pictures; i++ {
			assets = append(assets, map[string]any{"image": map[string]any{"data_url": drawingDataURL()}, "caption": fmt.Sprintf("friend %d", i+1)})
		}
		return map[string]any{"content": map[string]any{"assets": assets, "story": []string{"It begins.", "It ends."}}}
	}
	bodies := map[string]func() map[string]any{
		"idea with both":   func() map[string]any { return map[string]any{"intent": "a cat who catches fish and dodges crabs"} },
		"idea with a hero": func() map[string]any { return map[string]any{"intent": "my dog"} },
		"notes only": func() map[string]any {
			return map[string]any{"content": map[string]any{"assets": []map[string]any{{"text": "Mochi the cat", "role": "hero"}}}}
		},
		"one kit picture":   func() map[string]any { return kit(1) },
		"four kit pictures": func() map[string]any { return kit(4) },
	}
	for name, body := range bodies {
		for _, play := range []string{"dodge", "catch", "survive", "pop", "whack"} {
			b := body()
			b["template"] = map[string]any{"play": play}
			game, _ := makeFrom(t, srv, st, b)
			if got := game.Recipe.Mechanic(); got != play {
				t.Errorf("%s: picked %s, plays %s", name, play, got)
			}
			if strings.Contains(name, "both") && game.Recipe.Hero.Name != "cat" {
				t.Errorf("%s: hero %q", name, game.Recipe.Hero.Name)
			}
			inElements := map[string]bool{}
			for _, e := range game.Elements {
				inElements[e.ID] = true
			}
			for _, a := range append(append([]string{}, spritesOf(game)...), game.Recipe.Hero.Sprite) {
				if a != "" && !inElements[a] {
					t.Errorf("%s/%s: sprite %s is not among the game's elements, so it cannot be remixed", name, play, a)
				}
			}
		}
	}

	// A role the creator chose for a picture outranks the way to play.
	b := map[string]any{"template": map[string]any{"play": "catch"}, "content": map[string]any{"assets": []map[string]any{
		{"image": map[string]any{"data_url": drawingDataURL()}, "caption": "Rex", "role": "hero"},
		{"image": map[string]any{"data_url": drawingDataURL()}, "caption": "the vacuum", "role": "hazard"},
	}}}
	game, _ := makeFrom(t, srv, st, b)
	if game.Recipe.Mechanic() != "dodge" || game.Recipe.Hazards[0].Name != "vacuum" {
		t.Errorf("pinned hazard: %+v", game.Recipe)
	}

	// A world picked with an idea only fills the empty roles.
	game, _ = makeFrom(t, srv, st, map[string]any{"intent": "my dog", "template": map[string]any{"play": "dodge", "pack": "snow", "title": "Dog Day"}})
	if game.Title != "Dog Day" || game.Recipe.Hero.Name != "dog" || game.Recipe.Hazards[0].Sprite != "art_snow_icicle" {
		t.Errorf("world with an idea: %+v", game.Recipe)
	}
}

func spritesOf(g *model.Game) []string {
	var out []string
	for _, a := range g.Recipe.Goodies {
		out = append(out, a.Sprite)
	}
	for _, a := range g.Recipe.Hazards {
		out = append(out, a.Sprite)
	}
	return out
}

func TestTemplatePicksAreChecked(t *testing.T) {
	srv := newGenServer(fakeCreative{})
	for _, c := range []struct{ body, code string }{
		{`{"template":{"play":"runner","pack":"space"}}`, "invalid_template"},
		{`{"template":{"pack":"castle"}}`, "invalid_template"},
		{`{"template":{"pack":"space","hero":"more/apple"}}`, "invalid_template"},
		{`{"template":{"pack":"space","level":"brutal"}}`, "invalid_template"},
		{`{"template":{"play":"pop","pack":"space"},"genre":"falling"}`, "invalid_template"},
		{`{"template":{"play":"pop","pack":"space"},"style":"pixel"}`, "invalid_genre_or_style"},
		{`{"template":{"pack":"space"},"parent_game_id":"x"}`, "invalid_template"},
		{`{"template":{"pack":"space","title":"shit show"}}`, "invalid_title"},
		{`{"template":{"play":"pop"}}`, "need elements"},
	} {
		var body map[string]any
		if err := json.Unmarshal([]byte(c.body), &body); err != nil {
			t.Fatal(err)
		}
		rec := do(t, srv, "POST", "/v1/games", body, "kid-1")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("%s: %d %s", c.body, rec.Code, rec.Body.String())
		}
	}
}

// What goes with a creator's pictures is served with the questions, in
// answers that exist, and a world tells its story around their cast.
func TestAWorldTellsItsStoryAroundTheCreatorsPictures(t *testing.T) {
	st := store.NewMemoryStore()
	newGenServer(fakeCreative{}) // sets the development identity
	srv := New(st, pipeline.NewRunner(st))
	var v templatesView
	decode(t, do(t, srv, "GET", "/v1/templates", nil, ""), &v)
	if len(v.Subjects) < 40 || v.Subjects[0].ID != "cat" || v.Subjects[0].Goes["catch"][0] != "more/fish" || !v.Subjects[0].Alive {
		t.Fatalf("%d subjects, first %+v", len(v.Subjects), v.Subjects[0])
	}
	for _, p := range v.Plays {
		if p.Pitch == "" || len(p.Titles) == 0 {
			t.Errorf("%s has no words", p.ID)
		}
	}
	for _, p := range v.Packs {
		if p.Place == "" || p.Told.Open == "" || p.Told.Dodge == "" || p.Told.Near == "" {
			t.Errorf("%s has no words: %+v", p.ID, p)
		}
	}

	picture := map[string]any{"image": map[string]any{"data_url": blobDataURL(color.RGBA{200, 90, 40, 255})}, "caption": "my cat Mochi", "role": "hero"}
	kit := func(story ...string) map[string]any {
		content := map[string]any{"title": "Mochi and the Falling Fish", "assets": []any{picture}}
		if len(story) > 0 {
			content["story"] = story
		}
		return map[string]any{"content": content, "template": map[string]any{"play": "dodge", "pack": "garden", "catch": []string{"more/fish"}, "dodge": "more/vacuum"}}
	}
	game, job := makeFrom(t, srv, st, kit())
	if r := game.Recipe; game.Title != "Mochi and the Falling Fish" || strings.Join(r.Story, "|") != "Good morning! Mochi is filling a basket with fish.|The basket is almost full!" ||
		r.WinText != "What a harvest, Mochi!" || r.Goodies[0].Name != "fish" || r.Hazards[0].Name != "vacuum cleaner" {
		t.Errorf("%q tells %q, %q", game.Title, r.Story, r.WinText)
	}
	for _, line := range job.DesignDoc.Story {
		if line.From != "ai" {
			t.Errorf("%q is passed off as the creator's", line.Text)
		}
	}
	// Their own story is the only one told.
	game, _ = makeFrom(t, srv, st, kit("Mochi wakes up hungry."))
	if told := strings.Join(game.Recipe.Story, "|"); !strings.Contains(told, "Mochi wakes up hungry.") || strings.Contains(told, "basket") {
		t.Errorf("tells %q", told)
	}
}

// Every surprise can be made with every way to play: a heart in a running
// game once failed the balance check, so the game was never made.
func TestEveryWayToPlayCanHaveASurprise(t *testing.T) {
	st := store.NewMemoryStore()
	newGenServer(fakeCreative{})
	srv := New(st, pipeline.NewRunner(st))
	for _, play := range templates.Plays {
		for _, surprise := range []string{"golden", "heart"} {
			game, _ := makeFrom(t, srv, st, map[string]any{"template": map[string]any{"play": play, "pack": "garden", "surprise": surprise}})
			if game.Recipe.Mechanic() != play {
				t.Errorf("%s with %s plays %s", play, surprise, game.Recipe.Mechanic())
			}
		}
	}
}

// The picks say who is in a game from pictures. Its name adds nobody, and
// a game of only dodging dodges what was picked to dodge, not what grows in
// the world.
func TestAPhotoGameHasThePickedThingsInIt(t *testing.T) {
	st := store.NewMemoryStore()
	newGenServer(fakeCreative{})
	srv := New(st, pipeline.NewRunner(st))
	picture := func(caption, role string) map[string]any {
		return map[string]any{"image": map[string]any{"data_url": drawingDataURL()}, "caption": caption, "role": role}
	}
	for _, c := range []struct {
		play, title, want string
		assets            []map[string]any
	}{
		{"survive", "Look Out for the Puddles!", "puddle", []map[string]any{picture("Biscuit", "hero")}},
		{"whack", "Apple Says Treasures Only", "puddle", []map[string]any{picture("apple", "hero"), picture("treasure", "goodie")}},
	} {
		game, _ := makeFrom(t, srv, st, map[string]any{"content": map[string]any{"title": c.title, "assets": c.assets},
			"template": map[string]any{"play": c.play, "pack": "garden", "dodge": "more/puddle"}})
		if h := game.Recipe.Hazards; len(h) != 1 || h[0].Name != c.want {
			t.Errorf("%s avoids %+v, not the %s", c.title, h, c.want)
		}
	}
}
