package api

import (
	"context"
	"net/http"
	"slices"

	"doodlequest/internal/templates"
)

// A Leaning nudges what the guided flow recommends toward one answer: a
// theme that is popular now, or a way to play this person keeps coming
// back to. It never decides. The client scores every answer from what the
// creator added and adds leanings on top, and one thing seen in one picture
// outweighs a full leaning.
type Leaning struct {
	// Question and Answer are IDs from GET /v1/templates, such as "play"
	// and "quest", or "pack" and "ocean".
	Question string `json:"question"`
	Answer   string `json:"answer"`
	// Weight is from 0 to 1.
	Weight float64 `json:"weight"`
	// Because is shown to the creator when the leaning settles an answer,
	// as in "You like adventures". Optional, at most 60 characters.
	Because string `json:"because,omitempty"`
}

// LeaningSource is the one place where ideas from elsewhere or a person's
// own history reach the recommendation. userID is the verified caller, ""
// when nobody is signed in. It is called for every GET /v1/templates, so it
// must answer from memory; an error is for the source to log, and nil is
// always a fine answer.
type LeaningSource interface {
	Leanings(ctx context.Context, userID string) []Leaning
}

// SetLeaningSource plugs a source in. Without one nothing leans.
func (s *Server) SetLeaningSource(src LeaningSource) { s.leanings = src }

const (
	maxLeanings       = 24
	maxLeaningBecause = 60
)

// leaningsFor returns the caller's leanings that name a real answer, with
// weights kept in range, so a source can never break a client.
func (s *Server) leaningsFor(r *http.Request) []Leaning {
	if s.leanings == nil {
		return nil
	}
	questions := templates.Questions()
	var out []Leaning
	for _, l := range s.leanings.Leanings(r.Context(), userID(r)) {
		known := slices.ContainsFunc(questions, func(q templates.Question) bool {
			return q.ID == l.Question && slices.ContainsFunc(q.Choices, func(a templates.Answer) bool { return a.ID == l.Answer })
		})
		if !known || !(l.Weight > 0) || len(out) == maxLeanings {
			continue
		}
		l.Weight = min(l.Weight, 1)
		if runes := []rune(l.Because); len(runes) > maxLeaningBecause || blockedWords(l.Because) {
			l.Because = ""
		}
		out = append(out, l)
	}
	return out
}
