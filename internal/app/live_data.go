package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"doodlequest/internal/api"
	"doodlequest/internal/durable"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

// liveData is the database side of a running server; nil when it keeps its
// games in the snapshot file.
type liveData struct {
	db     *durable.DB
	keeper *durable.Keeper
	done   chan struct{}
	// others are the unfinished jobs that this server did not start. The one
	// it replaces may still finish them.
	others map[string]bool
}

// databaseWakesWithin is how long a start waits for the database, which
// sleeps when nobody uses it.
const databaseWakesWithin = time.Minute

// liveDatabaseURL picks the database for the live data: the one named for it,
// or the one Replit attaches to the app. Naming a snapshot file picks the
// file instead, so that a practice server started on a copy of the games
// never touches the database.
func liveDatabaseURL(getenv func(string) string) string {
	if v := strings.TrimSpace(getenv("DQ_STORE_DATABASE_URL")); v != "" {
		return v
	}
	if strings.TrimSpace(getenv("DQ_STORE_FILE")) != "" {
		return ""
	}
	return strings.TrimSpace(getenv("DATABASE_URL"))
}

// openLiveStore opens the games from the database when there is one, and
// from the snapshot file otherwise.
func openLiveStore(storePath string) (*store.MemoryStore, *liveData, error) {
	dsn := liveDatabaseURL(os.Getenv)
	if dsn == "" {
		st, err := openPersistentStore(storePath)
		if err != nil {
			return nil, nil, err
		}
		log.Printf("live data: kept in files; a published Replit app loses them at the next publish (docs/LIVE_DATA.md)")
		return st, nil, nil
	}
	db, err := durable.Open(context.Background(), dsn, databaseWakesWithin)
	if err != nil {
		return nil, nil, err
	}
	live := &liveData{db: db, keeper: db.Keep(), done: make(chan struct{})}
	st, err := live.load(storePath)
	if err != nil {
		live.close()
		return nil, nil, err
	}
	return st, live, nil
}

// load fills the store and the live files from the database. The first time,
// the database is empty and is filled from the files instead. After that the
// files that came with a publish are only the workspace's copy, and are not
// read.
func (l *liveData) load(storePath string) (*store.MemoryStore, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	filled, err := l.db.Filled(ctx)
	if err != nil {
		return nil, fmt.Errorf("read live data: %w", err)
	}
	st := store.NewMemoryStore()
	if filled {
		kept, err := l.db.Records(ctx)
		if err != nil {
			return nil, fmt.Errorf("read games: %w", err)
		}
		if err := st.AttachSink(l.keeper, kept); err != nil {
			return nil, err
		}
	} else {
		old, err := openPersistentStore(storePath)
		if err != nil {
			return nil, err
		}
		if err := st.AttachSink(l.keeper, nil); err != nil {
			return nil, err
		}
		st.AddMissingFrom(old)
	}
	for _, f := range api.LiveFiles() {
		if err := l.loadFile(ctx, f); err != nil {
			return nil, fmt.Errorf("read %s: %w", f.Name, err)
		}
	}
	l.keeper.MarkFilled()
	api.KeepLiveCopy(l.keeper)
	log.Printf("live data: kept in the database (%d games)", len(st.ListGames()))
	return st, nil
}

// loadFile writes a live file from the database's copy, or makes that copy
// from the file when the database has none.
func (l *liveData) loadFile(ctx context.Context, f api.LiveFile) error {
	var body []byte
	if f.Log {
		if days := os.Getenv("DQ_TELEMETRY_RETENTION_DAYS"); days != "" && f.Name == "moderation-audit" {
			// The server prunes this log when it starts; prune the copy too.
			if n, err := time.ParseDuration(strings.TrimSpace(days) + "h"); err == nil && n > 0 {
				if err := l.db.ForgetLines(ctx, f.Name, time.Now().Add(-24*n)); err != nil {
					return err
				}
			}
		}
		lines, err := l.db.Lines(ctx, f.Name, f.Newest)
		if err != nil {
			return err
		}
		if len(lines) > 0 {
			body = append(bytes.Join(lines, []byte("\n")), '\n')
		}
	} else {
		var err error
		if body, err = l.db.Document(ctx, f.Name); err != nil {
			return err
		}
	}
	if body != nil {
		if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(f.Path, body, 0o600)
	}
	body, err := os.ReadFile(f.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !f.Log {
		l.keeper.PutDocument(f.Name, body)
		return nil
	}
	for _, line := range bytes.Split(body, []byte("\n")) {
		if len(bytes.TrimSpace(line)) > 0 {
			l.keeper.AddLine(f.Name, line)
		}
	}
	return nil
}

// settle saves everything the start itself changed.
func (l *liveData) settle() error {
	if l == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return l.keeper.Flush(ctx)
}

// recoverJobs retires the jobs that no server works on any more. In a
// publish the old server still runs while this one starts, and a game that it
// finishes in that moment must not be overwritten with a failed one, so a job
// that changed lately waits for followOthers.
func (l *liveData) recoverJobs(st *store.MemoryStore) int {
	if l == nil {
		return pipeline.RecoverInterruptedJobs(st)
	}
	l.others = map[string]bool{}
	for _, id := range pipeline.UnfinishedJobs(st) {
		l.others[id] = true
	}
	return l.retireOthers(st, time.Now().Add(-quietFor))
}

// retireOthers marks the jobs of other servers that have not changed since
// quietSince as interrupted.
func (l *liveData) retireOthers(st *store.MemoryStore, quietSince time.Time) int {
	return pipeline.RecoverJobs(st, func(job *model.Job) bool {
		return l.others[job.ID] && job.UpdatedAt.Before(quietSince)
	})
}

const (
	// quietFor is how long another server's job goes without a change before
	// it counts as interrupted.
	quietFor    = time.Minute
	followEvery = 15 * time.Second
	// followFor is short because the database only sleeps, and stops costing
	// compute time, when nobody asks it anything.
	followFor = 10 * time.Minute
)

// followOthers takes in games that the server this one replaces finishes
// after this one has started.
func (l *liveData) followOthers(st *store.MemoryStore) {
	if l == nil {
		return
	}
	go func() {
		seen := map[string][32]byte{}
		until := time.After(followFor)
		tick := time.NewTicker(followEvery)
		defer tick.Stop()
		for {
			select {
			case <-l.done:
				return
			case <-until:
				l.retireOthers(st, time.Now())
				return
			case <-tick.C:
				if err := l.takeInOthers(st, seen); err != nil {
					log.Printf("live data: could not look for games from the last server: %v", err)
					continue
				}
				if n := l.retireOthers(st, time.Now().Add(-quietFor)); n > 0 {
					log.Printf("recovered %d interrupted generation job(s) as failed", n)
				}
			}
		}
	}()
}

func (l *liveData) takeInOthers(st *store.MemoryStore, seen map[string][32]byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	records, err := l.db.FromOthers(ctx)
	if err != nil {
		return err
	}
	for _, r := range records {
		key, sum := r.Kind+"\x00"+r.ID+"\x00"+r.Name, sha256.Sum256(r.Body)
		if seen[key] == sum || l.keeper.Waiting(r) {
			continue
		}
		if err := st.Merge(r); err != nil {
			return err
		}
		seen[key] = sum
		if r.Kind == store.KindJob {
			l.others[r.ID] = true
		}
	}
	return nil
}

func (l *liveData) close() {
	if l == nil {
		return
	}
	close(l.done)
	api.KeepLiveCopy(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := l.keeper.Close(ctx); err != nil {
		log.Printf("live data: the last changes were not saved: %v", err)
	}
	_ = l.db.Close()
}

// addRestoredGames puts back the games in a backup file (store-backup) that
// are missing here, with the same IDs, authors and visibility. Games that are
// here stay as they are, so the file can be left in place.
func addRestoredGames(st *store.MemoryStore) {
	path := strings.TrimSpace(os.Getenv("DQ_RESTORE_GAMES_FILE"))
	if path == "" {
		path = filepath.Join("telemetry", "restore-games.json")
	}
	if _, err := os.Stat(path); err != nil {
		return
	}
	from := store.NewMemoryStore()
	if err := from.RestoreFrom(path); err != nil {
		log.Printf("restore games: the file was not used: %v", err)
		return
	}
	added := st.AddMissingFrom(from)
	log.Printf("restore games: put back %d game(s): %s", len(added), strings.Join(added, ", "))
}
