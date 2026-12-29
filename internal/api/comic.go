package api

// The comic that tells a posted game's story in the feed (internal/comic).
//
//	GET    /v1/games/{id}/comic                      what a viewer sees
//	GET    /v1/games/{id}/comic/draft                owner: what could go in, laid out
//	PUT    /v1/games/{id}/comic                      owner: change it on a posted game
//	DELETE /v1/games/{id}/comic                      owner: take it down now
//	GET    /v1/games/{id}/comic/{revision}/{picture} one of the creator's originals
//	GET    /v1/moderation/comics                     reviewer: comics waiting
//	POST   /v1/games/{id}/comic/moderation           reviewer: decide on one revision
//
// A creator's originals can be family photos. They leave the server only for
// their owner, for a reviewer, or while a public comic names them.

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"doodlequest/internal/comic"
	"doodlequest/internal/creative"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
)

const (
	drawingPicture = "drawing"
	artPrefix      = comic.ArtPrefix
	draftRevision  = "draft"
)

type comicRequest struct {
	Panels []model.ComicPanel `json:"panels"`
	Why    string             `json:"why"`
}

type comicPanelView struct {
	// Kind is photo (the creator's original), art (a sprite of the game),
	// poster (its first scene) or words.
	Kind     string `json:"kind"`
	ImageURL string `json:"image_url,omitempty"`
	Text     string `json:"text,omitempty"`
	// Aspect is width / height, so a client can leave room before it loads.
	Aspect float64 `json:"aspect,omitempty"`
	// From is creator, ai, or absent when it is not known.
	From   string `json:"from,omitempty"`
	Speech bool   `json:"speech,omitempty"`
	// Picture is the name to send back; only drafts carry it.
	Picture string `json:"picture,omitempty"`
}

type comicView struct {
	// Source is author for a comic its creator made, game for one drawn
	// from what the game already shows.
	Source string           `json:"source"`
	Panels []comicPanelView `json:"panels"`
	Why    string           `json:"why,omitempty"`
}

type comicPictureView struct {
	Picture  string  `json:"picture"`
	Kind     string  `json:"kind"`
	Label    string  `json:"label,omitempty"`
	ImageURL string  `json:"image_url"`
	Aspect   float64 `json:"aspect,omitempty"`
}

// comicSource is everything a game's comic can be made of.
type comicSource struct {
	photos, art []comic.Picture
	lines       []model.StoryLine
}

// comicSource reads it. Photos come from the design's gist (their captions)
// and the stored originals; lines are the story the game tells while it
// plays, with who wrote each when the design still says so.
func (s *Server) comicSource(g *model.Game, withPhotos bool) comicSource {
	var src comicSource
	told, byRule := creative.StoryOf(g.Recipe)
	for _, line := range told {
		l := model.StoryLine{Text: line}
		if byRule {
			l.From = comic.FromAI
		}
		src.lines = append(src.lines, l)
	}
	var gist *model.Gist
	if job, ok := s.store.GetJobByGame(g.ID); ok && job.DesignDoc != nil {
		gist = job.DesignDoc.Gist
		if known := creative.StoryLines(job.DesignDoc); sameStory(known, src.lines) {
			src.lines = known
		}
	}
	src.art = gameArt(g)
	if !withPhotos {
		return src
	}
	for i := 0; i < creative.MaxContentAssets; i++ {
		ref := pipeline.ContentSourceRef(i)
		if _, _, ok := s.store.GetArtifact(g.ID, pipeline.ContentSourceArtifact(ref)); !ok {
			continue
		}
		p := comic.Picture{ID: ref, Kind: comic.KindPhoto}
		if gist != nil {
			for _, subject := range gist.Subjects {
				if subject.Asset == i && subject.Picture {
					p.Label, p.Words, p.Hero = subject.Name, subject.NameFrom == "creator", subject.Role == "hero"
					break
				}
			}
		}
		src.photos = append(src.photos, p)
	}
	if _, _, ok := s.store.GetArtifact(g.ID, pipeline.SourceArtifact); ok {
		src.photos = append(src.photos, comic.Picture{ID: drawingPicture, Kind: comic.KindPhoto})
	}
	return src
}

func sameStory(a, b []model.StoryLine) bool {
	return slices.EqualFunc(a, b, func(x, y model.StoryLine) bool { return x.Text == y.Text })
}

// gameArt is the cast of a game: the pictures of its hero, what it collects
// and what it avoids, each once, in the order they appear.
func gameArt(g *model.Game) []comic.Picture {
	if g.GameIR == nil {
		return nil
	}
	labels := map[string]string{}
	for _, a := range g.GameIR.Assets {
		if a.Kind == "image" && a.URI != "" {
			labels[a.ID] = a.AltText
		}
	}
	var out []comic.Picture
	seen := map[string]bool{}
	for _, kind := range []string{"player", "pickup", "obstacle", "enemy"} {
		for _, scene := range g.GameIR.Scenes {
			for _, e := range scene.Entities {
				label, ok := labels[e.AssetID]
				if e.Kind != kind || !ok || seen[e.AssetID] {
					continue
				}
				seen[e.AssetID] = true
				out = append(out, comic.Picture{ID: artPrefix + e.AssetID, Kind: comic.KindArt, Label: label})
			}
		}
	}
	return out
}

func comicPictureURL(gameID, revision, picture string) string {
	return "/v1/games/" + url.PathEscape(gameID) + "/comic/" + revision + "/" + url.PathEscape(picture)
}

// comicPanelViews resolves picture names to addresses. revision says under
// which review state the originals are asked for.
func (s *Server) comicPanelViews(g *model.Game, panels []model.ComicPanel, revision, posterURL string, draft bool) []comicPanelView {
	out := make([]comicPanelView, 0, len(panels))
	for _, p := range panels {
		v := comicPanelView{Kind: "words", Text: p.Text, From: p.From, Speech: p.Speech}
		if asset, isArt := strings.CutPrefix(p.Picture, artPrefix); isArt {
			v.Kind, v.ImageURL = comic.KindArt, "/v1/games/"+url.PathEscape(g.ID)+"/assets/"+url.PathEscape(asset)
		} else if p.Picture == comic.KindPoster {
			v.Kind, v.ImageURL = comic.KindPoster, posterURL
		} else if p.Picture != "" {
			v.Kind, v.ImageURL = comic.KindPhoto, comicPictureURL(g.ID, revision, p.Picture)
			if data, _, ok := s.comicOriginal(g, p.Picture); ok {
				if size, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && size.Height > 0 {
					v.Aspect = math.Round(100*float64(size.Width)/float64(size.Height)) / 100
				}
			}
		}
		if draft {
			v.Picture = p.Picture
		}
		out = append(out, v)
	}
	return out
}

// publicComic is what anyone who can open the game sees: the creator's comic
// while it is public, otherwise one made only of what the game already shows.
func (s *Server) publicComic(g *model.Game, preview feedPreview) *comicView {
	if c := g.Comic; c != nil && c.Status == comic.Approved && len(c.Panels) > 0 {
		return &comicView{Source: "author", Why: c.Why,
			Panels: s.comicPanelViews(g, c.Panels, strconv.Itoa(c.Revision), "", false)}
	}
	src := s.comicSource(g, false)
	published := g.Idea
	if strings.TrimSpace(published) == "" {
		published = g.Caption
	}
	panels := comic.FromGame(preview.PosterURL != "", published, src.art, src.lines, g.Told)
	if len(panels) == 0 {
		return nil
	}
	return &comicView{Source: "game", Panels: s.comicPanelViews(g, panels, "", preview.PosterURL, false)}
}

func (s *Server) handleGetComic(w http.ResponseWriter, r *http.Request) {
	game, ok := s.deliverableGame(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	view := s.publicComic(game, safeFeedPreview(game, publishedGameVersion(game)))
	if view == nil {
		writeErr(w, http.StatusNotFound, "this game has no comic")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// ownComicGame is the caller's own finished game.
func (s *Server) ownComicGame(w http.ResponseWriter, r *http.Request) (*model.Game, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	g, ok := s.store.GetGame(r.PathValue("id"))
	if !ok || userID(r) == "" || g.OwnerID != userID(r) {
		// One answer for both, so nobody learns that a private game exists.
		writeErr(w, http.StatusNotFound, "game not found")
		return nil, false
	}
	if g.Status != model.GameReady {
		writeErr(w, http.StatusConflict, "the game is not ready yet")
		return nil, false
	}
	return g, true
}

func (s *Server) handleComicDraft(w http.ResponseWriter, r *http.Request) {
	g, ok := s.ownComicGame(w, r)
	if !ok {
		return
	}
	src := s.comicSource(g, true)
	panels, why, status := comic.Suggest(src.photos, src.art, src.lines), "", ""
	if c := g.Comic; c != nil && len(c.Panels) > 0 {
		panels, why, status = c.Panels, c.Why, c.Status
	}
	pictures := make([]comicPictureView, 0, len(src.photos)+len(src.art))
	for _, p := range append(slices.Clone(src.photos), src.art...) {
		one := s.comicPanelViews(g, []model.ComicPanel{{Picture: p.ID}}, draftRevision, "", true)[0]
		pictures = append(pictures, comicPictureView{Picture: p.ID, Kind: p.Kind, Label: p.Label, ImageURL: one.ImageURL, Aspect: one.Aspect})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"game_id": g.ID, "title": g.Title, "status": status, "why": why,
		"panels": s.comicPanelViews(g, panels, draftRevision, "", true), "pictures": pictures,
		"limits": map[string]int{"panels": comic.MaxPanels, "text": comic.MaxText, "why": comic.MaxWhy},
	})
}

// comicProblem is why a comic or a post is refused. Without a code the
// message alone is the answer.
type comicProblem struct {
	status        int
	code, message string
}

func (p *comicProblem) write(w http.ResponseWriter) {
	if p.code == "" {
		writeErr(w, p.status, p.message)
		return
	}
	writeErrorCode(w, p.status, p.code, p.message)
}

// chosenComic checks what a creator sent and returns the comic to keep. It is
// public at once, unless its words match the screening list or a reviewer took
// this game's comic down before: then it waits for a person. Nothing is stored
// here.
func (s *Server) chosenComic(ctx context.Context, g *model.Game, req *comicRequest) (*model.Comic, *comicProblem) {
	src := s.comicSource(g, true)
	c, problem := comic.Build(req.Panels, req.Why, append(slices.Clone(src.photos), src.art...), src.lines, blockedWords)
	if problem != "" {
		return nil, &comicProblem{http.StatusBadRequest, "invalid_comic", problem}
	}
	c.Revision, c.Status, c.UpdatedAt = 1, comic.Approved, time.Now().UTC()
	if g.Comic != nil {
		c.Revision = g.Comic.Revision + 1
		c.TakenDown = g.Comic.TakenDown || g.Comic.Status == comic.Rejected
	}
	if c.TakenDown || len(screenComic(c)) > 0 {
		c.Status = comic.Pending
	}
	if p := s.scanComicPictures(ctx, g, c); p != nil {
		return nil, p
	}
	return c, nil
}

// screenComic is the word categories a comic matches.
func screenComic(c *model.Comic) []string { return screenPublication(&model.Game{Comic: c}) }

// scanComicPictures puts each original through the same safety scan as an
// uploaded preview, when one is configured.
func (s *Server) scanComicPictures(ctx context.Context, g *model.Game, c *model.Comic) *comicProblem {
	unavailable := &comicProblem{http.StatusServiceUnavailable, "comic_pictures_unavailable", "your pictures can't be checked right now; try again later"}
	seen := map[string]bool{}
	for _, p := range c.Panels {
		data, _, ok := s.comicOriginal(g, p.Picture)
		if !ok || seen[p.Picture] {
			continue
		}
		seen[p.Picture] = true
		if s.previewScanner == nil {
			if s.previewScanRequired {
				return unavailable
			}
			continue
		}
		scan, err := s.previewScanner.ScanPreview(ctx, g.ID, c.Revision, "comic/"+p.Picture, data)
		status := scan.Status
		if err != nil {
			status = "error"
		} else if status == "" {
			status = "pending"
		}
		if auditErr := s.persistAudit(ctx, moderationAuditEvent{ID: pipeline.NewID(), Action: "comic_picture_scan", GameID: g.ID,
			ActorID: "preview-scanner", Status: status, Reason: scan.Reason, CreatedAt: time.Now().UTC()}); auditErr != nil || err != nil {
			return unavailable
		}
		if scan.Status != "passed" {
			return &comicProblem{http.StatusUnprocessableEntity, "comic_picture_refused", "one of the pictures can't be shown in a comic"}
		}
	}
	return nil
}

// comicOriginal is one of the creator's own pictures by name. Any other name
// finds nothing, so a request can never reach another stored file.
func (s *Server) comicOriginal(g *model.Game, picture string) ([]byte, string, bool) {
	if picture == drawingPicture {
		return s.store.GetArtifact(g.ID, pipeline.SourceArtifact)
	}
	n, isAsset := strings.CutPrefix(picture, "asset_")
	i, err := strconv.Atoi(n)
	if !isAsset || err != nil || i < 1 || i > creative.MaxContentAssets || picture != pipeline.ContentSourceRef(i-1) {
		return nil, "", false
	}
	if data, contentType, ok := s.store.GetArtifact(g.ID, pipeline.ContentWholeArtifact(picture)); ok {
		return data, contentType, ok
	}
	return s.store.GetArtifact(g.ID, pipeline.ContentSourceArtifact(picture))
}

func (s *Server) handlePutComic(w http.ResponseWriter, r *http.Request) {
	var req comicRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	g, ok := s.ownComicGame(w, r)
	if !ok {
		return
	}
	if g.PublishedAt == nil {
		writeErrorCode(w, http.StatusConflict, "not_posted", "send the comic with the post")
		return
	}
	c, problem := s.chosenComic(r.Context(), g, &req)
	if problem != nil {
		writeErrorCode(w, problem.status, problem.code, problem.message)
		return
	}
	if !s.saveComic(w, r, g, c, "comic_changed") {
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"game_id": g.ID, "status": c.Status, "revision": c.Revision})
}

func (s *Server) handleDeleteComic(w http.ResponseWriter, r *http.Request) {
	g, ok := s.ownComicGame(w, r)
	if !ok {
		return
	}
	if g.Comic != nil && !s.saveComic(w, r, g,
		&model.Comic{Revision: g.Comic.Revision, Status: comic.Removed, UpdatedAt: time.Now().UTC(),
			TakenDown: g.Comic.TakenDown || g.Comic.Status == comic.Rejected}, "comic_removed") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"game_id": g.ID, "status": ""})
}

// saveComic records the change, then makes it. The comic that was showing
// stops showing at once.
func (s *Server) saveComic(w http.ResponseWriter, r *http.Request, g *model.Game, c *model.Comic, action string, reasons ...string) bool {
	reason := fmt.Sprintf("revision %d", c.Revision)
	for _, why := range reasons {
		if why != "" {
			reason += ": " + why
		}
	}
	if err := s.persistAudit(r.Context(), moderationAuditEvent{ID: pipeline.NewID(), Action: action, GameID: g.ID,
		ActorID: moderationActor(r), Status: c.Status, Reason: reason, CreatedAt: time.Now().UTC()}); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "could not persist moderation audit")
		return false
	}
	g.Comic, g.UpdatedAt = c, time.Now().UTC()
	s.store.UpdateGame(g)
	return true
}

func (s *Server) handleComicPicture(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Vary", "Authorization, X-User-ID, X-Moderation-Token, Cookie")
	refuse := func() {
		w.Header().Set("Cache-Control", "private, no-store")
		writeErr(w, http.StatusNotFound, "picture not found")
	}
	g, ok := s.store.GetGame(r.PathValue("id"))
	if !ok {
		refuse()
		return
	}
	picture, revision := r.PathValue("picture"), r.PathValue("revision")
	owner := userID(r) != "" && userID(r) == g.OwnerID
	if revision != draftRevision || !owner {
		c := g.Comic
		shown := c != nil && revision == strconv.Itoa(c.Revision) &&
			slices.ContainsFunc(c.Panels, func(p model.ComicPanel) bool { return p.Picture == picture })
		if !shown || !(owner || isReviewer(r) || c.Status == comic.Approved && s.canDeliver(g, userID(r))) {
			refuse()
			return
		}
	}
	data, contentType, ok := s.comicOriginal(g, picture)
	if !ok {
		refuse()
		return
	}
	// Always asked again, so a picture its creator takes back is gone.
	etag := strongETag(data)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if revision == draftRevision || !owner && isReviewer(r) {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(data)
}

// handlePendingComics lists the comics waiting for a person, oldest first.
// The review screen reads /v1/moderation/queue, which has the posts too.
func (s *Server) handlePendingComics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if !requireModerationToken(w, r) {
		return
	}
	type row struct {
		GameID         string           `json:"game_id"`
		Title          string           `json:"title"`
		OwnerID        string           `json:"owner_id"`
		GameModeration string           `json:"game_moderation_status,omitempty"`
		Revision       int              `json:"revision"`
		UpdatedAt      time.Time        `json:"updated_at"`
		Panels         []comicPanelView `json:"panels"`
		Why            string           `json:"why,omitempty"`
	}
	rows := []row{}
	for _, g := range s.store.ListGames() {
		if c := g.Comic; c != nil && c.Status == comic.Pending {
			rows = append(rows, row{g.ID, g.Title, g.OwnerID, g.ModerationStatus, c.Revision, c.UpdatedAt,
				s.comicPanelViews(g, c.Panels, strconv.Itoa(c.Revision), "", false), c.Why})
		}
	}
	slices.SortStableFunc(rows, func(a, b row) int { return a.UpdatedAt.Compare(b.UpdatedAt) })
	writeJSON(w, http.StatusOK, map[string]any{"comics": rows})
}

func (s *Server) handleModerateComic(w http.ResponseWriter, r *http.Request) {
	if !requireReviewer(w, r) {
		return
	}
	var req struct {
		Status   string `json:"status"`
		Revision int    `json:"revision"`
		Reason   string `json:"reason"`
		From     string `json:"from"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Status != comic.Approved && req.Status != comic.Rejected {
		writeErr(w, http.StatusBadRequest, "status must be approved or rejected")
		return
	}
	g, ok := s.store.GetGame(r.PathValue("id"))
	if !ok || g.Comic == nil || len(g.Comic.Panels) == 0 {
		writeErr(w, http.StatusNotFound, "comic not found")
		return
	}
	if req.Revision != g.Comic.Revision {
		writeErrorCode(w, http.StatusConflict, "comic_changed", "the creator changed this comic; review the new one")
		return
	}
	if req.From != "" && req.From != g.Comic.Status {
		writeErrorCode(w, http.StatusConflict, "already_decided", "this comic was decided already")
		return
	}
	c := *g.Comic
	c.Status, c.TakenDown = req.Status, req.Status == comic.Rejected
	if !s.saveComic(w, r, g, &c, "comic_moderation_changed", reviewReason(req.Reason)) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"game_id": g.ID, "status": c.Status, "revision": c.Revision})
}

// moderateComicWithPost lets the decision on a waiting post cover the comic it
// was sent with. A comic changed since then waits for its own review, since
// the reviewer may have seen the earlier one.
func moderateComicWithPost(g *model.Game, status string) {
	if comicCameWithPost(g) && (status == comic.Approved || status == comic.Rejected) {
		g.Comic.Status, g.Comic.TakenDown = status, status == comic.Rejected
	}
}

// removeOwnerComics takes down the comics of a deleted account. The games
// stay, as docs/AUTH.md says; the person's own pictures and words do not.
func (s *Server) removeOwnerComics(owner string) {
	for _, g := range s.store.ListGames() {
		if g.OwnerID == owner && g.Comic != nil {
			g.Comic = &model.Comic{Revision: g.Comic.Revision, Status: comic.Removed, UpdatedAt: time.Now().UTC()}
			s.store.UpdateGame(g)
		}
	}
}

// publicGame is a game as anyone but its owner may read it: without the
// private words it was made from, the design job that holds the creator's
// notes, or a comic that is not public yet. The feed card carries the
// public comic.
func publicGame(g *model.Game, viewer string) *model.Game {
	if g == nil || viewer != "" && viewer == g.OwnerID {
		return g
	}
	out := *g
	out.Intent, out.JobID, out.Comic, out.PlayableExpression = "", "", nil, nil
	out.PostWhenReady, out.RequestID = nil, ""
	return &out
}

func publicGames(games []*model.Game, viewer string) []*model.Game {
	out := make([]*model.Game, len(games))
	for i, g := range games {
		out[i] = publicGame(g, viewer)
	}
	return out
}
