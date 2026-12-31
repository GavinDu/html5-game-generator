// Command rule-lab makes games of every kind from sample photos and from
// ready-made art, holds them to the rules (internal/rules) and counts what
// was found.
//
//	go run ./cmd/rule-lab -photos dir -out dir [-play] [-only name]
//
// dir holds the photos and sets.json: [{"name", "pics": [{"file", "caption",
// "role", "figure"}]}]. -play also has the play lab's test players play each
// game (needs Node). -out keeps every game's Game IR, pictures, a still of it
// and report.json.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/playlab"
	"doodlequest/internal/poster"
	"doodlequest/internal/recipe"
	"doodlequest/internal/rules"
	"doodlequest/internal/store"
	"doodlequest/internal/templates"
)

type pic struct{ File, Caption, Role, Figure string }
type set struct {
	Name string
	Pics []pic
}

type outcome struct {
	Name     string
	Mechanic string
	Style    string
	Photos   bool
	Seconds  float64
	Bytes    int
	Score    float64
	Won      string
	Report   *rules.Report
	Error    string
	// Kept is what the rules found and put right as the game was made.
	Kept rules.Outcome
	ir   *gameir.Document
}

func main() {
	photos := flag.String("photos", "", "directory of sample photos with sets.json")
	out := flag.String("out", "", "keep every game here")
	only := flag.String("only", "", "only games whose name holds this")
	play := flag.Bool("play", false, "have the play lab play them")
	looks := flag.Bool("looks", false, "every look of every kind for the ready-made games")
	flag.Parse()

	var all []*outcome
	var jobs []func() *outcome
	add := func(make func() *outcome) { jobs = append(jobs, make) }
	show := func(o *outcome) {
		what := fmt.Sprintf("%d found", 0)
		if o.Report != nil {
			what = fmt.Sprintf("%d found", len(o.Report.Findings))
		}
		if o.Error != "" {
			what = "FAILED " + o.Error
		}
		log.Printf("%-34s %-8s %-8s %5.2fs %5dk %s", o.Name, o.Mechanic, o.Style, o.Seconds, o.Bytes>>10, what)
	}
	for i, play := range templates.Plays {
		genre, _, _ := recipe.LookupMechanic(play)
		for j, style := range genre.Styles {
			if !*looks && j != i%len(genre.Styles) {
				continue
			}
			if name := "ready-" + play + "-" + style; strings.Contains(name, *only) {
				add(func() *outcome { return make1(name, templates.Pick{Play: play}, style, nil, "", *out) })
			}
		}
	}
	for i, a := range recipe.Adventures() {
		genre, _, _ := recipe.LookupMechanic("quest")
		if name := "ready-adventure-" + a.ID; strings.Contains(name, *only) {
			add(func() *outcome {
				return make1(name, templates.Pick{Play: "quest", Adventure: a.ID, Pack: templates.Packs()[i%len(templates.Packs())].ID}, genre.Styles[i%len(genre.Styles)], nil, "", *out)
			})
		}
	}
	if *photos != "" {
		var sets []set
		raw, err := os.ReadFile(filepath.Join(*photos, "sets.json"))
		if err == nil {
			err = json.Unmarshal(raw, &sets)
		}
		if err != nil {
			log.Fatal(err)
		}
		for i, s := range sets {
			for k := 0; k < 3; k++ {
				play := templates.Plays[(i*3+k)%len(templates.Plays)]
				genre, _, _ := recipe.LookupMechanic(play)
				style := genre.Styles[(i+k)%len(genre.Styles)]
				if name := s.Name + "-" + play + "-" + style; strings.Contains(name, *only) {
					add(func() *outcome { return make1(name, templates.Pick{Play: play}, style, s.Pics, *photos, *out) })
				}
			}
		}
	}
	all = make([]*outcome, len(jobs))
	var wait sync.WaitGroup
	free := make(chan bool, runtime.NumCPU())
	for i, job := range jobs {
		wait.Add(1)
		go func() {
			defer wait.Done()
			free <- true
			all[i] = job()
			<-free
		}()
	}
	wait.Wait()
	for _, o := range all {
		show(o)
	}
	if *play {
		var docs []*gameir.Document
		var who []*outcome
		for _, o := range all {
			if o.ir != nil {
				docs, who = append(docs, o.ir), append(who, o)
			}
		}
		reports, err := playlab.Lab{Timeout: 30 * time.Minute}.Play(context.Background(), docs)
		if err != nil {
			log.Fatal(err)
		}
		for i, r := range reports {
			who[i].Score, who[i].Won = r.Score, strings.Join(r.Notes, "; ")
			if r.Error != "" {
				who[i].Won = "ERROR " + r.Error
			}
		}
	}
	summary(all)
	if *out != "" {
		raw, _ := json.MarshalIndent(all, "", " ")
		if err := os.WriteFile(filepath.Join(*out, "report.json"), raw, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

func make1(name string, pick templates.Pick, style string, pics []pic, dir, out string) *outcome {
	o := &outcome{Name: name, Photos: pics != nil}
	st := store.NewMemoryStore()
	id := strings.ReplaceAll(name, " ", "-")
	game := &model.Game{ID: id, OwnerID: "lab", Status: model.GameGenerating}
	st.CreateGame(game)
	opts := pipeline.StartOptions{AutoConfirm: true, Style: style}
	var elements []model.Element
	intent := ""
	if pics == nil {
		if pick.Pack == "" {
			pick.Pack = templates.Packs()[len(name)%len(templates.Packs())].ID
		}
		pick, genre, problem := templates.Resolve(pick, "")
		if problem != "" {
			o.Error = problem
			return o
		}
		pack, _ := templates.LookupPack(pick.Pack)
		opts.Template, opts.Genre, opts.ReadyMade = pick, genre, true
		elements = pack.Elements(pick)
	} else {
		in := &pipeline.ContentInput{Title: "Our day"}
		for k, p := range pics {
			raw, err := os.ReadFile(filepath.Join(dir, p.File))
			if err != nil {
				o.Error = err.Error()
				return o
			}
			if err := keep(st, id, k, p, raw); err != nil {
				o.Error = err.Error()
				return o
			}
			in.Assets = append(in.Assets, pipeline.ContentPiece{Caption: p.Caption, Role: p.Role, Figure: p.Figure,
				Source: pipeline.ContentSourceArtifact(pipeline.ContentSourceRef(k))})
		}
		genre, _, _ := recipe.LookupMechanic(pick.Play)
		opts.Content, opts.Template, opts.Genre, intent = in, pick, genre.ID, in.Title
	}
	start := time.Now()
	job := pipeline.NewRunner(st).CreateAndStartWith(game, elements, intent, nil, opts)
	for {
		j, _ := st.GetJob(job.ID)
		if j.Status == model.JobDone {
			break
		}
		if j.Status == model.JobFailed || time.Since(start) > 2*time.Minute {
			o.Error = "job " + string(j.Status) + " " + j.Error
			return o
		}
		time.Sleep(5 * time.Millisecond)
	}
	o.Seconds = time.Since(start).Seconds()
	g, _ := st.GetGame(id)
	load := func(uri string) ([]byte, bool) {
		d, _, ok := st.GetArtifact(id, uri)
		return d, ok
	}
	o.ir = g.GameIR
	o.Report = rules.Look(g.GameIR, load)
	if raw, ok := load(pipeline.RulesArtifact); ok {
		_ = json.Unmarshal(raw, &o.Kept)
	}
	o.Mechanic, o.Style = o.Report.Mechanic, o.Report.Style
	for _, a := range g.GameIR.Assets {
		d, _ := load(a.URI)
		if a.Kind == "image" {
			o.Bytes += len(d)
		}
		if out != "" {
			f := filepath.Join(out, name, a.URI)
			_ = os.MkdirAll(filepath.Dir(f), 0o755)
			_ = os.WriteFile(f, d, 0o644)
		}
	}
	if out != "" {
		raw, _ := json.Marshal(g.GameIR)
		_ = os.WriteFile(filepath.Join(out, name, "game-ir.json"), raw, 0o644)
		if still, err := poster.Render(g.GameIR, load); err == nil {
			_ = os.WriteFile(filepath.Join(out, name+".jpg"), still.JPEG, 0o644)
		}
	}
	return o
}

// keep stores a photo as the API does.
func keep(st store.Store, id string, k int, p pic, raw []byte) error {
	img, err := media.DecodeBounded(raw)
	if err != nil {
		return err
	}
	at := pipeline.ContentSourceArtifact(pipeline.ContentSourceRef(k))
	if media.IsCutout(img) && p.Role != "place" {
		st.PutArtifact(id, at, raw, "image/png")
		return nil
	}
	st.PutArtifact(id, at, media.EncodeJPEG(media.OnWhite(media.Downscale(img, media.SourceMaxEdge)), 85), "image/jpeg")
	return nil
}

func summary(all []*outcome) {
	kinds := map[string]map[string]int{}
	games := map[string]int{}
	score := map[string]float64{}
	broken, seconds := 0, 0.0
	total := map[string]int{}
	for _, o := range all {
		if o.Report == nil {
			continue
		}
		games[o.Mechanic]++
		score[o.Mechanic] += o.Score
		seconds += o.Seconds
		if len(o.Report.Findings) > 0 {
			broken++
		}
		once := map[string]bool{}
		for _, f := range o.Report.Findings {
			if !once[f.Rule] {
				once[f.Rule] = true
				if kinds[f.Rule] == nil {
					kinds[f.Rule] = map[string]int{}
				}
				kinds[f.Rule][o.Mechanic]++
				total[f.Rule]++
			}
		}
	}
	caught := map[string]int{}
	for _, o := range all {
		once := map[string]bool{}
		for _, f := range o.Kept.Found {
			if !once[f.Rule] {
				once[f.Rule] = true
				caught[f.Rule]++
			}
		}
	}
	var names []string
	for m := range games {
		names = append(names, m)
	}
	sort.Strings(names)
	fmt.Printf("%d games, %d break a rule, %.2f s each\n%-18s", len(all), broken, seconds/float64(max(1, len(all))), "games that break")
	for _, m := range names {
		fmt.Printf("%8s", m)
	}
	fmt.Printf("%8s%8s\n%-18s", "all", "mended", "(of)")
	for _, m := range names {
		fmt.Printf("%8d", games[m])
	}
	fmt.Printf("%8d\n", len(all))
	for _, r := range rules.Book {
		if r.Level != rules.Code {
			continue
		}
		fmt.Printf("%-18s", r.ID)
		for _, m := range names {
			fmt.Printf("%8d", kinds[r.ID][m])
		}
		fmt.Printf("%8d%8d\n", total[r.ID], caught[r.ID]-total[r.ID])
	}
	fmt.Printf("%-18s", "play score")
	for _, m := range names {
		fmt.Printf("%8.1f", score[m]/float64(games[m]))
	}
	fmt.Println()
}
