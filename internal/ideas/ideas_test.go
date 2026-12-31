package ideas

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"doodlequest/internal/recipe"
	"doodlequest/internal/templates"
)

var ctx = context.Background()

func library(t *testing.T) *Library {
	t.Helper()
	l, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func newest(l *Library) time.Time {
	var at time.Time
	for _, o := range l.Observations {
		if o.Read.After(at) {
			at = o.Read.Time
		}
	}
	return at
}

// The library that ships has a dated source for every claim, and every
// idea in it can be made.
func TestTheShippedLibraryIsSound(t *testing.T) {
	l := library(t)
	if problems := l.Check(ctx); len(problems) > 0 {
		t.Fatal(strings.Join(problems, "\n"))
	}
	if len(l.Ideas) < 6 {
		t.Fatalf("only %d ideas", len(l.Ideas))
	}
	for _, d := range l.Ideas {
		if len(d.Sources) == 0 || d.Title == "" || d.Pitch == "" || d.Why == "" {
			t.Errorf("idea %s says too little: %+v", d.ID, d)
		}
	}
	for _, d := range Starters() {
		if _, _, err := Build(ctx, d.Template, d.Style); err != nil {
			t.Errorf("starter %s: %v", d.ID, err)
		}
	}
}

// A site whose terms bar collecting is never read, whatever the address,
// and nothing can be written down from it. Neither is an unknown site or
// one meant for people.
func TestOnlyOpenSourcesAreReadByMachine(t *testing.T) {
	l := library(t)
	for _, addr := range []string{"https://poki.com/en/g/x", "https://www.poki.com/", "https://www.crazygames.com/hot", "https://itch.io/games",
		"https://www.pocketgamer.biz/x", "https://unknown.example/", "http://wikimedia.org/x", "https://evilwikimedia.org/x", "https://wikimedia.org.evil.example/"} {
		if l.MayRead(addr) == nil {
			t.Errorf("a program may read %s", addr)
		}
	}
	if err := l.MayRead(wikimediaAPI); err != nil {
		t.Error(err)
	}
	day := Day(newest(l))
	for _, id := range []string{"poki", "crazygames"} {
		s, _ := l.source(id)
		if s.Access != AccessNo {
			t.Errorf("%s is marked %q", id, s.Access)
		}
		if err := l.Add(Observation{Trait: "play:sort", Source: id, URL: "https://" + s.Host + "/x", Claim: "x", Published: day, Read: day, Strength: 1}); err == nil {
			t.Errorf("a claim from %s was kept", id)
		}
	}
}

func small() *Library {
	day := func(s string) Date { d, _ := time.Parse(dateLayout, s); return Day(d) }
	o := func(trait, source, origin string, strength int, published string) Observation {
		return Observation{Trait: trait, Source: source, Origin: origin, URL: "https://" + source + ".example/" + trait, Claim: "c", Published: day(published), Read: day("2026-12-24"), Strength: strength}
	}
	src := func(id string) Source {
		return Source{ID: id, Name: id, Host: id + ".example", Access: AccessPerson, Weight: 0.6, Rule: "r", Checked: day("2026-12-24")}
	}
	return &Library{
		Sources: []Source{src("a"), src("b"), src("c")},
		Traits: []Trait{
			{ID: "play:one", Kind: KindPlay, Name: "One", Reason: "One is big", Plays: []string{"catch"}},
			{ID: "play:two", Kind: KindPlay, Name: "Two", Reason: "Two is big", Plays: []string{"pop"}},
			{ID: "play:board", Kind: KindPlay, Name: "Board", Reason: "Boards are big", Needs: "a board"},
			{ID: "theme:sea", Kind: KindTheme, Name: "Sea", Pack: "ocean", Plays: []string{"catch", "pop"}},
			{ID: "style:soft", Kind: KindStyle, Name: "Soft", Styles: []string{"cozy"}},
		},
		Observations: []Observation{
			o("play:one", "a", "", 3, "2026-12-24"), o("play:one", "b", "", 3, "2026-12-24"), o("play:one", "c", "a", 3, "2026-12-24"),
			o("play:two", "a", "", 3, "2026-09-25"), o("play:board", "a", "", 3, "2026-12-24"),
			o("theme:sea", "a", "", 3, "2026-12-24"), o("style:soft", "b", "", 1, "2026-12-24"),
		},
	}
}

// Independent sources add up, a study quoted twice counts once, and a
// claim fades by half in ninety days.
func TestScoring(t *testing.T) {
	l, now := small(), time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	if got := l.Score("play:one", now); got != 0.84 { // 1 - 0.4*0.4
		t.Errorf("two sources and an echo score %v", got)
	}
	if got := l.Score("play:two", now); got != 0.3 {
		t.Errorf("a ninety-day-old claim scores %v", got)
	}
	if l.Score("play:one", now.AddDate(1, 0, 0)) > 0.1 {
		t.Error("a year-old claim still counts")
	}
}

func TestProposalsWaitForAPersonAndKeepTheirAnswer(t *testing.T) {
	l, now := small(), time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	fresh, err := l.Propose(ctx, now)
	if err != nil || len(fresh) != 2 {
		t.Fatalf("%v %+v", err, fresh)
	}
	if fresh[0].ID != "catch-sea-cozy" || fresh[1].Template.Play != "pop" {
		t.Fatalf("order: %s, %s", fresh[0].ID, fresh[1].ID)
	}
	if got := Rank(l.Ideas, Taste{}, nil, now, 6); len(got) != 0 {
		t.Fatalf("an unreviewed idea was served: %+v", got)
	}
	if w := l.Wanted(now); len(w) != 1 || w[0].ID != "play:board" {
		t.Fatalf("wanted %+v", w)
	}
	if err := l.SetStatus(ctx, fresh[0].ID, Approved, now); err != nil {
		t.Fatal(err)
	}
	if l.SetStatus(ctx, "nope", Approved, now) == nil {
		t.Error("an unknown idea was approved")
	}
	later := now.AddDate(0, 0, 30)
	if _, err := l.Propose(ctx, later); err != nil {
		t.Fatal(err)
	}
	if d := l.Ideas[0]; d.Status != Approved || d.Trend >= fresh[0].Trend || d.Scored != Day(later) {
		t.Fatalf("approved idea after another round: %+v", d)
	}
	// Its trend gone, an approved idea stays until a person retires it, and
	// one nobody reviewed goes.
	l.Observations = nil
	if _, err := l.Propose(ctx, later); err != nil || len(l.Ideas) != 1 {
		t.Fatalf("%v %+v", err, l.Ideas)
	}
	again := library(t)
	at := newest(again)
	first, _ := again.Propose(ctx, at)
	second, _ := again.Propose(ctx, at)
	if len(first) == 0 || !reflect.DeepEqual(first, second) {
		t.Error("the same observations gave different ideas")
	}
}

func TestSaveAndLoad(t *testing.T) {
	l, dir := library(t), t.TempDir()
	for _, f := range []string{"sources.json", "traits.json"} {
		raw, _ := embedded.ReadFile("data/" + f)
		if err := os.WriteFile(filepath.Join(dir, f), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil || !reflect.DeepEqual(got, l) {
		t.Fatalf("a saved library read back differs: %v", err)
	}
}

// approvedPool is the shipped ideas as they will be once reviewed.
func approvedPool(t *testing.T) []Idea {
	pool := slices.Clone(library(t).Ideas)
	for i := range pool {
		pool[i].Status = Approved
	}
	return append(pool, Starters()...)
}

func liked(play, pack, style string, now time.Time) []Signal {
	return []Signal{{Game: "g1", Traits: GameTraits{play, pack, style}, Kind: "completion", At: now},
		{Game: "g1", Traits: GameTraits{play, pack, style}, Kind: "save", At: now}}
}

func TestRankingFollowsThePerson(t *testing.T) {
	pool, now := approvedPool(t), newest(library(t))
	stranger := Rank(pool, Taste{}, nil, now, 6)
	if len(stranger) != 6 || strings.HasPrefix(stranger[0].ID, "starter-") || !strings.HasPrefix(stranger[0].Reason, "Popular now") {
		t.Fatalf("a stranger sees %+v", stranger)
	}
	plays := map[string]int{}
	for _, s := range stranger {
		plays[s.Template.Play]++
	}
	if len(plays) < 3 {
		t.Errorf("a stranger's list is all alike: %v", plays)
	}

	sorter := Learn(liked("sort", "snack", "cozy", now), now)
	got := Rank(pool, sorter, nil, now, 6)
	if got[0].Template.Play != "sort" || !strings.Contains(got[0].Reason, "sort it") {
		t.Errorf("someone who likes sorting sees %s first: %s", got[0].ID, got[0].Reason)
	}
	if got[2].Template.Play == "sort" || !strings.HasPrefix(got[2].Reason, "Something new") {
		t.Errorf("third is %s: %s", got[2].ID, got[2].Reason)
	}

	// Quitting and "not interested" push a way to play down.
	var no []Signal
	for i := range 3 {
		no = append(no, Signal{Game: fmt.Sprint(i), Traits: GameTraits{Play: "run"}, Kind: "not_interested"})
	}
	for _, s := range Rank(pool, Learn(no, now), nil, now, 4) {
		if s.Template.Play == "run" {
			t.Errorf("%s is offered to someone who turned lanes down", s.ID)
		}
	}
	for _, s := range Rank(pool, Taste{Muted: []string{"Garden"}}, nil, now, 12) {
		if s.Template.Pack == "garden" {
			t.Errorf("%s is set in a muted world", s.ID)
		}
	}
	// What other people finish counts when nothing else decides.
	pop := Rank(pool, Taste{}, Popular{"wander": 1}, now, 1)
	if pop[0].Template.Play != "wander" {
		t.Errorf("a favorite here is not offered: %s", pop[0].ID)
	}
}

func TestTasteIsBoundedAndFades(t *testing.T) {
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	var many []Signal
	for range 200 {
		many = append(many, Signal{Game: "one", Traits: GameTraits{Play: "pop"}, Kind: "replay", At: now})
	}
	many = append(many, liked("quest", "ocean", "", now)...)
	t1 := Learn(many, now)
	if t1.Plays["pop"] > t1.Plays["quest"] {
		t.Errorf("one game played over and over drowns the rest: %v", t1.Plays)
	}
	if old := Learn(liked("quest", "ocean", "", now.AddDate(-1, 0, 0)), now); old.Plays["quest"] > 0.05 {
		t.Errorf("a taste from a year ago still counts %v", old.Plays)
	}
	if Learn(nil, now).Known() || (Taste{}).Known() {
		t.Error("no history reads as a taste")
	}
	if got := Prefer(map[string]float64{"a": 0.2, "b": -0.4, "c": 0.7}, []string{"a", "b", "c", "d"}); !slices.Equal(got, []string{"c", "a"}) {
		t.Errorf("prefers %v", got)
	}
}

func TestTraitsOfARecipe(t *testing.T) {
	r, _, err := Build(ctx, templates.Pick{Play: "sort", Pack: "snack"}, "cozy")
	if err != nil {
		t.Fatal(err)
	}
	if got := TraitsOf(r); got != (GameTraits{"sort", "snack", "cozy"}) {
		t.Errorf("%+v", got)
	}
	if TraitsOf(nil) != (GameTraits{}) || TraitsOf(&recipe.Recipe{Genre: "gone"}).Play != "" {
		t.Error("an unknown game has traits")
	}
	if _, _, err := Build(ctx, templates.Pick{Play: "sort", Pack: "snack"}, "nope"); err == nil {
		t.Error("an unknown look was built")
	}
}

// The gatherer names itself, asks one thing at a time, and turns growth in
// readers into a dated observation; what it cannot read is reported.
func TestGather(t *testing.T) {
	l, now := library(t), time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if !strings.HasPrefix(r.UserAgent(), "idea-learner/") {
			t.Errorf("user agent %q", r.UserAgent())
		}
		if strings.Contains(r.URL.Path, "Endless_runner") {
			http.NotFound(w, r)
			return
		}
		type item struct {
			Timestamp string `json:"timestamp"`
			Views     int    `json:"views"`
		}
		var items []item
		for d := now.AddDate(0, 0, -2-recentDays-baseDays+1); !d.After(now.AddDate(0, 0, -2)); d = d.AddDate(0, 0, 1) {
			v := 100
			if strings.Contains(r.URL.Path, "Cozy_game") && !d.Before(now.AddDate(0, 0, -2-recentDays+1)) {
				v = 160
			}
			items = append(items, item{d.Format("20060102") + "00", v})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}))
	defer srv.Close()
	g := NewGatherer("")
	g.Base, g.Pause = srv.URL, 0
	before := len(l.Observations)
	added, notes, err := l.Gather(ctx, g, now)
	if err != nil || added != 1 || len(l.Observations) != before+1 {
		t.Fatalf("added %d, %v, %v", added, notes, err)
	}
	o := l.Observations[before]
	if o.Trait != "style:cozy" || o.Strength != 3 || o.Published.String() != "2026-12-22" || !strings.Contains(o.Claim, "+60%") {
		t.Errorf("%+v", o)
	}
	if !strings.Contains(strings.Join(notes, "\n"), "Endless_runner: no figures") {
		t.Errorf("notes %v", notes)
	}
	if len(asked) != 6 || !strings.HasSuffix(asked[0], "/daily/20260902/20261222") {
		t.Errorf("asked %v", asked)
	}
	if problems := l.Check(ctx); len(problems) > 0 {
		t.Error(problems)
	}
	// Again, it refreshes rather than repeats.
	if _, _, err := l.Gather(ctx, g, now.AddDate(0, 0, 0)); err != nil || len(l.Observations) != before+1 {
		t.Errorf("%v, %d observations", err, len(l.Observations))
	}
}

// The kinds of adventure are offered as popular as they are: in the order of
// their scores on the day they were last looked up. Those that nobody ranks
// come after, and the gentle one last.
func TestAdventuresAreInOrderOfPopularity(t *testing.T) {
	l, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	read := Date{}
	for _, o := range l.Observations {
		if strings.HasPrefix(o.Trait, KindAdventure+":") && o.Read.After(read.Time) {
			read = o.Read
		}
	}
	var want []string
	for _, s := range l.Scored(KindAdventure, read.Time) {
		t.Logf("%.3f %s", s.Score, s.ID)
		want = append(want, strings.TrimPrefix(s.ID, KindAdventure+":"))
	}
	if len(want) < 6 {
		t.Fatalf("only %v have sources", want)
	}
	got := recipe.AdventureIDs
	if !slices.Equal(got[:len(want)], want) || got[len(got)-1] != recipe.Friends {
		t.Errorf("offered as %v, but popular as %v", got, want)
	}
	for _, id := range got {
		if _, ok := l.trait(KindAdventure + ":" + id); !ok {
			t.Errorf("nothing says why %s is offered", id)
		}
	}
}
