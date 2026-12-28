package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"doodlequest/internal/comic"
	"doodlequest/internal/creative"
	"doodlequest/internal/model"
	"doodlequest/internal/pipeline"
	"doodlequest/internal/socialgraph"
)

type commentIdempotencyRecord struct {
	UserID  string        `json:"user_id"`
	GameID  string        `json:"game_id"`
	Body    string        `json:"body"`
	Comment socialComment `json:"comment"`
}

type socialComment struct {
	ID        string    `json:"id"`
	GameID    string    `json:"game_id"`
	UserID    string    `json:"user_id"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}
type socialReport struct {
	ID               string     `json:"id"`
	GameID           string     `json:"game_id"`
	Reporter         string     `json:"reporter_id"`
	Reason           string     `json:"reason"`
	CreatedAt        time.Time  `json:"created_at"`
	Status           string     `json:"status"`
	ResolvedAt       *time.Time `json:"resolved_at,omitempty"`
	ResolvedBy       string     `json:"resolved_by,omitempty"`
	ResolutionReason string     `json:"resolution_reason,omitempty"`
}
type socialEventKey struct {
	UserID  string
	EventID string
}

type socialEvent struct {
	SchemaVersion       int       `json:"schema_version,omitempty"`
	EventID             string    `json:"event_id,omitempty"`
	UserID              string    `json:"user_id"`
	GameID              string    `json:"game_id"`
	Kind                string    `json:"kind"`
	DurationMS          int       `json:"duration_ms,omitempty"`
	ExpectedMS          int       `json:"expected_duration_ms,omitempty"`
	PreviewDwellMS      int       `json:"preview_dwell_ms,omitempty"`
	TimeToInteractiveMS int       `json:"time_to_interactive_ms,omitempty"`
	TimeToFirstInputMS  int       `json:"time_to_first_input_ms,omitempty"`
	FrameTimeP95MS      int       `json:"frame_time_p95_ms,omitempty"`
	FrameTimeAvgMS      int       `json:"frame_time_avg_ms,omitempty"`
	FrameCount          int       `json:"frame_count,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
}
type publishPostRequest struct {
	Caption       string   `json:"caption"`
	Idea          string   `json:"idea,omitempty"`
	Topics        []string `json:"topics"`
	RemixParentID string   `json:"remix_parent_id,omitempty"`
	AllowRemixes  bool     `json:"allow_remixes"`
	// Comic is what the creator chose to show of their pictures and story.
	// Without it nothing of theirs goes public beyond caption and idea.
	Comic *comicRequest `json:"comic,omitempty"`
}
type textRequest struct {
	Body string `json:"body"`
}
type reactionRequest struct {
	Reaction string `json:"reaction"`
}
type reportRequest struct {
	Reason string `json:"reason"`
}
type moderationRequest struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
	// From, when given, is the status the decision was made on; another
	// one by now is 409, so two open screens can't undo each other.
	From string `json:"from"`
}
type socialFeedbackRequest struct {
	Kind string `json:"kind"`
}
type socialEventRequest struct {
	SchemaVersion       int    `json:"schema_version"`
	EventID             string `json:"event_id"`
	GameID              string `json:"game_id"`
	Kind                string `json:"kind"`
	DurationMS          int    `json:"duration_ms"`
	ExpectedMS          int    `json:"expected_duration_ms"`
	PreviewDwellMS      int    `json:"preview_dwell_ms"`
	TimeToInteractiveMS int    `json:"time_to_interactive_ms"`
	TimeToFirstInputMS  int    `json:"time_to_first_input_ms"`
	FrameTimeP95MS      int    `json:"frame_time_p95_ms"`
	FrameTimeAvgMS      int    `json:"frame_time_avg_ms"`
	FrameCount          int    `json:"frame_count"`
}

type creatorProfile struct {
	DisplayName string    `json:"display_name"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type creatorProfileRequest struct {
	DisplayName string `json:"display_name"`
	AvatarURL   string `json:"avatar_url"`
}

type socialStateSnapshot struct {
	MutedTopics        map[string]map[string]bool          `json:"muted_topics"`
	CommentIdempotency map[string]commentIdempotencyRecord `json:"comment_idempotency"`
	Reactions          map[string]map[string]string        `json:"reactions"`
	Comments           map[string][]socialComment          `json:"comments"`
	Saves              map[string]map[string]bool          `json:"saves"`
	Blocks             map[string]map[string]bool          `json:"blocks"`
	NotInterested      map[string]map[string]bool          `json:"not_interested"`
	Reports            []socialReport                      `json:"reports"`
	Events             []socialEvent                       `json:"events"`
	// Follows were the one social edge missing from the snapshot
	// (architecture review 2026-10-23): every other relation survived
	// a restart, follow graphs silently reset.
	Follows         map[string]map[string]struct{}  `json:"follows"`
	FollowedAt      map[string]map[string]time.Time `json:"followed_at,omitempty"`
	ReactedAt       map[string]map[string]time.Time `json:"reacted_at,omitempty"`
	ActivitySeen    map[string]time.Time            `json:"activity_seen,omitempty"`
	TasteResetAt    map[string]time.Time            `json:"taste_reset_at,omitempty"`
	Profiles        map[string]creatorProfile       `json:"profiles,omitempty"`
	DeletedSubjects map[string]bool                 `json:"deleted_subjects,omitempty"`
}

func socialStatePath() string {
	if path := strings.TrimSpace(os.Getenv("DQ_SOCIAL_STATE_FILE")); path != "" {
		return path
	}
	return filepath.Join("telemetry", "social-state.json")
}
func socialEventsPath() string {
	if path := strings.TrimSpace(os.Getenv("DQ_SOCIAL_EVENTS_FILE")); path != "" {
		return path
	}
	return filepath.Join("telemetry", "social-events.jsonl")
}
func persistSocialEvent(ev socialEvent) {
	data, err := json.Marshal(ev)
	if err != nil {
		return
	}
	path := socialEventsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(data, '\n'))
	_ = f.Close()
}

func (s *Server) loadSocialState() {
	data, err := os.ReadFile(socialStatePath())
	if err == nil {
		var state socialStateSnapshot
		if json.Unmarshal(data, &state) == nil {
			s.socialMu.Lock()
			if state.Reactions != nil {
				s.reactions = state.Reactions
			}
			if state.Comments != nil {
				s.comments = state.Comments
			}
			if state.Saves != nil {
				s.saves = state.Saves
			}
			if state.Blocks != nil {
				s.blocks = state.Blocks
			}
			if state.NotInterested != nil {
				s.notInterested = state.NotInterested
			}
			if state.MutedTopics != nil {
				s.mutedTopics = state.MutedTopics
			}
			if state.CommentIdempotency != nil {
				s.commentIdempotency = state.CommentIdempotency
			}
			s.reports = state.Reports
			s.events = state.Events
			if state.Follows != nil {
				s.follows = state.Follows
			}
			if state.FollowedAt != nil {
				s.followedAt = state.FollowedAt
			}
			if state.ReactedAt != nil {
				s.reactedAt = state.ReactedAt
			}
			if state.ActivitySeen != nil {
				s.activitySeen = state.ActivitySeen
			}
			if state.TasteResetAt != nil {
				s.tasteResetAt = state.TasteResetAt
			}
			if state.Profiles != nil {
				s.profiles = state.Profiles
			}
			if state.DeletedSubjects != nil {
				s.deletedSubjects = state.DeletedSubjects
			}
			s.socialMu.Unlock()
		}
	}
	// Events use append-only JSONL so a single impression doesn't rewrite all social state.
	raw, err := os.ReadFile(socialEventsPath())
	if err == nil {
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) > 20000 {
			lines = lines[len(lines)-20000:]
		}
		loaded := make([]socialEvent, 0, len(lines))
		for _, line := range lines {
			var ev socialEvent
			if json.Unmarshal([]byte(line), &ev) == nil {
				loaded = append(loaded, ev)
			}
		}
		s.socialMu.Lock()
		s.events = append(s.events, loaded...)
		if len(s.events) > 20000 {
			s.events = append([]socialEvent(nil), s.events[len(s.events)-20000:]...)
		}
		s.socialMu.Unlock()
	}
	s.socialMu.Lock()
	if s.socialEventIDs == nil {
		s.socialEventIDs = make(map[socialEventKey]struct{})
	}
	for _, event := range s.events {
		if event.EventID != "" {
			s.socialEventIDs[socialEventKey{UserID: event.UserID, EventID: event.EventID}] = struct{}{}
		}
	}
	s.socialMu.Unlock()
}

// appendSocialEventLocked maintains the bounded event window and its
// O(1) idempotency index. The caller must hold socialMu.
func (s *Server) appendSocialEventLocked(event socialEvent) {
	if s.socialEventIDs == nil {
		s.socialEventIDs = make(map[socialEventKey]struct{})
	}
	s.events = append(s.events, event)
	if event.EventID != "" {
		s.socialEventIDs[socialEventKey{UserID: event.UserID, EventID: event.EventID}] = struct{}{}
	}
	if len(s.events) > 20000 {
		drop := len(s.events) - 20000
		for _, old := range s.events[:drop] {
			if old.EventID != "" {
				delete(s.socialEventIDs, socialEventKey{UserID: old.UserID, EventID: old.EventID})
			}
		}
		s.events = append([]socialEvent(nil), s.events[drop:]...)
	}
}

func (s *Server) persistSocialStateLocked() error {
	state := socialStateSnapshot{Reactions: s.reactions, Comments: s.comments, Saves: s.saves, Blocks: s.blocks, NotInterested: s.notInterested, MutedTopics: s.mutedTopics, CommentIdempotency: s.commentIdempotency, Reports: s.reports, Follows: s.follows, FollowedAt: s.followedAt, ReactedAt: s.reactedAt, ActivitySeen: s.activitySeen, TasteResetAt: s.tasteResetAt, Profiles: s.profiles, DeletedSubjects: s.deletedSubjects}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	path := socialStatePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Server) registerSocialRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/users/me/profile", s.handleGetMyProfile)
	mux.HandleFunc("PUT /v1/users/me/profile", s.handleSetMyProfile)
	mux.HandleFunc("GET /v1/users/me/activity", s.handleListActivity)
	mux.HandleFunc("POST /v1/users/me/activity/seen", s.handleMarkActivitySeen)
	mux.HandleFunc("GET /v1/users/me/following", s.handleListFollowing)
	mux.HandleFunc("GET /v1/users/me/saved", s.handleSavedGames)
	mux.HandleFunc("GET /v1/creators", s.handleDiscoverCreators)
	mux.HandleFunc("GET /v1/users/{id}", s.handleCreatorProfile)
	mux.HandleFunc("POST /v1/users/{id}/follow", s.handleFollow)
	mux.HandleFunc("DELETE /v1/users/{id}/follow", s.handleUnfollow)
	mux.HandleFunc("POST /v1/users/{id}/block", s.handleBlock)
	mux.HandleFunc("DELETE /v1/users/{id}/block", s.handleUnblock)
	mux.HandleFunc("POST /v1/games/{id}/publish", s.handlePublishPost)
	mux.HandleFunc("GET /v1/games/{id}/post", s.handleGetPost)
	mux.HandleFunc("GET /v1/games/{id}/comic", s.handleGetComic)
	mux.HandleFunc("GET /v1/games/{id}/comic/draft", s.handleComicDraft)
	mux.HandleFunc("PUT /v1/games/{id}/comic", s.handlePutComic)
	mux.HandleFunc("DELETE /v1/games/{id}/comic", s.handleDeleteComic)
	mux.HandleFunc("GET /v1/games/{id}/comic/{revision}/{picture}", s.handleComicPicture)
	mux.HandleFunc("POST /v1/games/{id}/comic/moderation", s.handleModerateComic)
	mux.HandleFunc("GET /v1/moderation/comics", s.handlePendingComics)
	mux.HandleFunc("GET /v1/moderation/session", s.handleReviewSession)
	mux.HandleFunc("POST /v1/moderation/session", s.handleReviewSignIn)
	mux.HandleFunc("DELETE /v1/moderation/session", s.handleReviewSignOut)
	mux.HandleFunc("GET /v1/moderation/queue", s.handleReviewQueue)
	mux.HandleFunc("POST /v1/games/{id}/reactions", s.handleSetReaction)
	mux.HandleFunc("DELETE /v1/games/{id}/reactions", s.handleDeleteReaction)
	mux.HandleFunc("GET /v1/games/{id}/comments", s.handleListComments)
	mux.HandleFunc("POST /v1/games/{id}/comments", s.handleAddComment)
	mux.HandleFunc("DELETE /v1/games/{id}/comments/{commentID}", s.handleDeleteComment)
	mux.HandleFunc("POST /v1/games/{id}/save", s.handleSaveGame)
	mux.HandleFunc("DELETE /v1/games/{id}/save", s.handleUnsaveGame)
	mux.HandleFunc("POST /v1/games/{id}/report", s.handleReportGame)
	mux.HandleFunc("POST /v1/games/{id}/moderation-appeals", s.handleModerationAppeal)
	mux.HandleFunc("GET /v1/moderation/contact", s.handleModerationContact)
	mux.HandleFunc("POST /v1/games/{id}/feedback", s.handleSocialFeedback)
	mux.HandleFunc("GET /v1/users/me/preferences", s.handleGetPreferences)
	mux.HandleFunc("PUT /v1/users/me/preferences/topics", s.handleSetTopicPreferences)
	mux.HandleFunc("DELETE /v1/users/me/preferences", s.handleResetPreferences)
	mux.HandleFunc("POST /v1/games/{id}/moderation", s.handleModerateGame)
	mux.HandleFunc("GET /v1/moderation/reports", s.handleListReports)
	mux.HandleFunc("GET /v1/moderation/audit", s.handleModerationAudit)
	mux.HandleFunc("POST /v1/moderation/reports/{id}/resolve", s.handleResolveReport)
	mux.HandleFunc("POST /v1/telemetry/social-event", s.handleSocialEvent)
}

// followingPager is the store-level cursor pagination interface for
// the following list. This is the template for the remaining id lists.
type followingPager interface {
	ListFollowingPage(ctx context.Context, viewerID string, p socialgraph.Page) (socialgraph.IDPage, error)
}

func (s *Server) handleListFollowing(w http.ResponseWriter, r *http.Request) {
	viewer := strings.TrimSpace(userID(r))
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		if pager, ok := s.socialGraph.(followingPager); ok {
			limit := 0
			if raw := r.URL.Query().Get("limit"); raw != "" {
				n, err := strconv.Atoi(raw)
				if err != nil || n < 1 || n > 50 {
					writeErr(w, http.StatusBadRequest, "limit must be between 1 and 50")
					return
				}
				limit = n
			}
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			page, err := pager.ListFollowingPage(ctx, viewer, socialgraph.Page{Limit: limit, Cursor: strings.TrimSpace(r.URL.Query().Get("cursor"))})
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			if page.IDs == nil {
				page.IDs = []string{}
			}
			writeJSON(w, http.StatusOK, map[string]any{"creator_ids": page.IDs, "next_cursor": page.NextCursor})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		ids, err := s.socialGraph.ListFollowing(ctx, viewer)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not read shared social graph")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"creator_ids": ids})
		return
	}
	s.socialMu.RLock()
	ids := make([]string, 0, len(s.follows[viewer]))
	for id := range s.follows[viewer] {
		ids = append(ids, id)
	}
	s.socialMu.RUnlock()
	sort.Strings(ids)
	writeJSON(w, http.StatusOK, map[string]any{"creator_ids": ids})
}
func (s *Server) handleFollow(w http.ResponseWriter, r *http.Request) {
	viewer, creator := strings.TrimSpace(userID(r)), strings.TrimSpace(r.PathValue("id"))
	if creator == "" || creator == viewer {
		writeErr(w, http.StatusBadRequest, "a different creator ID is required")
		return
	}
	if !s.hasPublicCreator(creator) {
		writeErr(w, http.StatusNotFound, "creator not found")
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := s.socialGraph.Follow(ctx, viewer, creator)
		cancel()
		if err != nil {
			writeErr(w, http.StatusBadRequest, "could not create follow relationship")
			return
		}
	}
	s.socialMu.Lock()
	if s.follows[viewer] == nil {
		s.follows[viewer] = map[string]struct{}{}
	}
	if _, already := s.follows[viewer][creator]; !already {
		s.follows[viewer][creator] = struct{}{}
		setActivityTime(s.followedAt, viewer, creator, time.Now())
	}
	s.persistSocialStateLocked()
	s.socialMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"following": true, "creator_id": creator})
}
func (s *Server) handleUnfollow(w http.ResponseWriter, r *http.Request) {
	viewer, creator := strings.TrimSpace(userID(r)), strings.TrimSpace(r.PathValue("id"))
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := s.socialGraph.Unfollow(ctx, viewer, creator)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not update shared social graph")
			return
		}
	}
	s.socialMu.Lock()
	delete(s.follows[viewer], creator)
	delete(s.followedAt[viewer], creator)
	s.persistSocialStateLocked()
	s.socialMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"following": false, "creator_id": creator})
}
func (s *Server) hasPublicCreator(id string) bool {
	for _, g := range s.store.ListGames() {
		if g.OwnerID == id && g.Status == model.GameReady && g.Visibility == model.VisibilityPublic && !g.Quarantined && g.ModerationStatus != "pending" && g.ModerationStatus != "rejected" {
			return true
		}
	}
	return false
}

type creatorDiscoveryEntry struct {
	CreatorID string   `json:"creator_id"`
	PostCount int      `json:"post_count"`
	Topics    []string `json:"topics"`
}

// handleDiscoverCreators lists creators with eligible public games.
func (s *Server) handleDiscoverCreators(w http.ResponseWriter, r *http.Request) {
	blocked, err := s.blockedCreatorIDs(r.Context(), userID(r))
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "could not read block relations")
		return
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	topic := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(r.URL.Query().Get("topic"), "#")))
	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 50 {
			writeErr(w, http.StatusBadRequest, "limit must be between 1 and 50")
			return
		}
		limit = n
	}
	cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
	type aggregate struct {
		count  int
		topics map[string]string
		titles []string
	}
	byCreator := map[string]*aggregate{}
	for _, game := range s.store.ListGames() {
		if game.Status != model.GameReady || game.Visibility != model.VisibilityPublic ||
			game.Quarantined || game.ModerationStatus == "pending" || game.ModerationStatus == "rejected" || blocked[game.OwnerID] {
			continue
		}
		entry := byCreator[game.OwnerID]
		if entry == nil {
			entry = &aggregate{topics: map[string]string{}}
			byCreator[game.OwnerID] = entry
		}
		entry.count++
		entry.titles = append(entry.titles, game.Title)
		for _, raw := range game.Topics {
			display := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
			normalized := strings.ToLower(display)
			if normalized != "" {
				if _, exists := entry.topics[normalized]; !exists {
					entry.topics[normalized] = display
				}
			}
		}
	}
	ids := make([]string, 0, len(byCreator))
	for id, entry := range byCreator {
		if id == "" || (cursor != "" && id <= cursor) {
			continue
		}
		if query != "" {
			matched := strings.Contains(strings.ToLower(id), query)
			for _, title := range entry.titles {
				if strings.Contains(strings.ToLower(title), query) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if topic != "" {
			if _, exists := entry.topics[topic]; !exists {
				continue
			}
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	hasMore := len(ids) > limit
	if hasMore {
		ids = ids[:limit]
	}
	creators := make([]creatorDiscoveryEntry, 0, len(ids))
	for _, id := range ids {
		entry := byCreator[id]
		topics := make([]string, 0, len(entry.topics))
		for _, value := range entry.topics {
			topics = append(topics, value)
		}
		sort.Strings(topics)
		creators = append(creators, creatorDiscoveryEntry{
			CreatorID: id,
			PostCount: entry.count,
			Topics:    topics,
		})
	}
	nextCursor := ""
	if hasMore && len(ids) > 0 {
		nextCursor = ids[len(ids)-1]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"creators":    creators,
		"next_cursor": nextCursor,
	})
}

func (s *Server) handleGetMyProfile(w http.ResponseWriter, r *http.Request) {
	actorID := strings.TrimSpace(userID(r))
	if actorID == "" {
		writeErr(w, http.StatusUnauthorized, "authenticated user is required")
		return
	}
	s.socialMu.RLock()
	profile := s.profiles[actorID]
	s.socialMu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id": actorID, "display_name": profile.DisplayName,
		"avatar_url": profile.AvatarURL, "updated_at": profile.UpdatedAt,
	})
}

func (s *Server) handleSetMyProfile(w http.ResponseWriter, r *http.Request) {
	actorID := strings.TrimSpace(userID(r))
	if actorID == "" {
		writeErr(w, http.StatusUnauthorized, "authenticated user is required")
		return
	}
	var req creatorProfileRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.DisplayName)
	if name == "" || utf8.RuneCountInString(name) > 50 {
		writeErr(w, http.StatusBadRequest, "display_name must contain 1 to 50 characters")
		return
	}
	avatar := strings.TrimSpace(req.AvatarURL)
	if len(avatar) > 2048 {
		writeErr(w, http.StatusBadRequest, "avatar_url must be at most 2048 characters")
		return
	}
	if avatar != "" {
		parsed, err := url.Parse(avatar)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
			writeErr(w, http.StatusBadRequest, "avatar_url must be an absolute HTTPS URL without credentials")
			return
		}
	}
	profile := creatorProfile{DisplayName: name, AvatarURL: avatar, UpdatedAt: time.Now().UTC()}
	s.socialMu.Lock()
	if s.profiles == nil {
		s.profiles = map[string]creatorProfile{}
	}
	s.profiles[actorID] = profile
	err := s.persistSocialStateLocked()
	s.socialMu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "could not save creator profile")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id": actorID, "display_name": profile.DisplayName,
		"avatar_url": profile.AvatarURL, "updated_at": profile.UpdatedAt,
	})
}

func (s *Server) handleCreatorProfile(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.isBlockedEitherDirection(userID(r), id) {
		writeErr(w, http.StatusNotFound, "creator not found")
		return
	}
	var games []*model.Game
	for _, g := range s.store.ListGames() {
		if g.OwnerID == id && g.Status == model.GameReady && g.Visibility == model.VisibilityPublic && !g.Quarantined && g.ModerationStatus != "rejected" && g.ModerationStatus != "pending" {
			games = append(games, g)
		}
	}
	s.socialMu.RLock()
	profile := s.profiles[id]
	followers, following := 0, len(s.follows[id])
	for _, edges := range s.follows {
		if _, ok := edges[id]; ok {
			followers++
		}
	}
	viewer := userID(r)
	_, isFollowing := s.follows[viewer][id]
	_, followsBack := s.follows[id][viewer]
	s.socialMu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"creator_id": id, "display_name": profile.DisplayName, "avatar_url": profile.AvatarURL, "posts": publicGames(games, viewer), "post_count": len(games), "follower_count": followers, "following_count": following, "is_following": isFollowing, "is_friend": isFollowing && followsBack})
}
func (s *Server) handlePublishPost(w http.ResponseWriter, r *http.Request) {
	var req publishPostRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	g, ok := s.store.GetGame(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "game not found")
		return
	}
	if g.OwnerID != userID(r) {
		writeErr(w, 403, "only the creator can publish this game")
		return
	}
	if g.Status != model.GameReady || g.Quarantined {
		writeErr(w, 409, "game must be ready and not quarantined")
		return
	}
	if req.RemixParentID != "" {
		parent, exists := s.store.GetGame(req.RemixParentID)
		if !exists || parent.Status != model.GameReady || parent.Visibility != model.VisibilityPublic || parent.Quarantined || parent.ModerationStatus == "pending" || parent.ModerationStatus == "rejected" {
			writeErr(w, 400, "remix_parent_id must identify an eligible public game")
			return
		}
	}
	if g.PublishedAt != nil {
		writeErr(w, 409, "published versions are immutable; create a new version to edit a post")
		return
	}
	if len(req.Caption) > 1000 {
		writeErr(w, 400, "caption must be at most 1000 characters")
		return
	}
	// The idea line is one line on the card: newlines fold to spaces.
	idea := strings.Join(strings.Fields(req.Idea), " ")
	if len([]rune(idea)) > creative.MaxIdeaRunes {
		writeErr(w, 400, fmt.Sprintf("idea must be at most %d characters", creative.MaxIdeaRunes))
		return
	}
	topics := make([]string, 0, len(req.Topics))
	seen := map[string]bool{}
	for _, t := range req.Topics {
		t = strings.TrimSpace(strings.TrimPrefix(t, "#"))
		if t == "" {
			continue
		}
		if len(t) > 40 {
			writeErr(w, 400, "topic must be at most 40 characters")
			return
		}
		k := strings.ToLower(t)
		if !seen[k] {
			topics = append(topics, t)
			seen[k] = true
		}
		if len(topics) > 10 {
			writeErr(w, 400, "at most 10 topics are allowed")
			return
		}
	}
	var chosen *model.Comic
	if req.Comic != nil {
		c, problem := s.chosenComic(r.Context(), g, req.Comic)
		if problem != nil {
			writeErrorCode(w, problem.status, problem.code, problem.message)
			return
		}
		chosen = c
	}
	original := *g
	if g.Manifest != nil {
		manifest := *g.Manifest
		original.Manifest = &manifest
	}
	now := time.Now().UTC()
	g.Caption = strings.TrimSpace(req.Caption)
	g.Idea = idea
	g.Topics = topics
	g.RemixParentID = strings.TrimSpace(req.RemixParentID)
	// Immutable publish-time consent: public visibility alone is not a
	// license for unrelated creators to copy the game IR or source assets.
	g.RemixAllowed = req.AllowRemixes
	g.PublishedAt = &now
	g.PublishedVersion = 1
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
	var report *socialReport
	if len(flags) > 0 {
		g.ModerationStatus = comic.Pending
		now := time.Now().UTC()
		report = &socialReport{
			ID: pipeline.NewID(), GameID: g.ID, Reporter: "automated-screening",
			Reason:    "automated_screening: " + strings.Join(flags, ","),
			CreatedAt: now, Status: "open",
		}
		if err := s.persistAudit(r.Context(), moderationAuditEvent{
			ID: pipeline.NewID(), Action: "automated_screening_flagged",
			GameID: g.ID, ReportID: report.ID, ActorID: "automated-screening",
			Status: "open", Reason: strings.Join(flags, ","), CreatedAt: now,
		}); err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not persist moderation audit")
			return
		}
	}
	if chosen != nil {
		chosen.Status = g.ModerationStatus
	}
	// Screening audit must be durable before the immutable publish mutation.
	// Otherwise an audit-write failure leaves the game pending and immutable
	// with no moderator queue item, and the creator cannot retry publication.
	s.store.UpdateGame(g)
	if report != nil {
		s.socialMu.Lock()
		s.reports = append(s.reports, *report)
		if err := s.persistSocialStateLocked(); err != nil {
			s.reports = s.reports[:len(s.reports)-1]
			s.socialMu.Unlock()
			s.store.UpdateGame(&original)
			writeErr(w, http.StatusServiceUnavailable, "could not persist moderation queue")
			return
		}
		s.socialMu.Unlock()
	}
	s.attachPublishPoster(r.Context(), g)
	s.invalidateDeliveryCache(r.Context(), g.ID)
	writeJSON(w, 202, map[string]any{"post": g, "moderation_status": g.ModerationStatus})
}
func (s *Server) handleGetPost(w http.ResponseWriter, r *http.Request) {
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	g, ok := s.store.GetGame(r.PathValue("id"))
	if !ok || !s.socialGameAvailableFor(g.ID, userID(r)) {
		writeErr(w, 404, "published post not found")
		return
	}
	engagement, err := s.engagement(r.Context(), g.ID)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "could not read engagement summary")
		return
	}
	writeJSON(w, 200, map[string]any{"post": publicGame(g, userID(r)), "engagement": engagement})
}
func (s *Server) handleSetReaction(w http.ResponseWriter, r *http.Request) {
	var req reactionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	allowed := map[string]bool{"like": true, "love": true, "funny": true, "wow": true}
	if !allowed[req.Reaction] {
		writeErr(w, 400, "reaction must be like, love, funny, or wow")
		return
	}
	gameID, viewer := r.PathValue("id"), userID(r)
	if !s.socialGameAvailableFor(gameID, viewer) {
		writeErr(w, 404, "game not found")
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := s.socialGraph.SetReaction(ctx, viewer, gameID, req.Reaction)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not persist reaction")
			return
		}
	}
	s.socialMu.Lock()
	if s.reactions[gameID] == nil {
		s.reactions[r.PathValue("id")] = map[string]string{}
	}
	// Changing a reaction keeps the time of the first one, so it is not
	// new activity again.
	if _, already := s.reactions[gameID][viewer]; !already {
		setActivityTime(s.reactedAt, gameID, viewer, time.Now())
	}
	s.reactions[gameID][viewer] = req.Reaction
	s.persistSocialStateLocked()
	s.socialMu.Unlock()
	writeJSON(w, 200, map[string]any{"reaction": req.Reaction})
}
func (s *Server) handleDeleteReaction(w http.ResponseWriter, r *http.Request) {
	gameID, viewer := r.PathValue("id"), userID(r)
	if !s.socialGameAvailableFor(gameID, viewer) {
		writeErr(w, http.StatusNotFound, "game not found")
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := s.socialGraph.DeleteReaction(ctx, viewer, gameID)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not delete reaction")
			return
		}
	}
	s.socialMu.Lock()
	delete(s.reactions[gameID], viewer)
	delete(s.reactedAt[gameID], viewer)
	s.persistSocialStateLocked()
	s.socialMu.Unlock()
	writeJSON(w, 200, map[string]any{"reaction": ""})
}

// commentPager is the store-level cursor pagination interface for
// comments. A store that does not implement it falls back to the
// full-list + in-memory paginator below, so legacy and mock stores keep
// working.
type commentPager interface {
	ListCommentsPage(ctx context.Context, gameID string, p socialgraph.Page) (socialgraph.CommentPage, error)
}

// reportPager is the store-level cursor pagination interface for
// moderation reports. The file fallback below keeps its truncated,
// cursor-less list; only the PostgreSQL path pages.
type reportPager interface {
	ListReportsPage(ctx context.Context, status, gameID string, p socialgraph.Page) (socialgraph.ReportPage, error)
}

// isOpaqueCursor reports whether a cursor decodes as a versioned opaque
// cursor. Anything else is a legacy raw id on the endpoints that had
// one (comments, feed, discovery), and must keep legacy semantics.
func isOpaqueCursor(cursor string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return false
	}
	var payload struct {
		Version int `json:"v"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return false
	}
	return payload.Version == 1
}

func (s *Server) handleListComments(w http.ResponseWriter, r *http.Request) {
	gameID := r.PathValue("id")
	if !s.socialGameAvailableFor(gameID, userID(r)) {
		writeErr(w, 404, "game not found")
		return
	}
	var out []socialComment
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social storage is unavailable")
		return
	}
	// Opaque cursors (and first pages) take the store path; legacy raw
	// id cursors keep the in-memory path below, with its 400 on an
	// unknown cursor, exactly as before.
	if s.socialGraph != nil {
		if pager, ok := s.socialGraph.(commentPager); ok {
			cursor := r.URL.Query().Get("cursor")
			if cursor == "" || isOpaqueCursor(cursor) {
				limit := 0
				if raw := r.URL.Query().Get("limit"); raw != "" {
					n, err := strconv.Atoi(raw)
					if err != nil || n < 1 || n > 50 {
						writeErr(w, http.StatusBadRequest, "limit must be between 1 and 50")
						return
					}
					limit = n
				}
				ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
				defer cancel()
				page, err := pager.ListCommentsPage(ctx, gameID, socialgraph.Page{Limit: limit, Cursor: cursor})
				if err != nil {
					writeErr(w, http.StatusBadRequest, err.Error())
					return
				}
				out := make([]socialComment, 0, len(page.Comments))
				for _, c := range page.Comments {
					out = append(out, socialComment{ID: c.ID, GameID: c.GameID, UserID: c.UserID, Body: c.Body, CreatedAt: c.CreatedAt})
				}
				writeJSON(w, 200, map[string]any{"comments": out, "next_cursor": page.NextCursor})
				return
			}
		}
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		comments, err := s.socialGraph.ListComments(ctx, gameID)
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not read comments")
			return
		}
		out = make([]socialComment, 0, len(comments))
		for _, c := range comments {
			out = append(out, socialComment{ID: c.ID, GameID: c.GameID, UserID: c.UserID, Body: c.Body, CreatedAt: c.CreatedAt})
		}
	} else {
		s.socialMu.RLock()
		out = append([]socialComment(nil), s.comments[gameID]...)
		s.socialMu.RUnlock()
		sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	}
	page, next, err := paginateComments(out, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"comments": page, "next_cursor": next})
}

func paginateComments(items []socialComment, r *http.Request) ([]socialComment, string, error) {
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 50 {
			return nil, "", fmt.Errorf("limit must be between 1 and 50")
		}
		limit = n
	}
	start := 0
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		found := false
		for i, c := range items {
			if c.ID == cursor {
				start = i + 1
				found = true
				break
			}
		}
		if !found {
			return nil, "", fmt.Errorf("cursor does not match a comment")
		}
	}
	if start >= len(items) {
		return []socialComment{}, "", nil
	}
	end := start + limit
	if end > len(items) {
		end = len(items)
	}
	page := items[start:end]
	next := ""
	if end < len(items) && len(page) > 0 {
		next = page[len(page)-1].ID
	}
	return page, next, nil
}

func (s *Server) handleAddComment(w http.ResponseWriter, r *http.Request) {
	var req textRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	body := strings.TrimSpace(req.Body)
	if body == "" || len(body) > 2000 {
		writeErr(w, 400, "comment must contain 1–2000 characters")
		return
	}
	id := r.PathValue("id")
	viewer := userID(r)
	if !s.socialGameAvailableFor(id, viewer) {
		writeErr(w, 404, "game not found")
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) > 128 {
		writeErr(w, http.StatusBadRequest, "Idempotency-Key must be at most 128 characters")
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social storage is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		created := socialgraph.Comment{ID: pipeline.NewID(), GameID: id, UserID: viewer, Body: body, CreatedAt: time.Now().UTC()}
		comment, replay, err := s.socialGraph.CreateComment(ctx, created, key)
		if errors.Is(err, socialgraph.ErrCommentIdempotencyConflict) {
			writeErr(w, http.StatusConflict, "Idempotency-Key was already used for a different comment")
			return
		}
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not persist comment")
			return
		}
		out := socialComment{ID: comment.ID, GameID: comment.GameID, UserID: comment.UserID, Body: comment.Body, CreatedAt: comment.CreatedAt}
		status := http.StatusCreated
		if replay {
			writeJSON(w, status, map[string]any{"comment": out, "idempotent_replay": true})
		} else {
			writeJSON(w, status, map[string]any{"comment": out})
		}
		return
	}
	s.socialMu.Lock()
	if key != "" {
		if prior, ok := s.commentIdempotency[key]; ok {
			if prior.UserID != viewer || prior.GameID != id || prior.Body != body {
				s.socialMu.Unlock()
				writeErr(w, http.StatusConflict, "Idempotency-Key was already used for a different comment")
				return
			}
			s.socialMu.Unlock()
			writeJSON(w, http.StatusCreated, map[string]any{"comment": prior.Comment, "idempotent_replay": true})
			return
		}
	}
	c := socialComment{ID: pipeline.NewID(), GameID: id, UserID: viewer, Body: body, CreatedAt: time.Now().UTC()}
	s.comments[id] = append(s.comments[id], c)
	if key != "" {
		if s.commentIdempotency == nil {
			s.commentIdempotency = map[string]commentIdempotencyRecord{}
		}
		s.commentIdempotency[key] = commentIdempotencyRecord{UserID: viewer, GameID: id, Body: body, Comment: c}
	}
	if err := s.persistSocialStateLocked(); err != nil {
		// Roll back the in-memory mutation as well as the failed disk write so
		// a client retry cannot receive a false idempotent success.
		items := s.comments[id]
		if len(items) > 0 && items[len(items)-1].ID == c.ID {
			s.comments[id] = items[:len(items)-1]
		}
		if key != "" {
			delete(s.commentIdempotency, key)
		}
		s.socialMu.Unlock()
		writeErr(w, http.StatusServiceUnavailable, "could not persist comment")
		return
	}
	s.socialMu.Unlock()
	writeJSON(w, 201, map[string]any{"comment": c})
}

func (s *Server) handleDeleteComment(w http.ResponseWriter, r *http.Request) {
	gameID, commentID, viewer := r.PathValue("id"), r.PathValue("commentID"), userID(r)
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social storage is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		found, owned, err := s.socialGraph.DeleteComment(ctx, gameID, commentID, viewer)
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not delete comment")
			return
		}
		if !found {
			writeErr(w, http.StatusNotFound, "comment not found")
			return
		}
		if !owned {
			writeErr(w, http.StatusForbidden, "only the comment author can delete it")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
		return
	}
	s.socialMu.Lock()
	defer s.socialMu.Unlock()
	items := s.comments[gameID]
	for i, c := range items {
		if c.ID != commentID {
			continue
		}
		if c.UserID != viewer {
			writeErr(w, http.StatusForbidden, "only the comment author can delete it")
			return
		}
		previous := append([]socialComment(nil), items...)
		s.comments[gameID] = append(items[:i], items[i+1:]...)
		if err := s.persistSocialStateLocked(); err != nil {
			// Keep memory consistent with disk when a delete cannot be persisted.
			s.comments[gameID] = previous
			writeErr(w, http.StatusServiceUnavailable, "could not persist comment deletion")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
		return
	}
	writeErr(w, http.StatusNotFound, "comment not found")
}

func (s *Server) handleSaveGame(w http.ResponseWriter, r *http.Request) {
	viewer := userID(r)
	id := strings.TrimSpace(r.PathValue("id"))
	if !s.socialGameAvailableFor(id, viewer) {
		writeErr(w, http.StatusNotFound, "game not found")
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := s.socialGraph.SaveGame(ctx, viewer, id)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not persist saved game")
			return
		}
	}
	s.socialMu.Lock()
	if s.saves[viewer] == nil {
		s.saves[viewer] = map[string]bool{}
	}
	s.saves[viewer][id] = true
	_ = s.persistSocialStateLocked()
	s.socialMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "game_id": id})
}

func (s *Server) handleUnsaveGame(w http.ResponseWriter, r *http.Request) {
	viewer := userID(r)
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeErr(w, http.StatusBadRequest, "game ID is required")
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := s.socialGraph.UnsaveGame(ctx, viewer, id)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not persist saved game")
			return
		}
	}
	s.socialMu.Lock()
	delete(s.saves[viewer], id)
	_ = s.persistSocialStateLocked()
	s.socialMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"saved": false, "game_id": id})
}

// savedGamesPager is the store-level cursor pagination interface for
// saved games.
type savedGamesPager interface {
	ListSavedGamesPage(ctx context.Context, viewerID string, p socialgraph.Page) (socialgraph.IDPage, error)
}

func (s *Server) handleSavedGames(w http.ResponseWriter, r *http.Request) {
	viewer := userID(r)
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	// Paging happens BEFORE the block/game-availability filter below,
	// per the cursor contract: a page can legitimately return fewer
	// than limit items with a next_cursor, and the handler must not
	// top it up by fetching extra pages, or the cursor contract
	// becomes handler-dependent.
	if s.socialGraph != nil {
		if pager, ok := s.socialGraph.(savedGamesPager); ok {
			limit := 0
			if raw := r.URL.Query().Get("limit"); raw != "" {
				n, err := strconv.Atoi(raw)
				if err != nil || n < 1 || n > 50 {
					writeErr(w, http.StatusBadRequest, "limit must be between 1 and 50")
					return
				}
				limit = n
			}
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			page, err := pager.ListSavedGamesPage(ctx, viewer, socialgraph.Page{Limit: limit, Cursor: strings.TrimSpace(r.URL.Query().Get("cursor"))})
			cancel()
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			s.writeSavedGamesPage(w, r, viewer, page.IDs, page.NextCursor)
			return
		}
	}
	var ids []string
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		var err error
		ids, err = s.socialGraph.ListSavedGames(ctx, viewer)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not read saved games")
			return
		}
	} else {
		s.socialMu.RLock()
		ids = make([]string, 0, len(s.saves[viewer]))
		for id := range s.saves[viewer] {
			ids = append(ids, id)
		}
		s.socialMu.RUnlock()
	}
	games, err := s.savedGamesFiltered(r, viewer, ids)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "could not read block relations")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"games": publicGames(games, viewer)})
}

// writeSavedGamesPage filters one store page of saved ids and returns
// it with its next_cursor. See handleSavedGames for the paging-before-
// filter rule.
func (s *Server) writeSavedGamesPage(w http.ResponseWriter, r *http.Request, viewer string, ids []string, nextCursor string) {
	games, err := s.savedGamesFiltered(r, viewer, ids)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "could not read block relations")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"games": publicGames(games, viewer), "next_cursor": nextCursor})
}

// savedGamesFiltered applies block and availability filtering to a
// saved-game id list (a full list or a single store page).
func (s *Server) savedGamesFiltered(r *http.Request, viewer string, ids []string) ([]*model.Game, error) {
	sort.Strings(ids)
	blocked := map[string]bool{}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		all, err := s.loadAllIDs(ctx, viewer)
		cancel()
		if err != nil {
			return nil, err
		}
		blockedIDs := append(all.Blocked, all.Blockers...)
		for _, id := range blockedIDs {
			blocked[id] = true
		}
	} else {
		s.socialMu.RLock()
		for id := range s.blocks[viewer] {
			blocked[id] = true
		}
		for creator, users := range s.blocks {
			if users[viewer] {
				blocked[creator] = true
			}
		}
		s.socialMu.RUnlock()
	}
	games := make([]*model.Game, 0, len(ids))
	for _, id := range ids {
		game, ok := s.store.GetGame(id)
		if !ok || !socialGamePubliclyAvailable(game) || blocked[game.OwnerID] {
			continue
		}
		games = append(games, game)
	}
	return games, nil
}
func (s *Server) handleReportGame(w http.ResponseWriter, r *http.Request) {
	var req reportRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" || len(reason) > 500 {
		writeErr(w, http.StatusBadRequest, "a report reason of 1–500 characters is required")
		return
	}
	gameID := r.PathValue("id")
	if _, ok := s.store.GetGame(gameID); !ok {
		writeErr(w, http.StatusNotFound, "game not found")
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social storage is unavailable")
		return
	}
	var shared socialgraph.ModerationStore
	if s.socialGraph != nil {
		var ok bool
		shared, ok = s.socialGraph.(socialgraph.ModerationStore)
		if !ok {
			writeErr(w, http.StatusServiceUnavailable, "shared social storage does not support moderation reports")
			return
		}
	}
	report := socialReport{ID: pipeline.NewID(), GameID: gameID, Reporter: userID(r), Reason: reason, CreatedAt: time.Now().UTC(), Status: "open"}
	if shared != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if auditStore, ok := shared.(socialgraph.AuditStore); ok {
			// Single transaction: report and its audit row commit together.
			err := auditStore.CreateReportWithAudit(ctx, socialgraph.Report{
				ID: report.ID, GameID: report.GameID, ReporterID: report.Reporter, Reason: report.Reason,
				CreatedAt: report.CreatedAt, Status: report.Status,
			}, socialgraph.AuditEvent{
				ID: pipeline.NewID(), Action: "report_created", GameID: report.GameID, ReportID: report.ID,
				ActorID: report.Reporter, Reason: reason, CreatedAt: report.CreatedAt,
			})
			if err != nil {
				writeErr(w, http.StatusServiceUnavailable, "could not persist moderation report")
				return
			}
			writeJSON(w, http.StatusCreated, map[string]any{"report_id": report.ID, "status": report.Status})
			return
		}
		if err := s.persistAudit(r.Context(), moderationAuditEvent{ID: pipeline.NewID(), Action: "report_created", GameID: report.GameID, ReportID: report.ID, ActorID: report.Reporter, Reason: reason, CreatedAt: report.CreatedAt}); err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not persist moderation audit")
			return
		}
		err := shared.CreateReport(ctx, socialgraph.Report{
			ID: report.ID, GameID: report.GameID, ReporterID: report.Reporter, Reason: report.Reason,
			CreatedAt: report.CreatedAt, Status: report.Status,
		})
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not persist moderation report")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"report_id": report.ID, "status": report.Status})
		return
	}
	if err := s.persistAudit(r.Context(), moderationAuditEvent{ID: pipeline.NewID(), Action: "report_created", GameID: report.GameID, ReportID: report.ID, ActorID: report.Reporter, Reason: reason, CreatedAt: report.CreatedAt}); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "could not persist moderation audit")
		return
	}
	s.socialMu.Lock()
	s.reports = append(s.reports, report)
	if err := s.persistSocialStateLocked(); err != nil {
		s.socialMu.Unlock()
		writeErr(w, http.StatusServiceUnavailable, "could not persist moderation report")
		return
	}
	s.socialMu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{"report_id": report.ID, "status": report.Status})
}

func (s *Server) handleBlock(w http.ResponseWriter, r *http.Request) {
	viewer := userID(r)
	creator := strings.TrimSpace(r.PathValue("id"))
	if creator == "" || creator == viewer {
		writeErr(w, http.StatusBadRequest, "a different creator ID is required")
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := s.socialGraph.Block(ctx, viewer, creator)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not persist block relation")
			return
		}
	}
	s.socialMu.Lock()
	if s.blocks[viewer] == nil {
		s.blocks[viewer] = map[string]bool{}
	}
	s.blocks[viewer][creator] = true
	_ = s.persistSocialStateLocked()
	s.socialMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"blocked": true, "creator_id": creator})
}

func (s *Server) handleUnblock(w http.ResponseWriter, r *http.Request) {
	viewer := userID(r)
	creator := strings.TrimSpace(r.PathValue("id"))
	if creator == "" || creator == viewer {
		writeErr(w, http.StatusBadRequest, "a different creator ID is required")
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := s.socialGraph.Unblock(ctx, viewer, creator)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not persist block relation")
			return
		}
	}
	s.socialMu.Lock()
	delete(s.blocks[viewer], creator)
	_ = s.persistSocialStateLocked()
	s.socialMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"blocked": false, "creator_id": creator})
}
func (s *Server) handleSocialFeedback(w http.ResponseWriter, r *http.Request) {
	var req socialFeedbackRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Kind != "not_interested" {
		writeErr(w, 400, "kind must be not_interested")
		return
	}
	id := r.PathValue("id")
	if !s.socialGameAvailableFor(id, userID(r)) {
		writeErr(w, 404, "game not found")
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := s.socialGraph.MarkNotInterested(ctx, userID(r), id)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not persist feed preference")
			return
		}
	}
	s.socialMu.Lock()
	if s.notInterested[userID(r)] == nil {
		s.notInterested[userID(r)] = map[string]bool{}
	}
	s.notInterested[userID(r)][id] = true
	s.persistSocialStateLocked()
	s.socialMu.Unlock()
	writeJSON(w, 200, map[string]any{"accepted": true})
}

type topicPreferencesRequest struct {
	MutedTopics []string `json:"muted_topics"`
}

func (s *Server) handleGetPreferences(w http.ResponseWriter, r *http.Request) {
	viewer := userID(r)
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		all, err := s.loadAllIDs(ctx, viewer)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not read shared preferences")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"muted_topics": all.MutedTopics, "not_interested_game_ids": all.NotInterested})
		return
	}
	s.socialMu.RLock()
	muted := make([]string, 0, len(s.mutedTopics[viewer]))
	for topic, value := range s.mutedTopics[viewer] {
		if value {
			muted = append(muted, topic)
		}
	}
	ignored := make([]string, 0, len(s.notInterested[viewer]))
	for id, value := range s.notInterested[viewer] {
		if value {
			ignored = append(ignored, id)
		}
	}
	s.socialMu.RUnlock()
	sort.Strings(muted)
	sort.Strings(ignored)
	writeJSON(w, http.StatusOK, map[string]any{"muted_topics": muted, "not_interested_game_ids": ignored})
}

func (s *Server) handleSetTopicPreferences(w http.ResponseWriter, r *http.Request) {
	var req topicPreferencesRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.MutedTopics) > 100 {
		writeErr(w, http.StatusBadRequest, "at most 100 muted topics are allowed")
		return
	}
	muted := map[string]bool{}
	for _, raw := range req.MutedTopics {
		topic := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(raw, "#")))
		if topic == "" || len(topic) > 40 {
			writeErr(w, http.StatusBadRequest, "each topic must contain 1–40 characters")
			return
		}
		muted[topic] = true
	}
	viewer := userID(r)
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := s.socialGraph.SetMutedTopics(ctx, viewer, req.MutedTopics)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not persist topic preferences")
			return
		}
	}
	s.socialMu.Lock()
	if s.mutedTopics == nil {
		s.mutedTopics = map[string]map[string]bool{}
	}
	s.mutedTopics[viewer] = muted
	s.persistSocialStateLocked()
	s.socialMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"muted_topics": req.MutedTopics})
}

func (s *Server) handleResetPreferences(w http.ResponseWriter, r *http.Request) {
	viewer := userID(r)
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social graph is unavailable")
		return
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		err := s.socialGraph.ResetPreferences(ctx, viewer)
		cancel()
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not reset shared preferences")
			return
		}
	}
	s.socialMu.Lock()
	delete(s.mutedTopics, viewer)
	delete(s.notInterested, viewer)
	if viewer != "" {
		s.tasteResetAt[viewer] = time.Now().UTC()
	}
	s.persistSocialStateLocked()
	s.socialMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"reset": true})
}
func (s *Server) handleModerateGame(w http.ResponseWriter, r *http.Request) {
	if !requireReviewer(w, r) {
		return
	}
	var req moderationRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	switch req.Status {
	case "approved", "rejected", "quarantined":
	default:
		writeErr(w, 400, "status must be approved, rejected, or quarantined")
		return
	}
	g, ok := s.store.GetGame(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "game not found")
		return
	}
	if req.From != "" && req.From != g.ModerationStatus {
		writeErrorCode(w, http.StatusConflict, "already_decided", "this post was decided already")
		return
	}
	moderationReason := strings.TrimSpace(req.Reason)
	if err := s.persistAudit(r.Context(), moderationAuditEvent{ID: pipeline.NewID(), Action: "game_moderation_changed", GameID: g.ID, ActorID: moderationActor(r), Status: req.Status, Reason: moderationReason, CreatedAt: time.Now().UTC()}); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "could not persist moderation audit")
		return
	}
	g.ModerationStatus = req.Status
	moderateComicWithPost(g, req.Status)
	g.QuarantineReason = moderationReason
	g.UpdatedAt = time.Now().UTC()
	if req.Status == "quarantined" {
		g.Quarantined = true
	}
	if req.Status == "approved" {
		g.Quarantined = false
		g.QuarantineReason = ""
	}
	s.store.UpdateGame(g)
	s.invalidateDeliveryCache(r.Context(), g.ID)
	writeJSON(w, 200, map[string]any{"game_id": g.ID, "moderation_status": g.ModerationStatus})
}
func (s *Server) handleSocialEvent(w http.ResponseWriter, r *http.Request) {
	var req socialEventRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.SchemaVersion == 0 {
		// Existing clients omit the version; treat them as schema v1.
		req.SchemaVersion = 1
	}
	if req.SchemaVersion != 1 {
		writeErr(w, 400, "unsupported social event schema_version")
		return
	}
	allowed := map[string]bool{"impression": true, "preview_dwell": true, "play_start": true, "completion": true, "replay": true, "share": true, "save": true, "follow": true, "quick_exit": true, "player_ready": true, "player_session_summary": true}
	if !allowed[req.Kind] {
		writeErr(w, 400, "unsupported social event kind")
		return
	}
	if req.DurationMS < 0 || req.ExpectedMS < 0 || req.PreviewDwellMS < 0 || req.TimeToInteractiveMS < 0 || req.TimeToFirstInputMS < 0 || req.FrameTimeP95MS < 0 || req.FrameTimeAvgMS < 0 || req.FrameCount < 0 || req.PreviewDwellMS > 3600000 || req.TimeToInteractiveMS > 3600000 || req.TimeToFirstInputMS > 3600000 || req.FrameTimeP95MS > 60000 || req.FrameTimeAvgMS > 60000 {
		writeErr(w, 400, "invalid social event measurement")
		return
	}
	req.EventID = strings.TrimSpace(req.EventID)
	if len(req.EventID) > 128 {
		writeErr(w, 400, "event_id must be at most 128 characters")
		return
	}
	if _, ok := s.store.GetGame(req.GameID); !ok {
		writeErr(w, 404, "game not found")
		return
	}
	viewer := userID(r)
	s.socialMu.Lock()
	// Client-supplied event IDs make retries safe. Dedupe is intentionally
	// bounded to the in-memory event window; legacy clients without IDs
	// retain the original at-least-once behavior.
	if req.EventID != "" {
		if _, exists := s.socialEventIDs[socialEventKey{UserID: viewer, EventID: req.EventID}]; exists {
			s.socialMu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			return
		}
	}
	ev := socialEvent{SchemaVersion: req.SchemaVersion, EventID: req.EventID, UserID: viewer, GameID: req.GameID, Kind: req.Kind, DurationMS: req.DurationMS, ExpectedMS: req.ExpectedMS, PreviewDwellMS: req.PreviewDwellMS, TimeToInteractiveMS: req.TimeToInteractiveMS, TimeToFirstInputMS: req.TimeToFirstInputMS, FrameTimeP95MS: req.FrameTimeP95MS, FrameTimeAvgMS: req.FrameTimeAvgMS, FrameCount: req.FrameCount, CreatedAt: time.Now().UTC()}
	s.appendSocialEventLocked(ev)
	persistSocialEvent(ev)
	s.socialMu.Unlock()
	w.WriteHeader(http.StatusAccepted)
}
func (s *Server) socialGameAvailableFor(id, viewer string) bool {
	g, ok := s.store.GetGame(id)
	return ok && socialGamePubliclyAvailable(g) && !s.isBlockedEitherDirection(viewer, g.OwnerID)
}

func (s *Server) isBlockedEitherDirection(viewer, creator string) bool {
	if viewer == "" || creator == "" || viewer == creator {
		return false
	}
	if s.socialGraphErr != nil {
		return true
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		all, err := s.loadAllIDs(ctx, viewer)
		cancel()
		if err != nil {
			return true
		}
		for _, id := range append(all.Blocked, all.Blockers...) {
			if id == creator {
				return true
			}
		}
		return false
	}
	s.socialMu.RLock()
	defer s.socialMu.RUnlock()
	return s.blocks[viewer][creator] || s.blocks[creator][viewer]
}

func (s *Server) blockedCreatorIDs(ctx context.Context, viewer string) (map[string]bool, error) {
	blocked := map[string]bool{}
	if viewer == "" {
		return blocked, nil
	}
	if s.socialGraphErr != nil {
		return nil, s.socialGraphErr
	}
	if s.socialGraph != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		all, err := s.loadAllIDs(dbCtx, viewer)
		cancel()
		if err != nil {
			return nil, err
		}
		for _, id := range append(all.Blocked, all.Blockers...) {
			blocked[id] = true
		}
		return blocked, nil
	}
	s.socialMu.RLock()
	for id := range s.blocks[viewer] {
		blocked[id] = true
	}
	for creator, users := range s.blocks {
		if users[viewer] {
			blocked[creator] = true
		}
	}
	s.socialMu.RUnlock()
	return blocked, nil
}

func socialGamePubliclyAvailable(g *model.Game) bool {
	return g != nil && g.Status == model.GameReady && g.Visibility == model.VisibilityPublic &&
		!g.Quarantined && g.ModerationStatus != "pending" && g.ModerationStatus != "rejected"
}
func (s *Server) isBlocked(viewer, creator string) bool {
	if viewer == "" || creator == "" {
		return false
	}
	if s.socialGraphErr != nil {
		// If shared storage is configured but unavailable, fail closed for
		// visibility-sensitive social actions rather than trusting stale maps.
		return true
	}
	if s.socialGraph != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		all, err := s.loadAllIDs(ctx, viewer)
		cancel()
		if err != nil {
			return true
		}
		for _, id := range all.Blocked {
			if id == creator {
				return true
			}
		}
		return false
	}
	s.socialMu.RLock()
	defer s.socialMu.RUnlock()
	return s.blocks[viewer][creator]
}
func (s *Server) engagement(ctx context.Context, gameID string) (map[string]any, error) {
	reactionCount := 0
	if s.socialGraph != nil {
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		counts, _, err := s.socialGraph.ListReactionSummary(dbCtx, "", []string{gameID})
		cancel()
		if err != nil {
			return nil, err
		}
		reactionCount = counts[gameID]
	} else {
		s.socialMu.RLock()
		reactionCount = len(s.reactions[gameID])
		s.socialMu.RUnlock()
	}
	commentCounts, err := s.commentCounts(ctx, []string{gameID})
	if err != nil {
		return nil, err
	}
	commentCount := commentCounts[gameID]
	s.socialMu.RLock()
	eventCount := countGameEvents(s.events, gameID)
	s.socialMu.RUnlock()
	return map[string]any{"reaction_count": reactionCount, "comment_count": commentCount, "event_count": eventCount}, nil
}
func countGameEvents(events []socialEvent, gameID string) int {
	n := 0
	for _, ev := range events {
		if ev.GameID == gameID {
			n++
		}
	}
	return n
}

func (s *Server) handleResolveReport(w http.ResponseWriter, r *http.Request) {
	if !requireReviewer(w, r) {
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social storage is unavailable")
		return
	}
	id := r.PathValue("id")
	reason := strings.TrimSpace(r.URL.Query().Get("reason"))
	if len(reason) > 500 {
		writeErr(w, http.StatusBadRequest, "resolution reason must be at most 500 characters")
		return
	}
	if s.socialGraph != nil {
		shared, ok := s.socialGraph.(socialgraph.ModerationStore)
		if !ok {
			writeErr(w, http.StatusServiceUnavailable, "shared social storage does not support moderation reports")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		prior, found, err := shared.GetReport(ctx, id)
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not read moderation report")
			return
		}
		if !found {
			writeErr(w, http.StatusNotFound, "report not found")
			return
		}
		actor := moderationActor(r)
		if actor == "" {
			actor = "moderation-token"
		}
		if auditStore, ok := shared.(socialgraph.AuditStore); ok {
			// Single transaction: resolution (or a repeat attempt, which
			// leaves the first resolution untouched) and its audit row.
			report, _, err := auditStore.ResolveReportWithAudit(ctx, id, actor, reason, time.Now().UTC(), pipeline.NewID())
			if err != nil {
				writeErr(w, http.StatusServiceUnavailable, "could not resolve moderation report")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"report_id": report.ID, "status": report.Status, "resolved_at": report.ResolvedAt,
				"resolved_by": report.ResolvedBy, "resolution_reason": report.ResolutionReason,
			})
			return
		}
		if prior.Status != "resolved" {
			now := time.Now().UTC()
			if err := s.persistAudit(r.Context(), moderationAuditEvent{ID: pipeline.NewID(), Action: "report_resolved", GameID: prior.GameID, ReportID: id, ActorID: actor, Status: "resolved", Reason: reason, CreatedAt: now}); err != nil {
				writeErr(w, http.StatusServiceUnavailable, "could not persist moderation audit")
				return
			}
		}
		report, _, err := shared.ResolveReport(ctx, id, actor, reason, time.Now().UTC())
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not resolve moderation report")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"report_id": report.ID, "status": report.Status, "resolved_at": report.ResolvedAt,
			"resolved_by": report.ResolvedBy, "resolution_reason": report.ResolutionReason,
		})
		return
	}

	s.socialMu.Lock()
	defer s.socialMu.Unlock()
	for i := range s.reports {
		if s.reports[i].ID == id {
			wasResolved := s.reports[i].Status == "resolved"
			if s.reports[i].Status != "resolved" {
				now := time.Now().UTC()
				if err := s.persistAudit(r.Context(), moderationAuditEvent{ID: pipeline.NewID(), Action: "report_resolved", GameID: s.reports[i].GameID, ReportID: id, ActorID: moderationActor(r), Status: "resolved", Reason: reason, CreatedAt: now}); err != nil {
					writeErr(w, http.StatusServiceUnavailable, "could not persist moderation audit")
					return
				}
				s.reports[i].Status = "resolved"
				s.reports[i].ResolvedAt = &now
				s.reports[i].ResolvedBy = moderationActor(r)
				s.reports[i].ResolutionReason = reason
				if err := s.persistSocialStateLocked(); err != nil {
					writeErr(w, http.StatusServiceUnavailable, "could not persist moderation report")
					return
				}
			}
			if wasResolved {
				// Repeat attempts are audited even though the first decision stands.
				if err := s.persistAudit(r.Context(), moderationAuditEvent{ID: pipeline.NewID(), Action: "report_resolve_attempted", GameID: s.reports[i].GameID, ReportID: id, ActorID: moderationActor(r), Status: "resolved", Reason: reason, CreatedAt: time.Now().UTC()}); err != nil {
					writeErr(w, http.StatusServiceUnavailable, "could not persist moderation audit")
					return
				}
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"report_id": id, "status": s.reports[i].Status, "resolved_at": s.reports[i].ResolvedAt,
				"resolved_by": s.reports[i].ResolvedBy, "resolution_reason": s.reports[i].ResolutionReason,
			})
			return
		}
	}
	writeErr(w, http.StatusNotFound, "report not found")
}

func (s *Server) handleListReports(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(os.Getenv("DQ_MODERATION_TOKEN"))
	if token == "" {
		writeErr(w, http.StatusServiceUnavailable, "moderation is not configured; set DQ_MODERATION_TOKEN")
		return
	}
	if r.Header.Get("X-Moderation-Token") != token {
		writeErr(w, http.StatusForbidden, "invalid moderation token")
		return
	}
	if s.socialGraphErr != nil {
		writeErr(w, http.StatusServiceUnavailable, "shared social storage is unavailable")
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 500 {
			writeErr(w, http.StatusBadRequest, "limit must be between 1 and 500")
			return
		}
		limit = n
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" && status != "open" && status != "resolved" {
		writeErr(w, http.StatusBadRequest, "status must be open or resolved")
		return
	}
	gameID := strings.TrimSpace(r.URL.Query().Get("game_id"))
	if s.socialGraph != nil {
		shared, ok := s.socialGraph.(socialgraph.ModerationStore)
		if !ok {
			writeErr(w, http.StatusServiceUnavailable, "shared social storage does not support moderation reports")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		// Store cursor path: reports had no legacy cursor, so any
		// cursor here must be opaque; a non-opaque cursor errors
		// from the store decode, which is the correct 400.
		if pager, ok := shared.(reportPager); ok {
			page, err := pager.ListReportsPage(ctx, status, gameID, socialgraph.Page{Limit: limit, Cursor: strings.TrimSpace(r.URL.Query().Get("cursor"))})
			if err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			reports := make([]socialReport, 0, len(page.Reports))
			for _, item := range page.Reports {
				reports = append(reports, socialReport{
					ID: item.ID, GameID: item.GameID, Reporter: item.ReporterID, Reason: item.Reason,
					CreatedAt: item.CreatedAt, Status: item.Status, ResolvedAt: item.ResolvedAt,
					ResolvedBy: item.ResolvedBy, ResolutionReason: item.ResolutionReason,
				})
			}
			writeJSON(w, http.StatusOK, map[string]any{"reports": reports, "next_cursor": page.NextCursor})
			return
		}
		items, err := shared.ListReports(ctx, status, gameID, limit)
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "could not read moderation reports")
			return
		}
		reports := make([]socialReport, 0, len(items))
		for _, item := range items {
			reports = append(reports, socialReport{
				ID: item.ID, GameID: item.GameID, Reporter: item.ReporterID, Reason: item.Reason,
				CreatedAt: item.CreatedAt, Status: item.Status, ResolvedAt: item.ResolvedAt,
				ResolvedBy: item.ResolvedBy, ResolutionReason: item.ResolutionReason,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"reports": reports})
		return
	}
	s.socialMu.RLock()
	reports := make([]socialReport, 0, len(s.reports))
	for _, report := range s.reports {
		if status != "" && report.Status != status {
			continue
		}
		if gameID != "" && report.GameID != gameID {
			continue
		}
		reports = append(reports, report)
	}
	s.socialMu.RUnlock()
	sort.SliceStable(reports, func(i, j int) bool { return reports[i].CreatedAt.After(reports[j].CreatedAt) })
	if len(reports) > limit {
		reports = reports[:limit]
	}
	if reports == nil {
		reports = []socialReport{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"reports": reports})
}

func (s *Server) recordSocialPlay(viewer, gameID string) {
	s.socialMu.Lock()
	kind := "play_start"
	for _, prior := range s.events {
		if prior.UserID == viewer && prior.GameID == gameID && (prior.Kind == "play_start" || prior.Kind == "replay") {
			kind = "replay"
			break
		}
	}
	ev := socialEvent{UserID: viewer, GameID: gameID, Kind: kind, CreatedAt: time.Now().UTC()}
	s.appendSocialEventLocked(ev)
	persistSocialEvent(ev)
	s.socialMu.Unlock()
}

func (s *Server) recordSocialCompletion(viewer, gameID string, durationMS int) {
	s.socialMu.Lock()
	ev := socialEvent{UserID: viewer, GameID: gameID, Kind: "completion", DurationMS: durationMS, CreatedAt: time.Now().UTC()}
	s.appendSocialEventLocked(ev)
	persistSocialEvent(ev)
	s.socialMu.Unlock()
}
