package restoredrill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"doodlequest/internal/inventory"
	"doodlequest/internal/model"
	"doodlequest/internal/store"
)

// sourceBackup loads the shipped inventory plus a private and a failed
// creator game into a store and backs it up.
func sourceBackup(t *testing.T) (string, *store.MemoryStore) {
	t.Helper()
	st := store.NewMemoryStore()
	if err := inventory.Load(st, filepath.Join("..", "..", "inventory")); err != nil {
		t.Fatal(err)
	}
	var donor *model.Game
	for _, g := range st.ListGames() {
		if published(g) {
			donor = g
			break
		}
	}
	if donor == nil {
		t.Fatal("inventory has no published game")
	}
	private := *donor
	private.ID, private.Visibility = "drill-private", model.VisibilityPrivate
	st.CreateGame(&private)
	failed := *donor
	failed.ID, failed.Status = "drill-failed", model.GameFailed
	st.CreateGame(&failed)
	path := filepath.Join(t.TempDir(), "backup.json")
	if err := st.BackupTo(path); err != nil {
		t.Fatal(err)
	}
	return path, st
}

func TestDrillRestoresIntoAnEmptyDirectoryAndServesEveryPublishedGame(t *testing.T) {
	backup, source := sourceBackup(t)
	work := filepath.Join(t.TempDir(), "drill")
	rep, err := Run(backup, work)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Passed {
		t.Fatalf("drill failed: %v", rep.Problems)
	}
	want := countsOf(source)
	if rep.Restored != want || rep.AfterRestart != want {
		t.Fatalf("counts: source %+v, restored %+v, after restart %+v", want, rep.Restored, rep.AfterRestart)
	}
	if rep.PackagesServed != want.Published || rep.PackagesServed == 0 || rep.AssetsVerified == 0 {
		t.Fatalf("served %d of %d published games, %d assets", rep.PackagesServed, want.Published, rep.AssetsVerified)
	}
	if rep.HiddenGames < 2 || rep.Readiness != 200 || len(rep.BackupSHA256) != 64 {
		t.Fatalf("report = %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(work, "store-state.json")); err != nil {
		t.Fatalf("restored snapshot was not written in the work directory: %v", err)
	}
}

func TestDrillRefusesATamperedBackupWithoutWritingAState(t *testing.T) {
	backup, _ := sourceBackup(t)
	raw, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(raw), `"sha256":"`, `"sha256":"0`, 1)
	if err := os.WriteFile(backup, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(t.TempDir(), "drill")
	rep, err := Run(backup, work)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Passed || len(rep.Problems) == 0 || !strings.Contains(rep.Problems[0], "restore refused") {
		t.Fatalf("a tampered backup must fail the drill: %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(work, "store-state.json")); !os.IsNotExist(err) {
		t.Fatalf("a refused restore must not leave a snapshot behind: %v", err)
	}
}

func TestDrillNeedsAnEmptyWorkDirectory(t *testing.T) {
	backup, _ := sourceBackup(t)
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "live.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(backup, work); err == nil || !strings.Contains(err.Error(), "must be empty") {
		t.Fatalf("want an empty-directory error, got %v", err)
	}
}
