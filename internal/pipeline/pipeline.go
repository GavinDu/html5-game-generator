// Package pipeline runs the async generation job: spec -> (user confirm) ->
// art -> codegen -> validate -> publish. ANALYZE and SPEC are rules
// (package creative); a model, when one is configured, is asked at most
// once per game, during SPEC, for what the creator left open. ART cuts
// sprites out of the creator's drawing; CODEGEN compiles the design's game
// recipe to Game IR. Every stage records latency/tokens/cost.
package pipeline

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"doodlequest/internal/creative"
	"doodlequest/internal/expression"
	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/restyle"
	"doodlequest/internal/rules"
	"doodlequest/internal/store"
	"doodlequest/internal/templates"
	"doodlequest/internal/validator"
)

// stageOrder is the full pipeline. Spec runs first and pauses for user
// confirmation; the rest run after Confirm.
var stageOrder = []model.StageName{
	model.StageSpec,
	model.StageArt,
	model.StageCodegen,
	model.StageValidate,
	model.StagePublish,
}

// Stages used to sleep on a fixed schedule (simulateMs) so the demo
// *looked* asynchronous; the sleeps are gone (architecture review
// 2026-10-23). The pipeline is genuinely async — jobs run on a
// goroutine and clients poll — it just no longer pretends the stub
// stages take time they do not.

// BrowserGate is a synchronous, bounded pre-publish validator for one
// canonical Game IR. A configured adapter must use an isolated unpublished
// staging transport, verify actual browser results and input provenance, and
// return an error rather than allow an inconclusive game to publish.
type BrowserGate func(ctx context.Context, gameID string, ir *gameir.Document) error

type Runner struct {
	store               store.Store
	analyzer            creative.Analyzer
	specifier           creative.Specifier
	providerName        string
	confirmMu           sync.Mutex // serializes confirmation check + running transition
	browserGateMu       sync.RWMutex
	browserGate         BrowserGate
	browserGateRequired bool
	// gapFiller is the model asked for what a creator left open; nil keeps
	// the rules' own names and words.
	gapFiller  creative.GapFiller
	gapTimeout time.Duration
	// designer, when there is one, takes the gap filler's place: it offers
	// several whole designs and the best is kept (designs.go).
	designer creative.Designer
	designs  DesignOptions
	// restyleEditor is the image model ART restyles with before the
	// procedural restylers; nil draws styles procedurally only.
	// judge is ConfigureJudge's; nil asks nobody.
	judge          rules.Judge
	restyleEditor  restyle.ImageEditor
	restyleTimeout time.Duration
	// onReady is told about a game that has just become ready, before its
	// job reads as done.
	onReady func(gameID string)
}

// OnReady sets what happens to a finished game before its job reads as done,
// such as posting it. It never runs for a game that failed. Call before
// serving.
func (r *Runner) OnReady(f func(gameID string)) { r.onReady = f }

// ConfigureBrowserGate is safe before or during generation. required=true
// fails closed when no adapter was supplied. The current prototype remains
// unchanged until the deployment explicitly enables this gate.
func (r *Runner) ConfigureBrowserGate(gate BrowserGate, required bool) {
	r.browserGateMu.Lock()
	defer r.browserGateMu.Unlock()
	r.browserGate = gate
	r.browserGateRequired = required
}

// runBrowserGate enforces the deadline even if a faulty adapter ignores
// context cancellation. The adapter must still cooperate with cancellation
// to release its browser and staging resources.
func runBrowserGate(ctx context.Context, gate BrowserGate, gameID string, ir *gameir.Document) error {
	done := make(chan error, 1)
	go func() { done <- gate(ctx, gameID, ir) }()
	select {
	case err := <-done:
		if err != nil {
			return err
		}
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// NewRunner designs games by rule (creative.Heuristic): it cuts shapes out
// of the drawing and reads the creator's words for the kind of game.
func NewRunner(st store.Store) *Runner {
	return &Runner{store: st, analyzer: creative.Heuristic{}, specifier: creative.Heuristic{}, providerName: "heuristic"}
}

// ConfigureRestyle installs the image model used to draw sprites in a
// style. Every model answer is locked to the creator's silhouette and
// guarded; when it fails, times out or loses the drawing's features the
// procedural restyle is used, and when that fails too the sprite stays as
// drawn. A nil editor restores procedural-only restyling. Call before
// serving.
func (r *Runner) ConfigureRestyle(editor restyle.ImageEditor, timeout time.Duration) {
	r.restyleEditor = editor
	r.restyleTimeout = timeout
}

// ConfigureCreative replaces the rules that read pictures and design
// games. Call before serving; nil arguments keep the Heuristic.
func (r *Runner) ConfigureCreative(name string, a creative.Analyzer, s creative.Specifier) {
	if a != nil {
		r.analyzer = a
	}
	if s != nil {
		r.specifier = s
	}
	if name != "" {
		r.providerName = name
	}
}

// ConfigureGapFiller installs the model that names and words what a creator
// left open. It is called at most once per game, never for a game made of
// picks alone, and a game never depends on its answer. timeout 0 is
// DefaultGapTimeout. Call before serving.
func (r *Runner) ConfigureGapFiller(name string, f creative.GapFiller, timeout time.Duration) {
	r.gapFiller, r.gapTimeout = f, timeout
	if name != "" {
		r.providerName = "heuristic + " + name
	}
}

// Provider names the configured creative provider ("heuristic" by default).
func (r *Runner) Provider() string { return r.providerName }

// SourceArtifact is where a game's downscaled source drawing is kept. It is
// never declared in Game IR, so delivery endpoints cannot serve it.
const SourceArtifact = "source/drawing.jpg"

// AnalyzeImage runs ANALYZE on an uploaded image: decode (bounded),
// downscale, and find the elements in it. It returns the downscaled
// JPEG so the caller can keep it for ART. With no image, keywords become
// elements and no model is called.
func (r *Runner) AnalyzeImage(ctx context.Context, images []model.ImageInput, keywords []string) (*creative.Analysis, []byte, *model.LLMUsage, error) {
	var dataURL string
	for _, img := range images {
		if img.DataURL != "" {
			dataURL = img.DataURL
			break
		}
	}
	if dataURL == "" {
		els, intent := creative.KeywordElements(keywords)
		return &creative.Analysis{Elements: els, Intent: intent}, nil, &model.LLMUsage{Provider: "heuristic"}, nil
	}
	img, err := media.DecodeDataURL(dataURL)
	if err != nil {
		return nil, nil, nil, &InputError{err}
	}
	jpeg := media.EncodeJPEG(media.OnWhite(media.Downscale(img, media.SourceMaxEdge)), 85)
	a, usage, err := r.analyzer.Analyze(ctx, toRead(jpeg), keywords)
	if err != nil {
		return nil, nil, usage, err
	}
	if len(a.Elements) == 0 {
		// Nothing found in the image: the keywords still make a game.
		a.Elements, a.Intent = creative.KeywordElements(keywords)
	}
	return a, jpeg, usage, nil
}

// InputError marks a creator-input problem (as opposed to a provider failure).
type InputError struct{ Err error }

func (e *InputError) Error() string { return e.Err.Error() }
func (e *InputError) Unwrap() error { return e.Err }

func newID() string {
	var b [9]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func NewID() string { return newID() }

func freshStages() []model.StageRecord {
	out := make([]model.StageRecord, len(stageOrder))
	for i, n := range stageOrder {
		out[i] = model.StageRecord{Name: n, Status: model.StagePending, Provider: "stub"}
	}
	return out
}

func stageIdx(j *model.Job, n model.StageName) int {
	for i := range j.Stages {
		if j.Stages[i].Name == n {
			return i
		}
	}
	return -1
}

// capTitle preserves the existing byte budget without cutting a UTF-8
// character in half. Remix parents can have bilingual or emoji titles; raw
// s[:n] produced invalid UTF-8 when the boundary landed inside a code point.
func capTitle(s string, n int) string {
	if n <= 0 {
		return ""
	}
	s = strings.ToValidUTF8(strings.TrimSpace(s), "")
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut])
}

// StartOptions tunes how a job runs after SPEC.
type StartOptions struct {
	// AutoConfirm continues straight to ART when SPEC succeeds instead of
	// pausing for the creator to confirm the design.
	AutoConfirm bool
	// Genre and Style are the creator's picks from the recipe catalogs;
	// empty lets the specifier choose.
	Genre string
	Style string
	// Template is the creator's answers to the guided questions, resolved
	// (templates.Resolve).
	Template templates.Pick
	// ReadyMade is a game made of the answers alone: its elements are
	// ready-made art, nothing is left open and no model is asked.
	ReadyMade bool
	// RecipeChanges edits the parent's recipe when the game is a remix of
	// a game that kept its recipe.
	RecipeChanges *model.RecipeChanges
	// Content makes the game from the creator's own pictures, notes and
	// story beats; its pictures are already stored on the game.
	Content *ContentInput
}

// CreateAndStart creates the job and runs the SPEC stage, then pauses for
// user confirmation of the design doc.
func (r *Runner) CreateAndStart(game *model.Game, elements []model.Element, intent string, keywords []string) *model.Job {
	return r.CreateAndStartWith(game, elements, intent, keywords, StartOptions{})
}

// CreateAndStartWith is CreateAndStart with options; with AutoConfirm the
// job runs SPEC through PUBLISH without waiting for Confirm.
func (r *Runner) CreateAndStartWith(game *model.Game, elements []model.Element, intent string, keywords []string, opts StartOptions) *model.Job {
	now := time.Now()
	job := &model.Job{
		ID:        newID(),
		GameID:    game.ID,
		Status:    model.JobQueued,
		Stages:    freshStages(),
		CreatedAt: now,
		UpdatedAt: now,
	}
	r.store.CreateJob(job)
	go r.runSpec(job.ID, elements, intent, keywords, opts)
	return job
}

// applyRemixDesignDoc derives the confirmation summary from the canonical
// parent package for every remix profile. The IR remains authoritative for
// mechanics, controls, objective, and failure behavior; a child must never
// silently replace a parent's loop with a Bobo-only questionnaire template.
func applyRemixDesignDoc(doc *model.DesignDoc, parent *model.Game) {
	if doc == nil || parent == nil {
		return
	}
	doc.Title = capTitle("Remix: "+parent.Title, 80)
	if parent.GameIR == nil {
		return
	}
	if description := strings.TrimSpace(parent.GameIR.Game.Description); description != "" {
		doc.Plot = description
	}
	if exp := parent.GameIR.Experience; exp != nil {
		doc.Mechanics = fmt.Sprintf("Preserve the parent's %s gameplay loop and adapt only its presentation and story.", exp.Archetype)
		doc.Controls = []string{exp.Controls.Scheme}
		doc.WinCondition = exp.Objective.Label
		switch exp.Failure.Mode {
		case "gentle", "none":
			doc.LoseCondition = "No failure penalty; preserve the parent's gentle play rules."
		case "health":
			if exp.Failure.Health > 0 {
				doc.LoseCondition = fmt.Sprintf("The run ends when the player exhausts %d health.", exp.Failure.Health)
			}
		case "sudden-death":
			doc.LoseCondition = "A single failed collision ends the run."
		}
	} else if parent.Manifest != nil {
		// The canonical input bindings remain authoritative even when the
		// parent predates the additive experience block.
		doc.Controls = append([]string(nil), parent.Manifest.Controls...)
	}
}

// specRequest is what a job's options ask of SPEC.
func specRequest(elements []model.Element, intent string, keywords []string, opts StartOptions) creative.SpecRequest {
	req := creative.SpecRequest{Elements: elements, Intent: intent, Keywords: keywords, Genre: opts.Genre, Style: opts.Style,
		Play: opts.Template.Play, Title: opts.Template.Title, Feel: templates.Feel(opts.Template), Scene: opts.Template.Pack,
		Journey: templates.Journey(opts.Template), Voice: voiceFor(opts)}
	if req.Play != "" {
		req.Spare = templates.Spare(opts.Template)
	}
	return req
}

// voiceFor is the story a game's options ask for: the world's own, and with
// pictures what goes with who is in them and where they were taken.
func voiceFor(opts StartOptions) creative.Voice {
	if opts.Content == nil {
		return templates.Voice(opts.Template)
	}
	hero, place := shownIn(opts)
	return templates.Tell(opts.Template, hero, place)
}

// shownIn is what the hero of a kit is and where a picture of it was taken,
// as subjects: as the creator's client says, else as the captions do.
func shownIn(opts StartOptions) (hero, place string) {
	if opts.Content == nil {
		return "", ""
	}
	hero, place = opts.Template.HeroKind, opts.Template.PlaceKind
	for _, a := range opts.Content.Assets {
		s, ok := templates.SubjectIn(a.Caption)
		switch {
		case !ok:
		case a.Role == "hero" && hero == "" && s.Place == "":
			hero = s.ID
		case a.Role == "place" && place == "" && s.Place != "":
			place = s.ID
		}
	}
	return hero, place
}

// giveFace has a face drawn on a hero that is a photo of a thing. Both what
// the hero is called and what the client says it is have to be such a thing:
// nothing is ever drawn on somebody.
func giveFace(doc *model.DesignDoc, opts StartOptions) {
	if doc == nil || doc.Recipe == nil || opts.Content == nil {
		return
	}
	if kind, ok := templates.LookupSubject(opts.Template.HeroKind); ok && !kind.Faceless() {
		return
	}
	for i, e := range doc.Elements {
		if e.ID == doc.Recipe.Hero.Sprite && contentRefPattern.MatchString(e.SourceRef) {
			s, ok := templates.SubjectNamed(e.Label)
			doc.Elements[i].Face = ok && s.Faceless()
		}
	}
}

func (r *Runner) specifierFor(opts StartOptions) creative.Specifier {
	if opts.ReadyMade {
		return templates.Specifier{Pick: opts.Template}
	}
	return r.specifier
}

func (r *Runner) runSpec(jobID string, elements []model.Element, intent string, keywords []string, opts StartOptions) {
	job, ok := r.store.GetJob(jobID)
	if !ok {
		return
	}
	job.Status = model.JobRunning
	r.runStageUsage(job, model.StageSpec, func(record func(*model.LLMUsage)) error {
		if game, ok := r.store.GetGame(job.GameID); ok && game.ParentGameID != "" {
			parent, found := r.store.GetGame(game.ParentGameID)
			if !found || parent.Manifest == nil {
				return fmt.Errorf("remix parent %q is unavailable", game.ParentGameID)
			}
			if parent.Recipe != nil {
				// A parent that kept its recipe is remixed through it, so
				// the remix may change how the game plays; no model call.
				job.DesignDoc = remixRecipeDesign(parent, opts)
				if problems := DesignProblems(job.DesignDoc, job.GameID); len(problems) > 0 {
					return fmt.Errorf("remix changes do not make a playable game: %s", strings.Join(problems, "; "))
				}
				return nil
			}
			// Without a recipe a remix keeps its parent's canonical
			// gameplay; no model call.
			job.DesignDoc = creative.RemixDesignDoc(elements, keywords)
			applyRemixDesignDoc(job.DesignDoc, parent)
			return nil
		}
		req := specRequest(elements, intent, keywords, opts)
		specifier := r.specifierFor(opts)
		if opts.Content != nil {
			words := intent
			if opts.Template.Play != "" && strings.TrimSpace(opts.Content.Title) == words {
				// Only a name for a game whose parts they picked. "Apple Says
				// Treasures Only" puts nobody else in it.
				words = ""
			}
			els, gist, err := r.analyzeContent(job.GameID, opts.Content, words, record)
			if err != nil {
				return err
			}
			req.Elements, req.Gist = els, gist
		}
		doc, err := r.design(specifier, job.GameID, req, opts.ReadyMade, record)
		giveFace(doc, opts)
		job.DesignDoc = doc
		if game, ok := r.store.GetGame(job.GameID); ok && doc != nil {
			// What a kit's pictures hold and any ready-made art that filled
			// a role are only known now; a remix starts from these.
			game.Elements = doc.Elements
			game.UpdatedAt = time.Now()
			r.store.UpdateGame(game)
		}
		return err
	})
	if job.Status == model.JobFailed {
		// Keep the stage's actionable reason (e.g. the oracle's problems).
		r.finishFailed(job, job.Error)
		return
	}
	if game, ok := r.store.GetGame(job.GameID); ok {
		game.Status = model.GameGenerating
		game.UpdatedAt = time.Now()
		r.store.UpdateGame(game)
	}
	if opts.AutoConfirm {
		// Same transition Confirm makes, under the same lock, so a stray
		// Confirm can never start a second pipeline for this job.
		r.confirmMu.Lock()
		job.AutoConfirmed = true
		job.Status = model.JobRunning
		job.UpdatedAt = time.Now()
		r.store.UpdateJob(job)
		r.confirmMu.Unlock()
		r.runRemaining(job.ID)
		return
	}
	job.Status = model.JobAwaitingConfirm
	job.UpdatedAt = time.Now()
	r.store.UpdateJob(job)
}

// Confirm resumes the pipeline after the user approves (or edits) the
// design doc. Returns an error if the job isn't awaiting confirmation.
func (r *Runner) Confirm(gameID string, doc *model.DesignDoc) (*model.Job, error) {
	// Multiple network retries can hit Confirm before the async ART goroutine
	// has reached its first stage update. Check and transition under one
	// lock so only one request starts the pipeline and wins the design edits.
	// The store returns value clones; the persisted transition MUST happen
	// before scheduling the worker, not afterward.
	r.confirmMu.Lock()
	defer r.confirmMu.Unlock()

	job, ok := r.store.GetJobByGame(gameID)
	if !ok {
		return nil, fmt.Errorf("no job for game %s", gameID)
	}
	if job.Status != model.JobAwaitingConfirm {
		return nil, fmt.Errorf("job %s is %s, not awaiting confirmation", job.ID, job.Status)
	}
	if doc != nil && (doc.Title != "" || doc.Recipe != nil) {
		if doc.Recipe == nil && job.DesignDoc != nil && job.DesignDoc.Recipe != nil {
			// The display fields of a recipe design always restate its
			// recipe, so an edit that carries no recipe changes nothing;
			// keep the design that passed the oracle.
		} else {
			// A recipe is authoritative: restate its display fields so the
			// creator's edits to the recipe show in the confirmed design.
			if job.DesignDoc != nil {
				// The gist is the server's reading of the creator's
				// content, never part of an edit.
				doc.Gist = job.DesignDoc.Gist
				keepReadyMadeArt(doc, job.DesignDoc)
			}
			creative.Describe(doc)
			job.DesignDoc = doc
		}
	}
	job.Status = model.JobRunning
	job.UpdatedAt = time.Now()
	r.store.UpdateJob(job)
	go r.runRemaining(job.ID)
	return job, nil
}

func (r *Runner) runRemaining(jobID string) {
	job, ok := r.store.GetJob(jobID)
	if !ok {
		return
	}
	doc := job.DesignDoc
	var parent *model.Game // set for a remix
	if child, ok := r.store.GetGame(job.GameID); ok && child.ParentGameID != "" {
		p, found := r.store.GetGame(child.ParentGameID)
		if !found || p.Manifest == nil || p.GameIR == nil {
			r.runStage(job, model.StageArt, func() error {
				return fmt.Errorf("remix parent %q has no published canonical Game IR", child.ParentGameID)
			})
			r.stopOnStageFailure(job)
			return
		}
		parent = p
	}
	// Every new game is compiled from a game recipe, and so is a remix of
	// a parent that kept its recipe; only a remix of an older parent
	// copies its parent's IR. Designs are re-checked after confirmation: a
	// creator's edits must not reach CODEGEN as an uncompilable design.
	recipeRemix := isRecipeRemix(parent, doc)
	compiled := parent == nil || recipeRemix
	var problems []string
	if compiled {
		problems = DesignProblems(doc, job.GameID)
	}
	if len(problems) > 0 {
		r.runStage(job, model.StageArt, func() error {
			return fmt.Errorf("confirmed design is invalid: %s", strings.Join(problems, "; "))
		})
		r.stopOnStageFailure(job)
		return
	}
	// cut records sprites cut out of the creator's own drawing.
	cut := map[string]bool{}

	// ART: the creator's drawing first, procedural art as the fallback. A
	// remix copies every asset its parent's IR declares, so the child
	// package cannot reference a file that was not copied.
	r.runStage(job, model.StageArt, func() error {
		files := artFiles{}
		if recipeRemix || parent == nil {
			if recipeRemix {
				r.renderRemixArt(job.GameID, parent, doc, cut, files)
			} else {
				r.renderPlannedArt(job.GameID, doc, cut, files)
			}
			files.putSounds(doc, job.GameID)
			r.store.PutArtifacts(job.GameID, files)
			return nil
		}
		for _, asset := range parent.GameIR.Assets {
			if asset.URI == "" {
				continue
			}
			data, contentType, exists := r.store.GetArtifact(parent.ID, asset.URI)
			if !exists {
				return fmt.Errorf("remix parent asset %q (%s) is missing", asset.ID, asset.URI)
			}
			files.put(asset.URI, data, contentType)
		}
		r.store.PutArtifacts(job.GameID, files)
		return nil
	})
	if r.stopOnStageFailure(job) {
		return
	}

	// CODEGEN: produce the canonical declarative Game IR. Game IR is the only
	// generated gameplay artifact; GameShim JavaScript was removed.
	var canonicalIR *gameir.Document
	r.runStage(job, model.StageCodegen, func() error {
		if !compiled {
			child, _ := r.store.GetGame(job.GameID)
			var err error
			canonicalIR, err = buildRemixIR(doc, child, parent)
			if err != nil {
				return err
			}
		} else {
			res, err := compileDesign(doc, job.GameID, cut)
			if err != nil {
				return err
			}
			canonicalIR = res.IR
			if recipeRemix {
				markRemixLineage(canonicalIR, parent)
			}
		}
		r.keepRules(job.GameID, canonicalIR, compiled)
		// The package names every capability the game uses, derived
		// from its content, so a host lacking one refuses it up front.
		gameir.DeclareRequiredCapabilities(canonicalIR)
		data, err := json.MarshalIndent(canonicalIR, "", "  ")
		if err != nil {
			return fmt.Errorf("encode Game IR: %w", err)
		}
		r.store.PutArtifact(job.GameID, "game-ir.json", data, "application/json")
		return nil
	})
	if r.stopOnStageFailure(job) {
		return
	}

	// VALIDATE: semantic Game IR validation is authoritative.
	r.runStage(job, model.StageValidate, func() error {
		if err := gameir.Validate(canonicalIR); err != nil {
			return fmt.Errorf("invalid generated Game IR: %w", err)
		}
		if missing := gameir.UndeclaredCapabilities(canonicalIR); len(missing) > 0 {
			return fmt.Errorf("generated Game IR uses undeclared capabilities: %s", strings.Join(missing, ", "))
		}
		// Recipe games must also pass every static experience check
		// (slots, balance, failure model, ramp, milestones).
		if compiled {
			if problems := validator.ExperienceProblems(canonicalIR); len(problems) > 0 {
				return fmt.Errorf("generated game failed experience checks: %s", strings.Join(problems, "; "))
			}
		}
		// Static IR validation does not verify persisted artifact bytes.
		// Fail the job before PUBLISH if a referenced hero, sound or other
		// asset is absent/corrupt; a syntactically valid missing-hero game
		// must never enter a playable feed.
		if err := validateGeneratedAssets(r.store, job.GameID, canonicalIR); err != nil {
			return fmt.Errorf("generated asset integrity: %w", err)
		}
		if game, ok := r.store.GetGame(job.GameID); ok && game.PlayableExpression != nil {
			if err := expression.ValidateAgainstGameIR(game.PlayableExpression, canonicalIR); err != nil {
				return fmt.Errorf("playable expression does not match generated Game IR: %w", err)
			}
		}
		// A required browser gate must execute on the canonical IR BEFORE any
		// manifest/ready state exists. Inconclusive or missing evidence fails
		// VALIDATE and stopOnStageFailure keeps PUBLISH strictly pending.
		r.browserGateMu.RLock()
		gate, required := r.browserGate, r.browserGateRequired
		r.browserGateMu.RUnlock()
		if required && gate == nil {
			return fmt.Errorf("browser playtest gate required but no adapter configured")
		}
		if gate != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			if err := runBrowserGate(ctx, gate, job.GameID, canonicalIR); err != nil {
				return fmt.Errorf("browser playtest gate: %w", err)
			}
		}
		// No quality number is recorded here: the validate stage used
		// to stamp a hard-coded 0.85 "stub vision-judge score", a
		// fabricated measurement (architecture review 2026-10-23).
		// Quality comes from the playtest scorecard or stays absent.
		return nil
	})
	if r.stopOnStageFailure(job) {
		return
	}

	// PUBLISH: assemble the versioned bundle manifest.
	r.runStage(job, model.StagePublish, func() error {
		game, ok := r.store.GetGame(job.GameID)
		if !ok {
			return fmt.Errorf("game %s not found", job.GameID)
		}
		m := &model.BundleManifest{
			GameID:   game.ID,
			Title:    doc.Title,
			Version:  1,
			Shim:     "gameir/v1.2",
			Entry:    "game-ir.json",
			Controls: doc.Controls,
		}
		if !compiled {
			m.Assets = parent.Manifest.Assets
			m.Controls = append([]string(nil), parent.Manifest.Controls...)
		} else {
			// Manifest order follows the art plan: hero, goodies, hazards,
			// scenery.
			library := readyMadeArt(doc)
			for _, ref := range planArt(doc, job.GameID) {
				source := "generated"
				switch {
				case library[ref.AssetID] || library[ref.Of] || ref.Procedure == "stock":
					source = "library"
				case cut[ref.AssetID]:
					source = "user_drawing"
				case ref.Procedure == "backdrop" || ref.Procedure == "bonus":
					source = "procedural"
				}
				m.Assets.Sprites = append(m.Assets.Sprites, model.SpriteAsset{ID: ref.AssetID, Src: ref.URI, Source: source, Label: ref.Alt})
			}
			m.Assets.Music = model.MusicAsset{Src: "audio/theme.wav", Mood: doc.MusicMood, Source: "library"}
		}
		m.Visibility = game.Visibility
		m.SharedGroupIDs = game.GroupIDs
		game.Manifest = m
		game.GameIR = canonicalIR
		if compiled {
			// Keep the recipe so a remix of this game can change how it
			// plays.
			game.Recipe = doc.Recipe.Clone()
		}
		game.Title = doc.Title
		game.Status = model.GameReady
		game.UpdatedAt = time.Now()
		r.store.UpdateGame(game)
		return nil
	})

	if r.stopOnStageFailure(job) {
		return
	}
	if r.onReady != nil {
		r.onReady(job.GameID)
	}
	job.Status = model.JobDone
	job.UpdatedAt = time.Now()
	r.store.UpdateJob(job)
}

// stopOnStageFailure keeps all later stages strictly unreachable after a
// failure. In particular PUBLISH must never temporarily expose a ready game
// (even privately) after missing assets, invalid IR, or failed validation.
// Leaving later stages queued also makes the first actionable failure clear
// to the creator instead of overwriting it with downstream symptoms.
func (r *Runner) stopOnStageFailure(job *model.Job) bool {
	if job.Status != model.JobFailed {
		return false
	}
	r.finishFailed(job, job.Error)
	return true
}

func (r *Runner) finishFailed(job *model.Job, errMsg string) {
	// Mark the game failed before the job: anyone who sees the job as
	// failed must also see the game as failed, never still "generating".
	if game, ok := r.store.GetGame(job.GameID); ok {
		game.Status = model.GameFailed
		game.UpdatedAt = time.Now()
		r.store.UpdateGame(game)
	}
	job.Status = model.JobFailed
	job.Error = errMsg
	job.UpdatedAt = time.Now()
	r.store.UpdateJob(job)
}

func (r *Runner) runStage(job *model.Job, name model.StageName, fn func() error) {
	r.runStageUsage(job, name, func(func(*model.LLMUsage)) error { return fn() })
}

// runStageUsage runs one stage; fn reports each model call through record
// so the stage carries real provider, token and cost totals.
func (r *Runner) runStageUsage(job *model.Job, name model.StageName, fn func(record func(*model.LLMUsage)) error) {
	i := stageIdx(job, name)
	if i < 0 {
		return
	}
	st := &job.Stages[i]
	now := time.Now()
	st.Status = model.StageRunning
	st.StartedAt = &now
	st.Provider = "stub"
	job.UpdatedAt = now
	r.store.UpdateJob(job)

	st.TokensIn, st.TokensOut, st.CostUSD = 0, 0, 0
	record := func(u *model.LLMUsage) {
		if u == nil {
			return
		}
		switch {
		case u.Provider == "" || u.Provider == "stub":
		case u.Model == "" && st.TokensIn+st.TokensOut > 0: // a model already named the stage
		case u.Model == "":
			st.Provider = u.Provider
		default:
			st.Provider = u.Provider + ":" + u.Model
		}
		st.TokensIn += u.TokensIn
		st.TokensOut += u.TokensOut
		st.CostUSD += u.CostUSD
	}
	start := time.Now()
	err := fn(record)

	end := time.Now()
	st.EndedAt = &end
	st.LatencyMs = end.Sub(start).Milliseconds()
	if err != nil {
		st.Status = model.StageFailed
		st.Error = err.Error()
		// Mark the game failed before the job is saved as failed, as
		// finishFailed does: a client (or test) that sees the failed job
		// must never still see the game generating.
		if game, ok := r.store.GetGame(job.GameID); ok && game.Status == model.GameGenerating {
			game.Status = model.GameFailed
			game.UpdatedAt = end
			r.store.UpdateGame(game)
		}
		job.Status = model.JobFailed
		job.Error = fmt.Sprintf("stage %s: %s", name, err)
	} else {
		st.Status = model.StageDone
	}
	job.UpdatedAt = end
	r.store.UpdateJob(job)
}

// validateGeneratedAssets checks persisted bytes before a game can be
// published. Canonical IR may validate even when a referenced file was
// never written (or was replaced with different bytes after its hash was
// declared); static schema checks alone cannot catch this.
func validateGeneratedAssets(st store.Store, gameID string, ir *gameir.Document) error {
	if ir == nil {
		return fmt.Errorf("missing canonical Game IR")
	}
	for _, asset := range ir.Assets {
		if strings.TrimSpace(asset.URI) == "" {
			return fmt.Errorf("asset %q has no URI", asset.ID)
		}
		data, mimeType, ok := st.GetArtifact(gameID, asset.URI)
		if !ok || len(data) == 0 {
			return fmt.Errorf("asset %q (%s) has no stored bytes", asset.ID, asset.URI)
		}
		if asset.MIMEType != "" && mimeType != asset.MIMEType {
			return fmt.Errorf("asset %q (%s) has MIME %q, expected %q", asset.ID, asset.URI, mimeType, asset.MIMEType)
		}
		if asset.SHA256 != "" {
			sum := sha256.Sum256(data)
			if !strings.EqualFold(asset.SHA256, hex.EncodeToString(sum[:])) {
				return fmt.Errorf("asset %q (%s) SHA-256 mismatch", asset.ID, asset.URI)
			}
		}
	}
	return nil
}

// buildGenericRemixIR applies a metadata delta to a canonical parent IR.
// Gameplay scenes, entities, assets, bindings, experience, and rules are
// copied intact so a remix does not silently replace its parent's game loop.
// buildRemixIR always copies the parent's canonical gameplay contract.
// A legacy manifest without Game IR is unsupported rather than silently
// compiling a profile-specific substitute that changes the parent's loop.
func buildRemixIR(doc *model.DesignDoc, child, parent *model.Game) (*gameir.Document, error) {
	return buildGenericRemixIR(doc, child, parent)
}

func buildGenericRemixIR(doc *model.DesignDoc, child, parent *model.Game) (*gameir.Document, error) {
	if parent == nil || parent.GameIR == nil || parent.Manifest == nil {
		return nil, fmt.Errorf("remix parent must have a published canonical Game IR")
	}
	encoded, err := json.Marshal(parent.GameIR)
	if err != nil {
		return nil, fmt.Errorf("encode remix parent Game IR: %w", err)
	}
	var remix gameir.Document
	if err := json.Unmarshal(encoded, &remix); err != nil {
		return nil, fmt.Errorf("copy remix parent Game IR: %w", err)
	}
	remix.Game.ID = child.ID
	if doc != nil && strings.TrimSpace(doc.Title) != "" {
		remix.Game.Title = strings.TrimSpace(doc.Title)
	}
	if doc != nil && strings.TrimSpace(doc.Plot) != "" {
		remix.Game.Description = strings.TrimSpace(doc.Plot)
	}
	markRemixLineage(&remix, parent)
	return &remix, nil
}

// markRemixLineage records a remix's immediate parent and version in its
// Game IR and tags it once as a remix.
func markRemixLineage(remix *gameir.Document, parent *model.Game) {
	remix.Metadata.ParentGameID = parent.ID
	remix.Metadata.ParentVersion = parent.Manifest.Version
	for _, tag := range remix.Metadata.Tags {
		if tag == "remix" {
			return
		}
	}
	remix.Metadata.Tags = append(remix.Metadata.Tags, "remix")
}
