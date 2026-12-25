// Package playlab has test players play games and measures what playing them
// is like (tools/playtest/play-lab.mjs): the shipped player with its real
// rules and physics, in Node, with no browser and nothing to install.
package playlab

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"doodlequest/internal/gameir"
)

// Script is where the lab is, from the repository's root.
var Script = filepath.Join("tools", "playtest", "play-lab.mjs")

// Report is what the lab says about one game.
type Report struct {
	ID       string          `json:"id"`
	Mechanic string          `json:"mechanic"`
	Score    float64         `json:"score"`
	Parts    map[string]Part `json:"parts"`
	Notes    []string        `json:"notes"`
	Measures json.RawMessage `json:"measures"`
	Error    string          `json:"error,omitempty"`
}

// Part is one thing the score is made of, 0 to 100.
type Part struct {
	Score float64 `json:"score"`
	Why   string  `json:"why"`
}

// Lab runs the script. The zero value looks for node on the PATH and for
// the script under the working directory.
type Lab struct {
	Node, Script string
	Timeout      time.Duration
	// Seed picks other players of the same kinds. Whoever chose the best of
	// several should be judged by players who had no part in the choice.
	Seed int
}

// Ready reports why the lab cannot run here, or nil.
func (l Lab) Ready() error {
	if _, err := exec.LookPath(l.node()); err != nil {
		return errors.New("node is not installed")
	}
	if _, err := os.Stat(l.script()); err != nil {
		return fmt.Errorf("the play lab is not at %s", l.script())
	}
	return nil
}

func (l Lab) node() string {
	if l.Node != "" {
		return l.Node
	}
	return "node"
}

func (l Lab) script() string {
	if l.Script != "" {
		return l.Script
	}
	return Script
}

// Play plays every game and returns a report for each, in order. A game
// that cannot be played has its Error set.
func (l Lab) Play(ctx context.Context, games []*gameir.Document) ([]Report, error) {
	type game struct {
		ID string           `json:"id"`
		IR *gameir.Document `json:"ir"`
	}
	in := struct {
		Games []game `json:"games"`
		Seed  int    `json:"seed,omitempty"`
	}{Seed: l.Seed}
	for i, g := range games {
		in.Games = append(in.Games, game{fmt.Sprint(i), g})
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	timeout := l.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, l.node(), l.script(), "--stdin")
	// The lab needs nothing from the server's environment, whose secrets
	// are none of its business.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	cmd.Stdin = bytes.NewReader(raw)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		tail := stderr.String()
		return nil, fmt.Errorf("play lab: %w: %s", err, tail[max(0, len(tail)-400):])
	}
	var out []Report
	lines := bufio.NewScanner(&stdout)
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		var r Report
		if err := json.Unmarshal(lines.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("play lab: %w", err)
		}
		out = append(out, r)
	}
	if len(out) != len(games) {
		return nil, fmt.Errorf("play lab: %d reports for %d games", len(out), len(games))
	}
	return out, nil
}
