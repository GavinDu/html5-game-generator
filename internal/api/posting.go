package api

// Posting a game. One request can do all of it: POST /v1/games with "post"
// makes a game and posts it with its comic when it is ready, whether or not
// the app is still open. POST /v1/games/{id}/publish posts a finished one, and
// PUT /v1/games/{id}/post changes the words of a posted one. All three go
// through the same checks (docs/POSTING.md).

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"doodlequest/internal/comic"
	"doodlequest/internal/creative"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/recipe"
)

const (
	maxCaptionBytes  = 1000
	maxTopics        = 10
	maxTopicBytes    = 40
	maxRequestIDSize = 64
)

// postWords checks and tidies the words of a post.
func postWords(caption, idea string, rawTopics []string) (string, string, []string, *comicProblem) {
	refuse := func(message string) (string, string, []string, *comicProblem) {
		return "", "", nil, &comicProblem{status: http.StatusBadRequest, message: message}
	}
	if len(caption) > maxCaptionBytes {
		return refuse(fmt.Sprintf("caption must be at most %d characters", maxCaptionBytes))
	}
	// The idea line is one line on the card: newlines fold to spaces.
	idea = strings.Join(strings.Fields(idea), " ")
	if len([]rune(idea)) > creative.MaxIdeaRunes {
		return refuse(fmt.Sprintf("idea must be at most %d characters", creative.MaxIdeaRunes))
	}
	topics := make([]string, 0, len(rawTopics))
	seen := map[string]bool{}
	for _, t := range rawTopics {
		t = strings.TrimSpace(strings.TrimPrefix(t, "#"))
		if t == "" {
			continue
		}
		if len(t) > maxTopicBytes {
			return refuse(fmt.Sprintf("topic must be at most %d characters", maxTopicBytes))
		}
		if k := strings.ToLower(t); !seen[k] {
			topics = append(topics, t)
			seen[k] = true
		}
		if len(topics) > maxTopics {
			return refuse(fmt.Sprintf("at most %d topics are allowed", maxTopics))
		}
	}
	return strings.TrimSpace(caption), idea, topics, nil
}

// postPlan checks what a create request says about posting, before anything
// is made, so a game never finishes and then can't be posted for its words.
func postPlan(req *model.CreateGameRequest, owner string) (*model.PostPlan, *comicProblem) {
	if len(req.RequestID) > maxRequestIDSize {
		return nil, &comicProblem{status: http.StatusBadRequest, message: fmt.Sprintf("request_id must be at most %d characters", maxRequestIDSize)}
	}
	if owner == "" {
		req.RequestID = "" // nobody to tell apart
	}
	if req.Post == nil {
		return nil, nil
	}
	if owner == "" {
		return nil, &comicProblem{http.StatusUnauthorized, "sign_in_to_post", "sign in to post a game"}
	}
	caption, idea, topics, problem := postWords(req.Post.Caption, req.Post.Idea, req.Post.Topics)
	if problem != nil {
		return nil, problem
	}
	return &model.PostPlan{Caption: caption, Idea: idea, Topics: topics, AllowRemixes: req.Post.AllowRemixes}, nil
}

// madeBefore is the game an owner's request already made. The caller holds
// createMu.
func (s *Server) madeBefore(owner, requestID string) (*model.Game, *model.Job, bool) {
	id := ""
	s.store.EachGame(func(g *model.Game) {
		if g.RequestID == requestID && g.OwnerID == owner {
			id = g.ID
		}
	})
	if id == "" {
		return nil, nil, false
	}
	game, haveGame := s.store.GetGame(id)
	job, haveJob := s.store.GetJobByGame(id)
	return game, job, haveGame && haveJob
}

// postWhenReady posts a game that has just become ready, when its creator
// asked for that as they made it. Whatever goes wrong leaves the game private
// and ready, for its creator to post. The pipeline waits for it, so a job that
// reads as done has its post out.
func (s *Server) postWhenReady(gameID string) {
	defer func() {
		// It runs outside any request, where a panic would stop the server.
		if p := recover(); p != nil {
			log.Printf("posting game %s when ready: panic: %v", gameID, p)
		}
	}()
	g, ok := s.store.GetGame(gameID)
	if !ok || g.PostWhenReady == nil {
		return
	}
	s.socialMu.RLock()
	gone := s.deletedSubjects[g.OwnerID]
	s.socialMu.RUnlock()
	if gone {
		return
	}
	plan := g.PostWhenReady
	if _, problem := s.postGame(context.Background(), gameID, publishPostRequest{Caption: plan.Caption, Idea: plan.Idea, Topics: plan.Topics,
		RemixParentID: g.ParentGameID, AllowRemixes: plan.AllowRemixes, DefaultComic: true}); problem != nil {
		log.Printf("game %s stays private: %s", gameID, problem.message)
	}
}

// PostReadyGames posts the games that became ready as the server stopped,
// before they could be posted. Only games made with a post plan have one, so
// an older or private game is never touched. It returns how many it posted.
func (s *Server) PostReadyGames() int {
	var waiting []string
	s.store.EachGame(func(g *model.Game) {
		if g.PostWhenReady != nil && g.Status == model.GameReady && g.PublishedAt == nil {
			waiting = append(waiting, g.ID)
		}
	})
	n := 0
	for _, id := range waiting {
		s.postWhenReady(id)
		if g, ok := s.store.GetGame(id); ok && g.PublishedAt != nil {
			n++
		}
	}
	return n
}

func (s *Server) handlePublishPost(w http.ResponseWriter, r *http.Request) {
	var req publishPostRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	if g, ok := s.store.GetGame(id); ok && g.OwnerID != userID(r) {
		writeErr(w, http.StatusForbidden, "only the creator can publish this game")
		return
	}
	g, problem := s.postGame(r.Context(), id, req)
	if problem != nil {
		problem.write(w)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"post": g, "moderation_status": g.ModerationStatus})
}

// postGame makes a finished game public, once. Whoever calls it has checked
// that the creator asked.
func (s *Server) postGame(ctx context.Context, id string, req publishPostRequest) (*model.Game, *comicProblem) {
	refuse := func(status int, message string) (*model.Game, *comicProblem) {
		return nil, &comicProblem{status: status, message: message}
	}
	s.postMu.Lock()
	defer s.postMu.Unlock()
	g, ok := s.store.GetGame(id)
	if !ok {
		return refuse(http.StatusNotFound, "game not found")
	}
	if g.Status != model.GameReady || g.Quarantined {
		return refuse(http.StatusConflict, "game must be ready and not quarantined")
	}
	if req.RemixParentID != "" {
		parent, exists := s.store.GetGame(req.RemixParentID)
		if !exists || parent.Status != model.GameReady || parent.Visibility != model.VisibilityPublic || parent.Quarantined || parent.ModerationStatus == "pending" || parent.ModerationStatus == "rejected" {
			return refuse(http.StatusBadRequest, "remix_parent_id must identify an eligible public game")
		}
	}
	if g.PublishedAt != nil {
		return refuse(http.StatusConflict, "published versions are immutable; create a new version to edit a post")
	}
	caption, idea, topics, problem := postWords(req.Caption, req.Idea, req.Topics)
	if problem != nil {
		return nil, problem
	}
	var chosen *model.Comic
	switch {
	case req.Comic != nil:
		c, problem := s.chosenComic(ctx, g, req.Comic)
		if problem != nil {
			return nil, problem
		}
		chosen = c
	case req.DefaultComic:
		if len(topics) == 0 {
			topics = topicsOf(g.Recipe)
		}
		chosen = s.defaultComic(ctx, g, idea)
	}
	original := *g
	if g.Manifest != nil {
		manifest := *g.Manifest
		original.Manifest = &manifest
	}
	now := time.Now().UTC()
	g.Caption, g.Idea, g.Topics = caption, idea, topics
	g.RemixParentID = strings.TrimSpace(req.RemixParentID)
	// Public visibility alone is not a license for unrelated creators to
	// copy the game IR or source assets.
	g.RemixAllowed = req.AllowRemixes
	g.PublishedAt, g.PublishedVersion, g.PostWhenReady = &now, 1, nil
	if chosen != nil {
		chosen.Revision, chosen.UpdatedAt = 1, now
		g.Comic = chosen
	}
	g.Visibility = model.VisibilityPublic
	if g.Manifest != nil {
		g.Manifest.Visibility = model.VisibilityPublic
	}
	g.UpdatedAt = now
	// A post and its comic go public at once. Only one whose words match the
	// screening list waits for a person, comic and all.
	g.ModerationStatus = comic.Approved
	flags := screenPublication(g)
	if len(flags) > 0 {
		g.ModerationStatus = comic.Pending
	}
	if chosen != nil {
		chosen.Status = g.ModerationStatus
	}
	if problem := s.savePost(ctx, g, &original, flags); problem != nil {
		return nil, problem
	}
	s.attachPublishPoster(ctx, g)
	s.invalidateDeliveryCache(ctx, g.ID)
	return g, nil
}

// savePost stores a post, and with flags the report a person decides on.
func (s *Server) savePost(ctx context.Context, g, original *model.Game, flags []string) *comicProblem {
	if len(flags) == 0 {
		s.store.UpdateGame(g)
		return nil
	}
	now := time.Now().UTC()
	report := socialReport{
		ID: pipeline.NewID(), GameID: g.ID, Reporter: "automated-screening",
		Reason:    "automated_screening: " + strings.Join(flags, ","),
		CreatedAt: now, Status: "open",
	}
	// Screening audit must be durable before the publish mutation. Otherwise
	// an audit-write failure leaves the game pending with no moderator queue
	// item, and the creator cannot retry publication.
	if err := s.persistAudit(ctx, moderationAuditEvent{
		ID: pipeline.NewID(), Action: "automated_screening_flagged",
		GameID: g.ID, ReportID: report.ID, ActorID: "automated-screening",
		Status: "open", Reason: strings.Join(flags, ","), CreatedAt: now,
	}); err != nil {
		return &comicProblem{status: http.StatusServiceUnavailable, message: "could not persist moderation audit"}
	}
	s.store.UpdateGame(g)
	s.socialMu.Lock()
	defer s.socialMu.Unlock()
	s.reports = append(s.reports, report)
	if err := s.persistSocialStateLocked(); err != nil {
		s.reports = s.reports[:len(s.reports)-1]
		s.store.UpdateGame(original)
		return &comicProblem{status: http.StatusServiceUnavailable, message: "could not persist moderation queue"}
	}
	return nil
}

// defaultComic is the comic of a post whose creator laid none out, or nil
// when the one made from the game itself (publicComic) serves it: without
// pictures of theirs, or when one can't be shown.
func (s *Server) defaultComic(ctx context.Context, g *model.Game, idea string) *model.Comic {
	src := s.comicSource(g, true)
	panels := comic.Default(src.photos, src.art, src.lines, idea)
	if len(panels) == 0 {
		return nil
	}
	c, problem := s.chosenComic(ctx, g, &comicRequest{Panels: panels})
	if problem != nil {
		log.Printf("game %s is posted without its creator's pictures: %s", g.ID, problem.message)
		return nil
	}
	return c
}

// topicsOf names what kind of game it is, for a post without topics: people
// find games and leave kinds out by them.
func topicsOf(r *recipe.Recipe) []string {
	if r == nil {
		return nil
	}
	if r.Genre != "" {
		return []string{r.Genre}
	}
	if kind := r.Mechanic(); kind != "" {
		return []string{kind}
	}
	return nil
}

type editPostRequest struct {
	Caption      *string   `json:"caption"`
	Idea         *string   `json:"idea"`
	Topics       *[]string `json:"topics"`
	AllowRemixes *bool     `json:"allow_remixes"`
}

// handleEditPost changes the words of the caller's own posted game. What is
// left out stays as it is. The game itself never changes, and its comic has
// its own request (comic.go).
func (s *Server) handleEditPost(w http.ResponseWriter, r *http.Request) {
	var req editPostRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	s.postMu.Lock()
	defer s.postMu.Unlock()
	g, ok := s.ownComicGame(w, r)
	if !ok {
		return
	}
	if g.PublishedAt == nil {
		writeErrorCode(w, http.StatusConflict, "not_posted", "this game is not posted")
		return
	}
	original := *g
	caption, idea, topics := g.Caption, g.Idea, g.Topics
	if req.Caption != nil {
		caption = *req.Caption
	}
	if req.Idea != nil {
		idea = *req.Idea
	}
	if req.Topics != nil {
		topics = *req.Topics
	}
	caption, idea, topics, problem := postWords(caption, idea, topics)
	if problem != nil {
		problem.write(w)
		return
	}
	g.Caption, g.Idea, g.Topics, g.UpdatedAt = caption, idea, topics, time.Now().UTC()
	if req.AllowRemixes != nil {
		g.RemixAllowed = *req.AllowRemixes
	}
	// Only a post that is showing goes back to wait; one that waits or was
	// taken down is with a person already.
	var flags []string
	if g.ModerationStatus == comic.Approved || g.ModerationStatus == "" {
		if flags = screenPublication(g); len(flags) > 0 {
			g.ModerationStatus = comic.Pending
		}
	}
	if problem := s.savePost(r.Context(), g, &original, flags); problem != nil {
		problem.write(w)
		return
	}
	s.invalidateDeliveryCache(r.Context(), g.ID)
	writeJSON(w, http.StatusOK, map[string]any{"post": g, "moderation_status": g.ModerationStatus})
}
