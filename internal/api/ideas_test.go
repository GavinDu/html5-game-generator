package api

import (
	"net/http"
	"testing"
	"time"

	"doodlequest/internal/ideas"
)

func getIdeas(t *testing.T, srv *Server, query, user string) ideasView {
	t.Helper()
	rec := do(t, srv, "GET", "/v1/ideas"+query, nil, user)
	if rec.Code != http.StatusOK {
		t.Fatalf("ideas %d %s", rec.Code, rec.Body.String())
	}
	var v ideasView
	decode(t, rec, &v)
	return v
}

func approvedServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("DQ_SOCIAL_STATE_FILE", t.TempDir()+"/state.json")
	t.Setenv("DQ_SOCIAL_EVENTS_FILE", t.TempDir()+"/events.jsonl")
	srv := newGenServer(fakeCreative{})
	l, err := ideas.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	srv.ideaPool = ideas.Starters()
	for _, d := range l.Ideas {
		d.Status = ideas.Approved
		srv.ideaPool = append(srv.ideaPool, d)
	}
	return srv
}

// An idea nobody reviewed is never served; starters are there regardless.
func TestOnlyReviewedIdeasAreServed(t *testing.T) {
	for _, d := range servedIdeas() {
		if d.Status != ideas.Approved {
			t.Errorf("%s is served as %s", d.ID, d.Status)
		}
	}
	if len(servedIdeas()) < len(ideas.Starters()) {
		t.Error("the starters are missing")
	}
}

// Signed out, the list is what is popular and names no one's taste, even
// when events without an account were recorded.
func TestIdeasForASignedOutPerson(t *testing.T) {
	srv := approvedServer(t)
	t.Setenv("DQ_ALLOW_INSECURE_USER_ID", "false")
	t.Setenv("DQ_AUTH_HMAC_SECRET", "test-secret")
	srv.events = append(srv.events, socialEvent{GameID: "g", Kind: "completion", CreatedAt: time.Now()})
	v := getIdeas(t, srv, "", "")
	if len(v.Ideas) != defaultIdeas || v.Personal || len(v.Likes.Plays) != 0 {
		t.Fatalf("%+v", v)
	}
	if rec := do(t, srv, "GET", "/v1/ideas?limit=99", nil, ""); rec.Code != http.StatusBadRequest {
		t.Errorf("limit 99: %d", rec.Code)
	}
}

// What a person made and finished shapes their list and nobody else's, an
// idea can be made as it is served, and a fresh start forgets.
func TestIdeasFollowWhatAPersonDid(t *testing.T) {
	srv := approvedServer(t)
	first := getIdeas(t, srv, "?limit=20", "kid-1")
	if first.Personal {
		t.Fatal("someone new has a taste")
	}
	var sorting ideaView
	for _, d := range first.Ideas {
		if rec := do(t, srv, "GET", d.Backdrop, nil, "kid-1"); rec.Code != http.StatusOK {
			t.Errorf("%s has no scene: %d", d.ID, rec.Code)
		}
		if rec := do(t, srv, "GET", d.Hero, nil, "kid-1"); rec.Code != http.StatusOK {
			t.Errorf("%s has no hero: %d", d.ID, rec.Code)
		}
		if d.Play.ID == "sort" {
			sorting = d
		}
	}
	game, _ := makeFrom(t, srv, srv.store, map[string]any{"template": sorting.Template, "style": sorting.Style})
	if game.Title != sorting.Title || game.Recipe.Mechanic() != "sort" {
		t.Fatalf("%s made %q", sorting.ID, game.Title)
	}
	srv.recordSocialPlay("kid-1", game.ID)
	srv.recordSocialCompletion("kid-1", game.ID, 20000)
	v := getIdeas(t, srv, "", "kid-1")
	if !v.Personal || v.Ideas[0].Play.ID != "sort" || len(v.Likes.Plays) != 1 || v.Likes.Plays[0] != "sort" {
		t.Fatalf("after a sorting game: %+v %+v", v.Likes, v.Ideas[0])
	}
	if other := getIdeas(t, srv, "", "kid-2"); other.Personal {
		t.Error("someone else's play became this person's taste")
	}
	if rec := do(t, srv, "DELETE", "/v1/users/me/preferences", nil, "kid-1"); rec.Code != http.StatusOK {
		t.Fatalf("reset %d", rec.Code)
	}
	if getIdeas(t, srv, "", "kid-1").Personal {
		t.Error("a fresh start still remembers")
	}
}

// How many people finish a way to play counts only from five people up.
func TestPopularNeedsFivePeople(t *testing.T) {
	srv := approvedServer(t)
	game, _ := makeFrom(t, srv, srv.store, map[string]any{"template": map[string]any{"play": "wander", "pack": "snow"}})
	for i, who := range []string{"a", "b", "c", "d", "e"} {
		if _, pop := srv.taste(t.Context(), "", time.Now()); len(pop) != 0 {
			t.Fatalf("%d people make a favorite: %v", i, pop)
		}
		srv.recordSocialCompletion(who, game.ID, 1000)
		srv.recordSocialCompletion(who, game.ID, 1000)
	}
	if _, pop := srv.taste(t.Context(), "", time.Now()); pop["wander"] != 1 {
		t.Errorf("five people: %v", pop)
	}
}

// The learner's leanings are real answers, light ones, strongest first: a
// favorite before something popular, and nothing a person turned down.
func TestIdeaLeanings(t *testing.T) {
	srv := approvedServer(t)
	srv.SetLeaningSource(srv.IdeaLeanings())
	read := func(user string) map[string][]Leaning {
		var v templatesView
		decode(t, do(t, srv, "GET", "/v1/templates", nil, user), &v)
		out := map[string][]Leaning{}
		for _, l := range v.Leanings {
			if l.Weight > 1 || l.Because == "" {
				t.Errorf("leaning %+v", l)
			}
			out[l.Question] = append(out[l.Question], l)
		}
		return out
	}
	if l := read("kid-1"); l["play"][0].Because != "Popular now" || l["play"][0].Weight > popularLeaning {
		t.Errorf("someone new leans %+v", l["play"])
	}
	liked, _ := makeFrom(t, srv, srv.store, map[string]any{"style": "cozy", "template": map[string]any{"play": "wander", "pack": "ocean"}})
	srv.recordSocialCompletion("kid-1", liked.ID, 1000)
	hated, _ := makeFrom(t, srv, srv.store, map[string]any{"template": map[string]any{"play": "run", "pack": "space"}})
	hated.OwnerID = "someone-else"
	srv.store.UpdateGame(hated)
	srv.notInterested["kid-3"] = map[string]bool{hated.ID: true}
	for _, l := range read("kid-3")["play"] {
		if l.Answer == "run" {
			t.Errorf("a way to play someone turned down leans %+v", l)
		}
	}
	l := read("kid-1")
	if p := l["play"][0]; p.Answer != "wander" || p.Because != "You like this way to play" || l["pack"][0].Answer != "ocean" || l["style"][0].Answer != "cozy" {
		t.Errorf("a taste leans %+v", l)
	}
}
