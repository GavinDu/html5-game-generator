package creative

// A creator's own content as the basis of a game (ContentKit): what each
// picture and note is about, which roles the creator pinned, their story
// beats, title and mood. ExtractGist reads that gist; a specifier fills
// only what the creator left open and connects the plot; PinGist and
// GistProblems make sure the gist survives whatever the specifier wrote.

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"doodlequest/internal/model"
	"doodlequest/internal/recipe"
)

// Content kit limits. Every picture is in the game, whatever the way to
// play: the least roomy one has a hero, two hazards and a row of scenery.
const (
	MaxContentAssets   = 12
	MaxContentImages   = recipe.MaxHazards + recipe.MaxScenery + 1
	MaxCaptionRunes    = 80
	MaxNoteRunes       = 280
	MaxContentTitle    = 60
	MaxContentElements = MaxContentImages + maxWordSubjects
	// fewElements is how many elements a kit may have before the other
	// things found in its pictures are left out.
	fewElements = 8
	// maxFound is how many of those a game shows with no role.
	maxFound = 2
	// maxWordSubjects bounds the subjects read from notes and story alone.
	maxWordSubjects = 3
)

// ContentRoles are the roles a creator can pin on a piece of content. A
// friend is met on an adventure and looks on in any other game; a place is
// a picture that is the scene behind play.
var ContentRoles = []string{"hero", "goodie", "hazard", "scenery", "friend", "place"}

// AnalysedAsset is one ContentAsset after ANALYZE: its words and pinned
// role, and the elements found in it (pictures only; the first element
// that is not background is the picture's subject).
type AnalysedAsset struct {
	Caption  string
	Text     string
	Role     string
	Picture  bool
	Elements []model.Element
}

// ContentElements orders the elements of a content kit for SPEC and ART:
// each picture's subject first, then one element per subject named only
// in words, then the other things found in the pictures, at most
// MaxContentElements in all, numbered el_1, el_2, ... Pictures' elements
// keep their box and SourceRef. It returns the elements and, for each
// asset, the ID of its subject element ("" for a note).
func ContentElements(assets []AnalysedAsset, words []model.GistSubject) ([]model.Element, []string) {
	var mains, extras []model.Element
	subject := make([]string, len(assets))
	mainOf := make([]int, len(assets))
	for i, a := range assets {
		mainOf[i] = -1
		if !a.Picture || len(a.Elements) == 0 {
			continue
		}
		pick := 0
		for j, e := range a.Elements {
			if e.Kind != "background" {
				pick = j
				break
			}
		}
		mainOf[i] = len(mains)
		mains = append(mains, a.Elements[pick])
		for j, e := range a.Elements {
			if j != pick {
				extras = append(extras, e)
			}
		}
	}
	out := append([]model.Element(nil), mains...)
	for _, w := range words {
		out = append(out, model.Element{
			Label: w.Name, Kind: "prop",
			Description: fmt.Sprintf("the %s from the creator's words", w.Name),
		})
	}
	for _, e := range extras {
		if len(out) >= fewElements {
			break
		}
		out = append(out, e)
	}
	if len(out) > MaxContentElements {
		out = out[:MaxContentElements]
	}
	for i := range out {
		out[i].ID = fmt.Sprintf("el_%d", i+1)
	}
	for i := range assets {
		if mainOf[i] >= 0 {
			subject[i] = out[mainOf[i]].ID
		}
	}
	return out, subject
}

// ExtractGist reads what a creator's content must keep. Pictures become
// subjects named by their caption (or what the analyzer saw); notes name
// subjects by the role the creator pinned or by what the words say about
// them ("scared of the vacuum" makes the vacuum a hazard); story beats,
// title and mood are kept as written. It is deterministic and model-free.
//
// The returned gist's word subjects (Picture false) have no ElementID yet:
// pass them to ContentElements, then BindGist.
func ExtractGist(assets []AnalysedAsset, story []string, title, mood, intent string) *model.Gist {
	g := &model.Gist{Title: clipRunes(cleanLine(title), MaxContentTitle)}
	for _, b := range story {
		if b = clipRunes(cleanLine(b), recipe.MaxStoryLine); b != "" && len(g.Story) < recipe.MaxStory {
			g.Story = append(g.Story, b)
		}
	}
	for i, a := range assets {
		if !a.Picture || len(a.Elements) == 0 {
			continue
		}
		main := a.Elements[0]
		for _, e := range a.Elements {
			if e.Kind != "background" {
				main = e
				break
			}
		}
		s := model.GistSubject{Asset: i, Picture: true, Name: main.Label, NameFrom: "picture", Detail: main.Description}
		if name := captionName(a.Caption); name != "" {
			s.Name, s.NameFrom = name, "creator"
		}
		if a.Role != "" {
			s.Role, s.RoleFrom = a.Role, "creator"
		}
		g.Subjects = append(g.Subjects, s)
	}
	words := 0
	addWord := func(asset int, name, role, roleFrom, nameFrom string) {
		for k := range g.Subjects {
			if nameMatch(g.Subjects[k].Name, name) {
				if g.Subjects[k].RoleFrom != "creator" && (g.Subjects[k].Role == "" || roleFrom == "creator") {
					g.Subjects[k].Role, g.Subjects[k].RoleFrom = role, roleFrom
				}
				return
			}
		}
		if words >= maxWordSubjects || name == "" {
			return
		}
		words++
		g.Subjects = append(g.Subjects, model.GistSubject{Asset: asset, Name: name, NameFrom: nameFrom, Role: role, RoleFrom: roleFrom})
	}
	// A note the creator gave a role names one subject in that role.
	for i, a := range assets {
		if !a.Picture && a.Role != "" {
			name := captionName(a.Text)
			if name == "" {
				name = captionName(a.Caption)
			}
			addWord(i, clipRunes(name, 40), a.Role, "creator", "creator")
		}
	}
	// Everything else the creator wrote is read for roles.
	type said struct {
		asset int
		text  string
	}
	var texts []said
	for i, a := range assets {
		if a.Picture || a.Role == "" {
			texts = append(texts, said{i, a.Text}, said{i, a.Caption})
		}
	}
	for _, b := range g.Story {
		texts = append(texts, said{-1, b})
	}
	texts = append(texts, said{-1, intent})
	for _, t := range texts {
		for _, hit := range roleCues(t.text) {
			addWord(t.asset, hit.phrase, hit.role, "words", "words")
		}
	}
	switch {
	case contains(MusicMoods, strings.ToLower(strings.TrimSpace(mood))):
		g.Mood, g.MoodFrom = strings.ToLower(strings.TrimSpace(mood)), "creator"
	default:
		all := []string{intent}
		for _, a := range assets {
			all = append(all, a.Caption, a.Text)
		}
		all = append(all, g.Story...)
		if m := moodFromWords(all...); m != "" {
			g.Mood, g.MoodFrom = m, "inferred"
		}
	}
	return g
}

// WordSubjects returns the gist's subjects named only in words, in order.
func WordSubjects(g *model.Gist) []model.GistSubject {
	var out []model.GistSubject
	for _, s := range g.Subjects {
		if !s.Picture {
			out = append(out, s)
		}
	}
	return out
}

// BindGist sets each subject's ElementID from ContentElements' output:
// picture subjects take their picture's subject element, word subjects
// the element made for them (matched by name). A word subject that did
// not fit gets none and is dropped.
func BindGist(g *model.Gist, elements []model.Element, subjectOf []string) {
	used := map[string]bool{}
	kept := g.Subjects[:0]
	for _, s := range g.Subjects {
		if s.Picture {
			if s.Asset >= 0 && s.Asset < len(subjectOf) {
				s.ElementID = subjectOf[s.Asset]
			}
		} else {
			for _, e := range elements {
				if e.Box == nil && e.SourceRef == "" && !used[e.ID] && e.Label == s.Name {
					s.ElementID = e.ID
					break
				}
			}
		}
		if s.ElementID == "" {
			continue
		}
		used[s.ElementID] = true
		kept = append(kept, s)
	}
	g.Subjects = kept
}

// SceneryFor picks elements that play no role in the recipe (backgrounds
// excluded), in element order, so everything the creator brought still
// appears in the game: every picture of theirs, up to recipe.MaxScenery,
// and a few of the other things found in the pictures.
func SceneryFor(doc *model.DesignDoc) []recipe.Actor {
	r := doc.Recipe
	used := map[string]bool{r.Hero.Sprite: true}
	for _, a := range r.Goodies {
		used[a.Sprite] = true
	}
	for _, a := range r.Hazards {
		used[a.Sprite] = true
	}
	for _, a := range r.Keepers() {
		used[a.Sprite] = true
	}
	brought := map[string]bool{}
	if doc.Gist != nil {
		for _, s := range doc.Gist.Subjects {
			brought[s.ElementID] = s.Picture
		}
	} else {
		// A remix keeps the elements but not the gist: the first thing cut
		// from each picture is what the picture is of.
		seen := map[string]bool{}
		for _, e := range doc.Elements {
			if strings.HasPrefix(e.SourceRef, "asset_") && !seen[e.SourceRef] {
				seen[e.SourceRef], brought[e.ID] = true, true
			}
		}
	}
	idle := func(e model.Element) bool {
		return !used[e.ID] && e.Kind != "background" && recipe.ValidSpriteID(e.ID)
	}
	room := recipe.MaxScenery
	for _, e := range doc.Elements {
		if brought[e.ID] && idle(e) {
			room--
		}
	}
	found := max(0, min(maxFound-(recipe.MaxScenery-room), room))
	var out []recipe.Actor
	for _, e := range doc.Elements {
		if len(out) == recipe.MaxScenery || !idle(e) {
			continue
		}
		if !brought[e.ID] {
			if found == 0 {
				continue
			}
			found--
		}
		used[e.ID] = true
		out = append(out, recipe.Actor{Name: e.Label, Sprite: e.ID})
	}
	return out
}

// needsGoodie reports whether a recipe's genre has no game without
// something to catch.
func needsGoodie(r *recipe.Recipe) bool {
	g, _ := recipe.LookupGenre(r.Genre)
	return g.NeedsGoodie()
}

// roleOf reports the role a sprite plays in a design: hero, goodie,
// hazard, friend (met on an adventure), place (the scene behind play),
// scenery (shown still because it has no role), or "" when the game does
// not show it at all. It also returns the actor that plays it.
func roleOf(doc *model.DesignDoc, sprite string) (string, *recipe.Actor) {
	r := doc.Recipe
	if r.Hero.Sprite == sprite {
		return "hero", &r.Hero
	}
	for i := range r.Goodies {
		if r.Goodies[i].Sprite == sprite {
			return "goodie", &r.Goodies[i]
		}
	}
	for i := range r.Hazards {
		if r.Hazards[i].Sprite == sprite {
			return "hazard", &r.Hazards[i]
		}
	}
	for _, a := range r.Keepers() {
		if a.Sprite == sprite {
			return "friend", a
		}
	}
	if contains(r.Photos, sprite) {
		return "place", nil
	}
	for _, s := range SceneryFor(doc) {
		if s.Sprite == sprite {
			return "scenery", nil
		}
	}
	return "", nil
}

// noRoom reports a pinned role that a game has no more room for: friends
// are met only on an adventure and only where nobody lives yet, and an
// adventure shows one kind of thing in each place. What does not fit is
// shown as scenery.
func noRoom(r *recipe.Recipe, role string) bool {
	switch role {
	case "friend":
		return true
	case "goodie":
		return r.Genre == recipe.GenreAdventure && len(r.Goodies) >= recipe.FindSpots(r.Trail)
	}
	return false
}

// GistProblems reports every way a design loses the creator's gist,
// worded so a model can fix it. Nil for a design with no gist.
func GistProblems(doc *model.DesignDoc) []string {
	if doc == nil || doc.Gist == nil || doc.Recipe == nil {
		return nil
	}
	g, r := doc.Gist, doc.Recipe
	var p []string
	if g.Title != "" && r.Title != g.Title {
		p = append(p, fmt.Sprintf("title must be the creator's title %q", g.Title))
	}
	if g.MoodFrom == "creator" && doc.MusicMood != g.Mood {
		p = append(p, fmt.Sprintf("music_mood must be the creator's mood %q", g.Mood))
	}
	if !keepsBeats(r.Story, g.Story) {
		p = append(p, fmt.Sprintf("story must keep the creator's beats word for word and in this order: %q", g.Story))
	}
	for _, s := range g.Subjects {
		if s.ElementID == "" {
			continue
		}
		role, actor := roleOf(doc, s.ElementID)
		picture := s.Picture
		switch {
		case s.RoleFrom == "creator" && role != s.Role && !(role == "scenery" && noRoom(r, s.Role)):
			p = append(p, fmt.Sprintf("%s (sprite %s) must be the %s, as the creator chose", s.Name, s.ElementID, s.Role))
		case picture && role == "":
			p = append(p, fmt.Sprintf("%s (sprite %s) is from the creator's pictures and must be in the game; give it a role", s.Name, s.ElementID))
		}
		if s.NameFrom == "creator" && actor != nil && !strings.EqualFold(strings.TrimSpace(actor.Name), s.Name) {
			p = append(p, fmt.Sprintf("the actor with sprite %s must be called %q, the creator's name for it", s.ElementID, s.Name))
		}
	}
	return p
}

// PinGist applies the parts of the gist that need no judgment to a
// design whatever the specifier wrote: the creator's title and mood, each
// pinned role, the creator's names, and their story beats in order. What
// it cannot settle (a game left with nothing to catch or dodge) is left to
// GistProblems and the design checks.
func PinGist(doc *model.DesignDoc) {
	if doc == nil || doc.Gist == nil || doc.Recipe == nil {
		return
	}
	g, r := doc.Gist, doc.Recipe
	if g.Title != "" {
		r.Title = g.Title
	}
	if g.MoodFrom == "creator" {
		doc.MusicMood = g.Mood
	}
	pinned := map[string]bool{}
	for _, s := range g.Subjects {
		if s.RoleFrom == "creator" && s.ElementID != "" {
			pinned[s.ElementID] = true
		}
	}
	for _, s := range g.Subjects {
		if s.RoleFrom == "creator" && s.ElementID != "" {
			if role, _ := roleOf(doc, s.ElementID); role != s.Role {
				place(r, s.ElementID, s.Name, s.Role, pinned)
			}
		}
	}
	for _, s := range g.Subjects {
		if s.NameFrom != "creator" || s.ElementID == "" {
			continue
		}
		if _, actor := roleOf(doc, s.ElementID); actor != nil {
			actor.Name = s.Name
		}
	}
	r.Story = withBeats(r.Story, g.Story)
}

// place moves a sprite into a role, taking it out of any other. A role
// list that overflows drops its last actor that is not pinned.
func place(r *recipe.Recipe, sprite, name, role string, pinned map[string]bool) {
	without := func(list []recipe.Actor) []recipe.Actor {
		out := list[:0:0]
		for _, a := range list {
			if a.Sprite != sprite {
				out = append(out, a)
			}
		}
		return out
	}
	r.Goodies, r.Hazards = without(r.Goodies), without(r.Hazards)
	if r.Hero.Sprite == sprite && role != "hero" {
		// The hero keeps its name and is drawn for the creator.
		r.Hero.Sprite = ""
	}
	trim := func(list []recipe.Actor, max int) []recipe.Actor {
		for len(list) > max {
			drop := -1
			for i := len(list) - 1; i >= 0; i-- {
				if !pinned[list[i].Sprite] {
					drop = i
					break
				}
			}
			if drop < 0 {
				drop = len(list) - 1
			}
			list = append(list[:drop], list[drop+1:]...)
		}
		return list
	}
	switch role {
	case "hero":
		r.Hero = recipe.Actor{Name: name, Sprite: sprite}
	case "goodie":
		r.Goodies = trim(append(r.Goodies, recipe.Actor{Name: name, Sprite: sprite, Points: 1}), recipe.MaxGoodies)
	case "hazard":
		r.Hazards = trim(append(r.Hazards, recipe.Actor{Name: name, Sprite: sprite}), recipe.MaxHazards)
	case "place":
		if len(r.Photos) < recipe.MaxPhotos {
			r.Photos, r.PhotoNames = append(r.Photos, sprite), append(r.PhotoNames, placeName(name))
		}
	}
}

// keepsBeats reports whether story holds every beat, word for word, in
// order (other lines may come between them).
func keepsBeats(story, beats []string) bool {
	j := 0
	for _, line := range story {
		if j < len(beats) && sameLine(line, beats[j]) {
			j++
		}
	}
	return j == len(beats)
}

// withBeats returns a story that keeps every creator beat in order. A
// story that already does is returned as it is (clipped to
// recipe.MaxStory by dropping generated lines from the end); otherwise
// the generated lines are kept where they connect beats: an opening line
// first, the rest after the beat they followed.
func withBeats(story, beats []string) []string {
	isBeat := func(s string) bool {
		for _, b := range beats {
			if sameLine(s, b) {
				return true
			}
		}
		return false
	}
	if !keepsBeats(story, beats) {
		var opening []string
		after := map[int][]string{}
		last := -1
		for _, line := range story {
			if strings.TrimSpace(line) == "" {
				continue
			}
			if isBeat(line) {
				for k, b := range beats {
					if sameLine(line, b) {
						last = k
						break
					}
				}
				continue
			}
			if last < 0 {
				opening = append(opening, line)
			} else {
				after[last] = append(after[last], line)
			}
		}
		rebuilt := append([]string(nil), opening...)
		for k, b := range beats {
			rebuilt = append(rebuilt, b)
			rebuilt = append(rebuilt, after[k]...)
		}
		story = rebuilt
	}
	for len(story) > recipe.MaxStory {
		drop := -1
		for i := len(story) - 1; i >= 0; i-- {
			if !isBeat(story[i]) {
				drop = i
				break
			}
		}
		if drop < 0 {
			break
		}
		story = append(story[:drop:drop], story[drop+1:]...)
	}
	return story
}

func sameLine(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// StorySuggested marks a story that a client made by rule from what the
// creator's pictures show, and that the creator let stand.
const StorySuggested = "suggested"

// StoryLines restates a design's story with who wrote each line. A suggested
// one is kept like a creator's own and is still not said to be theirs.
func StoryLines(doc *model.DesignDoc) []model.StoryLine {
	if doc == nil || doc.Recipe == nil || len(doc.Recipe.Story) == 0 {
		return nil
	}
	var beats []string
	if doc.Gist != nil && doc.Gist.StoryFrom != StorySuggested {
		beats = doc.Gist.Story
	}
	out := make([]model.StoryLine, 0, len(doc.Recipe.Story))
	j := 0
	for _, line := range doc.Recipe.Story {
		from := "ai"
		if j < len(beats) && sameLine(line, beats[j]) {
			from = "creator"
			j++
		}
		out = append(out, model.StoryLine{Text: line, From: from})
	}
	return out
}

// Cue words that say what a character does with something: a goodie is
// wanted, a hazard is feared or fled.
var (
	cueGoodie = words("loves", "love", "likes", "adores", "craves", "eats", "eat", "collects", "collect",
		"catches", "catch", "finds", "find", "gathers", "gather", "grabs", "grab", "saves", "save", "rescues",
		"rescue", "treasures")
	cueHazard = words("hates", "hate", "fears", "fear", "avoids", "avoid", "dodges", "dodge", "escapes",
		"escape", "flees", "flee", "evades", "evade", "beware")
	// Followed by "of": scared of, afraid of.
	cueHazardOf = words("scared", "afraid", "frightened", "terrified")
	// Followed by "by": chased by.
	cueHazardBy = words("chased", "hunted", "followed", "bothered", "attacked")
	// Followed by "from": runs from, hides from.
	cueHazardFrom = words("runs", "run", "running", "hides", "hide", "hiding", "escaping", "fleeing", "flees")
	// Followed by "for": looking for, searching for.
	cueGoodieFor = words("looking", "searching", "hunting", "hungry")
	cuePronouns  = words("him", "them", "she", "he", "they", "it", "me", "us", "you", "everything", "anything", "nothing", "something", "everyone", "someone")
	// Possessives come before the thing: "loves her fish".
	cuePossessive = words("her", "his", "their", "your", "its")
)

// cuePhrase reads the thing a cue word points at: up to two content words
// right after it, past articles and possessives. A pronoun, a break or
// another verb before any content word means the sentence names nothing.
func cuePhrase(ws []string) string {
	var got []string
	for _, w := range ws {
		switch {
		case w == "," || ideaBreak[w] || ideaCatchVerbs[w] || ideaDodgeVerbs[w] || cueGoodie[w] || cueHazard[w]:
			return ideaLabel(got)
		case cuePronouns[w] && len(got) == 0:
			return ""
		case ideaStop[w] || cuePossessive[w]:
			if len(got) > 0 {
				return ideaLabel(got)
			}
			continue
		}
		got = append(got, w)
		if len(got) == 2 {
			break
		}
	}
	return ideaLabel(got)
}

type cueHit struct{ phrase, role string }

// roleCues finds the things a sentence says are wanted (goodie) or feared
// (hazard): "Mochi loves fish but is scared of the vacuum" gives fish as a
// goodie and vacuum as a hazard.
func roleCues(text string) []cueHit {
	ws := ideaWords(text)
	var out []cueHit
	add := func(from int, role string) {
		if from >= len(ws) {
			return
		}
		phrase := cuePhrase(ws[from:])
		if phrase == "" {
			return
		}
		for _, h := range out {
			if h.phrase == phrase {
				return
			}
		}
		out = append(out, cueHit{phrase, role})
	}
	next := func(i int, w string) bool { return i+1 < len(ws) && ws[i+1] == w }
	for i, w := range ws {
		switch {
		case cueHazardOf[w] && next(i, "of"):
			add(i+2, "hazard")
		case cueHazardBy[w] && next(i, "by"):
			add(i+2, "hazard")
		case cueHazardFrom[w] && next(i, "from"):
			add(i+2, "hazard")
		case cueGoodieFor[w] && next(i, "for"):
			add(i+2, "goodie")
		case w == "watch" && next(i, "out") && i+2 < len(ws) && ws[i+2] == "for":
			add(i+3, "hazard")
		case cueHazard[w]:
			add(i+1, "hazard")
		case cueGoodie[w]:
			add(i+1, "goodie")
		}
	}
	return out
}

// moodFromWords reads a music mood from a creator's words, or "".
func moodFromWords(text ...string) string {
	seen := map[string]bool{}
	for _, t := range text {
		for _, w := range ideaWords(t) {
			seen[w] = true
		}
	}
	has := func(set map[string]bool) bool {
		for w := range set {
			if seen[w] {
				return true
			}
		}
		return false
	}
	switch {
	case has(words("spooky", "scary", "ghost", "ghosts", "haunted", "halloween", "witch", "monster", "monsters")):
		return "spooky"
	case has(words("calm", "sleepy", "bedtime", "gentle", "cozy", "peaceful", "quiet", "lullaby")):
		return "calm"
	case has(words("silly", "funny", "party", "giggle", "goofy", "bouncy", "dance", "dancing")):
		return "playful"
	case has(words("adventure", "quest", "journey", "brave", "explore", "treasure", "hero")):
		return "adventurous"
	}
	return ""
}

// captionName is what a caption calls its subject: a name at the end
// ("my cat Mochi" is Mochi) or before "the" ("Mochi the cat"), otherwise
// the caption without a leading "this is", "my" or "a".
func captionName(caption string) string {
	line := cleanLine(caption)
	line = strings.TrimRight(line, ".!?,;: ")
	fields := strings.Fields(line)
	lead := map[string]bool{"this": true, "is": true, "it's": true, "its": true, "here's": true, "meet": true,
		"my": true, "our": true, "a": true, "an": true, "the": true, "his": true, "her": true, "their": true}
	for len(fields) > 1 && lead[strings.ToLower(fields[0])] {
		fields = fields[1:]
	}
	if len(fields) == 0 {
		return ""
	}
	capital := func(w string) bool {
		r, _ := utf8.DecodeRuneInString(w)
		return unicode.IsUpper(r)
	}
	// A name at the end: the run of capitalised words that ends the line,
	// when something lowercase comes before it.
	end := len(fields)
	start := end
	for start > 0 && capital(fields[start-1]) {
		start--
	}
	if start > 0 && start < end {
		return clipRunes(strings.Join(fields[start:end], " "), 40)
	}
	// A name before "the": "Mochi the cat".
	for i := 1; i < len(fields); i++ {
		if strings.EqualFold(fields[i], "the") {
			allCap := true
			for _, w := range fields[:i] {
				allCap = allCap && capital(w)
			}
			if allCap {
				return clipRunes(strings.Join(fields[:i], " "), 40)
			}
			break
		}
	}
	return clipRunes(strings.Join(fields, " "), 40)
}

// nameMatch reports whether two names are the same subject: equal, one
// inside the other, or sharing a word of four or more letters ("vacuum"
// and "vacuum cleaner").
func nameMatch(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return false
	}
	if a == b || strings.Contains(" "+a+" ", " "+b+" ") || strings.Contains(" "+b+" ", " "+a+" ") {
		return true
	}
	for _, w := range strings.Fields(a) {
		w = strings.TrimSuffix(w, "s")
		if len(w) < 4 {
			continue
		}
		for _, v := range strings.Fields(b) {
			if strings.TrimSuffix(v, "s") == w {
				return true
			}
		}
	}
	return false
}

// cleanLine drops control characters and markup brackets from creator
// text that will be shown in a game, and folds runs of spaces.
func cleanLine(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '<' || r == '>' || r == '`':
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return strings.Join(strings.Fields(s), " ")
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n]))
}

// specifyContent is the Heuristic's SPEC for a game made from a creator's
// content. The gist decides everything it pins; the gaps are filled the
// way the no-model provider always fills them: the hero is the pinned
// hero or the first drawn character, unpinned pictures take the open
// roles in order (something to catch, then something to dodge, then more
// to catch, then scenery), subjects named in words take the role their
// words gave them, and a game with nothing to catch gets stars. The story
// opens with a line that sets up the goal, then tells the creator's beats.
func specifyContent(req SpecRequest) *model.DesignDoc {
	g, els := req.Gist, req.Elements
	byID := map[string]model.Element{}
	for _, e := range els {
		byID[e.ID] = e
	}
	subjects := make([]model.GistSubject, 0, len(g.Subjects))
	for _, s := range g.Subjects {
		if _, ok := byID[s.ElementID]; ok {
			subjects = append(subjects, s)
		}
	}
	hero := -1
	for i, s := range subjects {
		if s.Role == "hero" && s.RoleFrom == "creator" {
			hero = i
		}
	}
	open := func(s model.GistSubject) bool { return s.Role == "" || s.Role == "hero" }
	for pass := 0; hero < 0 && pass < 3; pass++ {
		for i, s := range subjects {
			ok := open(s) && s.Picture && byID[s.ElementID].Kind == "character"
			if pass == 1 {
				ok = open(s) && s.Picture
			} else if pass == 2 {
				ok = open(s)
			}
			if ok {
				hero = i
				break
			}
		}
	}
	r := &recipe.Recipe{Recipe: recipe.Version, Goal: restGoal, Genre: req.Genre, Style: req.Style}
	heroName := "hero"
	if hero >= 0 {
		heroName = subjects[hero].Name
		r.Hero = recipe.Actor{Name: heroName, Sprite: subjects[hero].ElementID}
	} else if req.Spare.Hero.ID != "" {
		// Nobody in the pictures is the hero, so one from the cast steps in.
		heroName = req.Spare.Hero.Label
		r.Hero = recipe.Actor{Name: heroName, Sprite: req.Spare.Hero.ID}
	} else {
		for _, e := range els {
			if e.Kind != "background" {
				heroName = e.Label
				break
			}
		}
		r.Hero = recipe.Actor{Name: heroName}
	}
	var leftover []model.GistSubject
	for i, s := range subjects {
		if i == hero {
			continue
		}
		role := s.Role
		if role == "hero" {
			role = "" // a second hero hint plays an open role
		}
		switch role {
		case "goodie":
			if len(r.Goodies) < recipe.MaxGoodies {
				r.Goodies = append(r.Goodies, recipe.Actor{Name: s.Name, Sprite: s.ElementID, Points: 1})
			}
		case "hazard":
			if len(r.Hazards) < recipe.MaxHazards {
				r.Hazards = append(r.Hazards, recipe.Actor{Name: s.Name, Sprite: s.ElementID})
			}
		case "scenery", "friend":
		case "place":
			r.Photos, r.PhotoNames = append(r.Photos, s.ElementID), append(r.PhotoNames, placeName(s.Name))
		default:
			leftover = append(leftover, s)
		}
	}
	for _, s := range leftover {
		if !s.Picture {
			continue
		}
		switch {
		case len(r.Goodies) == 0:
			r.Goodies = append(r.Goodies, recipe.Actor{Name: s.Name, Sprite: s.ElementID, Points: 1})
		case len(r.Hazards) == 0:
			r.Hazards = append(r.Hazards, recipe.Actor{Name: s.Name, Sprite: s.ElementID})
		case len(r.Goodies) < recipe.MaxGoodies:
			r.Goodies = append(r.Goodies, recipe.Actor{Name: s.Name, Sprite: s.ElementID, Points: 1})
		}
	}
	// In a game of only dodging, what they picked to dodge comes with the way
	// to play below.
	_, plays, picked := recipe.LookupMechanic(req.Play)
	if len(r.Goodies) == 0 && (len(r.Hazards) == 0 || needsGoodie(r)) && !(picked && !plays.Goodies) {
		r.Goodies = []recipe.Actor{{Name: "star", Points: 1}}
		if spare := req.Spare.Goodie; spare.ID != "" {
			// What they picked to collect, or what their world has.
			r.Goodies = []recipe.Actor{{Name: spare.Label, Sprite: spare.ID, Points: 1}}
		}
	}
	if len(r.Hazards) > 0 {
		r.Lives = 3
	}
	doc := &model.DesignDoc{Elements: els, Recipe: r, Gist: g}
	PinPlay(doc, req.Play, req.Spare)
	text := append([]string{req.Intent}, g.Story...)
	for _, s := range subjects {
		text = append(text, s.Name)
	}
	FitToWords(r, append(text, req.Keywords...)...)
	r.Title = g.Title
	if r.Title == "" {
		r.Title = heuristicTitle(r, called(heroName))
	}
	r.Pitch = clipText(heuristicPitch(r, spoken(heroName)), 200)
	r.Story = storyFor(r, spoken(heroName), "", "", g.Story)
	r.WinText = winLine(spoken(heroName))
	if len(g.Story) == 0 {
		req.Voice.tell(r, spoken(heroName))
	}
	mood := g.Mood
	if mood == "" {
		mood = musicMood(r, strings.Join(text, " "), req.Keywords)
	}
	doc.MusicMood = mood
	r.Scene = SceneFor(mood, append(text, req.Keywords...)...)
	return doc
}

// Voice is the small story a place tells while a game plays: how it opens
// with something to collect (Open) or only something to dodge (Dodge), a line
// half way (Mid) and one near the end, and what winning and losing say. {hero}, {goodies} and
// {hazards} stand for whoever is in the game.
type Voice struct{ Open, Dodge, Mid, Near, Win, Lose string }

// tell puts the place's words on a recipe. On an adventure every place has
// words of its own.
func (v Voice) tell(r *recipe.Recipe, hero string) {
	if v.Open == "" || r.Genre == recipe.GenreAdventure {
		return
	}
	first := func(actors []recipe.Actor) string {
		if len(actors) == 0 {
			return "trouble"
		}
		if shapeName(actors[0].Name) {
			return "treasures"
		}
		return recipe.Plural(actors[0].Name)
	}
	open := v.Open
	if len(r.Goodies) == 0 {
		open = v.Dodge
	}
	fill := strings.NewReplacer("{hero}", hero, "{goodies}", first(r.Goodies), "{hazards}", first(r.Hazards))
	say := func(line string, most int) string { return clipText(voiced(fill.Replace(line), hero), most) }
	r.Story = nil
	for _, line := range []string{open, v.Mid, v.Near} {
		if line != "" {
			r.Story = append(r.Story, say(line, recipe.MaxStoryLine))
		}
	}
	r.WinText, r.LoseText = say(v.Win, 80), say(v.Lose, 80)
}

// UnnamedPlace is what a picture of somewhere is called until somebody says.
const UnnamedPlace = "your place"

func placeName(name string) string {
	if name == UnnamedPlace {
		return ""
	}
	return name
}

// openingLine sets up a content game's goal in the hero's name.
func openingLine(r *recipe.Recipe, hero string) string {
	names := func(actors []recipe.Actor) string {
		plural := make([]recipe.Actor, len(actors))
		for i, a := range actors {
			plural[i] = recipe.Actor{Name: recipe.Plural(strings.TrimSpace(a.Name))}
		}
		return nameList(plural)
	}
	goods, bads := names(r.Goodies), names(r.Hazards)
	var line string
	switch r.Mechanic() {
	case "survive":
		line = fmt.Sprintf("Here come the %s! Hold on, %s!", bads, hero)
	case "dodge":
		line = fmt.Sprintf("Help %s catch the %s, and watch out for the %s!", hero, goods, bads)
	case "whack":
		line = fmt.Sprintf("Help %s tap the %s, but never the %s!", hero, goods, bads)
	case "pop":
		line = fmt.Sprintf("Help %s tap the %s!", hero, goods)
	case "run":
		line = fmt.Sprintf("Run, %s! Grab the %s on the way!", hero, goods)
	case "grow":
		line = fmt.Sprintf("Eat the %s and grow, %s!", goods, hero)
	case "sort":
		line = fmt.Sprintf("What a mess! Help %s put everything in its basket!", hero)
	case "quest", "wander":
		line = fmt.Sprintf("Help %s find %s and everyone who needs them!", hero, goods)
	default:
		line = fmt.Sprintf("Help %s catch the %s!", hero, goods)
	}
	return clipText(line, recipe.MaxStoryLine)
}

// heuristicTitle and heuristicPitch name a Heuristic game from its roles.
func heuristicTitle(r *recipe.Recipe, name string) string {
	first := func(actors []recipe.Actor, unnamed string) string {
		if len(actors) == 0 {
			return "Stars"
		}
		if shapeName(actors[0].Name) {
			return unnamed // "gray friend" is no name for a title
		}
		return titleWords(recipe.Plural(actors[0].Name))
	}
	goods, bads := first(r.Goodies, "Treasures"), first(r.Hazards, "Trouble")
	if name == unnamedHero {
		switch r.Mechanic() {
		case "dodge":
			return "Dash and Dodge"
		case "survive":
			return "Hold On Tight"
		case "whack":
			return "Tap the Good Ones"
		case "pop":
			return "Tap Party"
		case "quest", "wander":
			return "The Big Adventure"
		case "run":
			return "The Big Dash"
		case "grow":
			return "Eat and Grow"
		case "sort":
			return "Everything in Its Basket"
		}
		return "The Big Catch"
	}
	name = titleWords(name)
	var title string
	switch m := r.Mechanic(); {
	case m == "whack":
		title = fmt.Sprintf("%s Taps the %s", name, goods)
	case m == "pop":
		title = name + "'s Tap Party"
	case m == "run":
		title = name + "'s Big Dash"
	case m == "grow":
		title = "The Biggest " + name
	case m == "sort":
		title = fmt.Sprintf("%s Sorts the %s", name, goods)
	case len(r.Hazards) > 0 && r.Progress == "path":
		title = name + " Gets Away"
	case r.Genre == recipe.GenreAdventure:
		title = name + "'s Big Adventure"
	case len(r.Hazards) > 0:
		title = fmt.Sprintf("%s Dodges the %s", name, bads)
	default:
		title = name + "'s Big Catch"
	}
	return capWords(title, 60)
}

// titleWords capitalizes each word, for a title.
func titleWords(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		words[i] = upperFirst(w)
	}
	return strings.Join(words, " ")
}

func heuristicPitch(r *recipe.Recipe, name string) string {
	return upperFirst(pitchLine(r, name))
}

func pitchLine(r *recipe.Recipe, name string) string {
	collectible := "stars"
	if len(r.Goodies) > 0 {
		collectible = recipe.Plural(r.Goodies[0].Name)
	}
	tap := r.Genre == "tap"
	switch {
	case r.Genre == recipe.GenreAdventure:
		return fmt.Sprintf("%s explores, finds %s and helps friends on the way.", name, collectible)
	case r.Genre == recipe.GenreRunner:
		return fmt.Sprintf("%s runs down three lanes, grabbing %s.", name, collectible)
	case r.Genre == recipe.GenreGrow:
		return fmt.Sprintf("%s eats %s and grows until nothing is too big.", name, collectible)
	case r.Genre == recipe.GenreSort:
		return fmt.Sprintf("%s and everything else, each in the right basket.", upperFirst(collectible))
	case len(r.Hazards) > 0 && len(r.Goodies) == 0:
		return fmt.Sprintf("%s dodges the %s until they pass.", name, recipe.Plural(r.Hazards[0].Name))
	case len(r.Hazards) > 0 && tap:
		return fmt.Sprintf("Tap the %s for %s, but never the %s.", collectible, name, recipe.Plural(r.Hazards[0].Name))
	case len(r.Hazards) > 0 && r.Progress == "path":
		return fmt.Sprintf("Grab %s and dodge the %s to make it to the exit.", collectible, recipe.Plural(r.Hazards[0].Name))
	case len(r.Hazards) > 0:
		return fmt.Sprintf("%s catches %s while dodging the %s.", name, collectible, recipe.Plural(r.Hazards[0].Name))
	case tap:
		return fmt.Sprintf("Tap the drifting %s with %s.", collectible, name)
	}
	return fmt.Sprintf("%s catches falling %s.", name, collectible)
}
