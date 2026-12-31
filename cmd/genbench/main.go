// Command genbench measures Real Generation v1 against its exit criteria:
// it runs every input drawing through the real pipeline in-process
// (ANALYZE -> SPEC with revisions -> confirm -> ART -> CODEGEN -> VALIDATE
// -> PUBLISH) and reports pass rate, latency and cost per game. Passing
// games can be exported as inventory folders so a server can serve them to
// the browser playtest bot (tools/playtest/probe.mjs).
//
//	go run ./cmd/genbench -images ./drawings -provider anthropic -export /tmp/inv
//	go run ./cmd/genbench -synthetic -provider heuristic -export /tmp/inv
//	go run ./cmd/genbench -synthetic -ideas -kits -templates -provider heuristic -export /tmp/inv
//
// -ideas adds games made from typed ideas alone (one-screen Create with no
// picture): no drawing, so their sprites are drawn procedurally.
//
// -kits adds games made from creator content kits (several pictures with
// captions, notes, story beats and a title; see docs/CONTENT_TO_GAME.md):
// a kit game passes only if it publishes, cuts a sprite from a picture and
// tells every story beat.
//
// -templates adds games made from the guided questions alone (no words or
// pictures; see docs/GUIDED_FLOW.md).
//
// Providers: heuristic (rules only) | anthropic (the rules, with a model
// filling what the creator left open; DQ_LLM_MODEL, Anthropic credentials).
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/designer"
	"doodlequest/internal/inventory"
	"doodlequest/internal/llm"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/playlab"
	"doodlequest/internal/recipe"
	"doodlequest/internal/store"
	"doodlequest/internal/templates"
	"doodlequest/internal/validator"
)

type input struct {
	Name     string
	DataURL  string
	Keywords []string
	// Genre and Style are the creator's picks, as the app sends them; empty
	// lets SPEC choose.
	Genre string
	Style string
	// Idea, when set, makes the game from these words alone, as the app's
	// Create screen does when no picture is picked.
	Idea string
	// Caption is an idea typed alongside a picture; it becomes the intent.
	Caption string
	// Kit, when set, makes the game from a content kit.
	Kit *kitSpec
	// Pick is the creator's answers to the guided questions. With no Idea,
	// picture or Kit it is the whole game.
	Pick templates.Pick
	// Drawn has the rules draw levels for it and test players choose, with
	// no model (docs/GAME_DESIGNER.md).
	Drawn bool
}

// drawnGames cover every way to play that has levels to draw, so real
// browsers play drawn levels too.
var drawnGames = []input{
	{Name: "drawn-space-dodge", Pick: templates.Pick{Pack: "space", Play: "dodge"}, Drawn: true},
	{Name: "drawn-ocean-catch", Pick: templates.Pick{Pack: "ocean", Play: "catch", Length: "quick"}, Style: "sticker", Drawn: true},
	{Name: "drawn-garden-survive", Pick: templates.Pick{Pack: "garden", Play: "survive"}, Drawn: true},
	{Name: "drawn-spooky-whack", Pick: templates.Pick{Pack: "spooky", Play: "whack"}, Style: "neon", Drawn: true},
	{Name: "drawn-snack-pop", Pick: templates.Pick{Pack: "snack", Play: "pop", Length: "quick"}, Drawn: true},
	{Name: "drawn-snow-run", Pick: templates.Pick{Pack: "snow", Play: "run"}, Drawn: true},
}

// templateGames plays every ready-made world once, every way to play and
// every style, and two ways to play picked for a typed idea.
var templateGames = []input{
	{Name: "template-space-dodge", Pick: templates.Pick{Pack: "space", Play: "dodge"}},
	{Name: "template-ocean-catch", Pick: templates.Pick{Pack: "ocean", Play: "catch"}, Style: "sticker"},
	{Name: "template-garden-survive", Pick: templates.Pick{Pack: "garden", Play: "survive"}, Style: "pixel"},
	{Name: "template-snack-pop", Pick: templates.Pick{Pack: "snack", Play: "pop"}},
	{Name: "template-spooky-whack", Pick: templates.Pick{Pack: "spooky", Play: "whack"}, Style: "neon"},
	{Name: "template-snow-dodge", Pick: templates.Pick{Pack: "snow", Play: "dodge"}, Style: "sticker"},
	// Every other answer: another cast, each level, length and surprise, and
	// the run home.
	{Name: "guided-recast-long", Pick: templates.Pick{Pack: "ocean", Play: "dodge", Hero: "more/cat", Catch: []string{"more/fish", "ocean/shell"},
		Dodge: []string{"more/crab"}, Level: "easy", Length: "long", Surprise: "heart", Progress: "path"}},
	{Name: "guided-tricky-golden", Pick: templates.Pick{Pack: "spooky", Play: "catch", Hero: "more/robot", Level: "tricky", Length: "quick", Surprise: "golden"}},
	{Name: "guided-tricky-tap", Pick: templates.Pick{Pack: "garden", Play: "whack", Catch: []string{"more/flower"}, Dodge: []string{"more/bee"}, Level: "tricky", Surprise: "golden"}, Style: "sticker"},
	{Name: "guided-easy-survive", Pick: templates.Pick{Pack: "space", Play: "survive", Hero: "more/unicorn", Level: "easy", Length: "quick", Surprise: "heart"}},
	// Adventures: a journey of picked places with friends to meet, and the
	// default one where nothing can be lost.
	{Name: "adventure-shell-castle", Pick: templates.Pick{Pack: "ocean", Play: "quest", Hero: "more/explorer", Catch: []string{"more/pearl", "ocean/shell"},
		Dodge: []string{"more/crab"}, Level: "easy", Trail: []string{"ship", "reef", "kelp", "grotto", "castle"}, Title: "The Way to Shell Castle"}},
	{Name: "adventure-spooky-walk", Pick: templates.Pick{Pack: "spooky", Play: "wander", Length: "quick", Meet: []string{"more/robot"}}, Style: "sticker"},
	// The learner's ways to play and the cozy look, as its ideas pick them.
	{Name: "idea-lanes-treasure", Pick: templates.Pick{Pack: "spooky", Play: "run", Hero: "more/explorer", Catch: []string{"more/gem", "more/coin"}, Dodge: []string{"more/monster"}}},
	{Name: "idea-lanes-winter", Pick: templates.Pick{Pack: "snow", Play: "run", Length: "quick"}, Style: "sticker"},
	{Name: "idea-grow-dino", Pick: templates.Pick{Pack: "garden", Play: "grow", Hero: "more/dino", Catch: []string{"more/apple", "more/flower"}, Dodge: []string{"more/fire"}}},
	{Name: "idea-grow-sea", Pick: templates.Pick{Pack: "ocean", Play: "grow", Level: "tricky"}, Style: "cozy"},
	{Name: "idea-sort-bakery", Pick: templates.Pick{Pack: "snack", Play: "sort"}, Style: "cozy"},
	{Name: "idea-sort-fish", Pick: templates.Pick{Pack: "ocean", Play: "sort", Hero: "more/cat", Catch: []string{"more/fish", "ocean/shell", "more/pearl"}, Level: "easy"}},
	{Name: "idea-dragon-adventure", Idea: "a dragon on a snowy adventure finds stars but never bats"},
	{Name: "idea-dog-picked-dodge", Idea: "my dog", Pick: templates.Pick{Play: "dodge"}},
	{Name: "idea-cat-picked-pop", Idea: "A cat who catches fish and dodges crabs", Pick: templates.Pick{Play: "pop"}},
}

// kitSpec is a content kit built from shipped inventory sprites: each
// picture is one sprite on paper, or a background when its role is place.
type kitSpec struct {
	Pictures []kitPicture
	Notes    []string
	Story    []string
	Title    string
}

type kitPicture struct {
	Sprite, Caption, Role string
}

// contentKits cover a kit with pinned roles and a story, one played by
// tapping, one with no story where the note decides the roles, and two as
// full as a kit gets, with pictures of places: all roles left open, and an
// adventure with friends.
var contentKits = []input{
	{Name: "kit-bobo-finds-kitten", Kit: &kitSpec{
		Title: "Bobo Finds the Kitten",
		Pictures: []kitPicture{
			{Sprite: "13ui1k/assets/bear.png.b64", Caption: "Bobo the bear", Role: "hero"},
			{Sprite: "13ui1k/assets/kitten.png.b64", Caption: "a lost kitten", Role: "goodie"},
		},
		Notes: []string{"Bobo is scared of the wind demons."},
		Story: []string{"Bobo hears a kitten crying.", "The wind demons howl!", "The kitten is safe with Bobo."},
	}},
	{Name: "kit-fairy-mends-sky", Genre: "tap", Kit: &kitSpec{
		Pictures: []kitPicture{
			{Sprite: "u46ex5/assets/hero.png.b64", Caption: "my sister Lily", Role: "hero"},
			{Sprite: "u46ex5/assets/shard.png.b64", Caption: "rainbow shard"},
			{Sprite: "u46ex5/assets/demon.png.b64", Caption: "wind demon", Role: "hazard"},
		},
		Story: []string{"The sky is torn!", "Lily gathers the shards."},
	}},
	{Name: "kit-zip-notes-only-roles", Kit: &kitSpec{
		Pictures: []kitPicture{{Sprite: "2uowg9/assets/runner.png.b64", Caption: "Zip"}},
		Notes:    []string{"Zip collects stars and runs from the syringes."},
	}},
	{Name: "kit-full-day-out", Pick: templates.Pick{Play: "dodge"}, Style: "sticker", Kit: &kitSpec{
		Pictures: []kitPicture{
			{Sprite: "13ui1k/assets/bear.png.b64", Caption: "Bobo"},
			{Sprite: "13ui1k/assets/kitten.png.b64"},
			{Sprite: "u46ex5/assets/shard.png.b64"},
			{Sprite: "u46ex5/assets/demon.png.b64"},
			{Sprite: "p3ngui/assets/penguin-classic.png.b64"},
			{Sprite: "2uowg9/assets/runner.png.b64"},
			{Sprite: "u46ex5/assets/hero.png.b64"},
			{Sprite: "2uowg9/assets/star.png.b64"},
			{Sprite: "u46ex5/assets/bg.jpg.b64", Role: "place"},
			{Sprite: "2uowg9/assets/bg0.png.b64", Role: "place"},
		},
	}},
	{Name: "kit-full-adventure", Pick: templates.Pick{Play: "quest", Pack: "garden"}, Kit: &kitSpec{
		Pictures: []kitPicture{
			{Sprite: "u46ex5/assets/hero.png.b64", Caption: "my sister Lily", Role: "hero"},
			{Sprite: "13ui1k/assets/bear.png.b64", Caption: "Bobo", Role: "friend"},
			{Sprite: "13ui1k/assets/kitten.png.b64", Caption: "kitten", Role: "friend"},
			{Sprite: "p3ngui/assets/penguin-rainbow.png.b64", Caption: "Pip", Role: "friend"},
			{Sprite: "u46ex5/assets/shard.png.b64", Caption: "shard", Role: "goodie"},
			{Sprite: "2uowg9/assets/star.png.b64", Caption: "star", Role: "goodie"},
			{Sprite: "u46ex5/assets/demon.png.b64", Caption: "wind demon", Role: "hazard"},
			{Sprite: "2uowg9/assets/runner.png.b64", Caption: "Zip"},
			{Sprite: "u46ex5/assets/bg.jpg.b64", Caption: "the hills", Role: "place"},
			{Sprite: "2uowg9/assets/bg1.png.b64", Role: "place"},
		},
	}},
}

// typedIdeas are ideas a creator might type with no picture, covering the
// shapes the idea parser reads: catch and dodge, catch only, dodge only,
// a bare list of things, and the tap genre.
var typedIdeas = []input{
	{Name: "idea-cat-fish-crabs", Idea: "A cat who catches fish and dodges crabs"},
	{Name: "idea-penguin-snow", Idea: "penguin collects snowflakes while avoiding falling icicles"},
	{Name: "idea-robot-meteors", Idea: "A brave robot dodges meteors"},
	{Name: "idea-dragon-list", Idea: "dragon, castle, knights"},
	{Name: "idea-frog-tap", Idea: "a frog who eats flies but never bees", Genre: "tap"},
}

type result struct {
	Input       string  `json:"input"`
	GameID      string  `json:"game_id,omitempty"`
	Pass        bool    `json:"pass"`
	Genre       string  `json:"genre,omitempty"`    // falling | tap | adventure
	Style       string  `json:"style,omitempty"`    // drawn | sticker | pixel | neon
	Mechanic    string  `json:"mechanic,omitempty"` // catch | dodge | survive | pop | whack | quest | wander
	Title       string  `json:"title,omitempty"`
	Elements    int     `json:"elements"`
	FromDrawing int     `json:"sprites_from_drawing"`
	LatencyMs   int64   `json:"latency_ms"`
	CostUSD     float64 `json:"cost_usd"`
	Error       string  `json:"error,omitempty"`
	ExportDir   string  `json:"export_dir,omitempty"`
}

func main() {
	imagesDir := flag.String("images", "", "directory of .jpg/.png drawings")
	synthetic := flag.Bool("synthetic", false, "compose test drawings from the shipped inventory sprites")
	inventoryDir := flag.String("inventory", "inventory", "inventory dir (sprite source for -synthetic)")
	provider := flag.String("provider", "heuristic", "heuristic | anthropic | openai-compatible (or openai, gateway)")
	export := flag.String("export", "", "write passing games as inventory folders here")
	reportPath := flag.String("report", "", "write the JSON report here")
	ideas := flag.Bool("ideas", false, "also make games from typed ideas alone (no picture)")
	kits := flag.Bool("kits", false, "also make games from creator content kits (pictures, notes, story)")
	picks := flag.Bool("templates", false, "also make games from answers to the guided questions alone")
	drawn := flag.Bool("levels", false, "also make games whose levels are drawn by rule and chosen by test players (needs Node)")
	exportFailed := flag.Bool("export-failed", false, "also export published games that failed the bench (e.g. legacy stub designs) for diagnosis")
	flag.Parse()

	var inputs []input
	var err error
	switch {
	case *imagesDir != "":
		inputs, err = loadImages(*imagesDir)
	case *synthetic:
		inputs, err = syntheticDrawings(*inventoryDir)
	case *ideas, *kits, *picks, *drawn:
	default:
		log.Fatal("genbench: pass -images <dir>, -synthetic, -ideas, -kits, -templates or -levels")
	}
	if err != nil {
		log.Fatal(err)
	}
	if *ideas {
		inputs = append(inputs, typedIdeas...)
	}
	if *kits {
		kitInv = *inventoryDir
		inputs = append(inputs, contentKits...)
	}

	if *picks {
		inputs = append(inputs, templateGames...)
	}
	if *drawn {
		inputs = append(inputs, drawnGames...)
	}

	st := store.NewMemoryStore()
	runner := pipeline.NewRunner(st)
	switch *provider {
	case "heuristic": // the default; no model
	case "anthropic":
		os.Setenv("DQ_LLM_PROVIDER", "anthropic")
		c, err := llm.FromEnv()
		if err != nil {
			log.Fatal(err)
		}
		runner.ConfigureGapFiller("anthropic:"+c.Model(), c, 0)
	case "openai-compatible", "openai", "gateway": // DQ_LLM_BASE_URL and the rest from the environment
		os.Setenv("DQ_LLM_PROVIDER", *provider)
		said, err := designer.Install(runner, os.Getenv)
		if err != nil {
			log.Fatal(err)
		}
		log.Print(said)
	default:
		log.Fatalf("unknown provider %q", *provider)
	}

	drawer := pipeline.NewRunner(st)
	if *drawn {
		lab := playlab.Lab{}
		if err := lab.Ready(); err != nil {
			log.Fatal(err)
		}
		drawer.ConfigureDesigner("", nil, pipeline.DesignOptions{Drawn: 3, Play: lab.Play, Again: playlab.Lab{Seed: 100}.Play})
	}

	var results []result
	for _, in := range inputs {
		who := runner
		if in.Drawn {
			who = drawer
		}
		r := runOne(st, who, in)
		if (r.Pass || (*exportFailed && r.GameID != "")) && *export != "" {
			dir, err := exportGame(st, r.GameID, *export)
			if err != nil && r.Pass {
				r.Pass, r.Error = false, "export: "+err.Error()
			}
			r.ExportDir = dir
		}
		results = append(results, r)
		status := "PASS"
		if !r.Pass {
			status = "FAIL " + r.Error
		}
		fmt.Printf("%-28s %-7s %-34q sprites-from-drawing=%d  %6dms  $%.4f  %s\n",
			r.Input, r.Mechanic, r.Title, r.FromDrawing, r.LatencyMs, r.CostUSD, status)
	}
	summarize(results, runner.Provider())
	if *reportPath != "" {
		data, _ := json.MarshalIndent(map[string]any{"provider": runner.Provider(), "results": results}, "", "  ")
		if err := os.WriteFile(*reportPath, data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

func runOne(st store.Store, runner *pipeline.Runner, in input) (res result) {
	res = result{Input: in.Name}
	start := time.Now()
	defer func() { res.LatencyMs = time.Since(start).Milliseconds() }()

	if in.Kit != nil {
		return runKit(st, runner, in, res)
	}
	if in.Idea != "" || in.Pick.Pack != "" {
		return runIdea(st, runner, in, res)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	analysis, source, usage, err := runner.AnalyzeImage(ctx, []model.ImageInput{{DataURL: in.DataURL}}, in.Keywords)
	if usage != nil {
		res.CostUSD += usage.CostUSD
	}
	if err != nil {
		res.Error = "analyze: " + err.Error()
		return res
	}
	res.Elements = len(analysis.Elements)
	sum := sha256.Sum256([]byte(in.Name))
	id := "gen-" + hex.EncodeToString(sum[:])[:6]
	res.GameID = id
	intent := analysis.Intent
	if in.Caption != "" {
		intent = in.Caption
	}
	game := &model.Game{ID: id, OwnerID: "genbench", Title: "Untitled", Status: model.GameGenerating,
		Elements: analysis.Elements, Intent: intent, Visibility: model.VisibilityPublic}
	st.CreateGame(game)
	st.PutArtifact(id, pipeline.SourceArtifact, source, "image/jpeg")
	// One request, as the app sends it: no confirmation pause.
	job := runner.CreateAndStartWith(game, analysis.Elements, intent, in.Keywords, pipeline.StartOptions{AutoConfirm: true, Genre: in.Genre, Style: in.Style})
	j := waitJob(st, job.ID, model.JobDone)
	res.CostUSD += stageCost(j)
	if j.DesignDoc != nil {
		res.Title = j.DesignDoc.Title
		if j.DesignDoc.Recipe != nil {
			res.Mechanic = j.DesignDoc.Recipe.Mechanic()
			if g, ok := recipe.LookupGenre(j.DesignDoc.Recipe.Genre); ok {
				res.Genre = g.ID
			}
			res.Style = j.DesignDoc.Recipe.Style
		}
	}
	if j.Status != model.JobDone {
		res.Error = j.Error
		return res
	}
	g, _ := st.GetGame(id)
	for _, a := range g.GameIR.Assets {
		if a.Source == "user_drawing" {
			res.FromDrawing++
		}
	}
	problems := validator.ExperienceProblems(g.GameIR)
	switch {
	case res.Mechanic == "":
		res.Error = "design has no game recipe"
	case len(problems) > 0:
		res.Error = strings.Join(problems, "; ")
	case res.FromDrawing == 0:
		res.Error = "no sprite came from the drawing"
	default:
		res.Pass = true
	}
	return res
}

// runIdea makes a game the way POST /v1/games does for an idea with no
// picture (elements from the words, no drawing, procedural sprites) and
// for the short questions alone (the ready-made world is the cast).
func runIdea(st store.Store, runner *pipeline.Runner, in input, res result) result {
	pick, genre, problem := templates.Resolve(in.Pick, in.Genre)
	if problem != "" {
		res.Error = problem
		return res
	}
	elements := creative.IdeaElements(in.Idea)
	if in.Idea == "" {
		pack, _ := templates.LookupPack(pick.Pack)
		elements = pack.Elements(pick)
	}
	res.Elements = len(elements)
	sum := sha256.Sum256([]byte(in.Name))
	id := "gen-" + hex.EncodeToString(sum[:])[:6]
	res.GameID = id
	game := &model.Game{ID: id, OwnerID: "genbench", Title: "Untitled", Status: model.GameGenerating,
		Elements: elements, Intent: in.Idea, Visibility: model.VisibilityPublic}
	st.CreateGame(game)
	job := runner.CreateAndStartWith(game, elements, in.Idea, nil, pipeline.StartOptions{AutoConfirm: true, Genre: genre, Style: in.Style,
		Template: pick, ReadyMade: in.Idea == ""})
	j := waitJob(st, job.ID, model.JobDone)
	res.CostUSD += stageCost(j)
	if j.DesignDoc != nil {
		res.Title = j.DesignDoc.Title
		if j.DesignDoc.Recipe != nil {
			res.Mechanic = j.DesignDoc.Recipe.Mechanic()
			if g, ok := recipe.LookupGenre(j.DesignDoc.Recipe.Genre); ok {
				res.Genre = g.ID
			}
			res.Style = j.DesignDoc.Recipe.Style
		}
	}
	if j.Status != model.JobDone {
		res.Error = j.Error
		return res
	}
	g, _ := st.GetGame(id)
	switch problems := validator.ExperienceProblems(g.GameIR); {
	case res.Mechanic == "":
		res.Error = "design has no game recipe"
	case len(problems) > 0:
		res.Error = strings.Join(problems, "; ")
	case pick.Play != "" && res.Mechanic != pick.Play:
		res.Error = fmt.Sprintf("picked %s, plays %s", pick.Play, res.Mechanic)
	default:
		res.Pass = true
	}
	return res
}

// kitInv is the inventory directory kit pictures are read from.
var kitInv = "inventory"

// runKit makes a game the way POST /v1/games does for a content kit: each
// picture is stored privately on the game, and SPEC reads them, keeps the
// gist and fills the gaps.
func runKit(st store.Store, runner *pipeline.Runner, in input, res result) result {
	sum := sha256.Sum256([]byte(in.Name))
	id := "gen-" + hex.EncodeToString(sum[:])[:6]
	res.GameID = id
	game := &model.Game{ID: id, OwnerID: "genbench", Title: "Untitled", Status: model.GameGenerating,
		Intent: in.Kit.Title, Visibility: model.VisibilityPublic}
	st.CreateGame(game)
	content := &pipeline.ContentInput{Story: in.Kit.Story, Title: in.Kit.Title}
	for i, p := range in.Kit.Pictures {
		read := spriteOnPaper
		if p.Role == "place" {
			read = func(path string, _ int64) (*image.RGBA, error) { return inventoryPicture(path) }
		}
		img, err := read(filepath.Join(kitInv, p.Sprite), int64(i+1))
		if err != nil {
			res.Error = "kit picture: " + err.Error()
			return res
		}
		path := pipeline.ContentSourceArtifact(pipeline.ContentSourceRef(i))
		st.PutArtifact(id, path, media.EncodeJPEG(img, 90), "image/jpeg")
		content.Assets = append(content.Assets, pipeline.ContentPiece{Caption: p.Caption, Role: p.Role, Source: path})
	}
	for _, n := range in.Kit.Notes {
		content.Assets = append(content.Assets, pipeline.ContentPiece{Text: n})
	}
	genre := in.Genre
	if g, _, ok := recipe.LookupMechanic(in.Pick.Play); ok {
		genre = g.ID
	}
	job := runner.CreateAndStartWith(game, nil, game.Intent, nil, pipeline.StartOptions{AutoConfirm: true, Genre: genre, Style: in.Style, Content: content, Template: in.Pick})
	j := waitJob(st, job.ID, model.JobDone)
	res.CostUSD += stageCost(j)
	if j.DesignDoc != nil {
		res.Title = j.DesignDoc.Title
		if j.DesignDoc.Recipe != nil {
			res.Mechanic = j.DesignDoc.Recipe.Mechanic()
			if g, ok := recipe.LookupGenre(j.DesignDoc.Recipe.Genre); ok {
				res.Genre = g.ID
			}
			res.Style = j.DesignDoc.Recipe.Style
		}
	}
	if j.Status != model.JobDone {
		res.Error = j.Error
		return res
	}
	g, _ := st.GetGame(id)
	res.Elements = len(g.Elements)
	told := map[string]bool{}
	for _, rule := range g.GameIR.Rules {
		for _, a := range rule.Actions {
			if text, ok := a.Value.(string); ok && a.Type == "show_text" {
				told[text] = true
			}
		}
	}
	for _, a := range g.GameIR.Assets {
		if a.Source == "user_drawing" {
			res.FromDrawing++
		}
	}
	var untold []string
	for _, beat := range in.Kit.Story {
		if !told[beat] {
			untold = append(untold, beat)
		}
	}
	problems := validator.ExperienceProblems(g.GameIR)
	switch {
	case res.Mechanic == "":
		res.Error = "design has no game recipe"
	case len(problems) > 0:
		res.Error = strings.Join(problems, "; ")
	case res.FromDrawing == 0:
		res.Error = "no sprite came from the kit's pictures"
	case len(untold) > 0:
		res.Error = fmt.Sprintf("story beats not told: %q", untold)
	default:
		res.Pass = true
	}
	return res
}

// inventoryPicture reads one inventory picture (a .b64 file) as it is.
func inventoryPicture(path string) (*image.RGBA, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, err
	}
	img, err := media.DecodeBounded(dec)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return media.Downscale(img, media.SourceMaxEdge), nil
}

// spriteOnPaper draws one inventory sprite (a .png.b64 file) on noisy
// paper, as a photo of one drawing.
func spriteOnPaper(path string, seed int64) (*image.RGBA, error) {
	sp, err := inventoryPicture(path)
	if err != nil {
		return nil, err
	}
	rng := rand.New(rand.NewSource(seed))
	canvas := image.NewRGBA(image.Rect(0, 0, 800, 800))
	for y := 0; y < 800; y++ {
		for x := 0; x < 800; x++ {
			n := uint8(rng.Intn(10))
			canvas.SetRGBA(x, y, color.RGBA{238 + n, 234 + n, 222 + n, 255})
		}
	}
	scaled := media.Downscale(sp, 520)
	b := scaled.Bounds()
	draw.Draw(canvas, b.Add(image.Pt((800-b.Dx())/2, (800-b.Dy())/2)), scaled, image.Point{}, draw.Over)
	return canvas, nil
}

func stageCost(j *model.Job) float64 {
	c := 0.0
	for _, s := range j.Stages {
		c += s.CostUSD
	}
	return c
}

func waitJob(st store.Store, id string, want model.JobStatus) *model.Job {
	deadline := time.Now().Add(10 * time.Minute)
	for {
		j, _ := st.GetJob(id)
		if j.Status == want || j.Status == model.JobFailed || j.Status == model.JobDone || time.Now().After(deadline) {
			return j
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func summarize(rs []result, provider string) {
	pass := 0
	var lat []int64
	cost := 0.0
	for _, r := range rs {
		if r.Pass {
			pass++
		}
		lat = append(lat, r.LatencyMs)
		cost += r.CostUSD
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	median := int64(0)
	if len(lat) > 0 {
		median = lat[len(lat)/2]
	}
	fmt.Printf("\nprovider %s: %d/%d passed (%.0f%%), median submit->playable %dms, total cost $%.4f ($%.4f/game)\n",
		provider, pass, len(rs), 100*float64(pass)/float64(max(1, len(rs))), median, cost, cost/float64(max(1, len(rs))))
}

func loadImages(dir string) ([]input, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []input
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		mime := map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png"}[ext]
		if mime == "" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, input{Name: e.Name(), DataURL: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw)})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no .jpg/.png files in %s", dir)
	}
	return out, nil
}

// syntheticDrawings pastes real kid-drawn inventory sprites onto a noisy
// paper background, one scene per combination. A scene may carry the
// creator's genre and style picks, so every genre and a few styles are
// generated and played in CI.
func syntheticDrawings(inv string) ([]input, error) {
	scenes := []struct {
		name         string
		sprites      []string
		genre, style string
		caption      string
	}{
		{"bear-and-kitten", []string{"13ui1k/assets/bear.png.b64", "13ui1k/assets/kitten.png.b64"}, "", "", ""},
		{"penguin-alone", []string{"p3ngui/assets/penguin-rainbow.png.b64"}, "", "", ""},
		{"fairy-shard-demon", []string{"u46ex5/assets/hero.png.b64", "u46ex5/assets/shard.png.b64", "u46ex5/assets/demon.png.b64"}, "", "", ""},
		{"runner-star-syringe", []string{"2uowg9/assets/runner.png.b64", "2uowg9/assets/star.png.b64", "2uowg9/assets/syringe.png.b64"}, "", "", ""},
		{"penguin-and-kitten", []string{"p3ngui/assets/penguin-holiday.png.b64", "13ui1k/assets/kitten.png.b64"}, "", "", ""},
		{"bear-demon-star", []string{"13ui1k/assets/bear.png.b64", "2uowg9/assets/star.png.b64", "u46ex5/assets/demon.png.b64"}, "", "", ""},
		{"penguin-taps-stars", []string{"p3ngui/assets/penguin-rainbow.png.b64"}, "tap", "sticker", ""},
		{"fairy-taps-shards", []string{"u46ex5/assets/hero.png.b64", "u46ex5/assets/shard.png.b64", "u46ex5/assets/demon.png.b64"}, "tap", "neon", ""},
		{"penguin-pixel-rain", []string{"p3ngui/assets/penguin-holiday.png.b64", "2uowg9/assets/star.png.b64"}, "falling", "pixel", ""},
		// A picture with an idea typed alongside it.
		{"runner-escape-caption", []string{"2uowg9/assets/runner.png.b64", "2uowg9/assets/star.png.b64", "2uowg9/assets/syringe.png.b64"}, "", "", "a blob who grabs stars and escapes the syringes"},
		{"fairy-pop-caption", []string{"u46ex5/assets/hero.png.b64", "u46ex5/assets/shard.png.b64"}, "", "", "a fairy pops the sky shards"},
	}
	var out []input
	for i, sc := range scenes {
		rng := rand.New(rand.NewSource(int64(i + 1)))
		canvas := image.NewRGBA(image.Rect(0, 0, 1200, 900))
		for y := 0; y < 900; y++ {
			for x := 0; x < 1200; x++ {
				n := uint8(rng.Intn(10))
				canvas.SetRGBA(x, y, color.RGBA{238 + n, 234 + n, 222 + n, 255})
			}
		}
		slot := 1200 / len(sc.sprites)
		for k, path := range sc.sprites {
			raw, err := os.ReadFile(filepath.Join(inv, path))
			if err != nil {
				return nil, err
			}
			dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
			if err != nil {
				return nil, err
			}
			sp, err := png.Decode(bytes.NewReader(dec))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			size := 420 - 90*k // first (hero) drawn largest
			if len(sc.sprites) == 1 {
				size = 520
			}
			scaled := media.Downscale(sp, min(size, slot-60))
			b := scaled.Bounds()
			x0 := k*slot + (slot-b.Dx())/2
			y0 := (900-b.Dy())/2 + rng.Intn(80) - 40
			draw.Draw(canvas, b.Add(image.Pt(x0, y0)), scaled, image.Point{}, draw.Over)
		}
		out = append(out, input{Name: sc.name, Genre: sc.genre, Style: sc.style, Caption: sc.caption,
			DataURL: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(media.EncodeJPEG(canvas, 90))})
	}
	return out, nil
}

// exportGame writes a published game as an inventory folder.
func exportGame(st store.Store, gameID, root string) (string, error) {
	g, ok := st.GetGame(gameID)
	if !ok || g.GameIR == nil || g.Manifest == nil {
		return "", fmt.Errorf("game %s not published", gameID)
	}
	dir := filepath.Join(root, strings.TrimPrefix(gameID, "gen-"))
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		return "", err
	}
	type sprite struct {
		ID     string `json:"id"`
		Src    string `json:"src"`
		Mime   string `json:"mime"`
		Source string `json:"source"`
		Label  string `json:"label"`
		File   string `json:"file"`
	}
	var sprites []sprite
	for _, s := range g.Manifest.Assets.Sprites {
		data, mime, ok := st.GetArtifact(gameID, s.Src)
		if !ok {
			return "", fmt.Errorf("missing sprite %s", s.Src)
		}
		file := "assets/" + s.ID + filepath.Ext(s.Src) + ".b64"
		if err := os.WriteFile(filepath.Join(dir, file), []byte(base64.StdEncoding.EncodeToString(data)), 0o644); err != nil {
			return "", err
		}
		sprites = append(sprites, sprite{s.ID, s.Src, mime, s.Source, s.Label, file})
	}
	// Sound effects: every other IR asset but the music, which the loader
	// synthesizes from its mood. Without them the package endpoint refuses
	// the game ("published package asset is missing") and nothing plays.
	exported := map[string]bool{"audio/theme.wav": true}
	for _, s := range sprites {
		exported[s.Src] = true
	}
	var sfx []map[string]string
	for _, a := range g.GameIR.Assets {
		if exported[a.URI] {
			continue
		}
		exported[a.URI] = true
		data, mime, ok := st.GetArtifact(gameID, a.URI)
		if !ok {
			return "", fmt.Errorf("missing asset %s", a.URI)
		}
		file := "assets/" + filepath.Base(a.URI) + ".b64"
		if err := os.WriteFile(filepath.Join(dir, file), []byte(base64.StdEncoding.EncodeToString(data)), 0o644); err != nil {
			return "", err
		}
		sfx = append(sfx, map[string]string{"id": a.ID, "src": a.URI, "mime": mime, "file": file})
	}
	manifest := map[string]any{
		"game_id": gameID, "title": g.Manifest.Title, "owner": "genbench", "intent": g.Intent,
		"visibility": "public", "version": 1, "shim": "gameir/v1.2", "entry": "game-ir.json",
		"controls": g.Manifest.Controls, "elements": g.Elements,
		"music":   map[string]string{"src": "audio/theme.wav", "mood": g.Manifest.Assets.Music.Mood, "source": "generated"},
		"sprites": sprites,
	}
	if len(sfx) > 0 {
		manifest["sfx"] = sfx
	}
	irJSON, _ := json.MarshalIndent(g.GameIR, "", "  ")
	manJSON, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "game-ir.json"), irJSON, 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), manJSON, 0o644); err != nil {
		return "", err
	}
	if g.Recipe != nil {
		recipeJSON, _ := json.MarshalIndent(g.Recipe, "", "  ")
		if err := os.WriteFile(filepath.Join(dir, inventory.RecipeFile), recipeJSON, 0o644); err != nil {
			return "", err
		}
	}
	if src, _, ok := st.GetArtifact(gameID, pipeline.SourceArtifact); ok {
		_ = os.WriteFile(filepath.Join(dir, "source.jpg"), src, 0o644)
	}
	return dir, nil
}
