package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"doodlequest/internal/ideas"
)

// One round of the learner: write something down, propose, review.
func TestARound(t *testing.T) {
	dir, now := t.TempDir(), time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	files, _ := filepath.Glob("../../internal/ideas/data/*.json")
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(f) == "ideas.json" {
			raw = []byte("[]") // the round starts with nothing reviewed
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(f)), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	step := func(args ...string) error {
		out.Reset()
		return run(context.Background(), dir, args[0], args[1:], now, &out)
	}
	add := []string{"add", "-trait", "play:sort", "-source", "pocketgamer", "-url", "https://www.pocketgamer.biz/x", "-published", "2026-12-20", "-strength", "3", "-claim", "Sorting is big."}
	for _, args := range [][]string{add, {"propose"}, {"check"}, {"approve", "all"}, {"report"}} {
		if err := step(args...); err != nil {
			t.Fatalf("%s: %v", args[0], err)
		}
	}
	if !strings.Contains(out.String(), "| approved |") || strings.Contains(out.String(), "| proposed |") {
		t.Errorf("report after approving everything:\n%s", out.String())
	}
	l, err := ideas.Load(dir)
	if err != nil || l.Ideas[0].Reviewed.String() != "2026-12-24" {
		t.Fatalf("%v %+v", err, l.Ideas[0])
	}
	if err := step("retire", l.Ideas[0].ID); err != nil {
		t.Error(err)
	}
	add[4], add[6] = "poki", "https://poki.com/x"
	for _, bad := range [][]string{add, {"approve"}, {"approve", "nope"}, {"dance"}} {
		if step(bad...) == nil {
			t.Errorf("%v went through", bad)
		}
	}
}
