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
// How a game plays and how it looks are separate layers (genres.go). The
// recipe's optional genre picks the way to play; the roles it fills pick
// the mechanic within that genre:
//
//	falling (default)
//	  goodies only        -> catch   (archetype catcher, no-fail)
//	  goodies and hazards -> dodge   (archetype dodger, lives)
//	  hazards only        -> survive (archetype dodger, lives, win by time)
//	tap
//	  goodies only        -> pop     (archetype tapper, no-fail)
//	  goodies and hazards -> whack   (archetype tapper, lives)
//	adventure
//	  goodies only        -> wander  (archetype explorer, no-fail)
//	  goodies and hazards -> quest   (archetype explorer, lives)
//	runner -> run, grow -> grow, sort -> sort (no-fail without hazards)
//
// The optional style picks the look from the styles the genre lists. New
// genres and styles are added as catalog entries with defaults, never by
// asking the model for more IR.
package recipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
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
	Genre    string  `json:"genre,omitempty"`
	Style    string  `json:"style,omitempty"`
	Hint     string  `json:"hint,omitempty"`
	WinText  string  `json:"winText,omitempty"`
	LoseText string  `json:"loseText,omitempty"`
	// Risk is how hard hazards press: "low" makes falling hazards slower,
	// fewer and later, with a pause after each hit, for young players or
	// games where hazards are only a side risk to catching.
	Risk string `json:"risk,omitempty"`
	// Progress is the picture that fills as a catch goal fills: "rainbow"
	// (an arch colored in band by band) or "path" (the hero runs along a
	// track to an exit, leaving the first hazard behind).
	Progress string `json:"progress,omitempty"`
	// Story is the plot told while the game plays, one short line at a
	// time: the first line when play starts, the rest spread evenly over
	// the goal (catches, or seconds for survive), and winText closes it.
	// A game made from a creator's own content keeps their story beats
	// here word for word; generated lines connect them.
	Story []string `json:"story,omitempty"`
	// Scene is the painted place behind play (Scenes). Empty keeps the
	// plain background color games had before places existed.
	Scene string `json:"scene,omitempty"`
	// Bonus is a surprise that drops in now and then: "golden" (a swaying
	// golden star worth BonusPoints) or "heart" (gives a life back).
	Bonus string `json:"bonus,omitempty"`
	// Trail is where an adventure goes, place by place (places.go). Empty
	// is the default journey for the scene.
	Trail []Place `json:"trail,omitempty"`
	// Adventure is the kind of adventure (AdventureIDs). Empty is Friends.
	Adventure string `json:"adventure,omitempty"`
	// Photos are the creator's own pictures of places, by sprite ID. They
	// stand in for the painted scene, the first where play starts and the
	// others as the goal fills, or place by place on an adventure.
	Photos []string `json:"photos,omitempty"`
	// PhotoNames are what those places are called, in the same order: an
	// adventure through a photo of a tower goes to the tower. An empty one
	// is a place nobody named.
	PhotoNames []string `json:"photo_names,omitempty"`
	// Acts are the level design, row by row (acts.go). Empty sends the
	// genre's own few things down over and over.
	Acts []Act `json:"acts,omitempty"`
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
	Risks    = []string{"low", "normal"}
	Progress = []string{"rainbow", "path"}
	Scenes   = media.Scenes
	Bonuses  = []string{"golden", "heart"}
)

// Limits. Values outside the numeric ranges are clamped, not rejected,
// so a slightly-off generation still produces a playable game.
const (
	// MaxGoodies is one kind for each thing in the pool that falls.
	MaxGoodies   = 4
	MaxHazards   = 3
	MinCatchGoal = 5
	MaxCatchGoal = 30
	MinSurvive   = 15
	MaxSurvive   = 90
	MinLives     = 1
	MaxLives     = 5
	MaxPoints    = 5
	// MaxScenery is how many more things a row along the ground holds.
	MaxScenery = 7
	MaxPhotos  = 4
	// MaxStory is the most story lines a recipe tells; a catch goal is
	// raised to at least the number of lines so each line gets its own
	// moment.
	MaxStory     = 6
	MaxStoryLine = 120
	maxTitle     = 60
	maxPitch     = 200
	maxName      = 40
	maxLine      = 80
)

// Mechanic is derived from the genre and the roles the recipe fills; it
// is never written. An unknown genre reports "".
func (r *Recipe) Mechanic() string {
	g, ok := LookupGenre(r.Genre)
	if !ok {
		return ""
	}
	return g.mechanic(r)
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
	if r.Risk != "" && !contains(Risks, r.Risk) {
		add("risk must be one of %s", strings.Join(Risks, ", "))
	}
	if r.Progress != "" && !contains(Progress, r.Progress) {
		add("progress must be one of %s", strings.Join(Progress, ", "))
	}
	if r.Pace != "" && !contains(Paces, r.Pace) {
		add("pace must be one of %s", strings.Join(Paces, ", "))
	}
	genre, genreOK := LookupGenre(r.Genre)
	if !genreOK {
		add("genre must be one of %s", strings.Join(GenreIDs, ", "))
	}
	if r.Controls != "" && !contains(Controls, r.Controls) {
		add("controls must be one of %s", strings.Join(Controls, ", "))
	} else if r.Controls != "" && genreOK && !contains(genre.Controls, r.Controls) {
		add("controls for the %s genre must be %s", genre.ID, strings.Join(genre.Controls, " or "))
	}
	if r.Style != "" {
		if _, ok := LookupStyle(r.Style); !ok {
			add("style must be one of %s", strings.Join(StyleIDs, ", "))
		} else if genreOK && !genre.Suits(r.Style) {
			add("style %q does not suit the %s genre; pick one of %s", r.Style, genre.ID, strings.Join(genre.Styles, ", "))
		}
	}
	if genreOK && genre.needsGoodie && len(r.Goodies) == 0 {
		add("the %s genre needs at least one goodie to play with", genre.ID)
	}
	if r.Sky != "" && !validColor(r.Sky) {
		add("sky must be a hex color like #1e3a8a")
	}
	if r.Scene != "" && !contains(Scenes, r.Scene) {
		add("scene must be one of %s", strings.Join(Scenes, ", "))
	}
	if r.Bonus != "" && !contains(Bonuses, r.Bonus) {
		add("bonus must be one of %s", strings.Join(Bonuses, ", "))
	}
	if a, ok := LookupAdventure(r.Adventure); !ok {
		add("adventure must be one of %s", strings.Join(AdventureIDs, ", "))
	} else if r.Adventure != "" && genreOK && genre.ID != GenreAdventure {
		add("adventure is only for the %s genre", GenreAdventure)
	} else if !a.Suits(len(r.Hazards) > 0) {
		add("a %s adventure needs at least one hazard", a.ID)
	}
	if genreOK {
		r.checkTrail(genre, add, checkActor)
		r.checkActs(genre, add)
	}
	if len(r.Photos) > MaxPhotos {
		add("at most %d photos", MaxPhotos)
	}
	if len(r.PhotoNames) > len(r.Photos) {
		add("photo_names has more names than there are photos")
	}
	for i, name := range r.PhotoNames {
		if len(name) > maxName {
			add("photo_names[%d] is too long", i)
		}
	}
	seen := map[string]bool{}
	for i, id := range r.Photos {
		if !validID(id) {
			add("photos[%d] %q may use only letters, digits, - and _", i, id)
		}
		if seen[id] {
			add("photos[%d] is there twice", i)
		}
		seen[id] = true
	}
	if len(r.Story) > MaxStory {
		add("at most %d story lines", MaxStory)
	}
	for i, line := range r.Story {
		if strings.TrimSpace(line) == "" {
			add("story[%d] is empty; remove it or write the line", i)
		}
	}
	return out
}

// Options carries what the pipeline knows and the recipe does not.
type Options struct {
	GameID string
	// Drawn lists sprite asset IDs whose bytes were cut out of the
	// creator's drawing; their assets are recorded as user_drawing.
	Drawn map[string]bool
	// Platform lists sprite asset IDs taken from the ready-made art packs;
	// their assets are recorded as platform art.
	Platform map[string]bool
	// Scenery is up to MaxScenery other drawn elements shown as still
	// decorations along the bottom of the screen, so a creator sees every
	// character they drew even when the recipe gives it no role. It is
	// chosen by the pipeline, not written by the generator; each Sprite
	// must be set. Scenery whose sprite already plays a role is skipped.
	Scenery []Actor
}

// Sprite is one image the art stage must provide at sprites/<AssetID>.png
// (.jpg for a photo; see SpriteURI).
type Sprite struct {
	AssetID string `json:"assetId"`
	Name    string `json:"name"`
	// Role is hero, goodie, hazard or scenery: the role that first
	// registered this sprite. The art stage uses it to pick procedural art.
	Role string `json:"role"`
	// FromDrawing is true when the recipe named a sprite (an element of the
	// creator's drawing) rather than asking for procedural art.
	FromDrawing bool `json:"fromDrawing"`
	// Band is the rainbow band (0 outermost to 5 innermost) a "progress"
	// sprite shows. The art stage paints it with media.RainbowBandPNG, and
	// a "progress-arch" sprite (the faint whole arch) with
	// media.RainbowArchPNG. A "progress-path" sprite is the escape track
	// (media.PathPNG), "backdrop" is the painted scene (media.BackdropPNG),
	// "photo" the creator's own picture of a place (media.PhotoScene, a JPEG)
	// and "bonus" is the surprise (media.BonusPNG).
	Band int `json:"band,omitempty"`
	// Scene is the place a "backdrop" sprite shows when a game has several.
	// A "prop" or "keeper" sprite that is not FromDrawing is ready-made art
	// called Name.
	Scene string `json:"scene,omitempty"`
	// Of is the sprite a "prize" sprite is drawn from (media.Prize).
	Of string `json:"of,omitempty"`
}

// Result is the compiled game: canonical IR plus the art it references.
type Result struct {
	IR      *gameir.Document
	Sprites []Sprite
	// Sounds are the media.SFXWAV ids the IR plays. The art stage stores
	// each at SoundURI(id).
	Sounds []string
	// Genre and Style are the resolved catalog IDs. The art stage restyles
	// every sprite with Style.
	Genre string
	Style string
}

// World and tuning constants. They reproduce the physics pattern of the
// shipped inventory games and the Real Generation mechanic kits: a
// kinematic hero and recycling dynamic sensor bodies with zero gravity.
// Rapier reports no contacts between two kinematic bodies, which is why
// falling objects are dynamic sensors rather than behavior-driven sprites.
const (
	worldW     = 390.0
	worldH     = 844.0
	goodiePool = 4
	hazardPool = 3
	// lowRiskSpeed scales hazard speed for a recipe with risk "low".
	lowRiskSpeed = 0.8
	catchRate    = 0.5
	groupHero    = 0
	groupGoodie  = 1
	groupHazard  = 3
	// groupBonus is a surprise the hero cannot touch, only a finger.
	groupBonus  = 2
	heroSize    = 80.0
	goodieSize  = 44.0
	hazardSize  = 56.0
	bonusSize   = 54.0
	heroY       = 720.0
	respawnY    = -40.0
	scenerySize = 68.0
	sceneryY    = 804.0
	progressVar = "caught"
	storyVar    = "chapter"
	themeAsset  = "theme"
	// Progress bands: a rainbow arch behind play that lights up one band
	// at a time as the goal fills, so the world visibly changes with
	// progress. One faint image of the whole arch shows what is to come;
	// each band is hidden until earned, so only earned bands cost a draw.
	maxBands  = 6
	bandAlpha = 0.18
)

// Sound effect ids (media.SFXWAV) the compiler wires into rules.
const (
	sfxPop    = "pop"
	sfxBonk   = "bonk"
	sfxChime  = "chime"
	sfxJingle = "jingle"
)

// SoundURI is the bundle path of a sound effect id in Result.Sounds.
func SoundURI(id string) string { return "audio/" + id + ".wav" }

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
	genre    Genre
	style    Style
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
	genre, _ := LookupGenre(r.Genre)
	r.Genre = genre.ID
	if r.Style == "" {
		r.Style = genre.Styles[0]
	}
	style, _ := LookupStyle(r.Style)
	n := normalized{Recipe: r, genre: genre, style: style, mechanic: genre.mechanic(&r)}
	if n.Pace == "" {
		n.Pace = "normal"
	}
	if n.Controls == "" {
		n.Controls = genre.Controls[0]
	}
	if n.Risk == "" {
		n.Risk = "normal"
	}
	if n.Progress == "" {
		n.Progress = "rainbow"
	}
	n.speeds = genre.speeds[n.Pace]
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
		most := MaxCatchGoal
		if len(n.Acts) > 0 {
			most = MaxActGoal
		}
		n.Goal = clampInt(n.Goal, MinCatchGoal, most)
		if n.Goal < len(n.Story) {
			n.Goal = len(n.Story)
		}
	}
	if len(n.Hazards) > 0 {
		if n.Lives == 0 {
			n.Lives = 3
		}
		n.Lives = clampInt(n.Lives, MinLives, MaxLives)
	} else {
		n.Lives = 0
	}
	// A surprise needs the thing it gives: a star needs catching, and a
	// heart needs a life to give back.
	if (n.Bonus == "golden" && len(n.Goodies) == 0) || (n.Bonus == "heart" && n.Lives == 0) {
		n.Bonus = ""
	}
	if n.Genre == GenreAdventure {
		n.FillTrail()
		n.Trail = cleanTrail(n.Trail)
	}
	n.Story = append([]string(nil), n.Story...)
	for i := range n.Story {
		n.Story[i] = clip(strings.TrimSpace(n.Story[i]), MaxStoryLine)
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
	sounds   []string
	entities []gameir.Entity
	rules    []gameir.Rule
	exp      *gameir.Experience
	// heroArt and hazardArt are the first hero and hazard asset IDs,
	// reused by the path progress picture.
	heroArt, hazardArt string
	// prizes is the picture of a thing worth more, by the thing's.
	prizes map[string]string
	// waysTo are the ways into each place of a journey.
	waysTo map[string][]string
}

// sprite registers an actor's art once and returns its asset ID.
func (c *compiler) sprite(a Actor, fallback, role string) string {
	id := a.Sprite
	if id == "" {
		id = fallback
	}
	if role == "hero" && c.heroArt == "" {
		c.heroArt = id
	}
	if role == "hazard" && c.hazardArt == "" {
		c.hazardArt = id
	}
	if c.assets[id] {
		return id
	}
	c.assets[id] = true
	source := "generated"
	switch {
	case c.opts.Drawn[id]:
		source = "user_drawing"
	case c.opts.Platform[id]:
		source = "platform"
	}
	c.assetIDs = append(c.assetIDs, gameir.Asset{
		ID: id, Kind: "image", URI: "sprites/" + id + ".png", MIMEType: "image/png", Source: source, AltText: a.Name,
	})
	c.sprites = append(c.sprites, Sprite{AssetID: id, Name: a.Name, Role: role, FromDrawing: a.Sprite != ""})
	return id
}

// prize registers the picture of a thing worth BigCounts of it: the same
// picture on a halo, drawn from it.
func (c *compiler) prize(of, name string) string {
	id := of + "-prize"
	if p, ok := c.prizes[of]; ok {
		return p
	}
	for c.assets[id] {
		id += "x"
	}
	if c.prizes == nil {
		c.prizes = map[string]string{}
	}
	c.assets[id], c.prizes[of] = true, id
	source := "generated"
	switch {
	case c.opts.Drawn[of]:
		source = "user_drawing"
	case c.opts.Platform[of]:
		source = "platform"
	}
	c.assetIDs = append(c.assetIDs, gameir.Asset{
		ID: id, Kind: "image", URI: "sprites/" + id + ".png", MIMEType: "image/png", Source: source, AltText: "golden " + name,
	})
	c.sprites = append(c.sprites, Sprite{AssetID: id, Name: "golden " + name, Role: "prize", Of: of})
	return id
}

// Pictures are drawn a little larger than the part of them that touches:
// a small screen shows them better, and a near miss is a miss. A hero that
// slides along the bottom is not: the player keeps a wider picture further
// from the edge, and then it could not get out of the way there.
const (
	heroLook  = 1.2
	thingLook = 1.25
)

func look(scale float64) *gameir.Render {
	return &gameir.Render{Scale: []float64{scale, scale}}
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
	start := []gameir.Action{{Type: "play_sound", AssetID: themeAsset}}
	if len(n.Story) > 0 {
		start = append(start, gameir.Action{Type: "show_text", Value: n.Story[0]})
	}
	c.rules = append(c.rules, gameir.Rule{
		ID: "start-theme", When: gameir.Condition{Event: "game_start"},
		Actions: start,
	})
	play := n.genre.compile(c)

	// Scenery: still decorations, no physics and no rules, so they can
	// never change play or balance.
	for i, s := range c.opts.Scenery {
		if c.assets[s.Sprite] || play.world != nil {
			continue
		}
		art := c.sprite(cleanActor(s, false), s.Sprite, "scenery")
		// One or two stand in the corners; more fill the row between.
		x, size := float64(40+i*310), scenerySize
		if n := len(c.opts.Scenery); n > 2 {
			x = math.Round(40 + float64(i)*310/float64(n-1))
			size = math.Min(scenerySize, 310/float64(n-1)-4)
		}
		c.entities = append(c.entities, gameir.Entity{
			ID: fmt.Sprintf("scenery-%d", i+1), Kind: "decoration", AssetID: art,
			Position: []float64{x, sceneryY}, Size: []float64{size, size},
			Tweens: []gameir.Tween{wobble("rotation", -4, 4, 1400, i*300)},
		})
	}

	exp := c.exp
	visual := play.hero
	if len(play.goodieArt) > 0 {
		visual = play.goodieArt[0]
	}
	exp.MilestoneVisuals = map[string]string{"0.25": visual, "0.5": visual, "0.75": visual, "1": play.hero}
	// The style decides how lively feedback is; it never changes play.
	exp.Feedback.Juice = n.style.Juice

	c.assetIDs = append(c.assetIDs, gameir.Asset{
		ID: themeAsset, Kind: "audio", URI: "audio/theme.wav", MIMEType: "audio/wav", Source: "generated", AltText: "background music",
	})
	scene := gameir.Scene{ID: "main", WorldSize: []float64{worldW, worldH}, Entities: c.entities}
	if play.world != nil {
		// A journey paints each of its places itself.
		scene.WorldSize, scene.Places, scene.BackgroundColor = play.world, play.places, play.ground
	} else if len(n.Photos) > 0 {
		scene.BackgroundAssetID = c.photo(n.Photos[0])
		if n.Scene != "" {
			scene.BackgroundColor = media.SceneColor(n.Scene, n.style.ID)
		}
		c.photosAsItGoes()
		scene.Entities = c.entities
	} else if n.Scene != "" {
		scene.BackgroundAssetID = c.progressArt("backdrop", n.Scene+" scene", "backdrop", 0)
		scene.BackgroundColor = media.SceneColor(n.Scene, n.style.ID)
	}
	switch {
	case n.Scene != "" || play.world != nil:
	case n.Sky != "":
		scene.BackgroundColor = strings.ToLower(n.Sky)
	case n.style.Sky != "":
		scene.BackgroundColor = n.style.Sky
	}
	bindings := make([]gameir.InputBinding, len(play.bindings))
	for i, b := range play.bindings {
		bindings[i] = gameir.InputBinding{Action: b.action, Input: b.input}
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
		InputBindings: bindings,
		Rules:         c.rules,
		Experience:    exp,
		Metadata: gameir.Metadata{Tags: []string{
			"generated", "recipe:v" + Version, "genre:" + n.genre.ID, "style:" + n.style.ID, "mechanic:" + n.mechanic,
		}},
	}
	if k := n.kind(); n.Genre == GenreAdventure && k.ID != Friends {
		doc.Metadata.Tags = append(doc.Metadata.Tags, "adventure:"+k.ID)
	}
	gameir.DeclareRequiredCapabilities(doc)
	return &Result{IR: doc, Sprites: c.sprites, Sounds: c.sounds, Genre: n.genre.ID, Style: n.style.ID}
}

// SpriteURI is the bundle path of a sprite. A photo is a JPEG: as a PNG it
// would be ten times the size.
func (s Sprite) URI() string {
	if s.Role == "photo" {
		return "sprites/" + s.AssetID + ".jpg"
	}
	return "sprites/" + s.AssetID + ".png"
}

// photo registers one of the creator's pictures of a place.
func (c *compiler) photo(id string) string {
	if c.assets[id] {
		return id
	}
	c.assets[id] = true
	s := Sprite{AssetID: id, Name: "the creator's own place", Role: "photo", FromDrawing: true}
	c.assetIDs = append(c.assetIDs, gameir.Asset{
		ID: id, Kind: "image", URI: s.URI(), MIMEType: "image/jpeg", Source: "user_drawing", AltText: s.Name,
	})
	c.sprites = append(c.sprites, s)
	return id
}

// photosAsItGoes changes the place behind play to the creator's next
// picture as the goal fills, so every place they brought is seen.
func (c *compiler) photosAsItGoes() {
	n := c.n
	for k := 1; k < len(n.Photos); k++ {
		id := fmt.Sprintf("photo-%d", k+1)
		c.entities = append(c.entities, hidden(picture(id, c.photo(n.Photos[k]), []float64{worldW / 2, worldH / 2}, worldW, worldH, -100+k)))
		rule := gameir.Rule{ID: "to-" + id, When: gameir.Condition{Event: "variable_changed"}, Actions: []gameir.Action{show(id)},
			Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "eq", Value: n.Goal * k / len(n.Photos)}}}
		if n.mechanic == "survive" {
			at := math.Round(float64(n.Goal*k) / float64(len(n.Photos)))
			rule.When, rule.Conditions = gameir.Condition{Event: "timer_elapsed", Value: &at}, nil
		}
		c.rules = append(c.rules, rule)
	}
}

// catchSession is the length the platform balance model predicts for a catch
// goal: a pool of goodies each crosses the world in worldH/v seconds and
// rate of them are caught (or tapped). Declaring exactly this keeps the
// experience balance check at ratio ~1 by construction.
func catchSession(goal int, v, rate float64, pool int) int {
	fall := worldH / v
	expected := float64(goal) * fall / (rate * float64(pool))
	return clampInt(int(math.Round(expected)), 10, 1200)
}

// baseExperience is the part of the experience block every genre shares:
// the shell's start card, milestones, result text, leaderboard and ramp.
func (c *compiler) baseExperience(archetype, scheme string, catchRate float64) *gameir.Experience {
	ramp := []gameir.ExpRampStep{{At: 0, SpeedMul: 1}, {At: 0.6, SpeedMul: 1.15}, {At: 0.85, SpeedMul: 1.3}}
	if len(c.n.Acts) > 0 {
		ramp, catchRate = c.n.actRamp(), actRate
	}
	return &gameir.Experience{
		Archetype:   archetype,
		Controls:    gameir.ExpControls{Scheme: scheme},
		Start:       gameir.ExpStart{Mode: "tap_to_start"},
		Milestones:  []float64{0.25, 0.5, 0.75, 1},
		Result:      gameir.ExpResult{Win: gameir.ExpResultSide{Title: c.n.WinText}},
		Leaderboard: gameir.ExpLeaderboard{Metric: "score", Order: "desc"},
		Feedback:    gameir.ExpFeedback{Juice: "standard"},
		Pacing: gameir.ExpPacing{
			FirstRewardWithinSec: 5, ExpectedCatchRate: catchRate,
			Ramp: ramp,
		},
	}
}

// collectGoal declares a collect objective on the progress variable and
// the rule that wins the game when it reaches the goal.
func (c *compiler) collectGoal(exp *gameir.Experience, label string) {
	n := c.n
	exp.Objective = gameir.ExpObjective{
		Kind: "collect", Target: n.Goal, ProgressVariable: progressVar, Label: clip(label, maxTitle),
	}
	// Bands light before the win rule runs, so the last one shows too.
	if n.Progress == "path" {
		c.progressPath()
	} else {
		c.progressBands()
	}
	c.storyByProgress()
	c.rules = append(c.rules, gameir.Rule{
		ID: "win", When: gameir.Condition{Event: "variable_changed"},
		Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "gte", Value: n.Goal}},
		Actions:    c.winActions(),
	})
}

// storyByProgress tells story lines after the first as the catch goal
// fills: line k of n shows when the progress variable reaches
// floor(goal*k/n). normalize keeps the goal at least n, so every line has
// its own catch and the last one comes before the win.
func (c *compiler) storyByProgress() {
	lines := c.n.Story
	for k := 1; k < len(lines); k++ {
		at := c.n.Goal * k / len(lines)
		c.rules = append(c.rules, gameir.Rule{
			ID: fmt.Sprintf("story-%d", k+1), When: gameir.Condition{Event: "variable_changed"},
			Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "eq", Value: at}},
			Actions:    []gameir.Action{{Type: "show_text", Value: lines[k]}},
		})
	}
}

// storyByTime tells story lines after the first in a survive game: a
// chapter counter ticks every goal/n seconds and line k shows when it
// reaches k, so the lines are spread over the time to survive.
func (c *compiler) storyByTime() {
	lines := c.n.Story
	if len(lines) < 2 {
		return
	}
	every := float64(c.n.Goal) / float64(len(lines))
	c.rules = append(c.rules, gameir.Rule{
		ID: "story-clock", When: gameir.Condition{Event: "timer_elapsed", Value: &every},
		Actions: []gameir.Action{{Type: "add_variable", Variable: storyVar, Value: 1}},
	})
	for k := 1; k < len(lines); k++ {
		c.rules = append(c.rules, gameir.Rule{
			ID: fmt.Sprintf("story-%d", k+1), When: gameir.Condition{Event: "variable_changed"},
			Conditions: []gameir.Predicate{{Variable: storyVar, Operator: "eq", Value: k}},
			Actions:    []gameir.Action{{Type: "show_text", Value: lines[k]}},
		})
	}
}

// winActions shows the win text over a closing jingle and ends the game.
func (c *compiler) winActions() []gameir.Action {
	return []gameir.Action{
		{Type: "play_sound", AssetID: c.sound(sfxJingle)},
		{Type: "show_text", Value: c.n.WinText},
		{Type: "end_game", Value: true},
	}
}

// progressBands adds the rainbow arch: a faint outline of the whole arch
// and one hidden band per sixth of the goal, each shown by a rule when
// the progress variable reaches ceil(goal*(k+1)/6). A goal of five lights
// two bands on the last catch.
func (c *compiler) progressBands() {
	goal := c.n.Goal
	alpha := bandAlpha
	hidden := false
	chime := c.sound(sfxChime)
	art := c.progressArt
	arch := art("progress-arch", "faint rainbow", "progress-arch", 0)
	c.entities = append(c.entities, gameir.Entity{
		ID: arch, Kind: "decoration", AssetID: arch, Position: []float64{worldW / 2, 232}, Size: []float64{380, 230},
		ZIndex: -2, Components: []string{}, Render: &gameir.Render{Alpha: &alpha},
	})
	for k := 0; k < maxBands; k++ {
		id := art(fmt.Sprintf("progress-band-%d", k+1), fmt.Sprintf("rainbow band %d", k+1), "progress", k)
		c.entities = append(c.entities, gameir.Entity{
			ID: id, Kind: "decoration", AssetID: id, Position: []float64{worldW / 2, 232}, Size: []float64{380, 230},
			ZIndex: -1, Components: []string{}, Render: &gameir.Render{Visible: &hidden},
		})
		at := (goal*(k+1) + maxBands - 1) / maxBands
		c.rules = append(c.rules, gameir.Rule{
			ID: id + "-light", When: gameir.Condition{Event: "variable_changed"},
			Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "eq", Value: at}},
			Actions: []gameir.Action{
				{Type: "set_visible", Target: id, Value: true},
				{Type: "emit_particles", Target: id, Value: 12},
				{Type: "camera_shake", Value: 2},
				{Type: "play_sound", AssetID: chime},
			},
		})
	}
}

// progressArt registers one generated progress image and returns its
// asset ID.
func (c *compiler) progressArt(id, name, role string, band int) string {
	for c.assets[id] {
		id += "x"
	}
	c.assets[id] = true
	c.assetIDs = append(c.assetIDs, gameir.Asset{
		ID: id, Kind: "image", URI: "sprites/" + id + ".png", MIMEType: "image/png", Source: "generated", AltText: name,
	})
	c.sprites = append(c.sprites, Sprite{AssetID: id, Name: name, Role: role, Band: band})
	return id
}

// progressPath is the escape picture: a track along the top with an exit
// door, a small copy of the hero that runs one step toward the door per
// sixth of the goal, and the first hazard left behind at the start. Each
// step bursts and chimes like a rainbow band.
func (c *compiler) progressPath() {
	goal := c.n.Goal
	chime := c.sound(sfxChime)
	const trackY, runnerY, marker = 120.0, 136.0, 34.0
	alpha := 0.85
	track := c.progressArt("progress-path", "escape track", "progress-path", 0)
	c.entities = append(c.entities, gameir.Entity{
		ID: track, Kind: "decoration", AssetID: track, Position: []float64{worldW / 2, trackY}, Size: []float64{360, 56},
		ZIndex: -2, Components: []string{}, Render: &gameir.Render{Alpha: &alpha},
	})
	startX, endX := 40.0, 310.0
	if len(c.n.Hazards) > 0 && c.hazardArt != "" {
		c.entities = append(c.entities, gameir.Entity{
			ID: "progress-pursuer", Kind: "decoration", AssetID: c.hazardArt, Position: []float64{startX - 14, runnerY},
			Size: []float64{marker, marker}, ZIndex: -1, Components: []string{},
		})
		startX += 26
	}
	c.entities = append(c.entities, gameir.Entity{
		ID: "progress-runner", Kind: "decoration", AssetID: c.heroArt, Position: []float64{startX, runnerY},
		Size: []float64{marker, marker}, ZIndex: -1, Components: []string{},
	})
	for k := 0; k < maxBands; k++ {
		at := (goal*(k+1) + maxBands - 1) / maxBands
		x := startX + (endX-startX)*float64(k+1)/maxBands
		c.rules = append(c.rules, gameir.Rule{
			ID: fmt.Sprintf("progress-step-%d", k+1), When: gameir.Condition{Event: "variable_changed"},
			Conditions: []gameir.Predicate{{Variable: progressVar, Operator: "eq", Value: at}},
			Actions: []gameir.Action{
				{Type: "teleport_entity", Target: "progress-runner", Value: []any{x, runnerY}},
				{Type: "emit_particles", Target: "progress-runner", Value: 12},
				{Type: "camera_shake", Value: 2},
				{Type: "play_sound", AssetID: chime},
			},
		})
	}
}

// sound registers a sound effect once and returns its asset ID.
func (c *compiler) sound(id string) string {
	asset := "sfx-" + id
	if c.assets[asset] {
		return asset
	}
	c.assets[asset] = true
	c.sounds = append(c.sounds, id)
	c.assetIDs = append(c.assetIDs, gameir.Asset{
		ID: asset, Kind: "audio", URI: SoundURI(id), MIMEType: "audio/wav", Source: "generated", AltText: id + " sound",
	})
	return asset
}

// wobble is a gentle motion that never stops: life for things that would
// otherwise sit still. It moves only the picture, never the body, so it
// cannot change play.
func wobble(property string, from, to float64, ms, delay int) gameir.Tween {
	return gameir.Tween{Property: property, From: from, To: to, DurationMS: ms, DelayMS: delay, Repeat: -1, Yoyo: true, Easing: "sine"}
}

// breathe is the hero's idle motion.
func breathe() []gameir.Tween {
	return []gameir.Tween{wobble("scale_y", 1, 1.06, 620, 0), wobble("scale_x", 1, 0.96, 620, 0)}
}

// bob is the i-th falling thing's motion, out of step with the others.
func bob(i int) []gameir.Tween {
	return []gameir.Tween{wobble("scale", 0.96, 1.08, 540, i*170)}
}

// Surprises: how often one drops in, how fast it falls and what a golden
// star is worth.
const (
	BonusPoints    = 5
	goldenEverySec = 10.0
	heartEverySec  = 16.0
	bonusSpeedMul  = 1.25
	bonusSway      = 70
	bonusParkY     = -3000.0
)

// bonus adds the recipe's surprise. It waits far above the screen, and a
// timer sends it down from the top; caught or missed, it is back above
// the screen before the next one. trigger is how the genre takes a thing
// (a touch by the hero, or a tap).
func (c *compiler) bonus(size float64, member int, trigger func(id string) gameir.Condition) {
	kind := c.n.Bonus
	if kind == "" {
		return
	}
	art := c.progressArt("bonus-"+kind, map[string]string{"golden": "golden star", "heart": "extra heart"}[kind], "bonus", 0)
	const id = "bonus"
	v := math.Round(c.n.speeds[0] * bonusSpeedMul)
	still := sensorBody(0, member)
	c.entities = append(c.entities, gameir.Entity{
		ID: id, Kind: "pickup", AssetID: art, Position: []float64{worldW / 2, bonusParkY},
		Size: []float64{size, size}, Components: []string{"collider", "collectible", "physics_body"},
		Physics: still, Properties: map[string]any{"sway": bonusSway},
		Tweens: []gameir.Tween{wobble("scale", 0.92, 1.14, 380, 0)},
	})
	every := goldenEverySec
	gain := []gameir.Action{
		{Type: "add_score", Target: "hero", Value: BonusPoints},
		{Type: "add_variable", Variable: progressVar, Value: 1},
	}
	if kind == "heart" {
		every = heartEverySec
		gain = []gameir.Action{{Type: "change_health", Value: 1}}
	}
	actions := append([]gameir.Action{
		{Type: "emit_particles", Target: id, Value: 26},
		{Type: "play_sound", AssetID: c.sound(sfxChime)},
	}, gain...)
	actions = append(actions,
		gameir.Action{Type: "teleport_entity", Target: id, Value: []any{worldW / 2, bonusParkY}},
		gameir.Action{Type: "set_velocity", Target: id, Value: []any{0, 0}},
	)
	drop := func(rule string, every, x float64) gameir.Rule {
		return gameir.Rule{ID: rule, When: gameir.Condition{Event: "timer_elapsed", Value: &every}, Actions: []gameir.Action{
			{Type: "teleport_entity", Target: id, Value: []any{x, respawnY}},
			{Type: "set_velocity", Target: id, Value: []any{0, v}},
		}}
	}
	c.rules = append(c.rules,
		drop("bonus-drop", every, c.n.bonusX(0)),
		// Every second one comes down on the other side; asked later, so it
		// has the last word when both are due.
		drop("bonus-drop-across", 2*every, c.n.bonusX(1)),
		gameir.Rule{ID: "bonus-take", When: trigger(id), Actions: actions},
	)
}

// bonusX is where the nth bonus comes down: left and right in turns, never in
// the middle, where it would fall to somebody who does nothing.
func (n normalized) bonusX(i int) float64 {
	if n.genre.ID == GenreRunner {
		return runLanes[2*(i%2)]
	}
	return []float64{85, worldW - 85}[i%2]
}

// catchFX is the feedback for a caught or tapped goodie: a sparkle burst
// where it was and a pop. It runs before the goodie is recycled.
func (c *compiler) catchFX(target string) []gameir.Action {
	return []gameir.Action{
		{Type: "emit_particles", Target: target, Value: 10},
		{Type: "play_sound", AssetID: c.sound(sfxPop)},
	}
}

// hitFX is the feedback for a hazard that costs a life: a bonk, a short
// shake and a burst where the hazard was.
func (c *compiler) hitFX(target string) []gameir.Action {
	return []gameir.Action{
		{Type: "play_sound", AssetID: c.sound(sfxBonk)},
		{Type: "camera_shake", Value: 6},
		{Type: "emit_particles", Target: target, Value: 8},
	}
}

// failure declares lives when the recipe has hazards and gentle play
// otherwise.
func (c *compiler) failure(exp *gameir.Experience) {
	if c.n.Lives > 0 {
		exp.Failure = gameir.ExpFailure{Mode: "health", Health: c.n.Lives, InvulnerableMs: 1200}
		exp.Result.Lose = gameir.ExpResultSide{Title: c.n.LoseText}
	} else {
		exp.Failure = gameir.ExpFailure{Mode: "gentle"}
	}
}

func (c *compiler) hint(exp *gameir.Experience, fallback string) {
	hint := c.n.Hint
	if hint == "" {
		hint = fallback
	}
	exp.Controls.Hint = clip(hint, maxLine)
}

func goodieNames(goodies []Actor) string {
	if len(goodies) == 1 {
		return plural(goodies[0].Name)
	}
	// Kinds of one thing ("pink heart", "gold heart") are that thing.
	last := func(name string) string {
		f := strings.Fields(name)
		if len(f) == 0 {
			return ""
		}
		return f[len(f)-1]
	}
	shared := last(goodies[0].Name)
	for _, g := range goodies[1:] {
		if last(g.Name) != shared {
			shared = ""
			break
		}
	}
	if shared != "" {
		return plural(shared)
	}
	if len(goodies) == 2 {
		both := plural(goodies[0].Name) + " and " + plural(goodies[1].Name)
		if len(both) <= 32 {
			return both
		}
	}
	return "treats"
}

// plural is a deliberately simple English plural for generated labels;
// a recipe that needs exact wording sets hint itself.
func plural(name string) string { return Plural(name) }

// uncounted are things there is only more of.
var uncounted = []string{"trouble", "fruit", "bread", "cheese", "soup", "salad", "coffee", "juice", "chocolate"}

// Plural is the simple English plural generated labels use.
func Plural(name string) string {
	lower := strings.ToLower(name)
	switch {
	case name == "" || strings.HasSuffix(lower, "s"):
		return name
	case slices.Contains(uncounted, lower):
		return name
	case strings.HasSuffix(lower, "leaf"):
		return name[:len(name)-1] + "ves"
	case strings.HasSuffix(lower, "fish") || strings.HasSuffix(lower, "sheep") || strings.HasSuffix(lower, "deer"):
		return name
	case strings.HasSuffix(lower, "sh") || strings.HasSuffix(lower, "ch") || strings.HasSuffix(lower, "x") || strings.HasSuffix(lower, "z"):
		return name + "es"
	case len(lower) > 1 && strings.HasSuffix(lower, "y") && !strings.ContainsRune("aeiou", rune(lower[len(lower)-2])):
		return name[:len(name)-1] + "ies"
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

// Clone returns a deep copy, so a published game's recipe and a remix
// edited from it never share actor slices.
func (r *Recipe) Clone() *Recipe {
	if r == nil {
		return nil
	}
	out := *r
	out.Goodies = append([]Actor(nil), r.Goodies...)
	out.Hazards = append([]Actor(nil), r.Hazards...)
	out.Trail = cloneTrail(r.Trail)
	out.Photos = append([]string(nil), r.Photos...)
	out.PhotoNames = append([]string(nil), r.PhotoNames...)
	out.Acts = cloneActs(r.Acts)
	return &out
}
