// Command regen-inventory regenerates shipped inventory games through the
// Game Recipe: each tools/regen/<id>.regen.json names a source game, the
// recipe a generator would write for it (derived from the game's
// quality-rules gameplay contract and its Game IR) and which of its sprites
// came from the creator. The command compiles the recipe to Game IR 1.2,
// restyles the source game's own sprites in the recipe's style with the
// outline guard, and writes a loadable inventory folder per game:
//
//	go run ./cmd/regen-inventory -src inventory -specs tools/regen -out /tmp/regen
//
// Each output folder also carries recipe.json, the source game's
// quality-rules.json (re-pointed at the new game) and regen-report.json,
// which records the restyle outcome of every sprite and how the compiled IR
// compares with the hand-authored one. Nothing is written under -src.
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"doodlequest/internal/gameir"
	"doodlequest/internal/media"
	"doodlequest/internal/recipe"
	"doodlequest/internal/restyle"
	"doodlequest/internal/validator"
)

// Spec is one tools/regen/<id>.regen.json file.
type Spec struct {
	Source string   `json:"source"`
	Folder string   `json:"folder"`
	GameID string   `json:"gameId"`
	Drawn  []string `json:"drawn"`
	// KeepArt lists sprites shown exactly as the source game drew them,
	// never restyled: a shape the game depends on, such as a syringe that
	// must still read as a syringe.
	KeepArt []string `json:"keepArt,omitempty"`
	// Art gives procedural art (a procedural() spec) for sprites the
	// source game never drew, such as a hazard added to a game that had
	// nothing to avoid.
	Art     map[string]string `json:"art,omitempty"`
	Scenery []recipe.Actor    `json:"scenery"`
	Why     string            `json:"why"`
	Recipe  json.RawMessage   `json:"recipe"`
}

type spriteSpec struct {
	ID         string `json:"id"`
	Src        string `json:"src"`
	Mime       string `json:"mime"`
	Source     string `json:"source"`
	Label      string `json:"label"`
	File       string `json:"file,omitempty"`
	Procedural string `json:"procedural,omitempty"`
}

type sourceManifest struct {
	GameID   string            `json:"game_id"`
	Title    string            `json:"title"`
	Intent   string            `json:"intent"`
	Elements []json.RawMessage `json:"elements"`
	Music    struct {
		Mood string `json:"mood"`
	} `json:"music"`
	Sprites []spriteSpec `json:"sprites"`
}

// SpriteReport is the restyle outcome of one sprite.
type SpriteReport struct {
	AssetID    string `json:"assetId"`
	Role       string `json:"role"`
	From       string `json:"from"`
	Provenance string `json:"provenance"`
	Style      string `json:"style"`
	Restyler   string `json:"restyler,omitempty"`
	Restyled   bool   `json:"restyled"`
	Reason     string `json:"reason,omitempty"`
	// Fidelity is the outline guard's measurement (restyled sprites only).
	Fidelity *restyle.Fidelity `json:"fidelity,omitempty"`
}

// Report is regen-report.json.
type Report struct {
	Source        string         `json:"source"`
	GameID        string         `json:"gameId"`
	Folder        string         `json:"folder"`
	Genre         string         `json:"genre"`
	Style         string         `json:"style"`
	Mechanic      string         `json:"mechanic"`
	Why           string         `json:"why"`
	RecipeBytes   int            `json:"recipeBytes"`
	IRBytes       int            `json:"irBytes"`
	SourceIRBytes int            `json:"sourceIrBytes"`
	Entities      int            `json:"entities"`
	SourceEntity  int            `json:"sourceEntities"`
	Rules         int            `json:"rules"`
	SourceRules   int            `json:"sourceRules"`
	Sprites       []SpriteReport `json:"sprites"`
	// Dropped lists source sprites the recipe gave no role or scenery slot.
	Dropped []string `json:"droppedSprites"`
}

var folderRE = regexp.MustCompile(`^[a-z0-9]{6}$`)

func main() {
	src := flag.String("src", "inventory", "inventory directory holding the source games")
	specs := flag.String("specs", "tools/regen", "directory of <id>.regen.json files")
	out := flag.String("out", "", "directory to write the regenerated inventory folders into")
	flag.Parse()
	if *out == "" {
		fail("-out is required")
	}
	files, err := filepath.Glob(filepath.Join(*specs, "*.regen.json"))
	if err != nil || len(files) == 0 {
		fail(fmt.Sprintf("no *.regen.json files in %s", *specs))
	}
	sort.Strings(files)
	var reports []Report
	for _, f := range files {
		rep, err := regen(f, *src, *out)
		if err != nil {
			fail(fmt.Sprintf("%s: %v", filepath.Base(f), err))
		}
		reports = append(reports, rep)
		fmt.Fprintf(os.Stderr, "%s -> %s/%s (%s %s, %s): IR %d B vs source %d B, %d sprites\n",
			rep.Source, *out, rep.Folder, rep.Genre, rep.Style, rep.Mechanic, rep.IRBytes, rep.SourceIRBytes, len(rep.Sprites))
	}
	writeJSON(filepath.Join(*out, "regen-summary.json"), reports)
}

func regen(specPath, srcRoot, outRoot string) (Report, error) {
	var spec Spec
	if err := readJSON(specPath, &spec); err != nil {
		return Report{}, err
	}
	if !folderRE.MatchString(spec.Folder) {
		return Report{}, fmt.Errorf("folder %q must be 6 lowercase letters or digits", spec.Folder)
	}
	srcDir := filepath.Join(srcRoot, spec.Source)
	var man sourceManifest
	if err := readJSON(filepath.Join(srcDir, "manifest.json"), &man); err != nil {
		return Report{}, err
	}
	srcIR, err := os.ReadFile(filepath.Join(srcDir, "game-ir.json"))
	if err != nil {
		return Report{}, err
	}
	var srcDoc gameir.Document
	if err := json.Unmarshal(srcIR, &srcDoc); err != nil {
		return Report{}, fmt.Errorf("source IR: %w", err)
	}

	r, err := recipe.Decode(spec.Recipe)
	if err != nil {
		return Report{}, err
	}
	if problems := r.Check(); len(problems) > 0 {
		return Report{}, fmt.Errorf("recipe problems: %s", strings.Join(problems, "; "))
	}
	drawn := map[string]bool{}
	for _, id := range spec.Drawn {
		drawn[id] = true
	}
	res, err := recipe.Compile(r, recipe.Options{GameID: spec.GameID, Drawn: drawn, Scenery: spec.Scenery})
	if err != nil {
		return Report{}, err
	}
	if err := gameir.Validate(res.IR); err != nil {
		return Report{}, fmt.Errorf("compiled IR invalid: %w", err)
	}
	if problems := validator.ExperienceProblems(res.IR); len(problems) > 0 {
		return Report{}, fmt.Errorf("compiled IR fails experience checks: %s", strings.Join(problems, "; "))
	}

	dir := filepath.Join(outRoot, spec.Folder)
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		return Report{}, err
	}
	bySrc := map[string]spriteSpec{}
	for _, s := range man.Sprites {
		bySrc[s.ID] = s
	}
	for id, proc := range spec.Art {
		if _, ok := bySrc[id]; !ok {
			bySrc[id] = spriteSpec{ID: id, Source: "generated", Procedural: proc}
		}
	}
	used := map[string]bool{}
	keep := map[string]bool{}
	for _, id := range spec.KeepArt {
		keep[id] = true
	}
	rep := Report{
		Source: spec.Source, GameID: spec.GameID, Folder: spec.Folder, Genre: res.Genre, Style: res.Style,
		Mechanic: r.Mechanic(), Why: spec.Why, RecipeBytes: len(compact(spec.Recipe)),
		SourceIRBytes: len(compact(srcIR)), SourceEntity: countEntities(&srcDoc), SourceRules: len(srcDoc.Rules),
		Entities: countEntities(res.IR), Rules: len(res.IR.Rules),
	}
	var sprites []spriteSpec
	for _, s := range res.Sprites {
		data, label, provenance, from, err := spriteSource(srcDir, bySrc, s)
		if err != nil {
			return Report{}, err
		}
		used[s.AssetID] = true
		style := res.Style
		if keep[s.AssetID] || strings.HasPrefix(s.Role, "progress") {
			style = "" // kept as drawn: never restyled
		}
		styled, sr := restyleSprite(data, style, label)
		sr.AssetID, sr.Role, sr.From, sr.Provenance = s.AssetID, s.Role, from, provenance
		rep.Sprites = append(rep.Sprites, sr)
		file := "assets/" + s.AssetID + ".png.b64"
		if err := os.WriteFile(filepath.Join(dir, file), []byte(base64.StdEncoding.EncodeToString(styled)), 0o644); err != nil {
			return Report{}, err
		}
		sprites = append(sprites, spriteSpec{
			ID: s.AssetID, Src: "sprites/" + s.AssetID + ".png", Mime: "image/png",
			Source: provenance, Label: label, File: file,
		})
	}
	for _, s := range man.Sprites {
		if !used[s.ID] {
			rep.Dropped = append(rep.Dropped, s.ID)
		}
	}

	irJSON, err := json.MarshalIndent(res.IR, "", "  ")
	if err != nil {
		return Report{}, err
	}
	rep.IRBytes = len(compact(irJSON))
	title := r.Title
	if title == "" {
		title = man.Title
	}
	manifest := map[string]any{
		"game_id": spec.GameID, "title": title + " (regenerated)", "owner": "doodlequest",
		"intent": man.Intent, "visibility": "public", "version": 1, "shim": "gameir/v1.2",
		"entry": "game-ir.json", "controls": []string{res.IR.Experience.Controls.Scheme},
		"elements": man.Elements,
		"music":    map[string]string{"src": "audio/theme.wav", "mood": orDefault(man.Music.Mood, "playful"), "source": "synthesized"},
		"sprites":  sprites,
	}
	var sfx []map[string]string
	for _, id := range res.Sounds {
		file := "assets/" + id + ".wav.b64"
		if err := os.WriteFile(filepath.Join(dir, file), []byte(base64.StdEncoding.EncodeToString(media.SFXWAV(id))), 0o644); err != nil {
			return Report{}, err
		}
		sfx = append(sfx, map[string]string{"id": "sfx-" + id, "src": recipe.SoundURI(id), "mime": "audio/wav", "file": file})
	}
	if len(sfx) > 0 {
		manifest["sfx"] = sfx
	}
	writeJSON(filepath.Join(dir, "manifest.json"), manifest)
	if err := os.WriteFile(filepath.Join(dir, "game-ir.json"), append(irJSON, '\n'), 0o644); err != nil {
		return Report{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "recipe.json"), append(indent(spec.Recipe), '\n'), 0o644); err != nil {
		return Report{}, err
	}
	if err := writeRules(filepath.Join(srcDir, "quality-rules.json"), filepath.Join(dir, "quality-rules.json"), spec); err != nil {
		return Report{}, err
	}
	writeJSON(filepath.Join(dir, "regen-report.json"), rep)
	return rep, nil
}

// spriteSource returns a compiled sprite's source bytes: the source game's
// own sprite of the same ID, or procedural art when the recipe asked for
// none (an actor without a sprite).
func spriteSource(srcDir string, bySrc map[string]spriteSpec, s recipe.Sprite) (data []byte, label, provenance, from string, err error) {
	switch s.Role {
	case "progress":
		return media.RainbowBandPNG(s.Band), s.Name, "generated", fmt.Sprintf("procedural band:%d", s.Band), nil
	case "progress-arch":
		return media.RainbowArchPNG(), s.Name, "generated", "procedural arch", nil
	case "progress-path":
		return media.PathPNG(), s.Name, "generated", "procedural path", nil
	case "backdrop", "bonus":
		return nil, "", "", "", fmt.Errorf("the shipped games have no %s; leave it out of the recipe", s.Role)
	}
	src, ok := bySrc[s.AssetID]
	if !ok {
		if s.FromDrawing {
			return nil, "", "", "", fmt.Errorf("recipe names sprite %q, which the source game does not have", s.AssetID)
		}
		if s.Role == "goodie" {
			return media.StarPNG(), s.Name, "generated", "procedural star", nil
		}
		return media.SpritePNG(s.Name), s.Name, "generated", "procedural label", nil
	}
	label = orDefault(src.Label, s.Name)
	provenance = orDefault(src.Source, "generated")
	switch {
	case src.File != "":
		raw, err := os.ReadFile(filepath.Join(srcDir, src.File))
		if err != nil {
			return nil, "", "", "", err
		}
		data, err = base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil {
			return nil, "", "", "", fmt.Errorf("%s: %w", src.File, err)
		}
		return data, label, provenance, src.File, nil
	case src.Procedural != "":
		data, err = procedural(src.Procedural)
		return data, label, provenance, "procedural " + src.Procedural, err
	}
	return nil, "", "", "", fmt.Errorf("source sprite %q has no file or procedural art", s.AssetID)
}

// restyleSprite draws a sprite in style with the same guard as the
// generation pipeline: "drawn" keeps the bytes, a failed or outline-losing
// restyle keeps them too. Only PNG sprites are restyled.
func restyleSprite(data []byte, style, label string) ([]byte, SpriteReport) {
	rep := SpriteReport{Style: style}
	if style == "" || style == "drawn" {
		rep.Reason = "drawn style keeps the sprite as it is"
		return data, rep
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		rep.Reason = "not a PNG, kept as it is: " + err.Error()
		return data, rep
	}
	out := restyle.Apply(context.Background(), restyle.Procedural{}, restyle.Input{Sprite: img, Style: style, Label: label})
	rep.Restyler = out.Restyler
	f := out.Fidelity
	rep.Fidelity = &f
	if out.FellBack {
		rep.Reason = out.Reason
		return data, rep
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out.Image); err != nil {
		rep.Reason = err.Error()
		return data, rep
	}
	rep.Restyled = true
	return buf.Bytes(), rep
}

func procedural(spec string) ([]byte, error) {
	switch {
	case strings.HasPrefix(spec, "heart:"):
		h := strings.TrimPrefix(strings.TrimPrefix(spec, "heart:"), "#")
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil || len(h) != 6 {
			return nil, fmt.Errorf("bad heart color %q", spec)
		}
		return media.HeartPNG(color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}), nil
	case strings.HasPrefix(spec, "band:"):
		n, err := strconv.Atoi(strings.TrimPrefix(spec, "band:"))
		if err != nil || n < 0 || n > 5 {
			return nil, fmt.Errorf("bad band %q", spec)
		}
		return media.RainbowBandPNG(n), nil
	case spec == "storm-cloud":
		return media.StormCloudPNG(), nil
	case spec == "icicle":
		return media.IciclePNG(), nil
	}
	return nil, fmt.Errorf("unknown procedural sprite %q", spec)
}

// writeRules copies the source game's quality rules so the regenerated
// game is judged by the same criteria, re-pointed at the new game.
func writeRules(from, to string, spec Spec) error {
	var rules map[string]any
	if err := readJSON(from, &rules); err != nil {
		return err
	}
	rules["path"] = "regen/" + spec.Folder + "/quality-rules.json"
	rules["gameId"] = spec.GameID
	rules["regeneratedFrom"] = spec.Source
	writeJSON(to, rules)
	return nil
}

func countEntities(d *gameir.Document) int {
	n := 0
	for _, s := range d.Scenes {
		n += len(s.Entities)
	}
	return n
}

func compact(b []byte) []byte {
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil {
		return b
	}
	return buf.Bytes()
}

func indent(b []byte) []byte {
	var buf bytes.Buffer
	if err := json.Indent(&buf, b, "", "  "); err != nil {
		return b
	}
	return buf.Bytes()
}

func orDefault(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func writeJSON(path string, v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fail(err.Error())
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		fail(err.Error())
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}
