package creative

import (
	"fmt"
	"strings"
	"unicode"

	"doodlequest/internal/model"
)

// MaxIdeaRunes bounds an idea typed on its own (no picture). It is the
// one line a creator writes on the Create screen, not a design brief.
const MaxIdeaRunes = 280

// Verbs that name the thing the hero catches and the thing it dodges.
var (
	ideaCatchVerbs = map[string]bool{
		"catch": true, "catches": true, "catching": true, "collect": true, "collects": true,
		"collecting": true, "grab": true, "grabs": true, "grabbing": true, "eat": true, "eats": true,
		"eating": true, "gather": true, "gathers": true, "gathering": true, "save": true, "saves": true,
		"saving": true, "find": true, "finds": true, "finding": true, "chase": true, "chases": true,
		"chasing": true, "pop": true, "pops": true, "popping": true, "tap": true, "taps": true,
	}
	ideaDodgeVerbs = map[string]bool{
		"dodge": true, "dodges": true, "dodging": true, "avoid": true, "avoids": true,
		"avoiding": true, "escape": true, "escapes": true, "escaping": true, "evade": true,
		"evades": true, "evading": true, "flee": true, "flees": true, "fleeing": true,
		"survive": true, "survives": true, "surviving": true, "never": true,
	}
	// Words that never name a thing in the game, and words that end a
	// noun phrase.
	ideaStop = map[string]bool{
		"a": true, "an": true, "the": true, "my": true, "our": true, "some": true, "lots": true,
		"of": true, "all": true, "every": true, "many": true, "game": true, "games": true,
		"where": true, "who": true, "that": true, "which": true, "is": true, "are": true, "i": true,
		"you": true, "we": true, "want": true, "make": true, "lets": true, "let": true, "me": true,
		"about": true, "help": true, "helps": true, "helping": true, "have": true, "has": true,
		"to": true, "it": true, "its": true, "can": true, "must": true, "should": true, "will": true,
		"try": true, "tries": true, "trying": true, "falling": true, "flying": true, "little": true,
		"big": true, "giant": true, "tiny": true, "cute": true, "super": true, "very": true,
		"please": true, "like": true, "play": true, "plays": true, "playing": true, "as": true,
		"get": true, "gets": true, "getting": true, "go": true, "goes": true, "out": true,
		"up": true, "down": true, "around": true, "away": true, "stay": true, "stays": true,
		"run": true, "runs": true, "running": true, "jump": true, "jumps": true, "jumping": true,
		"swim": true, "swims": true, "swimming": true, "small": true, "short": true,
	}
	// Words for the journey itself, and for making one.
	ideaTrip = map[string]bool{
		"adventure": true, "adventures": true, "quest": true, "journey": true, "expedition": true, "voyage": true,
	}
	ideaExplore = map[string]bool{"explore": true, "explores": true, "exploring": true}
	ideaBreak   = map[string]bool{
		"and": true, "while": true, "but": true, "from": true, "in": true, "on": true, "with": true,
		"without": true, "at": true, "into": true, "under": true, "over": true, "before": true,
		"after": true, "then": true, "or": true, "for": true, "by": true, "so": true, "until": true,
		"when": true, "if": true, "who": true, "that": true, "which": true, "where": true,
	}
)

// IdeaElements turns an idea typed without a picture ("a cat who catches
// fish and dodges crabs") into the elements SPEC needs, in the order the
// Heuristic gives them roles: the hero first, then what it catches, then
// what it dodges. It is deterministic and model-free, so a game can be
// made from words alone with every paid model switched off. Labels are
// the creator's own words; ART draws them as procedural sprites.
func IdeaElements(idea string) []model.Element {
	words := ideaCast(ideaWords(idea))
	hero, goodie, hazard := "", "", ""
	firstVerb := -1
	for i, w := range words {
		if ideaCatchVerbs[w] || ideaDodgeVerbs[w] {
			if firstVerb < 0 {
				firstVerb = i
			}
			phrase := ideaPhrase(words[i+1:])
			if phrase == "" {
				continue
			}
			if ideaCatchVerbs[w] && goodie == "" && phrase != hazard {
				goodie = phrase
			} else if ideaDodgeVerbs[w] && hazard == "" && phrase != goodie {
				hazard = phrase
			}
		}
	}
	if firstVerb >= 0 {
		hero = ideaLastPhrase(words[:firstVerb])
	}
	if firstVerb < 0 || hero == "" {
		// No verb to go by: the first things named take the roles in order.
		var nouns []string
		for _, w := range words {
			if w != "," && !ideaStop[w] && !ideaBreak[w] && !ideaCatchVerbs[w] && !ideaDodgeVerbs[w] {
				nouns = append(nouns, w)
			}
		}
		pick := func(skip ...string) string {
			for _, n := range nouns {
				used := false
				for _, s := range skip {
					if s != "" && strings.Contains(s, n) {
						used = true
					}
				}
				if !used {
					return n
				}
			}
			return ""
		}
		if hero == "" {
			hero = pick(goodie, hazard)
		}
		if firstVerb < 0 {
			goodie = pick(hero)
			hazard = pick(hero, goodie)
		}
	}
	if hero == "" {
		hero = "hero"
	}
	els := []model.Element{ideaElement(1, hero, "character")}
	if goodie != "" && goodie != hero {
		els = append(els, ideaElement(len(els)+1, goodie, "prop"))
	}
	if hazard != "" && hazard != hero && hazard != goodie {
		if goodie == "" {
			// Keep the role order: something to catch comes before the hazard.
			els = append(els, ideaElement(len(els)+1, "star", "prop"))
		}
		els = append(els, ideaElement(len(els)+1, hazard, "prop"))
	}
	return els
}

// ideaCast leaves out the words that say where an adventure goes and not
// who is in it: "a fox on a snowy adventure" is about a fox, and "a girl
// explores the sea" about a girl. They still choose the genre and the place.
func ideaCast(words []string) []string {
	ends := func(w string) bool { return w == "," || ideaBreak[w] || ideaCatchVerbs[w] || ideaDodgeVerbs[w] }
	var out []string
	for i := 0; i < len(words); i++ {
		switch w := words[i]; {
		case ideaTrip[w]:
			from := len(out)
			for from > 0 && !ends(out[from-1]) {
				from--
			}
			if from > 1 && (out[from-1] == "on" || out[from-1] == "in" || out[from-1] == "for") {
				out = out[:from-1]
			}
		case ideaExplore[w] && len(out) > 0:
			for i+1 < len(words) && !ends(words[i+1]) {
				i++
			}
		default:
			out = append(out, w)
		}
	}
	return out
}

func ideaElement(n int, label, kind string) model.Element {
	return model.Element{
		ID:          fmt.Sprintf("el_%d", n),
		Label:       label,
		Kind:        kind,
		Description: fmt.Sprintf("the %s from the creator's idea", label),
	}
}

// ideaWords lowercases the idea and keeps letters, digits and apostrophes
// inside words, so "Cat's" stays one word and punctuation splits phrases.
func ideaWords(idea string) []string {
	r := []rune(idea)
	if len(r) > MaxIdeaRunes {
		r = r[:MaxIdeaRunes]
	}
	var out []string
	var cur strings.Builder
	flush := func(brk bool) {
		if cur.Len() > 0 {
			out = append(out, strings.Trim(cur.String(), "'"))
			cur.Reset()
		}
		if brk && len(out) > 0 && out[len(out)-1] != "," {
			out = append(out, ",")
		}
	}
	for _, c := range r {
		switch {
		case unicode.IsLetter(c) || unicode.IsDigit(c) || c == '\'':
			cur.WriteRune(unicode.ToLower(c))
		case unicode.IsSpace(c):
			flush(false)
		default:
			flush(true)
		}
	}
	flush(false)
	return out
}

// ideaPhrase reads the noun phrase that starts a run of words: up to two
// content words before the next break.
func ideaPhrase(words []string) string {
	var got []string
	for _, w := range words {
		if w == "," || ideaBreak[w] || ideaCatchVerbs[w] || ideaDodgeVerbs[w] {
			if len(got) > 0 {
				break
			}
			if w == "," || ideaCatchVerbs[w] || ideaDodgeVerbs[w] {
				break
			}
			continue
		}
		if ideaStop[w] {
			if len(got) > 0 {
				break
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

// ideaLastPhrase reads the noun phrase that ends a run of words, which is
// where the hero sits in "a brave little cat who catches fish".
func ideaLastPhrase(words []string) string {
	var got []string
	for i := len(words) - 1; i >= 0; i-- {
		w := words[i]
		if w == "," || ideaBreak[w] || ideaStop[w] {
			if len(got) > 0 {
				break
			}
			continue
		}
		got = append([]string{w}, got...)
		if len(got) == 2 {
			break
		}
	}
	return ideaLabel(got)
}

func ideaLabel(words []string) string {
	s := strings.Join(words, " ")
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return strings.TrimSpace(s)
}
