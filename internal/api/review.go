package api

// The review screen (GET /review): a phone page for the operator. A post goes
// public the moment its creator sends it, so this is where the operator takes a
// game or a comic down again, sees what players reported, and decides on the
// few posts whose words made them wait.
//
//	GET    /v1/moderation/session  is the screen set up, and is this browser signed in
//	POST   /v1/moderation/session  trade the moderation password for a session cookie
//	DELETE /v1/moderation/session  sign this browser out
//	GET    /v1/moderation/queue    what waits, what is public, what is hidden
//
// The password is DQ_MODERATION_TOKEN. The page sends it once and never keeps
// it: what stays in the browser is a signed cookie no script can read, good
// for reviewSessionTTL and void as soon as the password changes. The cookie
// opens only what a review needs (the queue, the pictures in it, playing a
// posted game, the two decisions, closing a report). Every other operator endpoint still takes
// the X-Moderation-Token header alone.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"doodlequest/internal/comic"
	"doodlequest/internal/model"
	"doodlequest/internal/socialgraph"
)

//go:embed web/review.html
var reviewHTML string

//go:embed web/review.js
var reviewJS string

const (
	reviewCookie     = "dq_review"
	reviewSessionTTL = 12 * time.Hour
	// reviewPageHeader marks the page's own requests. A form or a link on
	// another site can't add it, and cors does not allow it.
	reviewPageHeader = "X-Review-Page"
	// reviewPasswordMinLen keeps a guessable password from opening a page
	// anyone can reach. The header endpoints have no attempt limit, so the
	// length is what protects it.
	reviewPasswordMinLen = 12
	maxReviewReasonRunes = 300
	// reviewActor is who the audit log names for a decision made here.
	reviewActor = "review-screen"
)

var reviewSignInGuard = &webSignInLimiter{}

func moderationToken() string { return strings.TrimSpace(os.Getenv("DQ_MODERATION_TOKEN")) }

func moderationHeaderOK(r *http.Request) bool {
	want := moderationToken()
	return want != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Moderation-Token")), []byte(want)) == 1
}

func reviewSignature(expires, password string) string {
	mac := hmac.New(sha256.New, []byte(password))
	_, _ = mac.Write([]byte("review-session:" + expires))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func reviewSessionOK(r *http.Request) bool {
	password := moderationToken()
	c, err := r.Cookie(reviewCookie)
	if err != nil || len([]rune(password)) < reviewPasswordMinLen {
		return false
	}
	expires, sig, found := strings.Cut(c.Value, ".")
	if !found || !hmac.Equal([]byte(sig), []byte(reviewSignature(expires, password))) {
		return false
	}
	unix, err := strconv.ParseInt(expires, 10, 64)
	return err == nil && time.Now().Unix() < unix
}

// isReviewer is whether this request may read what waits for a review.
func isReviewer(r *http.Request) bool { return moderationHeaderOK(r) || reviewSessionOK(r) }

// requireReviewer lets in the moderation header or a review session. A
// session changes something only from the review page itself.
func requireReviewer(w http.ResponseWriter, r *http.Request) bool {
	if reviewSessionOK(r) && (r.Method == http.MethodGet || r.Header.Get(reviewPageHeader) != "") {
		return true
	}
	return requireModerationToken(w, r)
}

// moderationActor is who the audit log names.
func moderationActor(r *http.Request) string {
	if r.Header.Get(reviewPageHeader) != "" && reviewSessionOK(r) {
		return reviewActor
	}
	return userID(r)
}

// reviewerMayRead lets a reviewer open a game someone posted, also while it
// waits or after it was taken down. A game never posted stays its creator's.
func reviewerMayRead(g *model.Game, r *http.Request) bool {
	return r.Method == http.MethodGet && g.Status == model.GameReady &&
		g.Visibility == model.VisibilityPublic && isReviewer(r)
}

// GET /review
func (s *Server) handleReviewPage(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; "+
		"img-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	_, _ = w.Write([]byte(reviewHTML))
}

// GET /web/review.js
func (s *Server) handleReviewJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(reviewJS))
}

func setReviewCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	local := host == "localhost" || ip != nil && ip.IsLoopback()
	http.SetCookie(w, &http.Cookie{Name: reviewCookie, Value: value, Path: "/v1/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		// Only a practice server on this same computer runs without HTTPS.
		Secure: !local})
}

func (s *Server) handleReviewSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	n := len([]rune(moderationToken()))
	writeJSON(w, http.StatusOK, map[string]any{"configured": n > 0, "long_enough": n >= reviewPasswordMinLen,
		"signed_in": reviewSessionOK(r)})
}

func (s *Server) handleReviewSignIn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	password := moderationToken()
	if len([]rune(password)) < reviewPasswordMinLen {
		writeErrorCode(w, http.StatusServiceUnavailable, "review_not_set_up", "the server has no moderation password, or it is too short")
		return
	}
	now := time.Now()
	if reviewSignInGuard.blocked(now) {
		writeErrorCode(w, http.StatusTooManyRequests, "too_many_attempts", "too many wrong passwords; try again in a few minutes")
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !decodeJSONLimit(w, r, &req, 4096) {
		return
	}
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(req.Password)), []byte(password)) != 1 {
		reviewSignInGuard.fail(now)
		writeErrorCode(w, http.StatusUnauthorized, "wrong_password", "that password is not right")
		return
	}
	expires := strconv.FormatInt(now.Add(reviewSessionTTL).Unix(), 10)
	setReviewCookie(w, r, expires+"."+reviewSignature(expires, password), int(reviewSessionTTL/time.Second))
	writeJSON(w, http.StatusOK, map[string]any{"signed_in": true})
}

func (s *Server) handleReviewSignOut(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	setReviewCookie(w, r, "", -1)
	writeJSON(w, http.StatusOK, map[string]any{"signed_in": false})
}

type reviewComic struct {
	comicView
	// Revision is what a decision on this comic must name; 0 for a comic
	// the server makes from the game itself, which has no review of its own.
	Revision int `json:"revision,omitempty"`
	// Status is where the creator's comic stands.
	Status string `json:"status,omitempty"`
}

// reviewReport is an open report from a player, or the creator's own appeal.
type reviewReport struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
	Appeal bool   `json:"appeal,omitempty"`
}

type reviewItem struct {
	// Kind is post (a game, with the comic it shows or was sent with) or comic
	// (a comic that waits on its own).
	Kind      string      `json:"kind"`
	GameID    string      `json:"game_id"`
	Title     string      `json:"title"`
	Creator   feedCreator `json:"creator"`
	SentAt    time.Time   `json:"sent_at"`
	Caption   string      `json:"caption,omitempty"`
	Idea      string      `json:"idea,omitempty"`
	Topics    []string    `json:"topics,omitempty"`
	PosterURL string      `json:"poster_url,omitempty"`
	// PostStatus is where the game's own review stands.
	PostStatus string `json:"post_status,omitempty"`
	// Flags are the word-list categories that matched when it was sent.
	Flags       []string       `json:"flags,omitempty"`
	Reports     []reviewReport `json:"reports,omitempty"`
	Quarantined bool           `json:"quarantined,omitempty"`
	PlayURL     string         `json:"play_url"`
	Comic       *reviewComic   `json:"comic,omitempty"`
}

// The review page lists the newest games; the counts beside each list are of
// all of them.
const (
	maxReviewPublic = 100
	maxReviewHidden = 50
)

// comicCameWithPost is whether a decision on the post also decides on its
// comic. A comic changed since then waits for its own review.
func comicCameWithPost(g *model.Game) bool {
	return g.Comic != nil && g.Comic.Status == comic.Pending && g.Comic.Revision == 1 &&
		g.PublishedAt != nil && g.Comic.UpdatedAt.Equal(*g.PublishedAt)
}

// openReports is every open report by game: what players and creators sent,
// and the word-list categories that matched when a post was sent.
func (s *Server) openReports(ctx context.Context) (map[string][]reviewReport, map[string][]string, error) {
	s.socialMu.RLock()
	// Screening matches and appeals are always kept here, also when players'
	// reports go to the shared store.
	all := slices.Clone(s.reports)
	s.socialMu.RUnlock()
	if s.socialGraph != nil {
		shared, ok := s.socialGraph.(socialgraph.ModerationStore)
		if !ok {
			return nil, nil, errors.New("shared social storage does not support moderation reports")
		}
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		items, err := shared.ListReports(dbCtx, "open", "", 500)
		if err != nil {
			return nil, nil, err
		}
		for _, item := range items {
			all = append(all, socialReport{ID: item.ID, GameID: item.GameID, Reason: item.Reason, Status: item.Status})
		}
	}
	reports, flags := map[string][]reviewReport{}, map[string][]string{}
	for _, report := range all {
		if report.Status != "open" {
			continue
		}
		if found, ok := strings.CutPrefix(report.Reason, "automated_screening: "); ok {
			flags[report.GameID] = append(flags[report.GameID], strings.Split(found, ",")...)
			continue
		}
		reason, appeal := strings.CutPrefix(report.Reason, "creator_appeal: ")
		reports[report.GameID] = append(reports[report.GameID], reviewReport{report.ID, reason, appeal})
	}
	return reports, flags, nil
}

// handleReviewQueue lists what waits (items, oldest first), what is public
// (public, reported games first, then the newest) and what was taken down or
// paused (hidden, the same way). It holds only what the feed shows or an
// approval would make public, so never the creator's private idea or notes.
func (s *Server) handleReviewQueue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !requireReviewer(w, r) {
		return
	}
	reports, flags, err := s.openReports(r.Context())
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "could not read moderation reports")
		return
	}
	names := map[string]string{}
	s.socialMu.RLock()
	for id, p := range s.profiles {
		names[id] = p.DisplayName
	}
	s.socialMu.RUnlock()

	waiting, public, hidden := []reviewItem{}, []*model.Game{}, []*model.Game{}
	post := func(g *model.Game) (reviewItem, feedPreview) {
		preview := safeFeedPreview(g, publishedGameVersion(g))
		return reviewItem{Kind: "post", GameID: g.ID, Title: g.Title, Caption: g.Caption, Idea: g.Idea, Topics: g.Topics,
			Creator: feedCreator{ID: g.OwnerID, DisplayName: names[g.OwnerID]}, SentAt: postedAt(g),
			PosterURL: preview.PosterURL, PostStatus: g.ModerationStatus, Flags: flags[g.ID], Reports: reports[g.ID],
			Quarantined: g.Quarantined, PlayURL: "/player?game=" + url.QueryEscape(g.ID) + "&presentation=play&entry=review"}, preview
	}
	comicOf := func(g *model.Game, preview feedPreview) *reviewComic {
		return &reviewComic{comicView{Source: "author", Why: g.Comic.Why,
			Panels: s.comicPanelViews(g, g.Comic.Panels, strconv.Itoa(g.Comic.Revision), preview.PosterURL, false)}, g.Comic.Revision, g.Comic.Status}
	}
	for _, g := range s.store.ListGames() {
		// A creator who made the game private again took it back.
		if g.Status != model.GameReady || g.Visibility != model.VisibilityPublic {
			continue
		}
		comicWaits := g.Comic != nil && g.Comic.Status == comic.Pending
		together := g.ModerationStatus == "pending" && comicCameWithPost(g)
		switch {
		case g.ModerationStatus == "pending":
			item, preview := post(g)
			if together {
				item.Comic = comicOf(g, preview)
			} else if made := s.publicComic(g, preview); made != nil {
				item.Comic = &reviewComic{comicView: *made}
			}
			waiting = append(waiting, item)
		case socialGamePubliclyAvailable(g):
			public = append(public, g)
		default:
			hidden = append(hidden, g)
		}
		if comicWaits && !together {
			item, preview := post(g)
			item.Kind, item.SentAt, item.Comic = "comic", g.Comic.UpdatedAt, comicOf(g, preview)
			item.Flags, item.Reports = screenComic(g.Comic), nil
			waiting = append(waiting, item)
		}
	}
	slices.SortStableFunc(waiting, func(a, b reviewItem) int { return a.SentAt.Compare(b.SentAt) })
	list := func(games []*model.Game, limit int) []reviewItem {
		slices.SortStableFunc(games, func(a, b *model.Game) int {
			if ra, rb := len(reports[a.ID]) > 0, len(reports[b.ID]) > 0; ra != rb {
				if ra {
					return -1
				}
				return 1
			}
			return postedAt(b).Compare(postedAt(a))
		})
		out := []reviewItem{}
		for _, g := range games[:min(len(games), limit)] {
			item, preview := post(g)
			if c := g.Comic; c != nil && len(c.Panels) > 0 && c.Status != comic.Pending &&
				(c.Status == comic.Approved || g.ModerationStatus == comic.Rejected) {
				item.Comic = comicOf(g, preview)
			} else if made := s.publicComic(g, preview); made != nil {
				item.Comic = &reviewComic{comicView: *made}
			}
			out = append(out, item)
		}
		return out
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": waiting,
		"public": list(public, maxReviewPublic), "public_count": len(public),
		"hidden": list(hidden, maxReviewHidden), "hidden_count": len(hidden)})
}

// postedAt is when the game went up; a sample game that ships with the server
// has only the day it was made.
func postedAt(g *model.Game) time.Time {
	if g.PublishedAt != nil {
		return *g.PublishedAt
	}
	return g.CreatedAt
}

// reviewReason is one line of at most maxReviewReasonRunes.
func reviewReason(raw string) string {
	runes := []rune(strings.Join(strings.Fields(raw), " "))
	return string(runes[:min(len(runes), maxReviewReasonRunes)])
}
