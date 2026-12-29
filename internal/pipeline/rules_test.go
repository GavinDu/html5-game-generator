package pipeline

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"testing"

	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/rules"
	"doodlequest/internal/store"
	"doodlequest/internal/templates"
)

// made is a game after the whole pipeline, held to every rule once more.
func made(t *testing.T, st store.Store, game *model.Game, elements []model.Element, opts StartOptions) *model.Game {
	t.Helper()
	opts.AutoConfirm = true
	job := NewRunner(st).CreateAndStartWith(game, elements, "", nil, opts)
	if done := waitPipelineStatus(t, st, job.ID, model.JobDone); done.Status != model.JobDone {
		t.Fatalf("job %s: %s", done.Status, done.Error)
	}
	got, _ := st.GetGame(game.ID)
	report := rules.Look(got.GameIR, func(uri string) ([]byte, bool) {
		data, _, ok := st.GetArtifact(game.ID, uri)
		return data, ok
	})
	for _, f := range append(append(report.Findings, rules.Played(got.Recipe)...), rules.Fair(got.GameIR)...) {
		t.Errorf("breaks %s", f)
	}
	return got
}

// Every kind of game in every look it comes in keeps every rule about sizes
// and pictures: nothing is stretched, too soft, out of proportion or cut.
func TestEveryKindOfGameKeepsTheRules(t *testing.T) {
	for _, play := range templates.Plays {
		genre, _, ok := recipe.LookupMechanic(play)
		if !ok {
			t.Fatalf("no genre plays %s", play)
		}
		for i, style := range genre.Styles {
			if raceDetector && (i != 0 || !slices.Contains([]string{"catch", "quest", "sort"}, play)) {
				// The rules are held to every kind and look without the
				// detector, which makes painting twenty times slower. It is
				// here for what runs side by side: a journey's places, and
				// games made at the same time.
				continue
			}
			t.Run(play+"/"+style, func(t *testing.T) {
				t.Parallel()
				packs := templates.Packs()
				pick, genre, problem := templates.Resolve(templates.Pick{Pack: packs[(i+len(play))%len(packs)].ID, Play: play}, "")
				if problem != "" {
					t.Fatal(problem)
				}
				pack, _ := templates.LookupPack(pick.Pack)
				st := store.NewMemoryStore()
				game := &model.Game{ID: "rules-" + play + "-" + style, OwnerID: "a", Status: model.GameGenerating}
				st.CreateGame(game)
				made(t, st, game, pack.Elements(pick), StartOptions{Template: pick, Genre: genre, Style: style, ReadyMade: true})
				raw, _, ok := st.GetArtifact(game.ID, RulesArtifact)
				var out rules.Outcome
				if !ok || json.Unmarshal(raw, &out) != nil || len(out.Left) > 0 {
					t.Errorf("outcome %s", raw)
				}
			})
		}
	}
}

// snapshot is a made-up photo: many colors, shapes with edges, out of focus by
// so many pixels.
func snapshot(w, h int, blur float64) *image.NRGBA {
	p := image.NewNRGBA(image.Rect(0, 0, w, h))
	unit := float64(max(w, h)) / 12
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx, fy := float64(x)/unit, float64(y)/unit
			d := (math.Abs(math.Mod(fx+fy*0.4, 2)-1) - 0.5) * unit / math.Max(1, blur)
			s := math.Max(0, math.Min(1, 0.5+d))
			v := func(a, b float64) uint8 { return uint8(255 * math.Max(0, math.Min(1, a*(1-s)+b*s))) }
			p.SetNRGBA(x, y, color.NRGBA{v(0.2+fx/24, 0.9), v(0.4, 0.5+fy/24), v(0.75, 0.2+fx/30), 255})
		}
	}
	return p
}

// lifted is a snapshot cut out as the phone does it: an egg of it, see-through
// around.
func lifted(w, h int, blur float64) []byte {
	p := snapshot(w, h, blur)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if math.Hypot((float64(x)+0.5)/float64(w)-0.5, (float64(y)+0.5)/float64(h)-0.5) > 0.46 {
				p.SetNRGBA(x, y, color.NRGBA{})
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, p)
	return b.Bytes()
}

// Photos of every size: large, tiny, wide, slim and out of focus, as the hero,
// as something to collect and as the place.
func TestPhotosOfAnySizeKeepTheRules(t *testing.T) {
	photos := []struct {
		name         string
		hero, goodie []byte
		place        *image.NRGBA
	}{
		{"large", lifted(512, 400, 1), lifted(380, 512, 1), snapshot(2560, 1920, 1)},
		{"tiny", lifted(70, 90, 1), lifted(60, 50, 1), snapshot(640, 480, 1)},
		{"slim", lifted(150, 500, 1), lifted(500, 140, 1), snapshot(900, 1600, 1)},
		{"soft", lifted(400, 420, 9), lifted(300, 300, 8), snapshot(1600, 1200, 14)},
	}
	for i, play := range templates.Plays {
		genre, _, _ := recipe.LookupMechanic(play)
		for j, p := range photos {
			style := genre.Styles[(i+j)%len(genre.Styles)]
			if raceDetector && i != j {
				continue // each photo once, as above
			}
			t.Run(fmt.Sprintf("%s/%s/%s", play, p.name, style), func(t *testing.T) {
				t.Parallel()
				st := store.NewMemoryStore()
				game := &model.Game{ID: "photo-" + play + "-" + p.name, OwnerID: "a", Status: model.GameGenerating}
				st.CreateGame(game)
				in := &ContentInput{Title: "Our day", Assets: []ContentPiece{
					{Caption: "my robot", Role: "hero", Source: ContentSourceArtifact(ContentSourceRef(0))},
					{Caption: "a kite", Role: "goodie", Source: ContentSourceArtifact(ContentSourceRef(1))},
					{Caption: "the harbor", Role: "place", Source: ContentSourceArtifact(ContentSourceRef(2))},
				}}
				st.PutArtifact(game.ID, in.Assets[0].Source, p.hero, "image/png")
				st.PutArtifact(game.ID, in.Assets[1].Source, p.goodie, "image/png")
				st.PutArtifact(game.ID, in.Assets[2].Source, media.EncodeJPEG(media.Downscale(p.place, media.SourceMaxEdge), 85), "image/jpeg")
				st.PutArtifact(game.ID, ContentPlaceArtifact(ContentSourceRef(2)), media.EncodeJPEG(p.place, 85), "image/jpeg")
				made(t, st, game, nil, StartOptions{Template: templates.Pick{Play: play}, Genre: genre.ID, Style: style, Content: in})
			})
		}
	}
}
