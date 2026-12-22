package api

import (
	"context"
	"log"
	"time"

	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/poster"
)

const generatedPosterAsset = "poster.jpg"

// attachPublishPoster gives a newly published game a feed poster drawn from
// its own Game IR (the scene a moment after it starts). It is free: no
// browser, video encoder or model runs. The poster goes through the same
// preview safety scan as an uploaded one, and a game that already has a
// preview for its current version keeps it. A preview left over from an
// older version (which the feed no longer shows) is replaced. Failures are
// logged and leave the post as it was, so publishing never fails because
// of the poster.
func (s *Server) attachPublishPoster(ctx context.Context, g *model.Game) {
	if g == nil || g.GameIR == nil {
		return
	}
	version := publishedGameVersion(g)
	if version < 1 || hasCurrentPreview(g, version) {
		return
	}
	if s.previewScanner == nil && s.previewScanRequired {
		// A deployment that requires scanned previews and has no scanner
		// keeps the card's fallback art rather than an unscanned poster.
		return
	}
	res, err := poster.Render(g.GameIR, func(uri string) ([]byte, bool) {
		data, _, ok := s.store.GetArtifact(g.ID, uri)
		return data, ok
	})
	if err != nil {
		log.Printf("publish poster for %s: %v", g.ID, err)
		return
	}
	if len(res.JPEG) > maxPreviewPosterBytes || !validPreviewBytes(generatedPosterAsset, res.JPEG) {
		log.Printf("publish poster for %s: rendered poster is outside preview limits", g.ID)
		return
	}
	if s.previewScanner != nil {
		scan, scanErr := s.previewScanner.ScanPreview(ctx, g.ID, version, generatedPosterAsset, res.JPEG)
		status := scan.Status
		if scanErr != nil {
			status = "error"
		}
		if status == "" {
			status = "pending"
		}
		_ = s.persistAudit(ctx, moderationAuditEvent{
			ID: pipeline.NewID(), Action: "preview_scan", GameID: g.ID,
			ActorID: "preview-scanner", Status: status,
			Reason: scan.Reason, CreatedAt: time.Now().UTC(),
		})
		if scanErr != nil || scan.Status != "passed" {
			return
		}
	}
	key := previewArtifactKey(version, generatedPosterAsset)
	if _, _, exists := s.store.GetArtifact(g.ID, key); !exists {
		s.store.PutArtifact(g.ID, key, res.JPEG, "image/jpeg")
	}
	// "failed" is the preview contract's poster-only state: a still with
	// no clip. The app and feed show the poster as the card art.
	g.Preview = &model.PreviewMetadata{
		Version:       version,
		Status:        "failed",
		PosterURL:     previewAssetURL(g.ID, version, generatedPosterAsset),
		Aspect:        res.Aspect,
		DominantColor: res.DominantColor,
	}
	g.UpdatedAt = time.Now().UTC()
	s.store.UpdateGame(g)
}

// hasCurrentPreview reports whether g already has a preview record for
// version. A record for another version is stale: the feed hides it.
func hasCurrentPreview(g *model.Game, version int) bool {
	return g.Preview != nil && g.Preview.Version == version
}

// needsPoster reports whether a game the feed can show has no poster for
// its current version. That covers games published before posters were
// drawn at publish, and shipped sample games whose reviewed poster no
// longer matches their gameplay.
func needsPoster(g *model.Game) bool {
	if g == nil || g.GameIR == nil || g.Status != model.GameReady ||
		g.Visibility != model.VisibilityPublic || g.Quarantined ||
		g.ModerationStatus == "rejected" {
		return false
	}
	version := publishedGameVersion(g)
	return version >= 1 && !hasCurrentPreview(g, version)
}

// BackfillPublishPosters draws a poster for every public game that has none
// for its current version, so no feed card is left without one. The server
// runs it once at startup unless DQ_POSTER_BACKFILL=false (see
// internal/app). It costs nothing: no model or paid service runs. It
// returns how many games got a poster.
func (s *Server) BackfillPublishPosters(ctx context.Context) int {
	n := 0
	for _, g := range s.store.ListGames() {
		if !needsPoster(g) {
			continue
		}
		s.attachPublishPoster(ctx, g)
		if g.Preview != nil && hasCurrentPreview(g, publishedGameVersion(g)) {
			n++
		}
	}
	return n
}
