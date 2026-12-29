// Package comic lays out the short comic that tells a posted game's story in
// the feed: the creator's own pictures in order, their words, why they made
// it. Everything is a rule; no model is asked.
//
// Two comics exist. The one a creator chose (Suggest, then Build) may hold
// their original pictures and is public only after they send it. The one for
// every other game (FromGame) holds nothing that a player of the game could
// not already see.
package comic

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"doodlequest/internal/model"
)

const (
	// MaxPanels is room for every picture of a full kit and two more.
	MaxPanels = 12
	// MaxText is one story line; it stays readable in a phone panel.
	MaxText = 140
	// MaxWhy bounds the creator's "why I made this".
	MaxWhy = 280
	// minGamePanels is what a story takes: a game with fewer lines shows
	// more of its cast.
	minGamePanels = 3
	// maxGamePanels keeps a comic made from the game itself short.
	maxGamePanels = 5
)

// Picture kinds. A photo is the creator's original; art is a sprite of the
// game; a poster is the drawn first scene.
const (
	KindPhoto  = "photo"
	KindArt    = "art"
	KindPoster = "poster"
)

// ArtPrefix marks a picture that is one of the game's own sprites.
const ArtPrefix = "art:"

// Who wrote a panel's words.
const (
	FromCreator = "creator"
	FromAI      = "ai"
)

// Comic review states.
const (
	Pending  = "pending"
	Approved = "approved"
	Rejected = "rejected"
	// Removed keeps the revision count of a comic its creator took down.
	Removed = "removed"
)

// Picture is one picture a panel can show.
type Picture struct {
	ID    string
	Kind  string
	Label string
	// Words is true when Label is the creator's own caption.
	Words bool
	Hero  bool
}

// Suggest lays out a comic from everything the creator gave: the hero's
// picture is the cover, the other pictures follow in their order, and the
// story lines are spread over them in order. A picture with no line keeps the
// creator's caption when it is more than a name, and lines left over are told over the game's own art.
// The creator then takes out or rewords what they like.
func Suggest(photos, art []Picture, lines []model.StoryLine) []model.ComicPanel {
	pictures := heroFirst(photos)
	for i := 0; i < len(art) && len(pictures) < max(len(lines), 1); i++ {
		pictures = append(pictures, art[i])
	}
	panels := make([]model.ComicPanel, 0, max(len(pictures), len(lines)))
	for _, p := range pictures {
		panels = append(panels, model.ComicPanel{Picture: p.ID})
	}
	// The cover carries the title, so it gets a line only when every other
	// picture has one.
	first := 0
	if len(lines) < len(panels) {
		first = 1
	}
	room := len(panels) - first
	for i, line := range lines {
		at := first + i
		if room > len(lines) {
			at = first + i*room/len(lines)
		}
		for at >= len(panels) {
			panels = append(panels, model.ComicPanel{})
		}
		panels[at].Text, panels[at].From, panels[at].Speech = line.Text, line.From, IsSpeech(line.Text)
	}
	for i := range panels {
		// One word is a name ("dog"), not a line of a story.
		if panels[i].Text == "" && i < len(pictures) && pictures[i].Words && strings.Contains(fold(pictures[i].Label), " ") {
			panels[i].Text, panels[i].From = clip(pictures[i].Label), FromCreator
		}
	}
	if len(panels) > MaxPanels {
		panels = panels[:MaxPanels]
	}
	return panels
}

// Default is the comic of a game its creator posted without laying one out:
// every picture they gave, the story the game tells, and idea, the line they
// posted, on the cover. It is nil without pictures of theirs, since FromGame
// already tells such a game's story.
func Default(photos, art []Picture, lines []model.StoryLine, idea string) []model.ComicPanel {
	if len(photos) == 0 {
		return nil
	}
	told := make([]model.StoryLine, 0, len(lines)+1)
	for _, l := range lines {
		// A game named or told by its idea says it once, on the cover.
		if idea == "" || !strings.EqualFold(fold(l.Text), fold(idea)) {
			told = append(told, l)
		}
	}
	panels := Suggest(photos, art, told)
	if idea != "" {
		if panels[0].Text != "" {
			// Every picture has a line already, so the story moves on by one.
			panels = Suggest(photos, art, append([]model.StoryLine{{Text: clip(idea)}}, told...))
		}
		panels[0].Text, panels[0].From, panels[0].Speech = clip(idea), FromCreator, false
	}
	shown := map[string]bool{}
	for _, p := range panels {
		shown[p.Picture] = true
	}
	for _, a := range art {
		if len(panels) >= minGamePanels {
			break
		}
		if !shown[a.ID] {
			panels = append(panels, model.ComicPanel{Picture: a.ID})
		}
	}
	return panels
}

func heroFirst(photos []Picture) []Picture {
	out := make([]Picture, 0, len(photos))
	for _, p := range photos {
		if p.Hero {
			out = append(out, p)
		}
	}
	for _, p := range photos {
		if !p.Hero {
			out = append(out, p)
		}
	}
	return out
}

// Build checks what a creator sent and returns the comic to keep, or a
// sentence that says what is wrong. Who wrote each line is decided here and
// never taken from the request: a line the generator wrote stays marked as
// its own until the creator rewords it.
func Build(panels []model.ComicPanel, why string, known []Picture, lines []model.StoryLine, refuses func(string) bool) (*model.Comic, string) {
	if len(panels) > MaxPanels {
		return nil, fmt.Sprintf("a comic can have at most %d panels", MaxPanels)
	}
	ids := make(map[string]bool, len(known))
	for _, p := range known {
		ids[p.ID] = true
	}
	out := &model.Comic{Why: fold(why)}
	if utf8.RuneCountInString(out.Why) > MaxWhy {
		return nil, fmt.Sprintf("why can be at most %d characters", MaxWhy)
	}
	for i, p := range panels {
		text := fold(p.Text)
		switch {
		case p.Picture == "" && text == "":
			return nil, fmt.Sprintf("panels[%d] needs a picture or words", i+1)
		case p.Picture != "" && !ids[p.Picture]:
			return nil, fmt.Sprintf("panels[%d] names a picture this game does not have", i+1)
		case utf8.RuneCountInString(text) > MaxText:
			return nil, fmt.Sprintf("panels[%d].text can be at most %d characters", i+1, MaxText)
		}
		kept := model.ComicPanel{Picture: p.Picture, Text: text, Speech: p.Speech && text != ""}
		if text != "" {
			kept.From = author(text, lines)
		}
		out.Panels = append(out.Panels, kept)
	}
	if len(out.Panels) == 0 {
		return nil, "a comic needs at least one panel"
	}
	if refuses != nil {
		for _, t := range Texts(out) {
			if refuses(t) {
				return nil, "the comic contains words that cannot be shown"
			}
		}
	}
	return out, ""
}

// author says who wrote text: the generator only when it is one of the
// lines the generator wrote, unchanged.
func author(text string, lines []model.StoryLine) string {
	from := FromCreator
	for _, l := range lines {
		if strings.EqualFold(fold(l.Text), text) {
			if l.From == FromCreator {
				return FromCreator
			}
			from = FromAI
		}
	}
	return from
}

// FromGame is the comic of a game whose creator chose none: the poster, the
// line they published, and the story the game already tells, over its own art.
// told is that story laid out by hand, for a game we ship. A game with little
// or no story shows its cast instead, so every game with art has something to
// turn to. from is empty for a line whose writer is not known, never a guess.
func FromGame(poster bool, published string, art []Picture, lines []model.StoryLine, told []model.ComicPanel) []model.ComicPanel {
	cover := model.ComicPanel{Text: clip(published)}
	if cover.Text != "" {
		cover.From = FromCreator
	}
	switch {
	case poster:
		cover.Picture = KindPoster
	case len(art) > 0:
		cover.Picture = art[0].ID
	}
	var panels []model.ComicPanel
	if cover.Picture != "" || cover.Text != "" {
		panels = append(panels, cover)
	}
	if len(told) > 0 {
		panels = append(panels, told...)
		return panels[:min(len(panels), maxGamePanels)]
	}
	shown := map[string]bool{cover.Picture: true}
	for i, line := range lines {
		if len(panels) >= maxGamePanels {
			break
		}
		if strings.EqualFold(fold(line.Text), cover.Text) {
			continue
		}
		p := model.ComicPanel{Text: fold(line.Text), From: line.From, Speech: IsSpeech(line.Text)}
		if len(art) > 0 {
			p.Picture = art[i%len(art)].ID
			shown[p.Picture] = true
		}
		panels = append(panels, p)
	}
	for _, a := range art {
		if len(panels) >= minGamePanels {
			break
		}
		if !shown[a.ID] {
			panels = append(panels, model.ComicPanel{Picture: a.ID})
		}
	}
	return panels
}

// IsSpeech reports whether a line reads as someone talking: it is in quotes
// or says "I".
func IsSpeech(text string) bool {
	t := strings.TrimSpace(text)
	if r, _ := utf8.DecodeRuneInString(t); r == '"' || r == '“' {
		return true
	}
	words := strings.FieldsFunc(t, func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' && r != '’' })
	if len(words) == 0 {
		return false
	}
	switch words[0] {
	case "I", "I'm", "I’m", "I'll", "I’ll", "I've", "I’ve":
		return true
	}
	return false
}

// Texts are the words a comic shows, for the checks public words go through.
func Texts(c *model.Comic) []string {
	if c == nil {
		return nil
	}
	var out []string
	for _, p := range c.Panels {
		if p.Text != "" {
			out = append(out, p.Text)
		}
	}
	if c.Why != "" {
		out = append(out, c.Why)
	}
	return out
}

func fold(s string) string { return strings.Join(strings.Fields(s), " ") }

func clip(s string) string {
	r := []rune(fold(s))
	if len(r) <= MaxText {
		return string(r)
	}
	return strings.TrimSpace(string(r[:MaxText-1])) + "…"
}
