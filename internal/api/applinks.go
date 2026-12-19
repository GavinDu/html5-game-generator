package api

import "net/http"

// appLinksAppID is the iPhone app's Apple Team ID and bundle ID, the pair
// Apple checks before opening a universal link in the app (Hephaestus #384).
const appLinksAppID = "539P7N2QSC.ai.tinydream.Hephaestus"

// appSiteAssociation lets the app open shared game links,
// /player?game=<id>, and nothing else on this host. The app refuses any
// link that is not that exact shape, and the player's package preflight
// still decides whether the game may be played.
var appSiteAssociation = []byte(`{"applinks":{"details":[{"appIDs":["` + appLinksAppID + `"],"components":[{"/":"/player","?":{"game":"?*"},"comment":"A shared game"}]}]}}`)

// handleAppSiteAssociation serves the Apple App Site Association file.
// Apple's CDN fetches it over HTTPS with no redirect, as application/json.
func (s *Server) handleAppSiteAssociation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(appSiteAssociation)
}
