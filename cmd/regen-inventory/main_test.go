package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"doodlequest/internal/inventory"
	"doodlequest/internal/store"
)

// TestRegeneratedInventoryLoads regenerates every checked-in spec and
// loads the result the way the server does, so a spec that names a
// missing sprite or compiles to an unloadable folder fails here first.
func TestRegeneratedInventoryLoads(t *testing.T) {
	root := filepath.Join("..", "..")
	specs, _ := filepath.Glob(filepath.Join(root, "tools", "regen", "*.regen.json"))
	if len(specs) == 0 {
		t.Fatal("no tools/regen/*.regen.json specs")
	}
	out := t.TempDir()
	for _, spec := range specs {
		rep, err := regen(spec, filepath.Join(root, "inventory"), out)
		if err != nil {
			t.Fatalf("%s: %v", filepath.Base(spec), err)
		}
		if rep.Mechanic == "" || rep.IRBytes == 0 || len(rep.Sprites) == 0 {
			t.Fatalf("%s: empty report %+v", filepath.Base(spec), rep)
		}
		var rules map[string]any
		b, err := os.ReadFile(filepath.Join(out, rep.Folder, "quality-rules.json"))
		if err != nil || json.Unmarshal(b, &rules) != nil || rules["gameId"] != rep.GameID {
			t.Fatalf("%s: quality rules not re-pointed at %s", rep.Folder, rep.GameID)
		}
	}
	st := store.NewMemoryStore()
	if err := inventory.Load(st, out); err != nil {
		t.Fatalf("regenerated inventory does not load: %v", err)
	}
	for _, spec := range specs {
		var s Spec
		b, _ := os.ReadFile(spec)
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		if _, ok := st.GetGame(s.GameID); !ok {
			t.Errorf("%s not registered after load", s.GameID)
		}
	}
}
