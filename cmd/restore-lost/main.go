// Command restore-lost makes a backup of posted games from the answers a
// phone kept (internal/restorelost). It prints ids, counts and problems, and
// writes the backup only when there are no problems.
//
//	restore-lost -found DIR -out restore-games.json GAME_ID...
//
// DIR holds the kept answers: *-v1-feed.txt, *-v1-games-ID.txt,
// *-v1-jobs-*.txt and *-v1-games-ID-comic-1-asset-N.(png|jpg|webp).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"doodlequest/internal/restorelost"
	"doodlequest/internal/store"
)

var pictureName = regexp.MustCompile(`-comic-1-asset-([1-9][0-9]?)\.(?:png|jpg|webp|gif)$`)

func main() {
	found := flag.String("found", "", "folder with the kept answers")
	out := flag.String("out", "", "backup file to write")
	flag.Parse()
	if *found == "" || *out == "" || flag.NArg() == 0 {
		fail("-found, -out and at least one game id are required")
	}
	feed := one(*found, "*-v1-feed.txt")
	jobs := map[string][]byte{}
	files, _ := filepath.Glob(filepath.Join(*found, "*-v1-jobs-*.txt"))
	for _, f := range files {
		raw := read(f)
		var j struct {
			GameID string `json:"game_id"`
		}
		if json.Unmarshal(raw, &j) == nil {
			jobs[j.GameID] = raw
		}
	}
	st := store.NewMemoryStore()
	good := true
	for _, id := range flag.Args() {
		kept := restorelost.Kept{Owner: one(*found, "*-v1-games-"+id+".txt"), Job: jobs[id], Feed: feed, Pictures: map[string][]byte{}}
		pictures, _ := filepath.Glob(filepath.Join(*found, "*-v1-games-"+id+"-comic-1-asset-*"))
		for _, f := range pictures {
			if m := pictureName.FindStringSubmatch(filepath.Base(f)); m != nil {
				kept.Pictures["asset_"+m[1]] = read(f)
			}
		}
		rep, err := restorelost.Rebuild(st, kept)
		if err != nil {
			fail("%s: %v", id, err)
		}
		line, _ := json.Marshal(rep)
		fmt.Println(string(line))
		good = good && len(rep.Problems) == 0
	}
	if !good {
		fail("NOT WRITTEN: at least one game could not be rebuilt exactly")
	}
	if err := st.BackupTo(*out); err != nil {
		fail("write the backup: %v", err)
	}
	fmt.Println("written:", *out)
}

func one(dir, pattern string) []byte {
	files, _ := filepath.Glob(filepath.Join(dir, pattern))
	if len(files) != 1 {
		fail("%d files match %s, want 1", len(files), pattern)
	}
	return read(files[0])
}

func read(path string) []byte {
	raw, err := os.ReadFile(path)
	if err != nil {
		fail("%v", err)
	}
	return raw
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
