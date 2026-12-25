// Command idea-learner finds new kinds of games to suggest, one step at a
// time (docs/IDEAS.md):
//
//	go run ./cmd/idea-learner gather             refresh the open figures it may read by itself
//	go run ./cmd/idea-learner add -trait … -source … -url … -published … -strength … -claim …
//	                                             write down one thing read in an article
//	go run ./cmd/idea-learner propose            score everything and propose ideas
//	go run ./cmd/idea-learner report             show scores, ideas and what to build next (Markdown)
//	go run ./cmd/idea-learner approve ID… | retire ID…   record a person's review ("all" for every proposal)
//	go run ./cmd/idea-learner check              find problems; no ideas are served from a broken library
//
// It edits the JSON files in -dir, so every change is a diff to review and
// reaches the app only with the next release. It calls no model.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"doodlequest/internal/ideas"
	"doodlequest/internal/recipe"
	"doodlequest/internal/templates"
)

func main() {
	log.SetFlags(0)
	dir := flag.String("dir", "internal/ideas/data", "the learner's library")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: idea-learner [-dir DIR] gather | add | propose | report | approve ID… | retire ID… | check")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(context.Background(), *dir, flag.Arg(0), flag.Args()[1:], time.Now(), os.Stdout); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, dir, step string, args []string, now time.Time, out io.Writer) error {
	l, err := ideas.Load(dir)
	if err != nil {
		return err
	}
	switch step {
	case "gather":
		added, notes, err := l.Gather(ctx, ideas.NewGatherer(os.Getenv("DQ_IDEAS_CONTACT")), now)
		for _, n := range notes {
			fmt.Fprintln(out, "-", n)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%d figures refreshed\n", added)
	case "add":
		o, err := parseObservation(args, now)
		if err != nil {
			return err
		}
		if err := l.Add(o); err != nil {
			return err
		}
	case "propose":
		if _, err := l.Propose(ctx, now); err != nil {
			return err
		}
		report(l, now, out)
	case "report":
		report(l, now, out)
		return nil
	case "approve", "retire":
		status := map[string]string{"approve": ideas.Approved, "retire": ideas.Retired}[step]
		if len(args) == 1 && args[0] == "all" {
			args = nil
			for _, d := range l.Ideas {
				if d.Status == ideas.Proposed {
					args = append(args, d.ID)
				}
			}
		}
		if len(args) == 0 {
			return fmt.Errorf("name the ideas to %s", step)
		}
		for _, id := range args {
			if err := l.SetStatus(ctx, id, status, now); err != nil {
				return err
			}
		}
	case "check":
	default:
		return fmt.Errorf("unknown step %q", step)
	}
	if problems := l.Check(ctx); len(problems) > 0 {
		return fmt.Errorf("the library has problems, nothing was saved:\n- %s", strings.Join(problems, "\n- "))
	}
	if step == "check" {
		fmt.Fprintln(out, "no problems")
		return nil
	}
	return l.Save(dir)
}

func parseObservation(args []string, now time.Time) (ideas.Observation, error) {
	o := ideas.Observation{Read: ideas.Day(now)}
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.StringVar(&o.Trait, "trait", "", "trait id from traits.json")
	fs.StringVar(&o.Source, "source", "", "source id from sources.json")
	fs.StringVar(&o.URL, "url", "", "the page it was read on")
	fs.StringVar(&o.Claim, "claim", "", "what it says, in your own words")
	fs.StringVar(&o.Origin, "origin", "", "whose figures they are, when the page quotes someone else")
	published := fs.String("published", "", "the day it was published, 2026-12-24")
	fs.IntVar(&o.Strength, "strength", 0, "1 mentioned, 2 clearly popular, 3 measured among the fastest growing or the biggest")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	t, err := time.Parse(time.DateOnly, *published)
	if err != nil {
		return o, fmt.Errorf("-published must be a day like 2026-12-24")
	}
	o.Published = ideas.Day(t)
	return o, nil
}

func report(l *ideas.Library, now time.Time, out io.Writer) {
	fmt.Fprintf(out, "# Game ideas, %s\n\n", now.UTC().Format(time.DateOnly))
	fmt.Fprint(out, "## What is popular\n\n| Kind | What | Score now | Can we make it? |\n|---|---|---|---|\n")
	for _, kind := range []string{ideas.KindPlay, ideas.KindTheme, ideas.KindStyle} {
		for _, t := range l.Scored(kind, now) {
			can := "yes"
			if t.Needs != "" {
				can = "not yet"
			}
			fmt.Fprintf(out, "| %s | %s | %.2f | %s |\n", kind, t.Name, t.Score, can)
		}
	}
	fmt.Fprint(out, "\n## Ideas\n\n| Idea | Plays | World | Look | Trend | Status | Sources |\n|---|---|---|---|---|---|---|\n")
	for _, d := range l.Ideas {
		_, m, _ := recipe.LookupMechanic(d.Template.Play)
		p, _ := templates.LookupPack(d.Template.Pack)
		st, _ := recipe.LookupStyle(d.Style)
		var from []string
		for _, s := range d.Sources {
			from = append(from, fmt.Sprintf("[%s](%s), %s", s.Name, s.URL, s.Published))
		}
		fmt.Fprintf(out, "| **%s** `%s` | %s | %s | %s | %.2f | %s | %s |\n", d.Title, d.ID, m.Name, p.Name, st.Name, d.Trend, d.Status, strings.Join(from, "; "))
	}
	fmt.Fprint(out, "\n## Popular, but it needs a new kind of game\n\n")
	for _, t := range l.Wanted(now) {
		fmt.Fprintf(out, "- **%s** (%.2f): %s\n", t.Name, t.Score, t.Needs)
	}
}
