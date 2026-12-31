// Package ideas is the learner that finds new kinds of games to suggest.
//
// It works in four steps, all rules (docs/IDEAS.md):
//
//	gather   what is popular now becomes observations: one claim about one
//	         trait, in our own words, with its source and dates
//	propose  observations are scored and turned into ideas, each a complete
//	         set of answers to the guided questions
//	review   an idea is served only after a person approved it
//	rank     approved ideas are ordered for one person by what they played,
//	         finished, liked, saved and made
//
// It learns general traits only (a way to play, a theme, a look). It never
// keeps a game's art, code, text or characters, and it reads a source by
// machine only where the source allows it.
package ideas

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"doodlequest/internal/creative"
	"doodlequest/internal/gameir"
	"doodlequest/internal/recipe"
	"doodlequest/internal/templates"
)

//go:embed data/*.json
var embedded embed.FS

// Statuses of an idea. Only an approved idea reaches anyone.
const (
	Proposed = "proposed"
	Approved = "approved"
	Retired  = "retired"
)

// Kinds of trait.
const (
	KindPlay    = "play"
	KindTheme   = "theme"
	KindStyle   = "style"
	KindSession = "session"
	// KindAdventure is a kind of adventure (recipe.AdventureIDs). They are
	// offered in the order of their scores.
	KindAdventure = "adventure"
)

// Access says how a source may be read.
const (
	AccessAPI    = "api"    // offers its figures to programs
	AccessPerson = "person" // articles, read one at a time and put in our own words
	AccessNo     = "no"     // its terms bar collecting; never read
)

// Date is a day, written 2026-12-24.
type Date struct{ time.Time }

const dateLayout = "2006-01-02"

// Day is the calendar day of t in UTC.
func Day(t time.Time) Date {
	t = t.UTC()
	return Date{time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)}
}

func (d Date) String() string {
	if d.IsZero() {
		return ""
	}
	return d.Format(dateLayout)
}

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	if s == "" {
		*d = Date{}
		return nil
	}
	t, err := time.Parse(dateLayout, s)
	d.Time = t
	return err
}

// Source is somewhere ideas could come from, and how it may be read.
type Source struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Host   string `json:"host"`
	Access string `json:"access"`
	// Weight is how far one claim from here is trusted, 0 to 1.
	Weight float64 `json:"weight,omitempty"`
	// Terms is the page that says what is allowed, Checked when it was
	// read and Rule what it says, in our own words.
	Terms   string `json:"terms,omitempty"`
	Checked Date   `json:"checked"`
	Rule    string `json:"rule"`
}

// Trait is one general thing games have in common.
type Trait struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Reason finishes "…" for a player: why it is worth a try.
	Reason string `json:"reason"`
	// Plays are the ways to play that make this trait, best first. A theme
	// lists the ways to play it suits.
	Plays []string `json:"plays,omitempty"`
	// Styles are the looks that make this trait, best first.
	Styles []string `json:"styles,omitempty"`
	// Pack, Hero, Catch and Dodge cast a theme from ready-made art, and
	// Titles names the game for each way to play ("" keeps the world's own).
	Pack   string            `json:"pack,omitempty"`
	Hero   string            `json:"hero,omitempty"`
	Catch  []string          `json:"catch,omitempty"`
	Dodge  string            `json:"dodge,omitempty"`
	Titles map[string]string `json:"titles,omitempty"`
	// Needs says what the generator lacks to make this trait. A trait with
	// Needs is reported, never proposed.
	Needs string `json:"needs,omitempty"`
	// Articles are the encyclopedia articles whose readership stands for
	// interest in this trait.
	Articles []string `json:"articles,omitempty"`
}

// Observation is one claim about one trait.
type Observation struct {
	Trait  string `json:"trait"`
	Source string `json:"source"`
	URL    string `json:"url"`
	// Claim is what the source says, in our own words.
	Claim string `json:"claim"`
	// Origin is whose figures these are when the source passes on someone
	// else's, so two reports of one study count once.
	Origin    string `json:"origin,omitempty"`
	Published Date   `json:"published"`
	Read      Date   `json:"read"`
	// Strength is 1 (mentioned), 2 (clearly popular) or 3 (measured among
	// the fastest growing or the biggest).
	Strength int `json:"strength"`
}

// Cite is where part of an idea came from.
type Cite struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	Published Date   `json:"published"`
	Read      Date   `json:"read"`
}

// Idea is one game worth suggesting: a complete set of answers to the
// guided questions, so making it is POST /v1/games with template and style.
type Idea struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Pitch string `json:"pitch"`
	Theme string `json:"theme"`
	Style string `json:"style"`
	// Template is the answers.
	Template templates.Pick `json:"template"`
	// Why says what made this worth suggesting.
	Why     string `json:"why"`
	Sources []Cite `json:"sources"`
	// Trend is how popular it looked on Scored, 0 to 1; it fades from then.
	Trend    float64 `json:"trend"`
	Scored   Date    `json:"scored"`
	Status   string  `json:"status"`
	Reviewed Date    `json:"reviewed"`
}

// Library is everything the learner knows.
type Library struct {
	Sources      []Source
	Traits       []Trait
	Observations []Observation
	Ideas        []Idea
}

func (l *Library) files() []struct {
	name string
	v    any
} {
	return []struct {
		name string
		v    any
	}{{"sources.json", &l.Sources}, {"traits.json", &l.Traits}, {"observations.json", &l.Observations}, {"ideas.json", &l.Ideas}}
}

func load(read func(string) ([]byte, error)) (*Library, error) {
	l := &Library{}
	for _, f := range l.files() {
		raw, err := read(f.name)
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(f.v); err != nil {
			return nil, fmt.Errorf("%s: %w", f.name, err)
		}
	}
	return l, nil
}

// Embedded is the library this server was built with.
func Embedded() (*Library, error) {
	return load(func(name string) ([]byte, error) { return embedded.ReadFile("data/" + name) })
}

// Load reads a library from a directory.
func Load(dir string) (*Library, error) {
	return load(func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, name)) })
}

// Save writes the observations and ideas back. Sources and traits are
// edited by hand.
func (l *Library) Save(dir string) error {
	for _, f := range l.files()[2:] {
		raw, err := json.MarshalIndent(f.v, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, f.name), append(raw, '\n'), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (l *Library) source(id string) (Source, bool) {
	for _, s := range l.Sources {
		if s.ID == id {
			return s, true
		}
	}
	return Source{}, false
}

func (l *Library) trait(id string) (Trait, bool) {
	for _, t := range l.Traits {
		if t.ID == id {
			return t, true
		}
	}
	return Trait{}, false
}

// Check returns every problem in the library: a source nobody may read, a
// claim with no date or address, an idea the generator cannot make.
func (l *Library) Check(ctx context.Context) []string {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	seen := map[string]bool{}
	once := func(kind, id string) {
		if id == "" || seen[kind+id] {
			add("%s id %q is empty or repeated", kind, id)
		}
		seen[kind+id] = true
	}
	for _, s := range l.Sources {
		once("source", s.ID)
		if !slices.Contains([]string{AccessAPI, AccessPerson, AccessNo}, s.Access) || s.Host == "" || s.Rule == "" || s.Checked.IsZero() {
			add("source %s needs a host, an access, a rule and the day it was checked", s.ID)
		}
		if s.Weight < 0 || s.Weight > 1 {
			add("source %s: weight must be 0 to 1", s.ID)
		}
	}
	for _, t := range l.Traits {
		once("trait", t.ID)
		if t.Name == "" || !slices.Contains([]string{KindPlay, KindTheme, KindStyle, KindSession, KindAdventure}, t.Kind) {
			add("trait %s needs a name and a kind", t.ID)
		}
		if id, ok := strings.CutPrefix(t.ID, KindAdventure+":"); t.Kind == KindAdventure && (!ok || !slices.Contains(recipe.AdventureIDs, id)) {
			add("trait %s: there is no such adventure", t.ID)
		}
		for _, p := range t.Plays {
			if !slices.Contains(templates.Plays, p) {
				add("trait %s: there is no way to play %q", t.ID, p)
			}
		}
		for _, s := range t.Styles {
			if _, ok := recipe.LookupStyle(s); !ok {
				add("trait %s: there is no look %q", t.ID, s)
			}
		}
		for p := range t.Titles {
			if !slices.Contains(t.Plays, p) {
				add("trait %s names a game for %q, which it does not list", t.ID, p)
			}
		}
	}
	for i, o := range l.Observations {
		if err := l.checkObservation(o); err != nil {
			add("observation %d (%s): %v", i+1, o.Trait, err)
		}
	}
	for _, d := range l.Ideas {
		once("idea", d.ID)
		if !slices.Contains([]string{Proposed, Approved, Retired}, d.Status) {
			add("idea %s: unknown status %q", d.ID, d.Status)
		}
		if d.Status == Approved && d.Reviewed.IsZero() {
			add("idea %s is approved but was never reviewed", d.ID)
		}
		if _, _, err := Build(ctx, d.Template, d.Style); err != nil {
			add("idea %s cannot be made: %v", d.ID, err)
		}
	}
	return problems
}

const maxClaim = 240

func (l *Library) checkObservation(o Observation) error {
	if _, ok := l.trait(o.Trait); !ok {
		return fmt.Errorf("unknown trait %q", o.Trait)
	}
	s, ok := l.source(o.Source)
	if !ok {
		return fmt.Errorf("unknown source %q", o.Source)
	}
	if s.Access == AccessNo {
		return fmt.Errorf("%s does not allow collecting", s.Name)
	}
	if !onHost(o.URL, s.Host) {
		return fmt.Errorf("the address is not on %s", s.Host)
	}
	if o.Strength < 1 || o.Strength > 3 {
		return fmt.Errorf("strength must be 1 to 3")
	}
	if n := len([]rune(o.Claim)); n == 0 || n > maxClaim {
		return fmt.Errorf("the claim must be 1 to %d characters", maxClaim)
	}
	if o.Published.IsZero() || o.Read.IsZero() || o.Read.Before(o.Published.Time) {
		return fmt.Errorf("needs the day it was published and a later or equal day it was read")
	}
	return nil
}

// Add keeps one observation, replacing the same source's older claim about
// the same trait from the same page.
func (l *Library) Add(o Observation) error {
	if err := l.checkObservation(o); err != nil {
		return err
	}
	l.Observations = slices.DeleteFunc(l.Observations, func(x Observation) bool {
		return x.Trait == o.Trait && x.Source == o.Source && x.URL == o.URL
	})
	l.Observations = append(l.Observations, o)
	return nil
}

// SetStatus records a review. Approving checks that the idea can be made.
func (l *Library) SetStatus(ctx context.Context, id, status string, now time.Time) error {
	for i := range l.Ideas {
		d := &l.Ideas[i]
		if d.ID != id {
			continue
		}
		if status == Approved {
			if _, _, err := Build(ctx, d.Template, d.Style); err != nil {
				return fmt.Errorf("idea %s cannot be made: %w", id, err)
			}
		}
		d.Status, d.Reviewed = status, Day(now)
		return nil
	}
	return fmt.Errorf("there is no idea %q", id)
}

// Build makes an idea's game the way the server would, up to the art: the
// answers are resolved, designed, checked and compiled to valid Game IR.
func Build(ctx context.Context, pick templates.Pick, style string) (*recipe.Recipe, *gameir.Document, error) {
	resolved, genre, problem := templates.Resolve(pick, "")
	if problem != "" {
		return nil, nil, fmt.Errorf("%s", problem)
	}
	g, ok := recipe.LookupGenre(genre)
	if !ok || resolved.Pack == "" {
		return nil, nil, fmt.Errorf("a way to play and a world are both needed")
	}
	if style != "" && !g.Suits(style) {
		return nil, nil, fmt.Errorf("%s does not come in the %s look", g.Name, style)
	}
	pack, _ := templates.LookupPack(resolved.Pack)
	doc, _, err := templates.Specifier{Pick: resolved}.Specify(ctx, creative.SpecRequest{Elements: pack.Elements(resolved), Style: style})
	if err != nil {
		return nil, nil, err
	}
	creative.PinFeel(doc, templates.Feel(resolved))
	creative.PinAdventure(doc, creative.SpecRequest{Title: resolved.Title, Journey: templates.Journey(resolved)})
	creative.PinJourney(doc, templates.Journey(resolved), resolved.Length)
	if resolved.Title != "" {
		doc.Recipe.Title = resolved.Title
	}
	if problems := creative.ValidateDesign(doc); len(problems) > 0 {
		return nil, nil, fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	res, err := recipe.Compile(doc.Recipe, recipe.Options{GameID: "idea"})
	if err != nil {
		return nil, nil, err
	}
	return doc.Recipe, res.IR, gameir.Validate(res.IR)
}
