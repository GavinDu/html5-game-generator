package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The phone web app (GET /app) is the browser version of Hephaestus: a
// swipe feed that plays games in place, a one-screen Create (typed idea or
// photo, genre, style) and a list of the viewer's own games. It talks to
// the same /v1 API as the iOS app and adds no new game behaviour.
//
// Sign-in on the web. Sign in with Apple is native-only today, so a browser
// has no way to get a session. When DQ_WEB_ACCESS_CODE is set, the app can
// trade that code for an ordinary 30-day session (POST /v1/auth/web). The
// code keeps the deployment's model spend behind a passphrase the owner
// hands out; without it the endpoint is off and the app is read-only
// (browse and play public games).
//
// Each browser keeps a random device key. The session subject is derived
// from it with the server secret ("web:" + HMAC), so the same phone keeps
// the same games across sessions while the public owner id never reveals
// the key that claims it.

//go:embed web/app.html
var appHTML string

//go:embed web/app.js
var appJS string

const (
	webAccessCodeEnv = "DQ_WEB_ACCESS_CODE"
	// webAccessCodeMinLen keeps a trivially guessable code from switching
	// web sign-in on.
	webAccessCodeMinLen = 6
	// webSignInFailureLimit failed codes within webSignInFailureWindow pause
	// web sign-in for the rest of the window, whichever address they came
	// from (the deployment sits behind a proxy, so addresses are not trusted).
	webSignInFailureLimit  = 20
	webSignInFailureWindow = 10 * time.Minute
)

var webDeviceKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)

type webSignInLimiter struct {
	mu          sync.Mutex
	windowStart time.Time
	failures    int
}

func (l *webSignInLimiter) blocked(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.windowStart) >= webSignInFailureWindow {
		l.windowStart, l.failures = now, 0
	}
	return l.failures >= webSignInFailureLimit
}

func (l *webSignInLimiter) fail(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.windowStart) >= webSignInFailureWindow {
		l.windowStart, l.failures = now, 0
	}
	l.failures++
}

var webSignInGuard = &webSignInLimiter{}

func webAccessCode() string {
	code := strings.TrimSpace(os.Getenv(webAccessCodeEnv))
	if len([]rune(code)) < webAccessCodeMinLen {
		return ""
	}
	return code
}

// webSubject maps a browser's private device key to its public owner id.
func webSubject(deviceKey, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("web-device:" + deviceKey))
	return "web:" + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))[:22]
}

// GET /app — the phone web app shell.
func (s *Server) handleApp(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(appHTML))
}

// GET /web/app.js — the web app's module.
func (s *Server) handleAppJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(appJS))
}

// GET /app/manifest.webmanifest — lets "Add to Home Screen" open the app
// full screen.
func (s *Server) handleAppManifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"name":"Hephaestus","short_name":"Hephaestus","start_url":"/app","scope":"/","display":"standalone","orientation":"portrait","background_color":"#0b0f22","theme_color":"#0b0f22"}`))
}

// GET /v1/auth/web — whether web sign-in is switched on. Says nothing else.
func (s *Server) handleWebAuthStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"web_sign_in": webAccessCode() != "" && authSecret() != "",
	})
}

type webSignInRequest struct {
	AccessCode string `json:"access_code"`
	DeviceKey  string `json:"device_key"`
}

// POST /v1/auth/web — trade the deployment's web access code and this
// browser's device key for a session token.
func (s *Server) handleWebSignIn(w http.ResponseWriter, r *http.Request) {
	code, secret := webAccessCode(), authSecret()
	if code == "" || secret == "" {
		writeErrorCode(w, http.StatusNotFound, "web_sign_in_off",
			"web sign-in is not switched on for this server")
		return
	}
	now := time.Now()
	if webSignInGuard.blocked(now) {
		writeErrorCode(w, http.StatusTooManyRequests, "too_many_attempts",
			"too many wrong codes; try again in a few minutes")
		return
	}
	var req webSignInRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	given := strings.TrimSpace(req.AccessCode)
	if subtle.ConstantTimeCompare([]byte(given), []byte(code)) != 1 {
		webSignInGuard.fail(now)
		writeErrorCode(w, http.StatusUnauthorized, "wrong_access_code", "that access code is not right")
		return
	}
	if !webDeviceKeyPattern.MatchString(req.DeviceKey) {
		writeErrorCode(w, http.StatusBadRequest, "invalid_device_key",
			"device_key must be 32 to 128 URL-safe characters")
		return
	}
	subject := webSubject(req.DeviceKey, secret)
	if s.isSubjectDeleted(r.Context(), subject) {
		writeErrorCode(w, http.StatusForbidden, "account_deleted", "this account was deleted")
		return
	}
	expires := now.Add(sessionTTL)
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": mintSessionToken(subject, expires, secret),
		"token_type":   "Bearer",
		"expires_in":   int(sessionTTL / time.Second),
		"subject":      subject,
	})
}
