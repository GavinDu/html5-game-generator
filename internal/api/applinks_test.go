package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAppSiteAssociation(t *testing.T) {
	rec := httptest.NewRecorder()
	newTestServer().Routes().ServeHTTP(rec, httptest.NewRequest("GET", "/.well-known/apple-app-site-association", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content type %q", ct)
	}
	var got struct {
		Applinks struct {
			Details []struct {
				AppIDs     []string `json:"appIDs"`
				Components []struct {
					Path  string            `json:"/"`
					Query map[string]string `json:"?"`
				} `json:"components"`
			} `json:"details"`
		} `json:"applinks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	d := got.Applinks.Details
	if len(d) != 1 || len(d[0].AppIDs) != 1 || d[0].AppIDs[0] != "539P7N2QSC.ai.tinydream.Hephaestus" {
		t.Fatalf("app IDs %+v", d)
	}
	if c := d[0].Components; len(c) != 1 || c[0].Path != "/player" || c[0].Query["game"] != "?*" {
		t.Fatalf("components %+v", c)
	}
}
