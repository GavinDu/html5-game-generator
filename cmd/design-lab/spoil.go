package main

import (
	"context"
	"fmt"
	"strings"

	"doodlequest/internal/gameir"
	"doodlequest/internal/playlab"
	"doodlequest/internal/recipe"
)

// spoil is one known way to make a good level worse, and the part of the
// score that ought to notice. A measure that does not fall when its own
// fault is put in measures something else.
type spoil struct {
	name, part string
	do         func(r *recipe.Recipe)
}

func eachRow(r *recipe.Recipe, f func(k, j int, row []byte) []byte) {
	for k := range r.Acts {
		for j, row := range r.Acts[k].Rows {
			r.Acts[k].Rows[j] = string(f(k, j, []byte(row)))
		}
	}
}

// fill puts something to get into a row that a spoil left empty after
// another empty one, so only the fault meant is put in.
func fill(r *recipe.Recipe) {
	for k := range r.Acts {
		rows := r.Acts[k].Rows
		for j := range rows {
			if j > 0 && strings.Trim(rows[j]+rows[j-1], ".") == "" {
				row := []byte(rows[j])
				row[(j*3+k)%len(row)] = 'o'
				rows[j] = string(row)
			}
		}
	}
}

// row is an empty row with things put in it.
func row(wide int, put map[int]byte) string {
	out := []byte(strings.Repeat(".", wide))
	for c, what := range put {
		out[(c+wide)%wide] = what
	}
	return string(out)
}

var spoils = []spoil{
	{"trouble taken out", "choice", func(r *recipe.Recipe) {
		eachRow(r, func(_, _ int, row []byte) []byte { return []byte(strings.ReplaceAll(string(row), "x", ".")) })
		fill(r)
	}},
	{"good things in the middle, trouble at the edge", "needs_you", func(r *recipe.Recipe) {
		eachRow(r, func(_, _ int, was []byte) []byte {
			put := map[int]byte{}
			if strings.ContainsAny(string(was), "oO") {
				put[len(was)/2] = 'o'
			}
			if strings.Contains(string(was), "x") {
				put[0] = 'x'
			}
			return []byte(row(len(was), put))
		})
	}},
	{"the same two rows over and over", "variety", func(r *recipe.Recipe) {
		eachRow(r, func(k, j int, was []byte) []byte {
			switch {
			case j%2 == 0:
				return []byte(row(len(was), map[int]byte{0: 'o'}))
			case j%4 == 1 && k > 0:
				return []byte(row(len(was), map[int]byte{-1: 'x'}))
			}
			return []byte(row(len(was), nil))
		})
	}},
	{"the acts in the wrong order", "build", func(r *recipe.Recipe) {
		n := len(r.Acts)
		for i := 0; i < n/2; i++ {
			r.Acts[i].Rows, r.Acts[n-1-i].Rows = r.Acts[n-1-i].Rows, r.Acts[i].Rows
		}
		for k := range r.Acts {
			r.Acts[k].Speed = "gentle"
		}
		r.Acts[n-1].Speed = "steady"
		for j := 0; j < 2; j++ {
			r.Acts[0].Rows[j] = strings.ReplaceAll(r.Acts[0].Rows[j], "x", ".")
		}
		fill(r)
	}},
	{"much faster, more trouble, one life", "fair", func(r *recipe.Recipe) {
		r.Pace, r.Lives, r.Risk = "fast", 1, "normal"
		things := 0
		for k := range r.Acts {
			r.Acts[k].Speed = "quick"
			for _, row := range r.Acts[k].Rows {
				things += len(row) - strings.Count(row, ".")
			}
		}
		r.Acts[len(r.Acts)-1].Speed = "rush"
		at := len(r.Acts[0].Rows[0]) / 2
		eachRow(r, func(k, j int, row []byte) []byte {
			// The safe way is a zigzag; trouble is beside it.
			at = (at + 1) % (len(row) - 1)
			for _, c := range []int{at + 1, at - 1} {
				if c >= 0 && row[c] == '.' && strings.Count(string(row), "x") < 2 && things < recipe.MaxActThings && (k > 0 || j > 1) {
					row[c] = 'x'
					things++
				}
			}
			return row
		})
	}},
	{"everything one step away, no hurry", "skill", func(r *recipe.Recipe) {
		r.Pace = "calm"
		at := 0
		eachRow(r, func(k, j int, was []byte) []byte {
			at = (at + j%2) % 2
			put := map[int]byte{at: 'o'}
			if j%4 == 3 {
				put = map[int]byte{}
			}
			if strings.Contains(string(was), "x") {
				put[-1] = 'x'
			}
			return []byte(row(len(was), put))
		})
	}},
}

// runSpoils spoils every good level it is given and prints how the score and
// the part that should notice changed.
func runSpoils(lab playlab.Lab, good []outcome, only string) {
	fmt.Printf("\n%-52s %-10s %-14s %-14s %s\n", "What was spoiled", "part", "part", "whole score", "games")
	for _, s := range spoils {
		if !strings.Contains(s.part, only) {
			continue
		}
		var games []*gameir.Document
		var was []playlab.Report
		for _, o := range good {
			for _, d := range o.Designs {
				// Games with both, so every fault can be put in.
				if !d.Kept || len(d.Recipe.Acts) == 0 || len(d.Recipe.Goodies) == 0 || len(d.Recipe.Hazards) == 0 {
					continue
				}
				r := d.Recipe.Clone()
				s.do(r)
				r.Goal = max(recipe.GoalFor(r, 0), len(r.Story))
				res, err := recipe.Compile(r, recipe.Options{GameID: "spoiled-" + o.Brief})
				if err != nil {
					fmt.Printf("  (%s could not be spoiled so: %.110v)\n", o.Brief, err)
					continue
				}
				games, was = append(games, res.IR), append(was, d.Report)
			}
		}
		if len(games) == 0 {
			continue
		}
		reports, err := lab.Play(context.Background(), games)
		if err != nil {
			fmt.Println(s.name, err)
			continue
		}
		var partWas, partIs, allWas, allIs float64
		fell := 0
		for i, rep := range reports {
			partWas += float64(was[i].Parts[s.part].Score)
			partIs += float64(rep.Parts[s.part].Score)
			allWas += was[i].Score
			allIs += rep.Score
			if rep.Score < was[i].Score {
				fell++
			}
		}
		n := float64(max(len(reports), 1))
		fmt.Printf("%-52s %-10s %4.0f to %-6.0f %4.0f to %-6.0f %d of %d fell\n", s.name, s.part, partWas/n, partIs/n, allWas/n, allIs/n, fell, len(reports))
	}
}
