// Package model holds the domain types for the DoodleQuest backend:
// games generated from kids' drawings.
package model

import (
	"encoding/json"
	"time"

	"doodlequest/internal/expression"
	"doodlequest/internal/gameir"
	"doodlequest/internal/recipe"
)

// Visibility controls who can see/play a game. The author owns it.
type Visibility string

const (
	VisibilityPrivate Visibility = "private"
	VisibilityGroups  Visibility = "groups"
	VisibilityPublic  Visibility = "public"
)

// Element is one thing the vision stage pulled out of a kid's drawing:
// a character, prop, or background piece.
type Element struct {
	ID          string      `json:"id"`
	Label       string      `json:"label"`
	Kind        string      `json:"kind"` // character | prop | background
	Box         *[4]float64 `json:"box,omitempty"`
	Description string      `json:"description"`
	// Structured extraction detail (questionnaire v2 §7.21): how confident
	// the vision stage is, which upload the element came from, and any
	// ambiguity a human should resolve at confirmation time.
	Confidence *float64 `json:"confidence,omitempty"`
	SourceRef  string   `json:"source_ref,omitempty"` // upload ID this element was extracted from
	Ambiguity  string   `json:"ambiguity,omitempty"`
	// Face draws a small face on the picture: a photo of a thing (a cup, a
	// motorcycle) that plays the hero.
	Face bool `json:"face,omitempty"`
	// Figure is how much of a person the picture shows before its edge cuts
	// them off (media.PersonCuts), so the rest of them can be drawn.
	Figure string `json:"figure,omitempty"`
}

type ImageInput struct {
	URL     string `json:"url,omitempty"`
	DataURL string `json:"data_url,omitempty"`
}

type IngestRequest struct {
	Images   []ImageInput `json:"images"`
	Keywords []string     `json:"keywords"`
}

type IngestResult struct {
	IngestID      string    `json:"ingest_id"`
	Elements      []Element `json:"elements"`
	GuessedIntent string    `json:"guessed_intent"`
	Keywords      []string  `json:"keywords"`
	CreatedAt     time.Time `json:"created_at"`
	// HasSource is true when the uploaded image was kept (downscaled) so
	// ART can cut sprites out of it; Usage is the analysis model call.
	HasSource bool      `json:"has_source,omitempty"`
	Usage     *LLMUsage `json:"usage,omitempty"`
}

// DesignDoc is the structured game design the user confirms before codegen.
type DesignDoc struct {
	Title         string    `json:"title"`
	Plot          string    `json:"plot"`
	Mechanics     string    `json:"mechanics"`
	Controls      []string  `json:"controls"`
	WinCondition  string    `json:"win_condition"`
	LoseCondition string    `json:"lose_condition"`
	Elements      []Element `json:"elements"`
	MusicMood     string    `json:"music_mood"`

	// Recipe is the generation contract (Real Generation v1): the small
	// game recipe SPEC writes, compiled deterministically to Game IR by
	// internal/recipe. Its sprite fields name Elements by ID ("" asks for
	// procedural art). It is authoritative: the display fields above are
	// derived from it. A nil Recipe is a legacy template design (remixes
	// and designs confirmed before recipes).
	Recipe *recipe.Recipe `json:"recipe,omitempty"`

	// Gist is what the creator's own content must keep (set only for a
	// game made from a ContentKit): who each picture or note is, the role
	// the creator gave it, their story beats, title and mood. The server
	// extracts it; a specifier never writes it.
	Gist *Gist `json:"gist,omitempty"`
	// Story restates Recipe.Story line by line with who wrote each line:
	// "creator" for a beat kept from the creator's content, "ai" for a
	// line the generator wrote to connect them. Derived, like the other
	// display fields.
	Story []StoryLine `json:"story,omitempty"`
}

// StoryLine is one line of a design's story and who wrote it.
type StoryLine struct {
	Text string `json:"text"`
	From string `json:"from"` // creator | ai
}

// ContentKit is a creator's own material for a game: pictures and notes,
// optional story beats, title and mood. It is the basis of the game: the
// gist of every piece is kept (see Gist), and generation fills only what
// the creator left open and connects the plot.
type ContentKit struct {
	Assets []ContentAsset `json:"assets"`
	// Story is the creator's plot beats, in order; each is kept word for
	// word as a line of the game's story.
	Story []string `json:"story,omitempty"`
	// StoryFrom is "suggested" when the client made the story by rule from
	// what the pictures show, and the creator let it stand. The lines are
	// kept all the same, and never said to be the creator's.
	StoryFrom string `json:"story_from,omitempty"`
	Title     string `json:"title,omitempty"`
	// Mood is the music mood (adventurous, calm, spooky, playful).
	Mood string `json:"mood,omitempty"`
}

// ContentAsset is one piece of a ContentKit: a picture (Image) or a note
// (Text), never both. Caption says what a picture is ("my cat Mochi");
// Role pins what it does in the game: hero, goodie, hazard or scenery.
type ContentAsset struct {
	Image   *ImageInput `json:"image,omitempty"`
	Text    string      `json:"text,omitempty"`
	Caption string      `json:"caption,omitempty"`
	Role    string      `json:"role,omitempty"`
	// Figure says that the picture is of a person whom its edge cuts off, and
	// how much of them it shows: head, chest, waist or knees.
	Figure string `json:"figure,omitempty"`
	// At is "end" for a friend the story is about finding: they wait in the
	// last place of an adventure.
	At string `json:"at,omitempty"`
}

// Gist is the part of a creator's content a generated game must keep.
type Gist struct {
	Subjects []GistSubject `json:"subjects"`
	// Story is the creator's beats, word for word, in order.
	Story []string `json:"story,omitempty"`
	// StoryFrom is suggested when a client wrote them by rule.
	StoryFrom string `json:"story_from,omitempty"`
	Title     string `json:"title,omitempty"`
	Mood      string `json:"mood,omitempty"`
	// MoodFrom is creator when the creator named the mood, inferred when
	// it was read from their words.
	MoodFrom string `json:"mood_from,omitempty"`
}

// GistSubject is one character or thing from the creator's content.
type GistSubject struct {
	// Asset is the index of the ContentAsset it came from.
	Asset int `json:"asset"`
	// ElementID is the picture element that draws it; "" for a subject
	// that only the creator's words name (drawn procedurally).
	ElementID string `json:"element_id,omitempty"`
	// Picture is true for a subject cut out of one of the creator's
	// pictures; such a subject is always shown in the game.
	Picture bool   `json:"picture,omitempty"`
	Name    string `json:"name"`
	// NameFrom is creator (their caption or note), picture (what the
	// analyzer saw) or words.
	NameFrom string `json:"name_from"`
	// Role is hero, goodie, hazard or scenery; "" leaves it open.
	Role string `json:"role,omitempty"`
	// RoleFrom is creator for a role the creator pinned (always kept) or
	// words for one read from their notes ("scared of the vacuum"), which
	// is a strong hint a generator may override.
	RoleFrom string `json:"role_from,omitempty"`
	// Last says that an adventure ends with them.
	Last   bool   `json:"last,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// LLMUsage records one model call's provider, tokens, cost and latency.
type LLMUsage struct {
	Provider  string  `json:"provider"`
	Model     string  `json:"model,omitempty"`
	TokensIn  int     `json:"tokens_in"`
	TokensOut int     `json:"tokens_out"`
	CostUSD   float64 `json:"cost_usd"`
	LatencyMs int64   `json:"latency_ms"`
}

type StageName string

const (
	StageSpec     StageName = "spec"
	StageArt      StageName = "art"
	StageCodegen  StageName = "codegen"
	StageValidate StageName = "validate"
	StagePublish  StageName = "publish"
)

type StageStatus string

const (
	StagePending StageStatus = "pending"
	StageRunning StageStatus = "running"
	StageDone    StageStatus = "done"
	StageFailed  StageStatus = "failed"
)

// StageRecord is the per-stage cost/quality instrumentation. Every stage
// records latency, tokens, and cost from day one — even stub stages.
type StageRecord struct {
	Name      StageName   `json:"name"`
	Status    StageStatus `json:"status"`
	LatencyMs int64       `json:"latency_ms"`
	TokensIn  int         `json:"tokens_in"`
	TokensOut int         `json:"tokens_out"`
	CostUSD   float64     `json:"cost_usd"`
	Provider  string      `json:"provider"`
	Error     string      `json:"error,omitempty"`
	Quality   *float64    `json:"quality_score,omitempty"`
	StartedAt *time.Time  `json:"started_at,omitempty"`
	EndedAt   *time.Time  `json:"ended_at,omitempty"`
}

type JobStatus string

const (
	JobQueued          JobStatus = "queued"
	JobRunning         JobStatus = "running"
	JobAwaitingConfirm JobStatus = "awaiting_confirm"
	JobDone            JobStatus = "done"
	JobFailed          JobStatus = "failed"
)

type Job struct {
	ID        string        `json:"job_id"`
	GameID    string        `json:"game_id"`
	Status    JobStatus     `json:"status"`
	Stages    []StageRecord `json:"stages"`
	DesignDoc *DesignDoc    `json:"design_doc,omitempty"`
	Error     string        `json:"error,omitempty"`
	// AutoConfirmed is true when the design went to ART without a Confirm.
	AutoConfirmed bool      `json:"auto_confirmed,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type GameStatus string

const (
	GameDraft      GameStatus = "draft"
	GameGenerating GameStatus = "generating"
	GameReady      GameStatus = "ready"
	GameFailed     GameStatus = "failed"
)

type SpriteAsset struct {
	ID     string `json:"id"`
	Src    string `json:"src"`
	Source string `json:"source"` // user_drawing | library | generated | procedural
	Label  string `json:"label"`
}

type MusicAsset struct {
	Src    string `json:"src"`
	Mood   string `json:"mood"`
	Source string `json:"source"` // library | generated
}

type BundleManifest struct {
	GameID   string   `json:"game_id"`
	Title    string   `json:"title"`
	Version  int      `json:"version"`
	Shim     string   `json:"shim"`
	Entry    string   `json:"entry"`
	Controls []string `json:"controls"`
	Assets   struct {
		Sprites []SpriteAsset `json:"sprites"`
		Music   MusicAsset    `json:"music"`
	} `json:"assets"`
	Visibility     Visibility `json:"visibility"`
	SharedGroupIDs []string   `json:"shared_group_ids"`
}

// PreviewMetadata is ancillary, version-scoped media for a published game.
// It can be populated after publishing without mutating the immutable Game IR.
type PreviewMetadata struct {
	Version        int     `json:"version"`
	PosterURL      string  `json:"poster_url,omitempty"`
	ClipURL        string  `json:"clip_url,omitempty"`
	SourceImageURL string  `json:"source_image_url,omitempty"`
	Aspect         float64 `json:"aspect,omitempty"`
	DurationMS     int     `json:"duration_ms,omitempty"`
	DominantColor  string  `json:"dominant_color,omitempty"`
	Status         string  `json:"status"`
}

type Game struct {
	ID           string     `json:"game_id"`
	ParentGameID string     `json:"parent_game_id,omitempty"`
	Title        string     `json:"title"`
	OwnerID      string     `json:"owner_id"`
	Elements     []Element  `json:"elements"`
	Intent       string     `json:"intent"`
	Visibility   Visibility `json:"visibility"`
	GroupIDs     []string   `json:"group_ids"`
	Status       GameStatus `json:"status"`
	// Quarantined hides a ready game from the feed without touching its
	// visibility or data (detect-and-fix flow, Phase 2): set automatically
	// when runtime-error telemetry crosses the incident threshold, or
	// manually via the quarantine endpoint; cleared by unquarantine.
	Quarantined      bool   `json:"quarantined,omitempty"`
	QuarantineReason string `json:"quarantine_reason,omitempty"`
	Caption          string `json:"caption,omitempty"`
	// Idea is the one line the creator typed to make the game, shown on
	// its feed card. It is set only at publish, and only when the creator
	// keeps it in the publish form, so the public line is always one they
	// chose to share (Intent stays the private generation input).
	Idea   string   `json:"idea,omitempty"`
	Topics []string `json:"topics,omitempty"`
	// Comic is the comic the creator chose to tell this game's story with.
	// It may name their original pictures, so it is only ever set from
	// their own choice and shown to others once reviewed (internal/comic).
	Comic *Comic `json:"comic,omitempty"`
	// Told is the story of a shipped game, panel by panel, for its comic.
	Told []ComicPanel `json:"told,omitempty"`
	// PostWhenReady is set while the creator asked, as they made the game,
	// for it to be posted once it is ready. Posting clears it. A game
	// without it never becomes public by itself.
	PostWhenReady *PostPlan `json:"post_when_ready,omitempty"`
	// RequestID is the creator's own name for the request that made the
	// game, so a repeated one finds this game and makes no second.
	RequestID        string           `json:"request_id,omitempty"`
	PublishedAt      *time.Time       `json:"published_at,omitempty"`
	PublishedVersion int              `json:"published_version,omitempty"`
	RemixParentID    string           `json:"remix_parent_id,omitempty"`
	RemixAllowed     bool             `json:"remix_allowed,omitempty"`
	ModerationStatus string           `json:"moderation_status,omitempty"`
	JobID            string           `json:"job_id"`
	Manifest         *BundleManifest  `json:"manifest,omitempty"`
	Preview          *PreviewMetadata `json:"preview,omitempty"`
	GameIR           *gameir.Document `json:"game_ir,omitempty"`
	// Recipe is the game recipe the published Game IR was compiled from
	// (nil for games made before recipes were kept and for remixes of
	// such games). A remix starts from it, so a remix can change how the
	// game plays, not only how it looks.
	Recipe             *recipe.Recipe       `json:"recipe,omitempty"`
	PlayableExpression *expression.Document `json:"playable_expression,omitempty"`
	// PlayCheck is the result of the browser play check run before the
	// game was published (nil when no play check ran).
	PlayCheck *PlayCheck `json:"play_check,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// PostPlan is how a game is posted once it is ready.
type PostPlan struct {
	Caption string `json:"caption,omitempty"`
	// Idea is the line shown on the game's card and on its comic's cover.
	// It is never taken from the private Intent.
	Idea         string   `json:"idea,omitempty"`
	Topics       []string `json:"topics,omitempty"`
	AllowRemixes bool     `json:"allow_remixes,omitempty"`
}

// Comic is a posted game's story as a short comic. Pictures are named, not
// embedded: the delivery endpoint serves a creator's original only while an
// approved comic names it.
type Comic struct {
	// Revision counts the creator's changes, so a review belongs to exactly
	// what the reviewer saw.
	Revision int `json:"revision"`
	// Status is pending, approved, rejected or removed.
	Status string       `json:"status"`
	Panels []ComicPanel `json:"panels"`
	// Why is the creator's answer to "Why did you make this?".
	Why       string    `json:"why,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
	// TakenDown is true after a reviewer rejected this game's comic: the next
	// one its creator sends waits for a review instead of going public.
	TakenDown bool `json:"taken_down,omitempty"`
}

// ComicPanel is one panel: a picture, words, or both. The first panel is the
// cover.
type ComicPanel struct {
	// Picture is "asset_<n>" or "drawing" for the creator's original,
	// "art:<asset id>" for a picture of the game itself, or "".
	Picture string `json:"picture,omitempty"`
	Text    string `json:"text,omitempty"`
	// From is who wrote Text: creator or ai. The server decides it.
	From string `json:"from,omitempty"`
	// Speech draws Text as a speech bubble instead of a caption.
	Speech bool `json:"speech,omitempty"`
}

// PlayCheck is what the publish-time browser play check saw: a bot
// booted the generated game in a real browser and played it before the
// game could publish.
type PlayCheck struct {
	// Status is passed or failed.
	Status string `json:"status"`
	// Browser is the engine the game was played in (chromium or webkit).
	Browser string `json:"browser"`
	// FirstRewardMs is how long the bot played before the score first
	// changed, when it did.
	FirstRewardMs *int `json:"first_reward_ms,omitempty"`
	// Problems says what failed, in words, when Status is failed.
	Problems []string `json:"problems,omitempty"`
	// IRSHA256 is the full SHA-256 of the exact Game IR the bot played,
	// so the result belongs to one game version and no other.
	IRSHA256 string `json:"ir_sha256,omitempty"`
	// Checks is every check the bot measured, with its status.
	Checks []PlayCheckResult `json:"checks,omitempty"`
	// InputTrace is what the bot actually did in the browser, in order.
	// It is a record of bot actions, not a fixed-tick replay trace.
	InputTrace []PlayCheckInput `json:"input_trace,omitempty"`
	CheckedAt  time.Time        `json:"checked_at"`
}

// PlayCheckResult is one measured play check and its status
// (pass, fail or skip).
type PlayCheckResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// PlayCheckInput is one browser action the play check bot dispatched.
type PlayCheckInput struct {
	AtMS int      `json:"at_ms"`
	Type string   `json:"type"`
	Key  string   `json:"key,omitempty"`
	X    *float64 `json:"x,omitempty"`
	Y    *float64 `json:"y,omitempty"`
}

// Play check statuses.
const (
	PlayCheckPassed = "passed"
	PlayCheckFailed = "failed"
)

type Group struct {
	ID         string    `json:"group_id"`
	Name       string    `json:"name"`
	OwnerID    string    `json:"owner_id"`
	InviteCode string    `json:"invite_code"`
	MemberIDs  []string  `json:"member_ids"`
	CreatedAt  time.Time `json:"created_at"`
}

// ScoreEntry is one leaderboard row: a player's best run in a game,
// ranked by level reached first, then score.
type ScoreEntry struct {
	Name      string    `json:"name"`
	Score     int       `json:"score"`
	Level     int       `json:"level"`
	UpdatedAt time.Time `json:"updated_at"`
}

type CreateGameRequest struct {
	PlayableExpression *expression.Document `json:"playable_expression,omitempty"`
	IngestID           string               `json:"ingest_id"`
	ParentGameID       string               `json:"parent_game_id,omitempty"`
	Elements           []Element            `json:"elements"`
	Intent             string               `json:"intent"`
	Keywords           []string             `json:"keywords"`
	// AutoConfirm skips the design confirmation pause: the job goes from
	// SPEC straight to ART when the design passes, so one request yields a
	// playable game. Clients that omit it keep the confirm round trip.
	AutoConfirm bool `json:"auto_confirm,omitempty"`
	// Genre and Style, when set, are the creator's own picks from the
	// recipe catalogs (GET /v1/genres): the game is built in that genre
	// and look whatever the model would have chosen. Empty lets the
	// generator choose.
	Genre string `json:"genre,omitempty"`
	Style string `json:"style,omitempty"`
	// RecipeChanges edits the parent's recipe for a remix, so the remix
	// plays differently. Genre and Style above apply to a remix too. Only
	// a parent that kept its recipe can take gameplay changes.
	RecipeChanges *RecipeChanges `json:"recipe_changes,omitempty"`
	// Template is what the creator answered on the guided questions
	// (GET /v1/templates): a way to play, a ready-made world, a name for
	// the game. A world with nothing else is a whole game; with an idea,
	// pictures or a kit it only fills the roles they leave empty.
	Template *TemplatePick `json:"template,omitempty"`
	// Content makes the game from the creator's own pictures, notes and
	// story beats (see ContentKit). It cannot be combined with ingest_id,
	// elements or parent_game_id.
	Content *ContentKit `json:"content,omitempty"`
	// Post, when set, posts the game with its comic as soon as it is
	// ready, with no second request: the creator may have closed the app by
	// then. Without it the game stays private until it is published.
	Post *PostPlan `json:"post,omitempty"`
	// RequestID, when set, names this request. Sending it again answers
	// with the game it made the first time.
	RequestID string `json:"request_id,omitempty"`
}

// TemplatePick is a creator's answers to the guided questions. Every field
// is optional; internal/templates holds the catalog and checks it.
type TemplatePick struct {
	// Play is a way to play: a recipe mechanic such as catch or dodge.
	Play string `json:"play,omitempty"`
	// Pack is a ready-made world such as space.
	Pack string `json:"pack,omitempty"`
	// Hero, Catch and Dodge recast a ready-made world with other pieces of
	// ready-made art, named "world/item" as the catalog lists them. Next to
	// the creator's own pictures they are in the game as well.
	Hero  string    `json:"hero,omitempty"`
	Catch []string  `json:"catch,omitempty"`
	Dodge OneOrMore `json:"dodge,omitempty"`
	// Level, Length, Surprise and Progress say how the game feels.
	Level    string `json:"level,omitempty"`
	Length   string `json:"length,omitempty"`
	Surprise string `json:"surprise,omitempty"`
	Progress string `json:"progress,omitempty"`
	// Trail is where an adventure goes, place by place, and Meet who is met
	// on the way (ready-made art, like Hero).
	Trail []string `json:"trail,omitempty"`
	Meet  []string `json:"meet,omitempty"`
	// Adventure is what there is to do in an adventure: escape, chase,
	// treasure and so on (recipe.AdventureIDs). Left out, the creator's own
	// words decide, or else the most popular one that suits.
	Adventure string `json:"adventure,omitempty"`
	// Title is the creator's own name for the game.
	Title string `json:"title,omitempty"`
	// HeroKind and PlaceKind are what the hero is and where a picture was
	// taken, as subjects of GET /v1/templates: "cat" for a cat called Mochi.
	// The story is told accordingly. Without them the captions decide.
	HeroKind  string `json:"hero_kind,omitempty"`
	PlaceKind string `json:"place_kind,omitempty"`
}

// OneOrMore is a list that is one plain string in JSON when it holds one
// thing: what the field was before it could hold more. It reads both, so
// older clients, stored jobs and saved ideas mean what they meant.
type OneOrMore []string

func (l OneOrMore) MarshalJSON() ([]byte, error) {
	if len(l) == 1 {
		return json.Marshal(l[0])
	}
	return json.Marshal([]string(l))
}

func (l *OneOrMore) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*l = nil
		if one != "" {
			*l = OneOrMore{one}
		}
		return nil
	}
	return json.Unmarshal(data, (*[]string)(l))
}

// RecipeChanges are the gameplay fields a remix may change on its
// parent's recipe. Empty fields keep the parent's value.
type RecipeChanges struct {
	// Pace is calm, normal or fast.
	Pace string `json:"pace,omitempty"`
	// Goal is how many goodies win (or seconds to survive).
	Goal int `json:"goal,omitempty"`
	// Lives is how many hits end the run, for games with hazards.
	Lives int `json:"lives,omitempty"`
	// Risk is low or normal.
	Risk string `json:"risk,omitempty"`
	// Controls is drag or tap, where the genre accepts it.
	Controls string `json:"controls,omitempty"`
}

// Empty reports whether the changes change nothing.
func (c *RecipeChanges) Empty() bool {
	return c == nil || *c == RecipeChanges{}
}

type ConfirmRequest struct {
	DesignDoc *DesignDoc `json:"design_doc,omitempty"`
}

type VisibilityRequest struct {
	Visibility Visibility `json:"visibility"`
	GroupIDs   []string   `json:"group_ids"`
}

type JoinGroupRequest struct {
	InviteCode string `json:"invite_code"`
}

type CreateGroupRequest struct {
	Name string `json:"name"`
}
