// Package app wires and runs the DoodleQuest server.
package app

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"doodlequest/internal/api"
	"doodlequest/internal/designer"
	"doodlequest/internal/inventory"
	"doodlequest/internal/llm"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/playteststage"
	"doodlequest/internal/restyle"
	"doodlequest/internal/store"
)

// Run starts the HTTP server on $PORT (default 8080).
// openPersistentStore is deliberately all-or-nothing: if a snapshot is
// unreadable or corrupt, serving with a fresh in-memory state would let
// creators publish into a state that will disappear on restart. Operators
// must restore the snapshot (or explicitly relocate it after backing it up)
// before accepting writes again.
func openPersistentStore(path string) (*store.MemoryStore, error) {
	st := store.NewMemoryStore()
	if err := st.EnablePersistence(path); err != nil {
		return nil, fmt.Errorf("load durable game store: %w", err)
	}
	return st, nil
}

func Run() {
	// Inventory loads after the durable snapshot and re-seeds authoritatively.
	// Never silently replace an unreadable/corrupt creator store with empty
	// memory; /healthz alone cannot prove creations remain durable.
	storePath := os.Getenv("DQ_STORE_FILE")
	if storePath == "" {
		storePath = filepath.Join("telemetry", "store-state.json")
	}
	st, live, err := openLiveStore(storePath)
	if err != nil {
		log.Fatalf("refusing to serve without durable game store: %v", err)
	}
	invDir := os.Getenv("INVENTORY_DIR")
	if invDir == "" {
		invDir = "inventory"
	}
	st.Batch(func() { err = inventory.Load(st, invDir) })
	if err != nil {
		log.Fatalf("inventory: %v", err)
	}
	addRestoredGames(st)
	// Persisted goroutines cannot resume across restarts. Retire orphaned
	// queued/running work before accepting creator requests; awaiting-confirm
	// questionnaires and completed releases remain intact.
	// With a database the server this one replaces may still be finishing some.
	if interrupted := live.recoverJobs(st); interrupted > 0 {
		log.Printf("recovered %d interrupted generation job(s) as failed", interrupted)
	}
	runner := pipeline.NewRunner(st)
	// Games are designed by rule from the creator's answers.
	// DQ_LLM_PROVIDER=anthropic (model: DQ_LLM_MODEL, default
	// claude-opus-5-5) adds one optional call per game that names and words
	// what the creator left open; unset or "heuristic" leaves it out.
	// DQ_LLM_PROVIDER=openai-compatible (or gateway) has any model behind
	// DQ_LLM_BASE_URL design games instead (docs/GAME_DESIGNER.md).
	if p := strings.ToLower(strings.TrimSpace(os.Getenv("DQ_LLM_PROVIDER"))); p != "" && p != "heuristic" && !designer.Handles(p) {
		provider, err := llm.FromEnv()
		if err != nil {
			log.Fatalf("creative provider: %v", err)
		}
		if provider != nil {
			runner.ConfigureGapFiller("anthropic:"+provider.Model(), provider, 0)
		}
	}
	said, err := designer.Install(runner, os.Getenv)
	if err != nil {
		log.Fatalf("designer: %v", err)
	}
	log.Print(said)
	log.Printf("creative provider: %s", runner.Provider())
	// Sprite restyling: DQ_RESTYLE_PROVIDER=openai adds an image model
	// in front of the procedural styles; unset draws them procedurally.
	editor, restyleName, err := restyle.EditorFromEnv()
	if err != nil {
		log.Fatalf("restyle provider: %v", err)
	}
	runner.ConfigureRestyle(editor, restyle.DefaultEditTimeout)
	log.Printf("restyle provider: %s", restyleName)
	// Publish-time play check: DQ_PLAY_CHECK=on plays every generated
	// game in a real browser (playteststage, tools/playtest/probe.mjs)
	// before it can publish. Off by default: it needs Node and Playwright.
	if cfg, on := playteststage.ConfigFromEnv(os.Getenv); on {
		runner.ConfigurePlayCheck(playteststage.Checker(st, cfg))
		log.Printf("play check: on (%s)", cfg.Browser)
	} else {
		log.Printf("play check: off")
	}
	srv := api.New(st, runner)
	// What a person liked, then what is popular, settles what their own
	// pictures leave open (docs/IDEAS.md).
	srv.SetLeaningSource(srv.IdeaLeanings())
	// A game that became ready as the server stopped, before it was posted.
	if n := srv.PostReadyGames(); n > 0 {
		log.Printf("posted %d game(s) that were waiting to be", n)
	}
	// Posters are drawn at publish. At startup the server also draws one
	// for every public game still without a poster for its current version
	// (older posts, shipped samples whose gameplay changed). No model or
	// paid service is used. DQ_POSTER_BACKFILL=false turns this off.
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("DQ_POSTER_BACKFILL")), "false") {
		n := 0
		st.Batch(func() { n = srv.BackfillPublishPosters(context.Background()) })
		log.Printf("poster backfill: %d game(s) got a poster", n)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := ":" + port
	if err := live.settle(); err != nil {
		log.Fatalf("refusing to serve: the games could not be saved in the database: %v", err)
	}
	live.followOthers(st)
	// A publish stops this server with SIGTERM. Finish the requests in hand
	// and save what still waits.
	stopping, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{Addr: addr, Handler: srv.Routes()}
	served := make(chan error, 1)
	go func() { served <- server.ListenAndServe() }()
	log.Printf("doodlequest listening on %s", addr)
	select {
	case err := <-served:
		log.Fatal(err)
	case <-stopping.Done():
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
	live.close()
}
