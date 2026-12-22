// Package restoredrill restores a game store backup into an empty
// directory, restarts from the restored file and checks that the result
// serves what it should: the backup is only proven usable once a fresh
// process reading the restored snapshot serves every published game with
// the exact Game IR and asset bytes the backup holds, and keeps private
// and unfinished games hidden.
//
// The drill never touches the live snapshot or the backup file, never
// talks to a shared database, and keeps every file it writes (store
// snapshot, social state, telemetry) inside its own work directory.
package restoredrill

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"time"

	"doodlequest/internal/api"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

// Counts is how many records of each kind a store holds.
type Counts struct {
	Games     int `json:"games"`
	Jobs      int `json:"jobs"`
	Published int `json:"published_public_games"`
}

// Report is what one drill found. It names games only in Problems, and
// never users, tokens or payloads.
type Report struct {
	BackupSHA256     string   `json:"backup_sha256"`
	BackupBytes      int64    `json:"backup_bytes"`
	RestoreMS        int64    `json:"restore_ms"`
	Restored         Counts   `json:"restored"`
	AfterRestart     Counts   `json:"after_restart"`
	Readiness        int      `json:"readyz_status"`
	PackagesServed   int      `json:"packages_served"`
	AssetsVerified   int      `json:"assets_verified"`
	HiddenGames      int      `json:"hidden_games_checked"`
	Problems         []string `json:"problems,omitempty"`
	Passed           bool     `json:"passed"`
	ElapsedMS        int64    `json:"elapsed_ms"`
	DataNewestUpdate string   `json:"data_newest_update,omitempty"`
}

func (r *Report) problem(format string, args ...any) {
	r.Problems = append(r.Problems, fmt.Sprintf(format, args...))
}

// Run restores backupPath into workDir, which must be empty or missing,
// and checks the result. An error means the drill could not run at all;
// a drill that ran and found problems returns a Report with Passed false.
func Run(backupPath, workDir string) (*Report, error) {
	start := time.Now()
	if err := emptyDir(workDir); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(backupPath)
	if err != nil {
		return nil, fmt.Errorf("read backup: %w", err)
	}
	sum := sha256.Sum256(raw)
	rep := &Report{BackupSHA256: hex.EncodeToString(sum[:]), BackupBytes: int64(len(raw))}

	// Keep every file the server writes inside the work directory and
	// away from any shared database.
	for key, value := range map[string]string{
		"DQ_SOCIAL_STATE_FILE":     filepath.Join(workDir, "social-state.json"),
		"DQ_SOCIAL_EVENTS_FILE":    filepath.Join(workDir, "social-events.jsonl"),
		"DQ_MODERATION_AUDIT_FILE": filepath.Join(workDir, "moderation-audit.jsonl"),
		"DQ_TELEMETRY_DIR":         filepath.Join(workDir, "telemetry"),
		"DQ_SOCIAL_DATABASE_URL":   "",
	} {
		restore := setEnv(key, value)
		defer restore()
	}

	statePath := filepath.Join(workDir, "store-state.json")
	restored := store.NewMemoryStore()
	if err := restored.EnablePersistence(statePath); err != nil {
		return nil, fmt.Errorf("open empty store: %w", err)
	}
	restoreStart := time.Now()
	if err := restored.RestoreFrom(backupPath); err != nil {
		rep.problem("restore refused the backup: %v", err)
		rep.ElapsedMS = time.Since(start).Milliseconds()
		return rep, nil
	}
	rep.RestoreMS = time.Since(restoreStart).Milliseconds()
	rep.Restored = countsOf(restored)

	// A restore held only in memory is not a restore: reopen from disk.
	reopened := store.NewMemoryStore()
	if err := reopened.EnablePersistence(statePath); err != nil {
		rep.problem("restarting from the restored snapshot failed: %v", err)
		rep.ElapsedMS = time.Since(start).Milliseconds()
		return rep, nil
	}
	rep.AfterRestart = countsOf(reopened)
	if rep.AfterRestart != rep.Restored {
		rep.problem("record counts changed across restart: restored %+v, after restart %+v", rep.Restored, rep.AfterRestart)
	}
	checkReferences(rep, reopened)
	if newest := newestUpdate(reopened); !newest.IsZero() {
		rep.DataNewestUpdate = newest.UTC().Format(time.RFC3339)
	}

	srv := httptest.NewServer(api.New(reopened, pipeline.NewRunner(reopened)).Routes())
	defer srv.Close()
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if status, _, err := get(client, srv.URL+"/readyz"); err != nil {
		rep.problem("readiness check failed: %v", err)
	} else {
		rep.Readiness = status
		if status != http.StatusOK {
			rep.problem("readiness returned HTTP %d", status)
		}
	}
	checkPackages(rep, client, srv.URL, reopened)

	rep.Passed = len(rep.Problems) == 0
	rep.ElapsedMS = time.Since(start).Milliseconds()
	return rep, nil
}

// published mirrors who may see a game signed out (api canDeliver): a
// ready, unquarantined, public game that moderation has not held back.
func published(g *model.Game) bool {
	return g.Status == model.GameReady && !g.Quarantined && g.Visibility == model.VisibilityPublic &&
		g.ModerationStatus != "pending" && g.ModerationStatus != "rejected" && g.GameIR != nil
}

func countsOf(st *store.MemoryStore) Counts {
	c := Counts{Jobs: len(st.ListJobs())}
	for _, g := range st.ListGames() {
		c.Games++
		if published(g) {
			c.Published++
		}
	}
	return c
}

// checkReferences confirms every job points at a game that exists and
// that each game's own job index agrees.
func checkReferences(rep *Report, st *store.MemoryStore) {
	for _, j := range st.ListJobs() {
		if _, ok := st.GetGame(j.GameID); !ok {
			rep.problem("job %s refers to missing game %s", j.ID, j.GameID)
		}
	}
	for _, g := range st.ListGames() {
		if j, ok := st.GetJobByGame(g.ID); ok && j.GameID != g.ID {
			rep.problem("game %s is indexed to job %s of game %s", g.ID, j.ID, j.GameID)
		}
	}
}

func newestUpdate(st *store.MemoryStore) time.Time {
	var newest time.Time
	for _, g := range st.ListGames() {
		if g.UpdatedAt.After(newest) {
			newest = g.UpdatedAt
		}
	}
	return newest
}

// checkPackages fetches every game's package. Published public games must
// be served with their exact Game IR and asset bytes; everything else must
// stay hidden.
func checkPackages(rep *Report, client *http.Client, base string, st *store.MemoryStore) {
	games := st.ListGames()
	sort.Slice(games, func(i, j int) bool { return games[i].ID < games[j].ID })
	for _, g := range games {
		status, body, err := get(client, base+"/v1/games/"+g.ID+"/package")
		if err != nil {
			rep.problem("game %s: package request failed: %v", g.ID, err)
			continue
		}
		if !published(g) {
			rep.HiddenGames++
			if status == http.StatusOK {
				rep.problem("game %s (status %s, visibility %s) is served publicly after restore", g.ID, g.Status, g.Visibility)
			}
			continue
		}
		if status != http.StatusOK {
			rep.problem("published game %s returned HTTP %d after restore", g.ID, status)
			continue
		}
		var pkg api.GamePackage
		if err := json.Unmarshal(body, &pkg); err != nil {
			rep.problem("game %s: package is not JSON: %v", g.ID, err)
			continue
		}
		want, err := irSHA256(g)
		if err != nil {
			rep.problem("game %s: %v", g.ID, err)
			continue
		}
		if pkg.GameID != g.ID || pkg.IRSHA256 != want {
			rep.problem("game %s: package IR digest %q does not match the restored IR %q", g.ID, pkg.IRSHA256, want)
			continue
		}
		rep.PackagesServed++
		for _, asset := range pkg.Assets {
			url := asset.URL
			if url == "" {
				continue
			}
			if url[0] == '/' {
				url = base + url
			}
			status, data, err := get(client, url)
			if err != nil || status != http.StatusOK {
				rep.problem("game %s asset %s: HTTP %d %v", g.ID, asset.ID, status, err)
				continue
			}
			if asset.SHA256 != "" {
				got := sha256.Sum256(data)
				if hex.EncodeToString(got[:]) != asset.SHA256 {
					rep.problem("game %s asset %s: bytes do not match their SHA-256", g.ID, asset.ID)
					continue
				}
			}
			rep.AssetsVerified++
		}
	}
}

func irSHA256(g *model.Game) (string, error) {
	raw, err := json.Marshal(g.GameIR)
	if err != nil {
		return "", fmt.Errorf("encode IR: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

const maxBody = 64 << 20

func get(client *http.Client, url string) (int, []byte, error) {
	resp, err := client.Get(url)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if len(body) > maxBody {
		return resp.StatusCode, nil, fmt.Errorf("response larger than %d bytes", maxBody)
	}
	return resp.StatusCode, body, nil
}

func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return os.MkdirAll(dir, 0o700)
	}
	if err != nil {
		return fmt.Errorf("read work directory: %w", err)
	}
	if len(entries) > 0 {
		return fmt.Errorf("work directory %s must be empty: a drill restores into an empty environment", dir)
	}
	return nil
}

func setEnv(key, value string) func() {
	old, had := os.LookupEnv(key)
	if value == "" {
		os.Unsetenv(key)
	} else {
		os.Setenv(key, value)
	}
	return func() {
		if had {
			os.Setenv(key, old)
		} else {
			os.Unsetenv(key)
		}
	}
}
