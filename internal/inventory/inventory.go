// Package inventory loads the shipped game inventory: one folder per game
// under inventory/<6-char-id>/, each holding a manifest.json, the canonical
// game-ir.json, an optional recipe.json (the game recipe the IR was
// compiled from, which lets a remix change how the game plays), and an
// assets/ directory. Sprites are stored as base64 text (binary-safe for
// git); they are decoded at server start, never committed as raw images.
//
// Loading is idempotent by stable game ID: shipped content is refreshed in
// place, while operator moderation state is preserved across restarts.
package inventory

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"doodlequest/internal/comic"
	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
	"doodlequest/internal/store"
)

// dirName is the required shape of a game folder: a unique 6-char string.
var dirName = regexp.MustCompile(`^[a-z0-9]{6}$`)

// canonicalEntry is the only supported manifest entry: the Game IR document.
const canonicalEntry = "game-ir.json"

// RecipeFile is the optional game recipe beside the Game IR.
const RecipeFile = "recipe.json"

type spriteSpec struct {
	ID         string `json:"id"`
	Src        string `json:"src"`
	Mime       string `json:"mime"`
	Source     string `json:"source"`
	Label      string `json:"label"`
	File       string `json:"file,omitempty"`       // .b64 text path, relative to the game folder
	Procedural string `json:"procedural,omitempty"` // "heart:#RRGGBB" | "band:N"
}

type musicSpec struct {
	Src    string `json:"src"`
	Mood   string `json:"mood"`
	Source string `json:"source"`
}

// sfxSpec is one event sound effect shipped with a game (Phase E):
// a .b64 WAV file in the game folder, loaded as an artifact under
// Src so the IR's audio assets and play_sound rules resolve. The
// theme/music path stays synthesized; SFX are data.
type sfxSpec struct {
	ID   string `json:"id"`
	Src  string `json:"src"`
	Mime string `json:"mime"`
	File string `json:"file"` // .b64 text path, relative to the game folder
}

// manifest is the on-disk description of one inventory game.
type manifest struct {
	GameID     string          `json:"game_id"`
	Title      string          `json:"title"`
	Owner      string          `json:"owner"`
	Intent     string          `json:"intent"`
	Visibility string          `json:"visibility"`
	Version    int             `json:"version"`
	Shim       string          `json:"shim"`
	Entry      string          `json:"entry"`
	Controls   []string        `json:"controls"`
	Elements   []model.Element `json:"elements"`
	Music      musicSpec       `json:"music"`
	Sprites    []spriteSpec    `json:"sprites"`
	SFX        []sfxSpec       `json:"sfx,omitempty"`
	Story      []storySpec     `json:"story,omitempty"`
}

// storySpec is one panel of the comic that tells a shipped game in the feed:
// a line of its plot over one of its own sprites (docs/COMIC.md).
type storySpec struct {
	Art  string `json:"art"`
	Text string `json:"text"`
}

// Load reads every inventory/<6-char-id>/ folder under dir and seeds the
// games into the store.
func Load(st store.Store, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("inventory: cannot read %s: %w", dir, err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && dirName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return fmt.Errorf("inventory: no game folders (<6-char-id>) in %s", dir)
	}
	seen := map[string]string{}
	for _, n := range names {
		gdir := filepath.Join(dir, n)
		m, err := readManifest(gdir)
		if err != nil {
			return err
		}
		if prev, dup := seen[m.GameID]; dup {
			return fmt.Errorf("inventory: duplicate game_id %q in %s and %s", m.GameID, prev, n)
		}
		seen[m.GameID] = n
		if err := seedGame(st, gdir, m); err != nil {
			return err
		}
	}
	return nil
}

func readManifest(gdir string) (*manifest, error) {
	raw, err := os.ReadFile(filepath.Join(gdir, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("inventory: %s: cannot read manifest.json: %w", gdir, err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("inventory: %s: bad manifest.json: %w", gdir, err)
	}
	if m.GameID == "" || m.Title == "" || m.Entry == "" {
		return nil, fmt.Errorf("inventory: %s: manifest needs game_id, title, entry", gdir)
	}
	if m.Entry != canonicalEntry {
		return nil, fmt.Errorf("inventory: %s: manifest entry must be %q (GameShim game.js is no longer supported), got %q", gdir, canonicalEntry, m.Entry)
	}
	if len(m.Sprites) == 0 {
		return nil, fmt.Errorf("inventory: %s: manifest lists no sprites", gdir)
	}
	return &m, nil
}

// readStory turns the manifest's story into comic panels. Every one names a
// sprite the game ships and fits a panel. The lines were written with the
// generator, so they say so.
func readStory(m *manifest) ([]model.ComicPanel, error) {
	sprites := map[string]bool{}
	for _, s := range m.Sprites {
		sprites[s.ID] = true
	}
	var out []model.ComicPanel
	for i, s := range m.Story {
		text := strings.TrimSpace(s.Text)
		if !sprites[s.Art] || text == "" || utf8.RuneCountInString(text) > comic.MaxText {
			return nil, fmt.Errorf("manifest story[%d] needs one of the game's sprites and up to %d characters", i, comic.MaxText)
		}
		out = append(out, model.ComicPanel{Picture: comic.ArtPrefix + s.Art, Text: text, From: comic.FromAI})
	}
	return out, nil
}

func seedGame(st store.Store, gdir string, m *manifest) error {
	// Inventory content is authoritative: re-seed from disk on every
	// boot, even when the store already holds a copy. With the store's
	// file persistence enabled, a "skip if present" rule here made the
	// boot-time snapshot's stale copies win forever and shipped IR
	// updates stopped reaching the live server (found 2026-10-23 when
	// an Escape IR fix would not deploy). Operator state that is NOT
	// content — quarantine and moderation — is carried over from the
	// existing record.
	var prev *model.Game
	if existing, ok := st.GetGame(m.GameID); ok {
		prev = existing
	}
	irRaw, err := os.ReadFile(filepath.Join(gdir, canonicalEntry))
	if err != nil {
		return fmt.Errorf("inventory: %s: cannot read %s: %w", gdir, canonicalEntry, err)
	}
	now := time.Now()
	game := &model.Game{
		ID:         m.GameID,
		Title:      m.Title,
		OwnerID:    m.Owner,
		Elements:   m.Elements,
		Intent:     m.Intent,
		Visibility: model.Visibility(m.Visibility),
		Status:     model.GameReady,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	bm := &model.BundleManifest{
		GameID:   m.GameID,
		Title:    m.Title,
		Version:  m.Version,
		Shim:     m.Shim,
		Entry:    m.Entry,
		Controls: m.Controls,
	}
	for _, s := range m.Sprites {
		bm.Assets.Sprites = append(bm.Assets.Sprites, model.SpriteAsset{
			ID: s.ID, Src: s.Src, Source: s.Source, Label: s.Label,
		})
	}
	bm.Assets.Music = model.MusicAsset{Src: m.Music.Src, Mood: m.Music.Mood, Source: m.Music.Source}
	bm.Visibility = model.Visibility(m.Visibility)
	game.Manifest = bm
	// The canonical Game IR is required: it must decode, validate, and
	// belong to this game — a broken IR fails the load instead of silently
	// 409ing at request time.
	doc, err := gameir.DecodeAndValidate(irRaw)
	if err != nil {
		return fmt.Errorf("inventory: %s: %s: %w", gdir, canonicalEntry, err)
	}
	if doc.Game.ID != m.GameID {
		return fmt.Errorf("inventory: %s: %s game id %q != manifest game_id %q", gdir, canonicalEntry, doc.Game.ID, m.GameID)
	}
	game.GameIR = doc
	if game.Recipe, err = readRecipe(gdir); err != nil {
		return fmt.Errorf("inventory: %s: %w", gdir, err)
	}
	if game.Told, err = readStory(m); err != nil {
		return fmt.Errorf("inventory: %s: %w", gdir, err)
	}
	if err := seedPoster(st, game, prev, gdir, m.Version); err != nil {
		return fmt.Errorf("inventory: %s: preview: %w", gdir, err)
	}
	if prev != nil {
		game.Quarantined = prev.Quarantined
		game.QuarantineReason = prev.QuarantineReason
		game.ModerationStatus = prev.ModerationStatus
		st.UpdateGame(game)
	} else {
		st.CreateGame(game)
	}

	st.PutArtifact(m.GameID, canonicalEntry, irRaw, "application/json")
	for _, s := range m.Sprites {
		img, err := spriteBytes(gdir, s)
		if err != nil {
			return fmt.Errorf("inventory: %s: sprite %q: %w", gdir, s.ID, err)
		}
		st.PutArtifact(m.GameID, s.Src, img, s.Mime)
	}
	st.PutArtifact(m.GameID, m.Music.Src, media.MusicWAV(m.Music.Mood), "audio/wav")
	for _, s := range m.SFX {
		raw, err := os.ReadFile(filepath.Join(gdir, s.File))
		if err != nil {
			return fmt.Errorf("inventory: %s: sfx %q: %w", gdir, s.ID, err)
		}
		dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil {
			return fmt.Errorf("inventory: %s: sfx %q: corrupt base64 in %s: %w", gdir, s.ID, s.File, err)
		}
		mime := s.Mime
		if mime == "" {
			mime = "audio/wav"
		}
		st.PutArtifact(m.GameID, s.Src, dec, mime)
	}
	return nil
}

// readRecipe reads a game folder's optional recipe.json. A recipe that is
// there must decode strictly and pass Check: a remix compiles it, so a bad
// one fails the load instead of every remix of the game.
func readRecipe(gdir string) (*recipe.Recipe, error) {
	raw, err := os.ReadFile(filepath.Join(gdir, RecipeFile))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", RecipeFile, err)
	}
	r, err := recipe.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", RecipeFile, err)
	}
	if problems := r.Check(); len(problems) > 0 {
		return nil, fmt.Errorf("%s: %s", RecipeFile, strings.Join(problems, "; "))
	}
	return r, nil
}

func spriteBytes(gdir string, s spriteSpec) ([]byte, error) {
	switch {
	case s.File != "":
		raw, err := os.ReadFile(filepath.Join(gdir, s.File))
		if err != nil {
			return nil, fmt.Errorf("cannot read %s: %w", s.File, err)
		}
		dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil {
			return nil, fmt.Errorf("corrupt base64 in %s: %w", s.File, err)
		}
		return dec, nil
	case s.Procedural != "":
		return proceduralPNG(s.Procedural)
	default:
		return nil, fmt.Errorf("sprite needs file or procedural")
	}
}

// proceduralPNG renders the media-package stand-ins referenced by manifests.
func proceduralPNG(spec string) ([]byte, error) {
	if strings.HasPrefix(spec, "heart:") {
		c, err := parseHexColor(strings.TrimPrefix(spec, "heart:"))
		if err != nil {
			return nil, err
		}
		return media.HeartPNG(c), nil
	}
	if strings.HasPrefix(spec, "band:") {
		n, err := strconv.Atoi(strings.TrimPrefix(spec, "band:"))
		if err != nil || n < 0 || n > 5 {
			return nil, fmt.Errorf("bad band spec %q (want band:0..5)", spec)
		}
		return media.RainbowBandPNG(n), nil
	}
	return nil, fmt.Errorf("unknown procedural sprite %q", spec)
}

func parseHexColor(s string) (color.NRGBA, error) {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return color.NRGBA{}, fmt.Errorf("bad color %q (want #RRGGBB)", s)
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return color.NRGBA{}, fmt.Errorf("bad color %q", s)
	}
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, nil
}
