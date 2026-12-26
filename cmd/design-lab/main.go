// Command design-lab designs games several ways, has test players play each
// one (tools/playtest/play-lab.mjs) and reports what came out: the rules'
// own game, every design, and the one a creator would get.
//
//	go run ./cmd/design-lab -from rules                  today's games, no model
//	go run ./cmd/design-lab -from sketch                 a stand-in that draws at random
//	go run ./cmd/design-lab -from recorded -answers dir  a stand-in with written answers
//	go run ./cmd/design-lab -from model                  the model DQ_LLM_BASE_URL names
//
// Only -from model asks a real model, and the report always says which it
// was. -set held is for the final number only; tune on -set dev.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/gameir"
	"doodlequest/internal/llm/compat"
	"doodlequest/internal/llm/compat/standin"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/playlab"
	"doodlequest/internal/recipe"
	"doodlequest/internal/store"
	"doodlequest/internal/templates"
)

//go:embed briefs.json
var briefsJSON []byte

type brief struct {
	Name  string         `json:"name"`
	Idea  string         `json:"idea"`
	Pick  templates.Pick `json:"pick"`
	Style string         `json:"style"`
}

type played struct {
	Twist  string         `json:"twist"`
	Rules  bool           `json:"rules,omitempty"`
	Kept   bool           `json:"kept,omitempty"`
	Score  float64        `json:"score"`
	Report playlab.Report `json:"report"`
	Recipe *recipe.Recipe `json:"recipe"`
}

type outcome struct {
	Brief    string          `json:"brief"`
	Mechanic string          `json:"mechanic"`
	Rules    float64         `json:"rules_score"`
	Kept     float64         `json:"kept_score"`
	Designs  []played        `json:"designs"`
	Usage    *model.LLMUsage `json:"usage,omitempty"`
	Requests int             `json:"requests"`
	// FreshRules and FreshKept are the same two games played by players who
	// had no part in the choice.
	FreshRules float64 `json:"fresh_rules_score"`
	FreshKept  float64 `json:"fresh_kept_score"`
	Error      string  `json:"error,omitempty"`
}

func main() {
	from := flag.String("from", "rules", "rules | sketch | recorded | model")
	set := flag.String("set", "dev", "dev | held")
	only := flag.String("only", "", "only briefs whose name holds this")
	designs := flag.Int("designs", 3, "designs a request")
	rounds := flag.Int("rounds", 1, "requests a game: after the first, each asks for better than the best so far")
	drawn := flag.Int("drawn", 0, "levels the rules draw themselves, no request needed")
	seed := flag.Int64("seed", 1, "seed of the random stand-in")
	answers := flag.String("answers", "", "directory of written answers, <brief>.<round>.txt")
	out := flag.String("out", "", "write report.json, every recipe and every prompt here")
	spoiled := flag.Bool("spoil", false, "then spoil the kept levels in known ways and show what the score makes of it")
	load := flag.String("load", "", "take the levels of an earlier report.json instead of designing, and spoil them or play them again")
	flag.Parse()

	var briefs map[string]json.RawMessage
	if err := json.Unmarshal(briefsJSON, &briefs); err != nil {
		log.Fatal(err)
	}
	var list []brief
	if err := json.Unmarshal(briefs[*set], &list); err != nil {
		log.Fatalf("no set called %q", *set)
	}
	lab := playlab.Lab{}
	if err := lab.Ready(); err != nil {
		log.Fatal(err)
	}
	if *out != "" {
		if err := os.MkdirAll(*out, 0o755); err != nil {
			log.Fatal(err)
		}
	}

	if *load != "" {
		var before struct {
			Games []outcome `json:"games"`
		}
		raw, err := os.ReadFile(*load)
		if err == nil {
			err = json.Unmarshal(raw, &before)
		}
		if err != nil {
			log.Fatal(err)
		}
		if *spoiled {
			runSpoils(lab, before.Games, *only)
			return
		}
		fresh(lab, before.Games)
		for _, o := range before.Games {
			fmt.Printf("%-22s rules %5.1f then %5.1f   kept %5.1f then %5.1f\n", o.Brief, o.Rules, o.FreshRules, o.Kept, o.FreshKept)
		}
		return
	}

	runner := pipeline.NewRunner(store.NewMemoryStore())
	who := "the rules alone, no model"
	current, round := "", 0
	options := pipeline.DesignOptions{Count: *designs, Rounds: *rounds, Drawn: *drawn, Play: lab.Play, Again: playlab.Lab{Seed: 100}.Play, Timeout: 30 * time.Minute}
	var client *compat.Client
	switch *from {
	case "rules":
		runner.ConfigureDesigner("", nil, options)
	case "sketch", "recorded":
		sketch := standin.Sketch(*seed)
		srv := httptest.NewServer(&standin.Server{Answer: func(system, user string) standin.Reply {
			round++
			if *out != "" {
				_ = os.WriteFile(filepath.Join(*out, fmt.Sprintf("%s.%d.prompt.txt", current, round)), []byte(system+"\n=====\n"+user), 0o644)
			}
			if *from == "sketch" {
				return sketch(system, user)
			}
			raw, err := os.ReadFile(filepath.Join(*answers, fmt.Sprintf("%s.%d.txt", current, round)))
			if err != nil {
				return standin.Reply{Status: 400, Code: "provider_refused"}
			}
			return standin.Reply{Text: string(raw)}
		}})
		defer srv.Close()
		var err error
		if client, err = compat.New(compat.Config{BaseURL: srv.URL + "/v1"}); err != nil {
			log.Fatal(err)
		}
		who = "a stand-in that draws at random, no model"
		if *from == "recorded" {
			who = "a stand-in with answers written beforehand, no model asked"
		}
	case "model":
		var err error
		if client, err = compat.FromEnv(os.Getenv); err != nil {
			log.Fatal(err)
		}
		who = "a real model, " + client.Name()
	default:
		log.Fatalf("-from %q is not known", *from)
	}
	if client != nil {
		runner.ConfigureDesigner(client.Name(), client, options)
	}
	fmt.Printf("Designs from %s. Set: %s.\n", who, *set)

	var all []outcome
	for _, b := range list {
		if !strings.Contains(b.Name, *only) {
			continue
		}
		if client != nil {
			// Going on would quietly count the rules' games as the model's.
			if until, paused := client.Paused(); paused {
				fmt.Printf("Stopped before %s: the model's allowance is used up or its account was paused, until %s at least.\n", b.Name, until.Format(time.Kitchen))
				break
			}
		}
		current, round = b.Name, 0
		o := explore(runner, b)
		o.Requests = round
		all = append(all, o)
		line := fmt.Sprintf("%-22s %-8s", o.Brief, o.Mechanic)
		if o.Error != "" {
			fmt.Println(line, "FAILED", o.Error)
			continue
		}
		fmt.Printf("%s rules %5.1f  kept %5.1f  ", line, o.Rules, o.Kept)
		for _, d := range o.Designs {
			mark := ""
			if d.Kept {
				mark = "*"
			}
			fmt.Printf(" %.0f%s", d.Score, mark)
		}
		fmt.Println()
	}
	var rules, kept float64
	better, n, designed := 0, 0, 0
	for _, o := range all {
		if o.Error == "" {
			rules, kept, n = rules+o.Rules, kept+o.Kept, n+1
			if o.Kept > o.Rules {
				better++
			}
			if slices.ContainsFunc(o.Designs, func(d played) bool { return !d.Rules }) {
				designed++
			}
		}
	}
	if client != nil {
		fmt.Printf("%d of %d games got a design they could use from %s.\n", designed, n, who)
	}
	if n > 0 {
		fresh(lab, all)
		var a, b float64
		for _, o := range all {
			a, b = a+o.FreshRules, b+o.FreshKept
		}
		fmt.Printf("%d games: rules %.1f, kept %.1f (%+.1f); %d better, %d the rules' own\n", n, rules/float64(n), kept/float64(n), (kept-rules)/float64(n), better, n-better)
		fmt.Printf("Played again by others, who had no part in the choice: rules %.1f, kept %.1f (%+.1f)\n", a/float64(n), b/float64(n), (b-a)/float64(n))
	}
	if *spoiled {
		runSpoils(lab, all, "")
	}
	if *out != "" {
		raw, _ := json.MarshalIndent(map[string]any{"from": who, "set": *set, "games": all}, "", " ")
		if err := os.WriteFile(filepath.Join(*out, "report.json"), raw, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

func explore(runner *pipeline.Runner, b brief) outcome {
	o := outcome{Brief: b.Name}
	pick, genre, problem := templates.Resolve(b.Pick, "")
	if problem != "" {
		o.Error = problem
		return o
	}
	elements := creative.IdeaElements(b.Idea)
	if b.Idea == "" {
		pack, _ := templates.LookupPack(pick.Pack)
		elements = pack.Elements(pick)
	}
	list, usage, err := runner.Explore(context.Background(), "lab-"+b.Name, elements, b.Idea, pipeline.StartOptions{
		Genre: genre, Style: b.Style, Template: pick, ReadyMade: b.Idea == ""})
	if err != nil {
		o.Error = err.Error()
		return o
	}
	if len(list) == 0 {
		o.Error = "no candidate passed the checks"
		return o
	}
	o.Usage = usage
	for _, c := range list {
		o.Designs = append(o.Designs, played{Twist: c.Offer.Twist, Rules: c.Rules, Score: round1(c.Score), Report: c.Report, Recipe: c.Doc.Recipe})
	}
	o.Mechanic = list[0].Doc.Recipe.Mechanic()
	o.Designs[0].Kept = true
	o.Kept = o.Designs[0].Score
	for _, d := range o.Designs {
		if d.Twist == pipeline.OwnGame {
			o.Rules = d.Score
		}
	}
	return o
}

// fresh has other players play the rules' own game and the kept one.
func fresh(lab playlab.Lab, all []outcome) {
	lab.Seed = 1000
	var games []*gameir.Document
	var to []*float64
	for i := range all {
		for _, d := range all[i].Designs {
			res, err := recipe.Compile(d.Recipe, recipe.Options{GameID: "lab-" + all[i].Brief})
			if err != nil {
				log.Fatal(err)
			}
			if d.Twist == pipeline.OwnGame {
				games, to = append(games, res.IR), append(to, &all[i].FreshRules)
			}
			if d.Kept {
				games, to = append(games, res.IR), append(to, &all[i].FreshKept)
			}
		}
	}
	reports, err := lab.Play(context.Background(), games)
	if err != nil {
		log.Fatal(err)
	}
	for i, r := range reports {
		*to[i] = r.Score
	}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
