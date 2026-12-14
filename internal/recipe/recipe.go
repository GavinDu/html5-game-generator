// Package recipe is the small authoring format a generator (a model or a
// person) writes, and a deterministic compiler that lowers it to Game IR
// 1.2.
//
// Game IR is the runtime contract: it names Rapier bodies, collision
// groups, per-instance rules and shell pacing, because the PixiJS runtime,
// the Go semantic reducer and replay verification all need that much
// detail. None of that detail is a creative decision. A recipe states only
// the creative decisions (who the hero is, what falls, what hurts, how many
// to catch, how fast) and the compiler derives the rest, so a recipe that
// passes Check always compiles to IR that passes gameir.Validate and the
// experience checks. The model never has to keep two copies of one fact in
// agreement (an objective target and its winning rule, a failure mode and
// its end_game value, a progress variable and its increments).
//
// Recipe v1 covers the falling-object family the shipped games and the
// mechanic kits already use:
//
//	goodies only        -> catch   (archetype catcher, no-fail)
//	goodies and hazards -> dodge   (archetype dodger, lives)
//	hazards only        -> survive (archetype dodger, lives, win by time)
//
// New mechanics are added as an optional field with a default, never by
// asking the model for more IR.
package recipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"

	"doodlequest/internal/gameir"
)

// Version is the recipe format version a document must declare.
const Version = "1"

// Recipe is everything a generator writes. Only title and hero are
// required; every other field has a default.
type Recipe struct {
	Recipe   string  `json:"recipe"`
	Title    string  `json:"title"`
	Pitch    string  `json:"pitch,omitempty"`
	Hero     Actor   `json:"hero"`
	Goodies  []Actor `json:"goodies,omitempty"`
	Hazards  []Actor `json:"hazards,omitempty"`
	Goal     int     `json:"goal,omitempty"`
	Lives    int     `json:"lives,omitempty"`
	Pace     string  `json:"pace,omitempty"`
	Controls string  `json:"controls,omitempty"`
	Sky      string  `json:"sky,omitempty"`
	Hint     string  `json:"hint,omitempty"`
	WinText  string  `json:"winText,omitempty"`
	LoseText string  `json:"loseText,omitempty"`
}

// Actor is one character or object. Sprite names an image the art stage
// provides (an element cut out of the creator's drawing); an empty Sprite
// asks the art stage for procedural art named Name.
type Actor struct {
	Name   string `json:"name"`
	Sprite string `json:"sprite,omitempty"`
	Points int    `json:"points,omitempty"`
}

// Accepted enumerations. Keep these in step with Schema.
var (
	Paces    = []string{"calm", "normal", "fast"}
	Controls = []string{"drag", "tap"}
)

// Limits. Values outside the numeric ranges are clamped, not rejected,
// so a slightly-off generation still produces a playable game.
const (
	MaxGoodies   = 3
	MaxHazards   = 2
	MinCatchGoal = 5
	MaxCatchGoal = 30
	MinSurvive   = 15
	MaxSurvive   = 90
	MinLives     = 1
	MaxLives     = 5
	MaxPoints    = 5
	MaxScenery   = 2
	maxTitle     = 60
	maxPitch     = 200
	maxName      = 40
	maxLine      = 80
)

// Mechanic is derived from what the recipe contains; it is never written.
func (r *Recipe) Mechanic() string {
	switch {
	case len(r.Goodies) > 0 && len(r.Hazards) > 0:
		return "dodge"
	case len(r.Hazards) > 0:
		return "survive"
	default:
		return "catch"
	}
}

// Decode strictly decodes one recipe: unknown fields and trailing values
// are errors, so a misspelled field is reported instead of ignored.
func Decode(data []byte) (*Recipe, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var r Recipe
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("decode recipe: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("decode recipe: trailing JSON value")
	}
	return &r, nil
}

// Check returns every problem that stops the recipe from compiling, all
// at once, worded so they can be fed straight back to the generator.
// An empty result means Compile will succeed.
func (r *Recipe) Check() []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if r.Recipe != Version {
		add("recipe must be %q", Version)
	}
	if strings.TrimSpace(r.Title) == "" {
		add("title is required")
	}
	checkActor := func(path string, a Actor, points bool) {
		if strings.TrimSpace(a.Name) == "" {
			add("%s.name is required", path)
		}
		if a.Sprite != "" && !validID(a.Sprite) {
			add("%s.sprite %q may use only letters, digits, - and _", path, a.Sprite)
		}
		if !points && a.Points != 0 {
			add("%s.points is only for goodies", path)
		}
	}
	checkActor("hero", r.Hero, false)
	if len(r.Goodies) == 0 && len(r.Hazards) == 0 {
		add("add at least one goodie (to catch) or one hazard (to dodge)")
	}
	if len(r.Goodies) > MaxGoodies {
		add("at most %d goodies", MaxGoodies)
	}
	if len(r.Hazards) > MaxHazards {
		add("at most %d hazards", MaxHazards)
	}
	for i, g := range r.Goodies {
		checkActor(fmt.Sprintf("goodies[%d]", i), g, true)
	}
	for i, h := range r.Hazards {
		checkActor(fmt.Sprintf("hazards[%d]", i), h, false)
	}
	if r.Pace != "" && !contains(Paces, r.Pace) {
		add("pace must be one of %s", strings.Join(Paces, ", "))
	}
	if r.Controls != "" && !contains(Controls, r.Controls) {
		add("controls must be one of %s", strings.Join(Controls, ", "))
	}
	if r.Sky != "" && !validColor(r.Sky) {
		add("sky must be a hex color like #1e3a8a")
	}
	return out
}

// Options carries what the pipeline knows and the recipe does not.
type Options struct {
	GameID string
	// Drawn lists sprite asset IDs whose bytes were cut out of the
	// creator's drawing; their assets are recorded as user_drawing.
	Drawn map[string]bool
	// Scenery is up to MaxScenery other drawn elements shown as still
	// decorations along the bottom of the screen, so a creator sees every
	// character they drew even when the recipe gives it no role. It is
	// chosen by the pipeline, not written by the generator; each Sprite
	// must be set. Scenery whose sprite already plays a role is skipped.
	Scenery []Actor
}

// Sprite is one image the art stage must provide at sprites/<AssetID>.png.
type Sprite struct {
	AssetID string `json:"assetId"`
	Name    string `json:"name"`
	// Role is hero, goodie, hazard or scenery: the role that first
	// registered this sprite. The art stage uses it to pick procedural art.
	Role string `json:"role"`
	// FromDrawing is true when the recipe named a sprite (an element of the
	// creator's drawing) rather than asking for procedural art.
	FromDrawing bool `json:"fromDrawing"`
}

// Result is the compiled game: canonical IR plus the art it references.
type Result struct {
	IR      *gameir.Document
	Sprites []Sprite
}

// World and tuning constants. They reproduce the physics pattern of the
// shipped inventory games and the Real Generation mechanic kits: a
// kinematic hero and recycling dynamic sensor bodies with zero gravity.
// Rapier reports no contacts between two kinematic bodies, which is why
// falling objects are dynamic sensors rather than behavior-driven sprites.
const (
	worldW      = 390.0
	worldH      = 844.0
	goodiePool  = 4
	hazardPool  = 3
	catchRate   = 0.5
	groupHero   = 0
	groupGoodie = 1
	groupHazard = 3
	heroSize    = 80.0
	goodieSize  = 44.0
	hazardSize  = 56.0
	heroY       = 720.0
	respawnY    = -40.0
	scenerySize = 52.0
	sceneryY    = 808.0
	progressVar = "caught"
	themeAsset  = "theme"
)

var paceSpeeds = map[string][2]float64{ // goodie, hazard px/s
	"calm":   {120, 140},
	"normal": {150, 175},
	"fast":   {185, 215},
}

// Compile lowers a recipe to Game IR 1.2. It is deterministic: the same
// recipe and options always produce byte-identical IR.
func Compile(r *Recipe, opts Options) (*Result, error) {
	if problems := r.Check(); len(problems) > 0 {
		return nil, fmt.Errorf("recipe: %s", strings.Join(problems, "; "))
	}
	if !validID(opts.GameID) {
		return nil, fmt.Errorf("recipe: game id %q is invalid", opts.GameID)
	}
	if len(opts.Scenery) > MaxScenery {
		return nil, fmt.Errorf("recipe: at most %d scenery sprites", MaxScenery)
	}
	for i, s := range opts.Scenery {
		if !validID(s.Sprite) || strings.TrimSpace(s.Name) == "" {
			return nil, fmt.Errorf("recipe: scenery[%d] needs a valid sprite and a name", i)
		}
	}
	n := normalize(r)
	c := &compiler{n: n, opts: opts, assets: map[string]bool{}}
	return c.compile(), nil
}

// normalized is a recipe with every default applied and every number
// clamped into range.
type normalized struct {
	Recipe
	mechanic string
	speeds   [2]float64
}

func normalize(in *Recipe) normalized {
	r := *in
	r.Title = clip(strings.TrimSpace(r.Title), maxTitle)
	r.Pitch = clip(strings.TrimSpace(r.Pitch), maxPitch)
	r.Hero = cleanActor(r.Hero, false)
	r.Goodies = append([]Actor(nil), r.Goodies...)
	for i := range r.Goodies {
		r.Goodies[i] = cleanActor(r.Goodies[i], true)
	}
	r.Hazards = append([]Actor(nil), r.Hazards...)
	for i := range r.Hazards {
		r.Hazards[i] = cleanActor(r.Hazards[i], false)
	}
	n := normalized{Recipe: r, mechanic: r.Mechanic()}
	if n.Pace == "" {
		n.Pace = "normal"
	}
	if n.Controls == "" {
		n.Controls = "drag"
	}
	n.speeds = paceSpeeds[n.Pace]
	switch n.mechanic {
	case "survive":
		if n.Goal == 0 {
			n.Goal = 45
		}
		n.Goal = clampInt(n.Goal, MinSurvive, MaxSurvive)
	default:
		if n.Goal == 0 {
			n.Goal = 10
		}
		n.Goal = clampInt(n.Goal, MinCatchGoal, MaxCatchGoal)
	}
	if len(n.Hazards) > 0 {
		if n.Lives == 0 {
			n.Lives = 3
		}
		n.Lives = clampInt(n.Lives, MinLives, MaxLives)
	} else {
		n.Lives = 0
	}
	n.Hint = clip(strings.TrimSpace(n.Hint), maxLine)
	n.WinText = clip(strings.TrimSpace(n.WinText), maxLine)
	n.LoseText = clip(strings.TrimSpace(n.LoseText), maxLine)
	if n.WinText == "" {
		n.WinText = "You did it!"
	}
	if n.LoseText == "" {
		n.LoseText = "Try again!"
	}
	return n
}

func cleanActor(a Actor, goodie bool) Actor {
	a.Name = clip(strings.TrimSpace(a.Name), maxName)
	if goodie {
		if a.Points == 0 {
			a.Points = 1
		}
		a.Points = clampInt(a.Points, 1, MaxPoints)
	}
	return a
}

type compiler struct {
	n        normalized
	opts     Options
	assets   map[string]bool
	assetIDs []gameir.Asset
	sprites  []Sprite
	entities []gameir.Entity
	rules    []gameir.Rule
}

// sprite registers an actor's art once and returns its asset ID.
func (c *compiler) sprite(a Actor, fallback, role string) string {
	id := a.Sprite
	if id == "" {
		id = fallback
	}
	if c.assets[id] {
		return id
	}
	c.assets[id] = true
	source := "generated"
	if c.opts.Drawn[id] {
		source = "user_drawing"
	}
	c.assetIDs = append(c.assetIDs, gameir.Asset{
		ID: id, Kind: "image", URI: "sprites/" + id + ".png", MIMEType: "image/png", Source: source, AltText: a.Name,
	})
	c.sprites = append(c.sprites, Sprite{AssetID: id, Name: a.Name, Role: role, FromDrawing: a.Sprite != ""})
	return id
}

func sensorBody(speed float64, member int) *gameir.Physics {
	return &gameir.Physics{
		Body: "dynamic", Shape: "ball", Sensor: true, GravityScale: f64(0),
		InitialVelocity: []float64{0, speed}, CanSleep: boolp(false), ActiveEvents: boolp(true),
		CollisionGroups: &gameir.CollisionGroups{Memberships: []int{member}, Filter: []int{groupHero}},
	}
}

// laneX spreads a pool of n falling objects across the play width.
func laneX(i, n int, size float64) float64 {
	margin := size/2 + 16
	if n <= 1 {
		return worldW / 2
	}
	return math.Round(margin + float64(i)*(worldW-2*margin)/float64(n-1))
}

func (c *compiler) compile() *Result {
	n := c.n
	hero := c.sprite(n.Hero, "hero-art", "hero")
	heroFilter := []int{}
	if len(n.Goodies) > 0 {
		heroFilter = append(heroFilter, groupGoodie)
	}
	if len(n.Hazards) > 0 {
		heroFilter = append(heroFilter, groupHazard)
	}
	c.entities = append(c.entities, gameir.Entity{
		ID: "hero", Kind: "player", AssetID: hero, Position: []float64{worldW / 2, heroY}, Size: []float64{heroSize, heroSize},
		Components: []string{"movement", "collider", "score", "physics_body"},
		Physics: &gameir.Physics{
			Body: "kinematic_position", Shape: "ball", ActiveEvents: boolp(true),
			CollisionGroups: &gameir.CollisionGroups{Memberships: []int{groupHero}, Filter: heroFilter},
		},
	})
	c.rules = append(c.rules, gameir.Rule{
		ID: "start-theme", When: gameir.Condition{Event: "game_start"},
		Actions: []gameir.Action{{Type: "play_sound", AssetID: themeAsset}},
	})

	goodieArt := make([]string, len(n.Goodies))
	for k, g := range n.Goodies {
		goodieArt[k] = c.sprite(g, fmt.Sprintf("goodie%d-art", k+1), "goodie")
	}
	// A fixed pool staggered up the screen: the first goodie reaches the
	// hero within a few seconds and density never grows.
	if len(n.Goodies) > 0 {
		v := n.speeds[0]
		for i := 0; i < goodiePool; i++ {
			k := i % len(n.Goodies)
			id := fmt.Sprintf("goodie-%d", i+1)
			x := laneX(i, goodiePool, goodieSize)
			c.entities = append(c.entities, gameir.Entity{
				ID: id, Kind: "pickup", AssetID: goodieArt[k], Position: []float64{x, 260 - float64(i)*190},
				Size: []float64{goodieSize, goodieSize}, Components: []string{"collider", "collectible", "physics_body"},
				Physics: sensorBody(v, groupGoodie), Properties: map[string]any{"recycle": true},
			})
			actions := []gameir.Action{
				{Type: "add_score", Target: "hero", Value: n.Goodies[k].Points},
			}
			if n.mechanic != "survive" {
				actions = append(actions, gameir.Action{Type: "add_variable", Variable: progressVar, Value: 1})
			}
			actions = append(actions,
				gameir.Action{Type: "teleport_entity", Target: id, Value: []any{x, respawnY}},
				gameir.Action{Type: "set_velocity", Target: id, Value: []any{0, v}},
			)
			c.rules = append(c.rules, gameir.Rule{
				ID: "catch-" + id, When: gameir.Condition{Event: "collected", Source: "hero", Target: id}, Actions: actions,
			})
		}
	}

	if len(n.Hazards) > 0 {
		v := n.speeds[1]
		hazardArt := make([]string, len(n.Hazards))
		for k, h := range n.Hazards {
			hazardArt[k] = c.sprite(h, fmt.Sprintf("hazard%d-art", k+1), "hazard")
		}
		starts := [][2]float64{{300, -120}, {90, -420}, {200, -700}}
		for i := 0; i < hazardPool; i++ {
			k := i % len(n.Hazards)
			id := fmt.Sprintf("hazard-%d", i+1)
			pos := starts[i]
			c.entities = append(c.entities, gameir.Entity{
				ID: id, Kind: "obstacle", AssetID: hazardArt[k], Position: []float64{pos[0], pos[1]},
				Size: []float64{hazardSize, hazardSize}, Components: []string{"collider", "physics_body"},
				Physics: sensorBody(v, groupHazard), Properties: map[string]any{"recycle": true},
			})
			c.rules = append(c.rules, gameir.Rule{
				ID: "hit-" + id, When: gameir.Condition{Event: "collision", Source: "hero", Target: id},
				Actions: []gameir.Action{
					{Type: "change_health", Value: -1},
					{Type: "teleport_entity", Target: id, Value: []any{pos[0], -80}},
					{Type: "set_velocity", Target: id, Value: []any{0, v}},
				},
			})
		}
	}

	// Scenery: still decorations, no physics and no rules, so they can
	// never change play or balance.
	for i, s := range c.opts.Scenery {
		if c.assets[s.Sprite] {
			continue
		}
		art := c.sprite(cleanActor(s, false), s.Sprite, "scenery")
		c.entities = append(c.entities, gameir.Entity{
			ID: fmt.Sprintf("scenery-%d", i+1), Kind: "decoration", AssetID: art,
			Position: []float64{float64(40 + i*310), sceneryY}, Size: []float64{scenerySize, scenerySize},
		})
	}

	exp := c.experience(hero, goodieArt)
	c.assetIDs = append(c.assetIDs, gameir.Asset{
		ID: themeAsset, Kind: "audio", URI: "audio/theme.wav", MIMEType: "audio/wav", Source: "generated", AltText: "background music",
	})
	scene := gameir.Scene{ID: "main", WorldSize: []float64{worldW, worldH}, Entities: c.entities}
	if n.Sky != "" {
		scene.BackgroundColor = strings.ToLower(n.Sky)
	}
	doc := &gameir.Document{
		IRVersion:    gameir.Version12,
		Capabilities: []string{"shell.v1", "audio", "physics.bodies", "physics.colliders"},
		Game: gameir.Game{
			ID: c.opts.GameID, Title: n.Title, Description: n.Pitch, EntryScene: "main",
			Orientation: "portrait", SessionTargetSeconds: exp.Pacing.TargetSessionSec, Audience: "family",
		},
		Assets:        c.assetIDs,
		Scenes:        []gameir.Scene{scene},
		InputBindings: []gameir.InputBinding{{Action: "move", Input: "drag"}, {Action: "move", Input: "tap"}},
		Rules:         c.rules,
		Experience:    exp,
		Metadata:      gameir.Metadata{Tags: []string{"generated", "recipe:v" + Version, "mechanic:" + n.mechanic}},
	}
	return &Result{IR: doc, Sprites: c.sprites}
}

// session is the length the platform balance model predicts for a catch
// goal: a pool of goodies each crosses the world in worldH/v seconds and
// half of them are caught. Declaring exactly this keeps the experience
// balance check at ratio ~1 by construction.
func catchSession(goal int, v float64) int {
	fall := worldH / v
	expected := float64(goal) * fall / (catchRate * goodiePool)
	return clampInt(int(math.Round(expected)), 10, 1200)
}

func (c *compiler) experience(hero string, goodieArt []string) *gameir.Experience {
	n := c.n
	scheme := "drag_x"
	verb := "Drag"
	if n.Controls == "tap" {
		scheme, verb = "tap", "Tap"
	}
	exp := &gameir.Experience{
		Controls:    gameir.ExpControls{Scheme: scheme},
		Start:       gameir.ExpStart{Mode: "tap_to_start"},
		Milestones:  []float64{0.25, 0.5, 0.75, 1},
		Result:      gameir.ExpResult{Win: gameir.ExpResultSide{Title: n.WinText}},
		Leaderboard: gameir.ExpLeaderboard{Metric: "score", Order: "desc"},
		Feedback:    gameir.ExpFeedback{Juice: "standard"},
		Pacing: gameir.ExpPacing{
			FirstRewardWithinSec: 5, ExpectedCatchRate: catchRate,
			Ramp: []gameir.ExpRampStep{{At: 0, SpeedMul: 1}, {At: 0.6, SpeedMul: 1.15}, {At: 0.85, SpeedMul: 1.3}},
		},
	}
	visual := hero
	if len(goodieArt) > 0 {
		visual = goodieArt[0]
	}
	exp.MilestoneVisuals = map[string]string{"0.25": visual, "0.5": visual, "0.75": visual, "1": hero}

	switch n.mechanic {
	case "survive":
		exp.Archetype = "dodger"
		exp.Objective = gameir.ExpObjective{Kind: "survive", Target: n.Goal, Label: clip(fmt.Sprintf("Survive %d seconds", n.Goal), maxTitle)}
		exp.HUD = gameir.ExpHUD{Left: "timer", Right: "health"}
		exp.Pacing.TargetSessionSec = n.Goal
		exp.Pacing.FirstRewardWithinSec = 0
		exp.Pacing.ExpectedCatchRate = 0
		goal := float64(n.Goal)
		c.rules = append(c.rules, gameir.Rule{
			ID: "win", When: gameir.Condition{Event: "timer_elapsed", Value: &goal},
			Actions: []gameir.Action{{Type: "show_text", Value: n.WinText}, {Type: "end_game", Value: true}},
		})
	default:
		names := plural(n.Goodies[0].Name)
		if len(n.Goodies) > 1 {
			names = "treats"
		}
		exp.Objective = gameir.ExpObjective{
			Kind: "collect", Target: n.Goal, ProgressVariable: progressVar,
			Label: clip(fmt.Sprintf("Catch %d %s", n.Goal, names), maxTitle),
		}
		exp.Pacing.TargetSessionSec = catchSession(n.Goal, n.speeds[0])
		c.rules = append(c.rules, gameir.Rule{
			ID: "win", When: gameir.Condition{Event: "variable_changed"},
			Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "gte", Value: n.Goal}},
			Actions:    []gameir.Action{{Type: "show_text", Value: n.WinText}, {Type: "end_game", Value: true}},
		})
		if n.mechanic == "catch" {
			exp.Archetype = "catcher"
			exp.HUD = gameir.ExpHUD{Left: "objective_progress", Right: "score"}
		} else {
			exp.Archetype = "dodger"
			exp.HUD = gameir.ExpHUD{Left: "objective_progress", Right: "health"}
		}
	}

	if n.Lives > 0 {
		exp.Failure = gameir.ExpFailure{Mode: "health", Health: n.Lives, InvulnerableMs: 1200}
		exp.Result.Lose = gameir.ExpResultSide{Title: n.LoseText}
	} else {
		exp.Failure = gameir.ExpFailure{Mode: "gentle"}
	}

	hint := n.Hint
	if hint == "" {
		switch n.mechanic {
		case "catch":
			hint = fmt.Sprintf("%s to move the %s and catch %s", verb, n.Hero.Name, plural(n.Goodies[0].Name))
		case "dodge":
			hint = fmt.Sprintf("%s to catch %s and dodge %s", verb, plural(n.Goodies[0].Name), plural(n.Hazards[0].Name))
		default:
			hint = fmt.Sprintf("%s to dodge %s", verb, plural(n.Hazards[0].Name))
		}
	}
	exp.Controls.Hint = clip(hint, maxLine)
	return exp
}

// plural is a deliberately simple English plural for generated labels;
// a recipe that needs exact wording sets hint itself.
func plural(name string) string {
	if name == "" || strings.HasSuffix(name, "s") {
		return name
	}
	return name + "s"
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// clip shortens s to at most n bytes without splitting a UTF-8 rune.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut])
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// ValidSpriteID reports whether s can name a sprite (and so an asset).
func ValidSpriteID(s string) bool { return validID(s) }

func validID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func validColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

func f64(v float64) *float64 { return &v }
func boolp(v bool) *bool     { return &v }
