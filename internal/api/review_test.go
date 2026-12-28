package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const reviewPassword = "a-made-up-review-password"

func reviewServer(t *testing.T) *Server {
	t.Helper()
	srv := comicServer(t)
	t.Setenv("DQ_MODERATION_TOKEN", reviewPassword)
	reviewSignInGuard = &webSignInLimiter{}
	return srv
}

// fromPage sends a request the way the review page does; page=false leaves
// out the header only the page adds.
func fromPage(srv *Server, method, path, body string, cookie *http.Cookie, page bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if page {
		req.Header.Set(reviewPageHeader, "1")
	}
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	return rec
}

func reviewSignIn(t *testing.T, srv *Server) *http.Cookie {
	t.Helper()
	rec := fromPage(srv, "POST", "/v1/moderation/session", `{"password":"`+reviewPassword+`"}`, nil, true)
	want(t, rec, http.StatusOK)
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies: %+v", cookies)
	}
	return cookies[0]
}

type reviewLists struct {
	Items       []reviewItem `json:"items"`
	Public      []reviewItem `json:"public"`
	Hidden      []reviewItem `json:"hidden"`
	PublicCount int          `json:"public_count"`
	HiddenCount int          `json:"hidden_count"`
}

func reviewAll(t *testing.T, srv *Server, cookie *http.Cookie) (reviewLists, string) {
	t.Helper()
	rec := fromPage(srv, "GET", "/v1/moderation/queue", "", cookie, true)
	want(t, rec, http.StatusOK)
	body := rec.Body.String()
	var out reviewLists
	decode(t, rec, &out)
	return out, body
}

func reviewQueue(t *testing.T, srv *Server, cookie *http.Cookie) ([]reviewItem, string) {
	t.Helper()
	lists, body := reviewAll(t, srv, cookie)
	return lists.Items, body
}

// heldCaption matches the screening list, so a post with it waits for a person.
const heldCaption = "Don't tell your parents!"

func postWithComic(t *testing.T, srv *Server, caption string) string {
	t.Helper()
	id := makeKitGame(t, srv)
	want(t, as(t, srv, "POST", "/v1/games/"+id+"/publish", map[string]any{"caption": caption, "comic": map[string]any{
		"why": "For my brother.", "panels": []map[string]any{{"picture": "asset_1", "text": "Here is Mochi."}}}}, "kid-1", false), http.StatusAccepted)
	return id
}

func TestReviewSessionKeepsThePasswordOutOfTheBrowser(t *testing.T) {
	srv := reviewServer(t)
	want(t, fromPage(srv, "POST", "/v1/moderation/session", `{"password":"nope"}`, nil, true), http.StatusUnauthorized)
	c := reviewSignIn(t, srv)
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.MaxAge != int(reviewSessionTTL/time.Second) ||
		strings.Contains(c.Value, reviewPassword) {
		t.Fatalf("cookie: %+v", c)
	}
	for _, value := range []string{"", "x", "9999999999.", c.Value + "x", "9" + c.Value,
		"1." + reviewSignature("1", reviewPassword)} {
		want(t, fromPage(srv, "GET", "/v1/moderation/queue", "", &http.Cookie{Name: reviewCookie, Value: value}, true), http.StatusForbidden)
	}
	want(t, fromPage(srv, "GET", "/v1/moderation/queue", "", nil, true), http.StatusForbidden)
	reviewQueue(t, srv, c)

	// A new password signs every browser out; a short or missing one opens nothing.
	t.Setenv("DQ_MODERATION_TOKEN", "another-made-up-password")
	want(t, fromPage(srv, "GET", "/v1/moderation/queue", "", c, true), http.StatusForbidden)
	for _, short := range []string{"", "short"} {
		t.Setenv("DQ_MODERATION_TOKEN", short)
		want(t, fromPage(srv, "POST", "/v1/moderation/session", `{"password":"`+short+`"}`, nil, true), http.StatusServiceUnavailable)
		forged := "9999999999." + reviewSignature("9999999999", short)
		if rec := fromPage(srv, "GET", "/v1/moderation/queue", "", &http.Cookie{Name: reviewCookie, Value: forged}, true); rec.Code == http.StatusOK {
			t.Fatalf("password %q opened the queue", short)
		}
	}
}

func TestReviewSignInPausesAfterManyWrongPasswords(t *testing.T) {
	srv := reviewServer(t)
	for range webSignInFailureLimit {
		want(t, fromPage(srv, "POST", "/v1/moderation/session", `{"password":"nope"}`, nil, true), http.StatusUnauthorized)
	}
	want(t, fromPage(srv, "POST", "/v1/moderation/session", `{"password":"`+reviewPassword+`"}`, nil, true), http.StatusTooManyRequests)
}

func TestReviewQueueShowsWhatAnApprovalMakesPublic(t *testing.T) {
	srv := reviewServer(t)
	draft := makeKitGame(t, srv)
	id := postWithComic(t, srv, heldCaption)
	path := "/v1/games/" + id
	c := reviewSignIn(t, srv)
	items, body := reviewQueue(t, srv, c)
	if len(items) != 1 || items[0].Kind != "post" || items[0].GameID != id || items[0].Comic == nil ||
		items[0].Comic.Source != "author" || items[0].Comic.Revision != 1 || items[0].Comic.Why != "For my brother." {
		t.Fatalf("queue: %+v", items)
	}
	for _, secret := range []string{"PRIVATE-IDEA", "scared of the vacuum", "job_id"} {
		if strings.Contains(body, secret) {
			t.Errorf("the queue shows %q", secret)
		}
	}
	// The reviewer sees the pictures and can play it; nobody else can yet.
	pic := items[0].Comic.Panels[0].ImageURL
	rec := fromPage(srv, "GET", pic, "", c, false)
	want(t, rec, http.StatusOK)
	if cc := rec.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("a waiting picture may stay on the phone: %q", cc)
	}
	rec = fromPage(srv, "GET", path+"/package", "", c, false)
	want(t, rec, http.StatusOK)
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("a waiting game may be cached: %q", cc)
	}
	want(t, fromPage(srv, "GET", items[0].PosterURL, "", c, false), http.StatusOK)
	for _, p := range []string{pic, path + "/package", items[0].PosterURL} {
		want(t, fromPage(srv, "GET", p, "", nil, true), http.StatusNotFound)
	}
	// A game nobody posted stays its creator's, and playing leaves no score.
	want(t, fromPage(srv, "GET", "/v1/games/"+draft+"/package", "", c, true), http.StatusNotFound)
	want(t, fromPage(srv, "GET", path+"/comic/1/asset_2", "", c, true), http.StatusNotFound)
	if rec = fromPage(srv, "POST", path+"/runs", `{"score":5,"durationMs":5000}`, c, true); rec.Code < 400 {
		t.Fatalf("a review play was scored: %d", rec.Code)
	}
	// Private again means taken back.
	g, _ := srv.store.GetGame(id)
	g.Visibility = "private"
	srv.store.UpdateGame(g)
	if items, _ = reviewQueue(t, srv, c); len(items) != 0 {
		t.Fatalf("a game taken back still waits: %+v", items)
	}
	want(t, fromPage(srv, "GET", path+"/package", "", c, true), http.StatusNotFound)
}

func TestReviewDecisionsComeOnlyFromThePage(t *testing.T) {
	srv := reviewServer(t)
	id := postWithComic(t, srv, heldCaption)
	path := "/v1/games/" + id
	c := reviewSignIn(t, srv)
	approve := `{"status":"approved","from":"pending"}`
	// Another site could make the browser send the cookie, never the header.
	want(t, fromPage(srv, "POST", path+"/moderation", approve, c, false), http.StatusForbidden)
	want(t, fromPage(srv, "POST", path+"/comic/moderation", `{"status":"approved","revision":1}`, c, false), http.StatusForbidden)
	want(t, fromPage(srv, "POST", path+"/moderation", approve, nil, true), http.StatusForbidden)
	// The cookie opens a review, not the other operator actions.
	for _, p := range []string{"/quarantine", "/unquarantine"} {
		want(t, fromPage(srv, "POST", path+p, `{}`, c, true), http.StatusForbidden)
	}
	want(t, fromPage(srv, "GET", "/v1/moderation/audit", "", c, true), http.StatusForbidden)
	pre := httptest.NewRecorder()
	srv.Routes().ServeHTTP(pre, httptest.NewRequest(http.MethodOptions, path+"/moderation", nil))
	if strings.Contains(strings.ToLower(pre.Header().Get("Access-Control-Allow-Headers")), strings.ToLower(reviewPageHeader)) ||
		pre.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatal("another site may send the page's requests")
	}

	want(t, fromPage(srv, "POST", path+"/moderation", approve, c, true), http.StatusOK)
	if items, _ := reviewQueue(t, srv, c); len(items) != 0 {
		t.Fatalf("still waiting: %+v", items)
	}
	if got := feedComicOf(t, srv, id); got.Source != "author" {
		t.Fatalf("the comic did not go public with the game: %+v", got)
	}
	// A second screen that still shows it as waiting changes nothing.
	want(t, fromPage(srv, "POST", path+"/moderation", `{"status":"rejected","from":"pending"}`, c, true), http.StatusConflict)
	want(t, fromPage(srv, "POST", path+"/comic/moderation", `{"status":"rejected","revision":1,"from":"pending"}`, c, true), http.StatusConflict)

	// A changed comic whose words match waits alone, and its reason is on record.
	want(t, as(t, srv, "PUT", path+"/comic", map[string]any{"panels": []map[string]any{{"picture": "asset_2", "text": heldCaption}}}, "kid-1", false), http.StatusAccepted)
	items, _ := reviewQueue(t, srv, c)
	if len(items) != 1 || items[0].Kind != "comic" || items[0].Comic.Revision != 2 || items[0].PostStatus != "approved" ||
		len(items[0].Flags) != 1 || items[0].Flags[0] != "grooming_risk" {
		t.Fatalf("queue after a change: %+v", items)
	}
	want(t, fromPage(srv, "POST", path+"/comic/moderation", `{"status":"rejected","revision":2,"from":"pending","reason":"Private\ninformation"}`, c, true), http.StatusOK)
	audit := as(t, srv, "GET", "/v1/moderation/audit", nil, "", false)
	want(t, audit, http.StatusForbidden)
	req := httptest.NewRequest("GET", "/v1/moderation/audit", nil)
	req.Header.Set("X-Moderation-Token", reviewPassword)
	audit = httptest.NewRecorder()
	srv.Routes().ServeHTTP(audit, req)
	want(t, audit, http.StatusOK)
	if b := audit.Body.String(); !strings.Contains(b, "revision 2: Private information") || !strings.Contains(b, reviewActor) || strings.Contains(b, reviewPassword) {
		t.Fatalf("audit: %s", b)
	}
}

// A public game can be taken down and put back, and a reported one comes first.
func TestReviewTakesAPublicGameDown(t *testing.T) {
	srv := reviewServer(t)
	id := postWithComic(t, srv, "Enjoy!")
	newer := postWithComic(t, srv, "Enjoy it too!")
	path, pic := "/v1/games/"+id, "/v1/games/"+id+"/comic/1/asset_1"
	c := reviewSignIn(t, srv)
	want(t, as(t, srv, "POST", path+"/report", map[string]any{"reason": "This is a photo of me"}, "viewer", false), http.StatusCreated)

	lists, body := reviewAll(t, srv, c)
	if len(lists.Items) != 0 || len(lists.Hidden) != 0 || lists.PublicCount != 2 || len(lists.Public) != 2 ||
		lists.Public[0].GameID != id || lists.Public[1].GameID != newer || len(lists.Public[0].Reports) != 1 ||
		lists.Public[0].Reports[0].Reason != "This is a photo of me" || lists.Public[0].Comic.Source != "author" {
		t.Fatalf("lists: %+v", lists)
	}
	for _, secret := range []string{"PRIVATE-IDEA", "scared of the vacuum", "job_id", "viewer"} {
		if strings.Contains(body, secret) {
			t.Errorf("the list shows %q", secret)
		}
	}

	down := `{"status":"rejected","from":"approved","reason":"Private information"}`
	want(t, fromPage(srv, "POST", path+"/moderation", down, c, false), http.StatusForbidden)
	want(t, as(t, srv, "GET", pic, nil, "viewer", false), http.StatusOK)
	want(t, fromPage(srv, "POST", path+"/moderation", down, c, true), http.StatusOK)
	for _, p := range []string{path, path + "/package", pic} {
		want(t, as(t, srv, "GET", p, nil, "viewer", false), http.StatusNotFound)
	}
	lists, _ = reviewAll(t, srv, c)
	if lists.PublicCount != 1 || lists.HiddenCount != 1 || lists.Hidden[0].GameID != id || lists.Hidden[0].PostStatus != "rejected" {
		t.Fatalf("after taking it down: %+v", lists)
	}

	// Closing the report takes the page too, and the audit names it.
	resolve := "/v1/moderation/reports/" + lists.Hidden[0].Reports[0].ID + "/resolve?reason=Taken%20down"
	want(t, fromPage(srv, "POST", resolve, "", c, false), http.StatusForbidden)
	want(t, fromPage(srv, "POST", resolve, "", c, true), http.StatusOK)
	want(t, fromPage(srv, "POST", path+"/moderation", `{"status":"approved","from":"rejected"}`, c, true), http.StatusOK)
	want(t, as(t, srv, "GET", path+"/package", nil, "viewer", false), http.StatusOK)
	if lists, _ = reviewAll(t, srv, c); lists.PublicCount != 2 || lists.HiddenCount != 0 || lists.Public[0].GameID != newer {
		t.Fatalf("after putting it back: %+v", lists)
	}
	if srv.reports[0].ResolvedBy != reviewActor {
		t.Fatalf("report closed by %q", srv.reports[0].ResolvedBy)
	}
}

// Taking a comic down leaves the game up, and its creator can't put the same
// comic straight back: the next one waits, also after they removed it.
func TestAComicTakenDownStaysDown(t *testing.T) {
	srv := reviewServer(t)
	id := postWithComic(t, srv, "Enjoy!")
	path := "/v1/games/" + id
	c := reviewSignIn(t, srv)
	again := func() {
		want(t, as(t, srv, "PUT", path+"/comic", map[string]any{"panels": []map[string]any{{"picture": "asset_1"}}}, "kid-1", false), http.StatusAccepted)
	}
	want(t, fromPage(srv, "POST", path+"/comic/moderation", `{"status":"rejected","revision":1,"from":"approved","reason":"Private information"}`, c, true), http.StatusOK)
	if got := feedComicOf(t, srv, id); got.Source != "game" {
		t.Fatalf("a comic taken down shows: %+v", got)
	}
	again()
	want(t, as(t, srv, "GET", path+"/comic/2/asset_1", nil, "viewer", false), http.StatusNotFound)
	want(t, as(t, srv, "DELETE", path+"/comic", nil, "kid-1", false), http.StatusOK)
	again()
	want(t, as(t, srv, "GET", path+"/comic/3/asset_1", nil, "viewer", false), http.StatusNotFound)
	if items, _ := reviewQueue(t, srv, c); len(items) != 1 || items[0].Kind != "comic" || items[0].Comic.Revision != 3 {
		t.Fatalf("it doesn't wait: %+v", items)
	}
	// Once one is approved, the next change is public at once again.
	want(t, fromPage(srv, "POST", path+"/comic/moderation", `{"status":"approved","revision":3,"from":"pending"}`, c, true), http.StatusOK)
	again()
	want(t, as(t, srv, "GET", path+"/comic/4/asset_1", nil, "viewer", false), http.StatusOK)
}

// The game can go public while its comic doesn't.
func TestReviewCanApproveAGameWithoutItsComic(t *testing.T) {
	srv := reviewServer(t)
	id := postWithComic(t, srv, heldCaption)
	path := "/v1/games/" + id
	c := reviewSignIn(t, srv)
	want(t, fromPage(srv, "POST", path+"/comic/moderation", `{"status":"rejected","revision":1,"from":"pending"}`, c, true), http.StatusOK)
	want(t, fromPage(srv, "POST", path+"/moderation", `{"status":"approved","from":"pending"}`, c, true), http.StatusOK)
	if got := feedComicOf(t, srv, id); got.Source != "game" {
		t.Fatalf("a rejected comic is public: %+v", got)
	}
	want(t, as(t, srv, "GET", path+"/comic/1/asset_1", nil, "viewer", false), http.StatusNotFound)
}

func TestReviewPageIsLockedDown(t *testing.T) {
	srv := reviewServer(t)
	rec := fromPage(srv, "GET", "/review", "", nil, false)
	want(t, rec, http.StatusOK)
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "script-src 'self';") || !strings.Contains(csp, "frame-ancestors 'none'") ||
		rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Robots-Tag") == "" {
		t.Fatalf("headers: %+v", rec.Header())
	}
	want(t, fromPage(srv, "GET", "/web/review.js", "", nil, false), http.StatusOK)
	// The page carries no password, and nothing in it writes markup.
	for _, body := range []string{reviewHTML, reviewJS} {
		if strings.Contains(body, reviewPassword) || strings.Contains(body, "innerHTML") || strings.Contains(body, "localStorage") || strings.Contains(body, "sessionStorage") {
			t.Fatal("the page stores something or writes markup")
		}
	}
}
