package templates

import (
	"slices"
	"strings"
	"testing"
)

// Whatever a picture shows, what goes with it can really be picked, for a
// way to play that has room for it, and makes a game.
func TestWhatGoesWithAPictureCanBePlayed(t *testing.T) {
	ids, words := map[string]bool{}, map[string]string{}
	questions := map[string]Question{}
	for _, q := range Questions() {
		questions[q.ID] = q
	}
	for _, s := range Subjects() {
		if ids[s.ID] || len(s.Words) == 0 {
			t.Errorf("%s is repeated or has no words", s.ID)
		}
		ids[s.ID] = true
		for _, w := range s.Words {
			if was, dup := words[w]; dup && was != s.ID || w != strings.ToLower(w) || strings.Contains(w, "_") {
				t.Errorf("%s: the word %q is also in %q or not plain", s.ID, w, was)
			}
			words[w] = s.ID
		}
		for id, answers := range s.Goes {
			if len(answers) == 0 {
				t.Errorf("%s: nothing for %s", s.ID, id)
			}
			for i, a := range answers {
				if !slices.ContainsFunc(questions[id].Choices, func(c Answer) bool { return c.ID == a }) || slices.Index(answers, a) != i {
					t.Errorf("%s: %s offers no %q, or it is there twice", s.ID, id, a)
				}
			}
		}
		for _, id := range []string{"play", "pack", "hero", "catch", "dodge", "meet", "trail", "surprise", "style"} {
			if len(s.Goes[id]) == 0 {
				t.Errorf("%s says nothing about %s", s.ID, id)
			}
		}
		for _, play := range s.Goes["play"] {
			for _, pack := range s.Goes["pack"] {
				p := Pick{Play: play, Pack: pack, Hero: s.Goes["hero"][0], Catch: s.Goes["catch"][:min(2, len(s.Goes["catch"]))],
					Dodge: s.Goes["dodge"][:1], Trail: s.Goes["trail"], Meet: s.Goes["meet"], Surprise: s.Goes["surprise"][0]}
				if r := made(t, p, ""); r.Mechanic() != play {
					t.Errorf("%s: %s plays %s", s.ID, play, r.Mechanic())
				}
			}
		}
	}
	if len(ids) < 40 {
		t.Errorf("only %d subjects", len(ids))
	}
}

// Every way to play has words for a creator's own cast, and a title that
// works when nobody named the hero.
func TestEveryWayToPlayHasWordsForAnyCast(t *testing.T) {
	left := strings.NewReplacer("{hero}", "", "{catch}", "", "{dodge}", "", "{place}", "", "{Hero}", "", "{Catch}", "", "{Dodge}", "", "{Place}", "", "{Thing}", "", "{Spot}", "")
	for _, play := range Plays {
		line := LineFor(play)
		if !strings.Contains(line.Pitch, "{hero}") || len(line.Titles) < 3 {
			t.Errorf("%s has too few words: %+v", play, line)
		}
		if !slices.ContainsFunc(line.Titles, func(s string) bool { return !strings.Contains(s, "{Hero}") }) {
			t.Errorf("%s has no title for a hero without a name", play)
		}
		for _, s := range append([]string{line.Pitch}, line.Titles...) {
			if strings.ContainsAny(left.Replace(s), "{}") || len(left.Replace(s)) > 45 && s != line.Pitch {
				t.Errorf("%s: %q has an unknown slot or is too long", play, s)
			}
		}
	}
	for _, p := range Packs() {
		if PlaceOf(p.ID) == "" {
			t.Errorf("%s is nowhere", p.ID)
		}
	}
	for _, q := range Questions() {
		for _, a := range q.Choices {
			if (q.ID == "level" || q.ID == "surprise" || q.ID == "progress") && !strings.Contains(Own(q.ID, a.ID), "{hero}") {
				t.Errorf("%s %s says nothing about the hero", q.ID, a.ID)
			}
			if q.Step == "cast" && q.ID != "trail" && Many(a.ID) == "" {
				t.Errorf("%s has no plural", a.ID)
			}
		}
	}
}
