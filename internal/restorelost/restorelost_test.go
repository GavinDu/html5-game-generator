package restorelost

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"doodlequest/internal/api"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

func photo(c color.RGBA) string {
	img := image.NewRGBA(image.Rect(0, 0, 900, 700))
	for y := range 700 {
		for x := range 900 {
			px := color.RGBA{uint8(180 + x%40), uint8(200 + y%30), 210, 255}
			if (x-450)*(x-450)+(y-350)*(y-350) < 200*200 {
				px = color.RGBA{c.R + uint8(x%20), c.G, c.B + uint8(y%20), 255}
			}
			img.SetRGBA(x, y, px)
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, nil)
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// What the phone keeps of a posted game is enough to give it back, file for
// file, as it was.
func TestAPostedGameComesBackFromWhatThePhoneKept(t *testing.T) {
	for _, picturesKept := range []bool{true, false} {
		t.Run(fmt.Sprint(picturesKept), func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("DQ_ALLOW_INSECURE_USER_ID", "true")
			t.Setenv("DQ_AUTH_HMAC_SECRET", "")
			t.Setenv("DQ_SOCIAL_STATE_FILE", filepath.Join(dir, "social.json"))
			t.Setenv("DQ_SOCIAL_EVENTS_FILE", filepath.Join(dir, "events.jsonl"))
			t.Setenv("DQ_TELEMETRY_DIR", dir)
			live := store.NewMemoryStore()
			routes := api.New(live, pipeline.NewRunner(live)).Routes()
			ask := func(method, path, user string, body any) []byte {
				raw, _ := json.Marshal(body)
				req := httptest.NewRequest(method, path, bytes.NewReader(raw))
				req.Header.Set("Content-Type", "application/json")
				if user != "" {
					req.Header.Set("X-User-ID", user)
				}
				rec := httptest.NewRecorder()
				routes.ServeHTTP(rec, req)
				if rec.Code/100 != 2 {
					t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
				}
				return rec.Body.Bytes()
			}
			var made struct {
				Game model.Game
				Job  model.Job
			}
			_ = json.Unmarshal(ask("POST", "/v1/games", "web:gavin", map[string]any{"auto_confirm": true, "content": map[string]any{
				"assets": []any{
					map[string]any{"image": map[string]string{"data_url": photo(color.RGBA{200, 60, 40, 255})}, "caption": "my red kite", "role": "hero"},
					map[string]any{"image": map[string]string{"data_url": photo(color.RGBA{30, 120, 200, 255})}, "caption": "a blue ball"},
					map[string]any{"image": map[string]string{"data_url": photo(color.RGBA{90, 180, 60, 255})}, "caption": "the park", "role": "place"},
					map[string]any{"text": "The kite is scared of the storm."},
				},
				"story": []string{"The kite wakes up.", "It flies home."}}}), &made)
			for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
				j, _ := live.GetJob(made.Job.ID)
				if j.Status == model.JobDone {
					break
				}
				if j.Status == model.JobFailed || time.Now().After(deadline) {
					t.Fatalf("job %s: %s", j.Status, j.Error)
				}
			}
			id := made.Game.ID
			kept := Kept{Owner: ask("GET", "/v1/games/"+id, "web:gavin", nil), Job: ask("GET", "/v1/jobs/"+made.Job.ID, "web:gavin", nil), Pictures: map[string][]byte{}}
			ask("POST", "/v1/games/"+id+"/publish", "web:gavin", map[string]any{"caption": "", "topics": []string{"arcade"}, "idea": "Fly home", "allow_remixes": true,
				"comic": map[string]any{"why": "For my son", "panels": []any{
					map[string]any{"picture": "asset_1", "text": "Here is my kite"}, map[string]any{"picture": "asset_3", "text": "\"Wait for me!\""}, map[string]any{"picture": "asset_2"}}}})
			kept.Feed = ask("GET", "/v1/feed?scope=for_you", "web:gavin", nil)
			for n := 1; n <= 3; n++ {
				name := fmt.Sprintf("asset_%d", n)
				kept.Pictures[name] = ask("GET", "/v1/games/"+id+"/comic/1/"+name, "web:gavin", nil)
			}
			if !picturesKept {
				delete(kept.Pictures, "asset_1")
			}

			back := store.NewMemoryStore()
			rep, err := Rebuild(back, kept)
			if err != nil {
				t.Fatal(err)
			}
			if !picturesKept {
				if len(rep.Problems) == 0 {
					t.Fatal("a missing picture must be reported")
				}
				return
			}
			if len(rep.Problems) > 0 || rep.FromPictures < 2 {
				t.Fatalf("%+v", rep)
			}
			was, _ := live.GetGame(id)
			now, _ := back.GetGame(id)
			was.Preview, was.UpdatedAt = nil, now.UpdatedAt
			was.Comic.UpdatedAt = now.Comic.UpdatedAt
			a, _ := json.Marshal(was)
			b, _ := json.Marshal(now)
			if !bytes.Equal(a, b) {
				t.Errorf("the game differs:\n%s\n%s", a, b)
			}
			names := []string{"game-ir.json", "source/asset_1.jpg", "source/asset_2.jpg", "source/asset_3.jpg"}
			for _, s := range was.GameIR.Assets {
				names = append(names, s.URI)
			}
			for _, name := range names {
				x, xt, _ := live.GetArtifact(id, name)
				y, yt, ok := back.GetArtifact(id, name)
				if !ok || xt != yt || !bytes.Equal(x, y) {
					t.Errorf("%s differs (%d and %d bytes)", name, len(x), len(y))
				}
			}
			if j, _ := back.GetJob(made.Job.ID); j.Status != model.JobDone || !strings.Contains(string(kept.Job), j.ID) {
				t.Errorf("job %+v", j)
			}
			if err := back.BackupTo(filepath.Join(dir, "backup.json")); err != nil {
				t.Fatal(err)
			}
			if err := store.NewMemoryStore().RestoreFrom(filepath.Join(dir, "backup.json")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
