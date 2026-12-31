package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"doodlequest/internal/durable/durabletest"
	"doodlequest/internal/model"
	"doodlequest/internal/store"
)

// These tests run the real server the way a published app runs: each publish
// is a new process on a new disk that holds only the workspace's files.

var shipped = []string{"escape-from-injection", "penguin-heartlight-rescue", "sample-rainbow-bear", "sample-ribbon-sky"}

type liveApp struct {
	t    *testing.T
	url  string
	cmd  *exec.Cmd
	disk string
	log  *bytes.Buffer
}

func buildServer(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "server")
	if out, err := exec.Command("go", "build", "-o", bin, "doodlequest/cmd/server").CombinedOutput(); err != nil {
		t.Fatalf("build the server: %v\n%s", err, out)
	}
	return bin
}

// publish starts the server on a fresh disk with the workspace's files.
func publish(t *testing.T, bin, databaseURL string, workspace map[string]string) *liveApp {
	t.Helper()
	disk := t.TempDir()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(disk, "telemetry"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, from := range workspace {
		body, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(disk, "telemetry", name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	app := &liveApp{t: t, url: fmt.Sprintf("http://127.0.0.1:%d", port), disk: disk, log: &bytes.Buffer{}}
	app.cmd = exec.Command(bin)
	app.cmd.Dir = disk
	app.cmd.Stdout, app.cmd.Stderr = app.log, app.log
	app.cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + disk, fmt.Sprintf("PORT=%d", port),
		"INVENTORY_DIR=" + filepath.Join(root, "inventory"), "DQ_ALLOW_INSECURE_USER_ID=true", "DATABASE_URL=" + databaseURL}
	if err := app.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.stop)
	app.wait("ready", func() bool {
		res, err := http.Get(app.url + "/readyz")
		if err != nil {
			return false
		}
		_ = res.Body.Close()
		return res.StatusCode == http.StatusOK
	})
	return app
}

// stop ends the server as a publish does.
func (a *liveApp) stop() {
	if a.cmd.ProcessState == nil {
		_ = a.cmd.Process.Signal(syscall.SIGTERM)
		_ = a.cmd.Wait()
	}
}

func (a *liveApp) wait(what string, ok func() bool) {
	a.t.Helper()
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if ok() {
			return
		}
	}
	a.t.Fatalf("never %s; the server said:\n%s", what, a.log)
}

func (a *liveApp) ask(method, path, user string, body any) (int, []byte) {
	a.t.Helper()
	var in io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			a.t.Fatal(err)
		}
		in = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, a.url+path, in)
	if err != nil {
		a.t.Fatal(err)
	}
	if user != "" {
		req.Header.Set("X-User-ID", user)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	return res.StatusCode, out
}

func (a *liveApp) must(method, path, user string, body, into any) {
	a.t.Helper()
	code, out := a.ask(method, path, user, body)
	if code/100 != 2 {
		a.t.Fatalf("%s %s: %d %s", method, path, code, out)
	}
	if into != nil {
		if err := json.Unmarshal(out, into); err != nil {
			a.t.Fatal(err)
		}
	}
}

func (a *liveApp) makeGame(user, pack string, post bool) string {
	a.t.Helper()
	req := map[string]any{"template": map[string]any{"pack": pack}, "auto_confirm": true}
	if post {
		req["post"] = map[string]any{"idea": "A little " + pack}
	}
	var made struct{ Game model.Game }
	a.must("POST", "/v1/games", user, req, &made)
	a.wait("made the game", func() bool {
		var g model.Game
		a.must("GET", "/v1/games/"+made.Game.ID, user, nil, &g)
		if g.Status == model.GameFailed {
			a.t.Fatalf("the game failed; the server said:\n%s", a.log)
		}
		return g.Status == model.GameReady && (!post || g.Visibility == model.VisibilityPublic)
	})
	return made.Game.ID
}

func (a *liveApp) feed() []string {
	a.t.Helper()
	var page struct {
		Cards []struct {
			ID string `json:"game_id"`
		}
	}
	a.must("GET", "/v1/feed?scope=for_you&limit=50", "", nil, &page)
	var ids []string
	for _, c := range page.Cards {
		ids = append(ids, c.ID)
	}
	slices.Sort(ids)
	return ids
}

func sorted(ids ...string) []string {
	out := slices.Clone(ids)
	slices.Sort(out)
	return out
}

func (a *liveApp) survives() any {
	a.t.Helper()
	var ready map[string]any
	a.must("GET", "/readyz", "", nil, &ready)
	return ready["games_survive_republish"]
}

func TestGamesMadeOnTheLiveAppSurviveARepublish(t *testing.T) {
	database := durabletest.Database(t)
	bin := buildServer(t)
	workspace := map[string]string{}

	first := publish(t, bin, database, workspace)
	if first.survives() != true {
		t.Fatal("the server must say that its games survive a republish")
	}
	one := first.makeGame("mia", "ocean", true)
	two := first.makeGame("leo", "space", true)
	secret := first.makeGame("mia", "garden", false)
	first.must("POST", "/v1/games/"+one+"/reactions", "leo", map[string]any{"reaction": "love"}, nil)
	first.must("POST", "/v1/games/"+one+"/comments", "leo", map[string]any{"body": "so good"}, nil)
	first.must("POST", "/v1/games/"+one+"/save", "leo", nil, nil)
	want := sorted(append(slices.Clone(shipped), one, two)...)
	if got := first.feed(); !slices.Equal(got, want) {
		t.Fatalf("feed before %v, want %v", got, want)
	}
	pages := []string{"/v1/games/" + one, "/v1/games/" + one + "/package", "/v1/games/" + one + "/bundle", "/v1/games/" + two + "/package",
		"/v1/games/" + one + "/comments", "/v1/games/" + secret + "/package"}
	before := map[string][]byte{}
	for _, p := range pages {
		_, before[p] = first.ask("GET", p, "mia", nil)
	}

	// The new server starts while the old one still runs. A game posted on
	// the old one in the last second is saved as it stops.
	second := publish(t, bin, database, workspace)
	first.must("POST", "/v1/games/"+two+"/visibility", "leo", map[string]any{"visibility": "private"}, nil)
	first.must("POST", "/v1/games/"+two+"/visibility", "leo", map[string]any{"visibility": "public"}, nil)
	first.stop()

	// The old server can finish saving a game just after the new one read the
	// database. The new one takes it in when it next looks.
	second.wait("took in the last games", func() bool {
		for _, id := range []string{one, two, secret} {
			owner := "mia"
			if id == two {
				owner = "leo"
			}
			if code, _ := second.ask("GET", "/v1/games/"+id+"/package", owner, nil); code != http.StatusOK {
				return false
			}
		}
		return true
	})
	if got := second.feed(); !slices.Equal(got, want) {
		t.Fatalf("feed after the republish %v, want %v", got, want)
	}
	for _, p := range pages {
		if code, got := second.ask("GET", p, "mia", nil); code != 200 || !bytes.Equal(got, before[p]) {
			t.Errorf("%s changed: %d\n%s\nwas\n%s", p, code, clip(got), clip(before[p]))
		}
	}
	if code, _ := second.ask("GET", "/v1/games/"+secret, "leo", nil); code != http.StatusNotFound {
		t.Fatalf("a private game answers %d to someone else", code)
	}
	var saved map[string]any
	second.must("GET", "/v1/users/me/saved", "leo", nil, &saved)
	if raw, _ := json.Marshal(saved); !strings.Contains(string(raw), one) {
		t.Fatalf("the saved game is gone: %s", raw)
	}

	// And again, now with games made on the second server.
	three := second.makeGame("leo", "snow", true)
	second.stop()
	third := publish(t, bin, database, workspace)
	if got := third.feed(); !slices.Equal(got, sorted(append(want, three)...)) {
		t.Fatalf("feed after two republishes %v", got)
	}
}

func clip(b []byte) []byte { return b[:min(len(b), 400)] }

// Without a database the next publish loses the games, which is what
// happened on December 29. The server must say so beforehand.
func TestWithoutADatabaseTheServerSaysItsGamesWontSurvive(t *testing.T) {
	bin := buildServer(t)
	first := publish(t, bin, "", nil)
	if first.survives() != false {
		t.Fatal("the server must say that its games do not survive a republish")
	}
	made := first.makeGame("mia", "ocean", true)
	if !slices.Contains(first.feed(), made) {
		t.Fatal("the game is not in the feed")
	}
	first.stop()
	if slices.Contains(publish(t, bin, "", nil).feed(), made) {
		t.Fatal("a fresh disk kept a game; this test no longer shows a publish")
	}
}

func TestSavedGamesArePutBackAsTheyWere(t *testing.T) {
	bin := buildServer(t)
	old := publish(t, bin, "", nil)
	open, hidden := old.makeGame("mia", "ocean", true), old.makeGame("leo", "space", false)
	old.stop()
	backup := filepath.Join(t.TempDir(), "restore-games.json")
	st, err := openPersistentStore(filepath.Join(old.disk, "telemetry", "store-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.BackupTo(backup); err != nil {
		t.Fatal(err)
	}

	database := durabletest.Database(t)
	workspace := map[string]string{"restore-games.json": backup}
	app := publish(t, bin, database, workspace)
	want := sorted(append(slices.Clone(shipped), open)...)
	if got := app.feed(); !slices.Equal(got, want) {
		t.Fatalf("feed %v, want %v", got, want)
	}
	var g model.Game
	app.must("GET", "/v1/games/"+hidden, "leo", nil, &g)
	if g.OwnerID != "leo" || g.Visibility != model.VisibilityPrivate {
		t.Fatalf("put back with owner %q and visibility %q", g.OwnerID, g.Visibility)
	}
	if code, _ := app.ask("GET", "/v1/games/"+hidden, "mia", nil); code != http.StatusNotFound {
		t.Fatalf("a private game answers %d to someone else", code)
	}

	// The file stays in the workspace. It must not undo what the author did since.
	app.must("POST", "/v1/games/"+open+"/visibility", "mia", map[string]any{"visibility": "private"}, nil)
	app.stop()
	if got := publish(t, bin, database, workspace).feed(); !slices.Equal(got, sorted(shipped...)) {
		t.Fatalf("a game its author took down is back in the feed: %v", got)
	}
}

// The first start with a database takes in the games the files hold.
func TestTheFirstDatabaseStartTakesInTheFiles(t *testing.T) {
	database := durabletest.Database(t)
	file := filepath.Join(t.TempDir(), "store-state.json")
	st, err := openPersistentStore(file)
	if err != nil {
		t.Fatal(err)
	}
	st.CreateGame(&model.Game{ID: "from-the-file", OwnerID: "mia", Title: "Kept"})
	t.Setenv("DQ_STORE_FILE", "")
	t.Setenv("DATABASE_URL", database)
	t.Setenv("DQ_TELEMETRY_DIR", t.TempDir())
	t.Setenv("DQ_SOCIAL_STATE_FILE", filepath.Join(t.TempDir(), "social.json"))
	t.Setenv("DQ_SOCIAL_EVENTS_FILE", filepath.Join(t.TempDir(), "events.jsonl"))
	open := func(path string) *store.MemoryStore {
		got, live, err := openLiveStore(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := live.settle(); err != nil {
			t.Fatal(err)
		}
		live.close()
		return got
	}
	if _, ok := open(file).GetGame("from-the-file"); !ok {
		t.Fatal("the file's game was not taken in")
	}
	// Later starts read the database, whatever the workspace's file holds.
	if g, ok := open(filepath.Join(t.TempDir(), "none.json")).GetGame("from-the-file"); !ok || g.OwnerID != "mia" {
		t.Fatalf("the game did not come back: %+v", g)
	}
}

func TestAPracticeServerOnACopyNeverOpensTheDatabase(t *testing.T) {
	env := func(pairs map[string]string) func(string) string { return func(k string) string { return pairs[k] } }
	for _, tc := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{}, ""},
		{map[string]string{"DATABASE_URL": "attached"}, "attached"},
		{map[string]string{"DATABASE_URL": "attached", "DQ_STORE_FILE": "/tmp/copy.json"}, ""},
		{map[string]string{"DATABASE_URL": "attached", "DQ_STORE_DATABASE_URL": "named", "DQ_STORE_FILE": "/tmp/copy.json"}, "named"},
	} {
		if got := liveDatabaseURL(env(tc.env)); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.env, got, tc.want)
		}
	}
}
