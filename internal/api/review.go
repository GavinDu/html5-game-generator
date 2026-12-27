package api

// The review screen (GET /review): a phone page where the operator sees the
// posts and comics waiting and approves or rejects each one.
//
//	GET    /v1/moderation/session  is the screen set up, and is this browser signed in
//	POST   /v1/moderation/session  trade the moderation password for a session cookie
//	DELETE /v1/moderation/session  sign this browser out
//	GET    /v1/moderation/queue    everything waiting, oldest first
//
// The password is DQ_MODERATION_TOKEN. The page sends it once and never keeps
// it: what stays in the browser is a signed cookie no script can read, good
// for reviewSessionTTL and void as soon as the password changes. The cookie
// opens only what a review needs (the queue, the waiting pictures, playing a
// posted game, the two decisions). Every other operator endpoint still takes
// the X-Moderation-Token header alone.

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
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
// waits or after it was rejected. A game never posted stays its creator's.
func reviewerMayRead(g *model.Game, r *http.Request) bool {
	return r.Method == http.MethodGet && g.PublishedAt != nil && g.Status == model.GameReady &&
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
}

type reviewItem struct {
	// Kind is post (a new game, with the comic it was sent with) or comic (a
	// comic added or changed later).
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
	Flags       []string     `json:"flags,omitempty"`
	Quarantined bool         `json:"quarantined,omitempty"`
	PlayURL     string       `json:"play_url"`
	Comic       *reviewComic `json:"comic,omitempty"`
}

// comicCameWithPost is whether a decision on the post also decides on its
// comic. A comic changed since then waits for its own review.
func comicCameWithPost(g *model.Game) bool {
	return g.Comic != nil && g.Comic.Status == comic.Pending && g.Comic.Revision == 1 &&
		g.PublishedAt != nil && g.Comic.UpdatedAt.Equal(*g.PublishedAt)
}

// handleReviewQueue lists what waits. It holds only what an approval would
// make public, so never the creator's private idea or notes.
func (s *Server) handleReviewQueue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !requireReviewer(w, r) {
		return
	}
	profiles, flags := map[string]creatorProfile{}, map[string][]string{}
	s.socialMu.RLock()
	for id, p := range s.profiles {
		profiles[id] = p
	}
	for _, report := range s.reports {
		if found, ok := strings.CutPrefix(report.Reason, "automated_screening: "); ok && report.Status == "open" {
			flags[report.GameID] = append(flags[report.GameID], strings.Split(found, ",")...)
		}
	}
	s.socialMu.RUnlock()

	items := []reviewItem{}
	for _, g := range s.store.ListGames() {
		// A creator who made the game private again took it back.
		if g.PublishedAt == nil || g.Status != model.GameReady || g.Visibility != model.VisibilityPublic {
			continue
		}
		preview := safeFeedPreview(g, publishedGameVersion(g))
		item := reviewItem{GameID: g.ID, Title: g.Title, Caption: g.Caption, Idea: g.Idea, Topics: g.Topics,
			Creator:   feedCreator{ID: g.OwnerID, DisplayName: profiles[g.OwnerID].DisplayName},
			PosterURL: preview.PosterURL, PostStatus: g.ModerationStatus, Flags: flags[g.ID], Quarantined: g.Quarantined,
			PlayURL: "/player?game=" + url.QueryEscape(g.ID) + "&presentation=play&entry=review"}
		var own *reviewComic
		if c := g.Comic; c != nil && c.Status == comic.Pending {
			own = &reviewComic{comicView{Source: "author", Why: c.Why,
				Panels: s.comicPanelViews(g, c.Panels, strconv.Itoa(c.Revision), preview.PosterURL, false)}, c.Revision}
		}
		together := comicCameWithPost(g)
		if g.ModerationStatus == "pending" {
			post := item
			post.Kind, post.SentAt = "post", *g.PublishedAt
			if together {
				post.Comic = own
			} else if made := s.publicComic(g, preview); made != nil {
				post.Comic = &reviewComic{comicView: *made}
			}
			items = append(items, post)
		}
		if own != nil && !(together && g.ModerationStatus == "pending") {
			item.Kind, item.SentAt, item.Comic = "comic", g.Comic.UpdatedAt, own
			items = append(items, item)
		}
	}
	slices.SortStableFunc(items, func(a, b reviewItem) int { return a.SentAt.Compare(b.SentAt) })
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// reviewReason is one line of at most maxReviewReasonRunes.
func reviewReason(raw string) string {
	runes := []rune(strings.Join(strings.Fields(raw), " "))
	return string(runes[:min(len(runes), maxReviewReasonRunes)])
}
