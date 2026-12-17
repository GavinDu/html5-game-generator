package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const webTestDeviceKey = "abcdefghijklmnopqrstuvwxyz0123456789_-ABCDE"

func webSignInRequestFor(code, device string) *http.Request {
	body, _ := json.Marshal(map[string]string{"access_code": code, "device_key": device})
	return httptest.NewRequest(http.MethodPost, "/v1/auth/web", bytes.NewReader(body))
}

func setupWebSignIn(t *testing.T) (*Server, string) {
	t.Helper()
	const secret = "test-only-secret-that-is-long-enough"
	t.Setenv("DQ_AUTH_HMAC_SECRET", secret)
	t.Setenv("DQ_ALLOW_INSECURE_USER_ID", "false")
	t.Setenv("DQ_SOCIAL_STATE_FILE", filepath.Join(t.TempDir(), "social.json"))
	t.Setenv(webAccessCodeEnv, "open-sesame")
	old := webSignInGuard
	webSignInGuard = &webSignInLimiter{}
	t.Cleanup(func() { webSignInGuard = old })
	return newTestServer(), secret
}

func TestWebAppPagesAreServed(t *testing.T) {
	srv := newTestServer()
	routes := srv.Routes()
	for path, wantType := range map[string]string{
		"/app":                      "text/html",
		"/web/app.js":               "text/javascript",
		"/app/manifest.webmanifest": "application/manifest+json",
	} {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), wantType) {
			t.Fatalf("%s: got %d %q, want 200 %s", path, rec.Code, rec.Header().Get("Content-Type"), wantType)
		}
	}
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/app" {
		t.Fatalf("root got %d to %q, want a redirect to /app", rec.Code, rec.Header().Get("Location"))
	}
	if !strings.Contains(appHTML, `src="/web/app.js"`) {
		t.Fatalf("app page does not load its module")
	}
	// The play surface's back link returns to the web app when opened from it.
	if !strings.Contains(pixiRuntimeJS, "entry === 'app' ? '/app' : '/player'") {
		t.Fatalf("player does not know the web app entry")
	}
}

func TestGenreCatalogIsPublicWhenAuthIsOn(t *testing.T) {
	t.Setenv("DQ_AUTH_HMAC_SECRET", "test-only-secret-that-is-long-enough")
	t.Setenv("DQ_ALLOW_INSECURE_USER_ID", "false")
	rec := httptest.NewRecorder()
	newTestServer().Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/genres", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"default_genre"`) {
		t.Fatalf("anonymous /v1/genres got %d %s, want the catalog", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	newTestServer().Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/games", strings.NewReader(`{"intent":"x"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous POST /v1/games got %d, want 401", rec.Code)
	}
}

func TestWebSignInIsOffWithoutAccessCode(t *testing.T) {
	t.Setenv("DQ_AUTH_HMAC_SECRET", "test-only-secret-that-is-long-enough")
	for _, code := range []string{"", "short"} {
		t.Setenv(webAccessCodeEnv, code)
		srv := newTestServer()
		rec := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, webSignInRequestFor(code, webTestDeviceKey))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("code %q: got %d, want 404 while web sign-in is off", code, rec.Code)
		}
		rec = httptest.NewRecorder()
		srv.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/auth/web", nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"web_sign_in":false`) {
			t.Fatalf("status got %d %s, want web_sign_in false", rec.Code, rec.Body.String())
		}
	}
}

func TestWebSignInIssuesStablePerDeviceSession(t *testing.T) {
	srv, secret := setupWebSignIn(t)
	routes := srv.Routes()

	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/auth/web", nil))
	if !strings.Contains(rec.Body.String(), `"web_sign_in":true`) {
		t.Fatalf("status = %s, want web_sign_in true", rec.Body.String())
	}

	signIn := func(device string) (string, string) {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, webSignInRequestFor("open-sesame", device))
		if rec.Code != http.StatusOK {
			t.Fatalf("sign-in got %d: %s", rec.Code, rec.Body.String())
		}
		var issued struct {
			AccessToken string `json:"access_token"`
			ExpiresIn   int    `json:"expires_in"`
			Subject     string `json:"subject"`
		}
		decode(t, rec, &issued)
		if issued.ExpiresIn != int(sessionTTL/time.Second) || !strings.HasPrefix(issued.Subject, "web:") {
			t.Fatalf("unexpected session: %+v", issued)
		}
		if strings.Contains(issued.Subject, device) {
			t.Fatalf("subject %q reveals the device key", issued.Subject)
		}
		return issued.AccessToken, issued.Subject
	}
	token, subject := signIn(webTestDeviceKey)
	_, again := signIn(webTestDeviceKey)
	if again != subject || subject != webSubject(webTestDeviceKey, secret) {
		t.Fatalf("same device got %q then %q", subject, again)
	}
	if _, other := signIn(strings.Repeat("Z", 43)); other == subject {
		t.Fatalf("two devices share subject %q", subject)
	}

	// The token works on an owner-only route.
	req := httptest.NewRequest(http.MethodGet, "/v1/users/me/projects", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	routes.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("projects with web session got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestWebSignInRejectsBadInput(t *testing.T) {
	srv, _ := setupWebSignIn(t)
	routes := srv.Routes()
	cases := []struct {
		name, code, device string
		want               int
	}{
		{"wrong code", "open-sesame!", webTestDeviceKey, http.StatusUnauthorized},
		{"short device key", "open-sesame", "too-short", http.StatusBadRequest},
		{"device key with slash", "open-sesame", strings.Repeat("a", 40) + "/", http.StatusBadRequest},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, webSignInRequestFor(c.code, c.device))
		if rec.Code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, rec.Code, c.want)
		}
	}
}

func TestWebSignInPausesAfterRepeatedWrongCodes(t *testing.T) {
	srv, _ := setupWebSignIn(t)
	routes := srv.Routes()
	for i := 0; i < webSignInFailureLimit; i++ {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, webSignInRequestFor("guess", webTestDeviceKey))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d got %d, want 401", i, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, webSignInRequestFor("open-sesame", webTestDeviceKey))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("right code during pause got %d, want 429", rec.Code)
	}
	// The pause ends with its window.
	webSignInGuard.windowStart = time.Now().Add(-webSignInFailureWindow)
	rec = httptest.NewRecorder()
	routes.ServeHTTP(rec, webSignInRequestFor("open-sesame", webTestDeviceKey))
	if rec.Code != http.StatusOK {
		t.Fatalf("right code after pause got %d, want 200", rec.Code)
	}
}
