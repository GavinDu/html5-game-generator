package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

type activityReply struct {
	Activity []activityItem `json:"activity"`
	Unread   int            `json:"unread_count"`
	Next     string         `json:"next_cursor"`
}

func readActivity(t *testing.T, srv *Server, query, user string) activityReply {
	t.Helper()
	rec := do(t, srv, "GET", "/v1/users/me/activity"+query, nil, user)
	if rec.Code != http.StatusOK {
		t.Fatalf("activity%s: %d %s", query, rec.Code, rec.Body.String())
	}
	var out activityReply
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func mustDo(t *testing.T, srv *Server, method, path string, body any, user string) {
	t.Helper()
	if rec := do(t, srv, method, path, body, user); rec.Code >= 300 {
		t.Fatalf("%s %s as %s: %d %s", method, path, user, rec.Code, rec.Body.String())
	}
}

func kinds(items []activityItem) string {
	out := []string{}
	for _, item := range items {
		out = append(out, item.Kind+":"+item.Actor.ID)
	}
	return strings.Join(out, " ")
}

func activityGameFixture(id, title, owner string) *model.Game {
	return &model.Game{ID: id, Title: title, OwnerID: owner, Status: model.GameReady,
		Visibility: model.VisibilityPublic, ModerationStatus: "approved", CreatedAt: time.Now().UTC()}
}

func useActivityState(t *testing.T) {
	t.Helper()
	t.Setenv("DQ_AUTH_HMAC_SECRET", "")
	t.Setenv("DQ_ALLOW_INSECURE_USER_ID", "true")
	t.Setenv("DQ_SOCIAL_STATE_FILE", filepath.Join(t.TempDir(), "social-state.json"))
	t.Setenv("DQ_SOCIAL_EVENTS_FILE", filepath.Join(t.TempDir(), "social-events.jsonl"))
}

// exerciseActivity runs one creator's inbox end to end. It is shared by
// the file-backed and the PostgreSQL-backed server, which must agree.
func exerciseActivity(t *testing.T, st *store.MemoryStore, srv *Server, run string) {
	mika, juno, otto, rae := "mika"+run, "juno"+run, "otto"+run, "rae"+run
	gameID := "bunny" + run
	st.CreateGame(activityGameFixture(gameID, "Bunny", mika))
	st.CreateGame(activityGameFixture("other"+run, "Other", juno))
	mustDo(t, srv, "PUT", "/v1/users/me/profile", map[string]string{"display_name": "Juno Plays"}, juno)

	if got := readActivity(t, srv, "", mika); len(got.Activity) != 0 || got.Unread != 0 || got.Activity == nil {
		t.Fatalf("a new creator's inbox should be an empty list, got %+v", got)
	}

	mustDo(t, srv, "POST", "/v1/games/"+gameID+"/reactions", map[string]string{"reaction": "like"}, juno)
	mustDo(t, srv, "POST", "/v1/games/"+gameID+"/comments", map[string]string{"body": strings.Repeat("é", 400)}, otto)
	mustDo(t, srv, "POST", "/v1/users/"+mika+"/follow", nil, rae)
	// None of these are activity for Mika: her own like and comment, and a
	// like on somebody else's game.
	mustDo(t, srv, "POST", "/v1/games/"+gameID+"/reactions", map[string]string{"reaction": "love"}, mika)
	mustDo(t, srv, "POST", "/v1/games/"+gameID+"/comments", map[string]string{"body": "thanks!"}, mika)
	mustDo(t, srv, "POST", "/v1/games/other"+run+"/reactions", map[string]string{"reaction": "like"}, otto)

	remix := activityGameFixture("remix"+run, "Remix: Bunny", otto)
	published := time.Now().UTC()
	remix.PublishedAt, remix.PublishedVersion, remix.RemixParentID = &published, 1, gameID
	st.CreateGame(remix)
	pending := activityGameFixture("pending"+run, "Not approved yet", otto)
	pending.RemixParentID, pending.ModerationStatus = gameID, "pending"
	st.CreateGame(pending)

	got := readActivity(t, srv, "", mika)
	want := "remix:" + otto + " follow:" + rae + " comment:" + otto + " like:" + juno
	if kinds(got.Activity) != want || got.Unread != 4 {
		t.Fatalf("inbox = %q unread %d, want %q unread 4", kinds(got.Activity), got.Unread, want)
	}
	remixRow, follow, comment, like := got.Activity[0], got.Activity[1], got.Activity[2], got.Activity[3]
	if remixRow.Remix == nil || remixRow.Remix.GameID != remix.ID || remixRow.Game.GameID != gameID {
		t.Errorf("remix row should name the new game and the original: %+v", remixRow)
	}
	if follow.Game != nil || follow.CreatedAt == nil {
		t.Errorf("follow row = %+v", follow)
	}
	if comment.Comment == nil || len([]rune(comment.Comment.Body)) != activityBodyRunes || !strings.HasSuffix(comment.Comment.Body, "…") {
		t.Errorf("a long comment should be cut to an excerpt: %+v", comment.Comment)
	}
	if like.Reaction != "like" || like.Actor.DisplayName != "Juno Plays" || like.Game.Title != "Bunny" || !like.Unread {
		t.Errorf("like row = %+v", like)
	}

	// Pages follow on from each other, even when the row a cursor names has
	// been taken back since.
	first := readActivity(t, srv, "?limit=2", mika)
	if len(first.Activity) != 2 || first.Next == "" || first.Unread != 4 {
		t.Fatalf("first page = %+v", first)
	}
	mustDo(t, srv, "DELETE", "/v1/users/"+mika+"/follow", nil, rae)
	second := readActivity(t, srv, "?limit=2&cursor="+first.Next, mika)
	if kinds(second.Activity) != "comment:"+otto+" like:"+juno || second.Next != "" {
		t.Fatalf("second page = %q next %q", kinds(second.Activity), second.Next)
	}
	for _, bad := range []string{"?limit=0", "?limit=51", "?limit=x", "?cursor=nope"} {
		if rec := do(t, srv, "GET", "/v1/users/me/activity"+bad, nil, mika); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", bad, rec.Code)
		}
	}

	// Seeing the comment row leaves only what is newer unread.
	seen := func(at time.Time) int {
		t.Helper()
		rec := do(t, srv, "POST", "/v1/users/me/activity/seen", map[string]any{"seen_through": at}, mika)
		var out struct {
			Unread int `json:"unread_count"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("seen: %d %s", rec.Code, rec.Body.String())
		}
		return out.Unread
	}
	if n := seen(*comment.CreatedAt); n != 1 {
		t.Fatalf("after seeing the comment %d are unread, want the remix only", n)
	}
	if n := seen(*remixRow.CreatedAt); n != 0 {
		t.Fatalf("after seeing the newest row %d are unread", n)
	}
	if n := seen(*like.CreatedAt); n != 0 {
		t.Fatalf("an older position must not make read rows unread again, got %d", n)
	}
	// Changing a reaction is not new activity; a position from a fast
	// clock does not hide what happens next.
	mustDo(t, srv, "POST", "/v1/games/"+gameID+"/reactions", map[string]string{"reaction": "wow"}, juno)
	if n := seen(time.Now().Add(24 * time.Hour)); n != 0 {
		t.Fatalf("changing a reaction made %d rows unread", n)
	}
	mustDo(t, srv, "POST", "/v1/games/"+gameID+"/reactions", map[string]string{"reaction": "like"}, rae)
	if got := readActivity(t, srv, "", mika); got.Unread != 1 || got.Activity[0].Actor.ID != rae {
		t.Fatalf("a new like should be unread on top: %q unread %d", kinds(got.Activity), got.Unread)
	}

	// People blocked in either direction disappear from the inbox.
	mustDo(t, srv, "POST", "/v1/users/"+otto+"/block", nil, mika)
	if got := readActivity(t, srv, "", mika); kinds(got.Activity) != "like:"+rae+" like:"+juno {
		t.Fatalf("after blocking Otto: %q", kinds(got.Activity))
	}

	// The feed counts comments and credits the original of a remix.
	card := func(viewer, id string) feedCard {
		t.Helper()
		rec := do(t, srv, "GET", "/v1/feed?limit=50", nil, viewer)
		var out struct {
			Cards []feedCard `json:"cards"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		for _, c := range out.Cards {
			if c.GameID == id {
				return c
			}
		}
		t.Fatalf("no card for %s as %s", id, viewer)
		return feedCard{}
	}
	original := card(juno, gameID)
	if original.Stats == nil || original.Stats.Comments != 2 || original.RemixOf != nil {
		t.Errorf("original card stats = %+v remix_of = %+v", original.Stats, original.RemixOf)
	}
	made := card(juno, remix.ID)
	if made.RemixOf == nil || made.RemixOf.GameID != gameID || made.RemixOf.Title != "Bunny" || made.RemixOf.Creator.ID != mika {
		t.Errorf("remix_of = %+v", made.RemixOf)
	}
	// Mika blocked Otto, so his view of the remix does not name her game.
	if c := card(otto, remix.ID); c.RemixOf != nil {
		t.Errorf("remix_of shown across a block: %+v", c.RemixOf)
	}
	post := do(t, srv, "GET", "/v1/games/"+gameID+"/post", nil, juno)
	if !strings.Contains(post.Body.String(), `"comment_count":2`) {
		t.Errorf("post engagement should count both comments: %s", post.Body.String())
	}

	// A game that is no longer public takes its credit and activity along.
	hidden, _ := st.GetGame(gameID)
	hidden.Quarantined = true
	st.UpdateGame(hidden)
	if got := readActivity(t, srv, "", mika); len(got.Activity) != 0 {
		t.Errorf("activity on a hidden game: %q", kinds(got.Activity))
	}
	if c := card(juno, remix.ID); c.RemixOf != nil {
		t.Errorf("remix_of names a hidden game: %+v", c.RemixOf)
	}
}

func TestActivityInboxFileBacked(t *testing.T) {
	useActivityState(t)
	t.Setenv("DQ_SOCIAL_DATABASE_URL", "")
	st := store.NewMemoryStore()
	exerciseActivity(t, st, New(st, pipeline.NewRunner(st)), "")
}

func TestActivityInboxPostgres(t *testing.T) {
	if os.Getenv("DQ_SOCIAL_DATABASE_URL") == "" {
		t.Skip("DQ_SOCIAL_DATABASE_URL is not configured")
	}
	useActivityState(t)
	st := store.NewMemoryStore()
	exerciseActivity(t, st, New(st, pipeline.NewRunner(st)), "-"+pipeline.NewID())
}

func TestActivitySurvivesRestartAndOldStateHasNoTimes(t *testing.T) {
	useActivityState(t)
	t.Setenv("DQ_SOCIAL_DATABASE_URL", "")
	// A state file from before follow and like times were kept.
	old := `{"reactions":{"bunny":{"juno":"like"}},"follows":{"rae":{"mika":{}}}}`
	if err := os.WriteFile(os.Getenv("DQ_SOCIAL_STATE_FILE"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st := store.NewMemoryStore()
	st.CreateGame(activityGameFixture("bunny", "Bunny", "mika"))
	srv := New(st, pipeline.NewRunner(st))
	mustDo(t, srv, "POST", "/v1/games/bunny/reactions", map[string]string{"reaction": "like"}, "otto")

	for name, server := range map[string]*Server{"running": srv, "restarted": New(st, pipeline.NewRunner(st))} {
		got := readActivity(t, server, "", "mika")
		if kinds(got.Activity) != "like:otto follow:rae like:juno" || got.Unread != 1 {
			t.Fatalf("%s: %q unread %d", name, kinds(got.Activity), got.Unread)
		}
		for _, item := range got.Activity[1:] {
			if item.CreatedAt != nil || item.Unread {
				t.Errorf("%s: an old row should have no time and not be unread: %+v", name, item)
			}
		}
		// Rows without a time still page.
		page := readActivity(t, server, "?limit=1", "mika")
		page = readActivity(t, server, "?limit=1&cursor="+page.Next, "mika")
		page = readActivity(t, server, "?limit=1&cursor="+page.Next, "mika")
		if kinds(page.Activity) != "like:juno" || page.Next != "" {
			t.Errorf("%s: last page = %q next %q", name, kinds(page.Activity), page.Next)
		}
	}
	newest := *readActivity(t, srv, "", "mika").Activity[0].CreatedAt
	mustDo(t, srv, "POST", "/v1/users/me/activity/seen", map[string]any{"seen_through": newest}, "mika")
	if got := readActivity(t, New(st, pipeline.NewRunner(st)), "", "mika"); got.Unread != 0 {
		t.Errorf("the read position was lost on restart: %d unread", got.Unread)
	}
}

func TestActivityIsPrivateAndLeavesWithTheAccount(t *testing.T) {
	useActivityState(t)
	t.Setenv("DQ_SOCIAL_DATABASE_URL", "")
	st := store.NewMemoryStore()
	st.CreateGame(activityGameFixture("bunny", "Bunny", "mika"))
	srv := New(st, pipeline.NewRunner(st))
	mustDo(t, srv, "POST", "/v1/games/bunny/reactions", map[string]string{"reaction": "like"}, "juno")
	mustDo(t, srv, "POST", "/v1/users/mika/follow", nil, "juno")

	const secret = "activity-test-secret"
	t.Setenv("DQ_AUTH_HMAC_SECRET", secret)
	call := func(method, path, subject string) int {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+authTokenForTest(subject, time.Now().Add(time.Hour), secret))
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, req)
		return rec.Code
	}
	// X-User-ID is not an identity here, and the public creator-profile
	// exemption for /v1/users/ must not cover the inbox.
	for _, req := range [][2]string{{"GET", "/v1/users/me/activity"}, {"POST", "/v1/users/me/activity/seen"}} {
		if rec := do(t, srv, req[0], req[1], map[string]any{"seen_through": time.Now()}, "mika"); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: got %d, want 401", req[0], req[1], rec.Code)
		}
	}
	if code := call("GET", "/v1/users/me/activity", "mika"); code != http.StatusOK {
		t.Fatalf("signed-in inbox: %d", code)
	}
	if code := call("DELETE", "/v1/users/me", "juno"); code != http.StatusOK {
		t.Fatalf("delete account: %d", code)
	}
	items, _, err := srv.activityFor(t.Context(), "mika")
	if err != nil || len(items) != 0 {
		t.Errorf("a deleted account is still in the inbox: %q %v", kinds(items), err)
	}
}
