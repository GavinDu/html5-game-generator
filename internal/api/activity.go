package api

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"doodlequest/internal/model"
	"doodlequest/internal/socialgraph"
)

// activityWindow is how far back the inbox goes: the newest events only,
// so one very popular creator cannot make each read unbounded. The unread
// count is counted inside the same window.
const activityWindow = 500

// activityBodyRunes is how much of a comment an inbox row carries.
const activityBodyRunes = 280

const activityRemix = "remix"

// activityGame is the game an inbox row is about, in the shape clients
// already read games in (game_id, title, owner_id, nested preview).
type activityGame struct {
	GameID  string      `json:"game_id"`
	Title   string      `json:"title"`
	OwnerID string      `json:"owner_id"`
	Preview feedPreview `json:"preview"`
}

type activityComment struct {
	ID   string `json:"id"`
	Body string `json:"body"`
}

// activityItem is one inbox row: who did what to one of the creator's
// games, or to their profile.
type activityItem struct {
	ID    string      `json:"id"`
	Kind  string      `json:"kind"` // like | comment | follow | remix
	Actor feedCreator `json:"actor"`
	// Game is the creator's own game; absent for a follow.
	Game     *activityGame    `json:"game,omitempty"`
	Reaction string           `json:"reaction,omitempty"`
	Comment  *activityComment `json:"comment,omitempty"`
	// Remix is the new game somebody made from Game.
	Remix *activityGame `json:"remix,omitempty"`
	// CreatedAt is absent for follows and likes made before their time was
	// kept; those sort last and are never unread.
	CreatedAt *time.Time `json:"created_at,omitempty"`
	Unread    bool       `json:"unread"`
}

func (a activityItem) time() time.Time {
	if a.CreatedAt == nil {
		return time.Time{}
	}
	return *a.CreatedAt
}

// before is the inbox order: newest first, then by id so that events in
// the same instant keep one order across pages.
func (a activityItem) before(at time.Time, id string) bool {
	if !a.time().Equal(at) {
		return a.time().After(at)
	}
	return a.ID < id
}

// setActivityTime records when a relation was made. Times are kept to the
// microsecond, which is what PostgreSQL stores, so that a client can send
// one back as its read position and mean exactly that event.
func setActivityTime(times map[string]map[string]time.Time, outer, inner string, at time.Time) {
	if times[outer] == nil {
		times[outer] = map[string]time.Time{}
	}
	times[outer][inner] = at.UTC().Truncate(time.Microsecond)
}

// commentCounts returns how many comments each game has, from the shared
// social graph when one is configured.
func (s *Server) commentCounts(ctx context.Context, gameIDs []string) (map[string]int, error) {
	counts := make(map[string]int, len(gameIDs))
	if s.socialGraph == nil {
		s.socialMu.RLock()
		defer s.socialMu.RUnlock()
		for _, id := range gameIDs {
			counts[id] = len(s.comments[id])
		}
		return counts, nil
	}
	dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if counter, ok := s.socialGraph.(socialgraph.CommentCounter); ok {
		return counter.CountComments(dbCtx, gameIDs)
	}
	for _, id := range gameIDs {
		comments, err := s.socialGraph.ListComments(dbCtx, id)
		if err != nil {
			return nil, err
		}
		counts[id] = len(comments)
	}
	return counts, nil
}

var errActivityUnavailable = errors.New("activity is unavailable")

// storedActivity returns likes, comments and follows on the creator's
// games and profile, and how far the creator has read.
func (s *Server) storedActivity(ctx context.Context, creator string, gameIDs []string) ([]socialgraph.ActivityEvent, time.Time, error) {
	if s.socialGraphErr != nil {
		return nil, time.Time{}, s.socialGraphErr
	}
	if s.socialGraph != nil {
		graph, ok := s.socialGraph.(socialgraph.ActivityStore)
		if !ok {
			return nil, time.Time{}, errActivityUnavailable
		}
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		seen, err := graph.ActivitySeenThrough(dbCtx, creator)
		if err != nil {
			return nil, time.Time{}, err
		}
		events, err := graph.ListActivity(dbCtx, creator, gameIDs, activityWindow)
		return events, seen, err
	}
	s.socialMu.RLock()
	defer s.socialMu.RUnlock()
	events := []socialgraph.ActivityEvent{}
	for _, gameID := range gameIDs {
		for actor, reaction := range s.reactions[gameID] {
			if actor != creator && reaction != "" {
				events = append(events, socialgraph.ActivityEvent{Kind: socialgraph.ActivityLike, ActorID: actor,
					GameID: gameID, Reaction: reaction, CreatedAt: s.reactedAt[gameID][actor]})
			}
		}
		for _, comment := range s.comments[gameID] {
			if comment.UserID != creator {
				events = append(events, socialgraph.ActivityEvent{Kind: socialgraph.ActivityComment, ActorID: comment.UserID,
					GameID: gameID, CommentID: comment.ID, Body: comment.Body, CreatedAt: comment.CreatedAt})
			}
		}
	}
	for follower, creators := range s.follows {
		if _, ok := creators[creator]; ok && follower != creator {
			events = append(events, socialgraph.ActivityEvent{Kind: socialgraph.ActivityFollow, ActorID: follower,
				CreatedAt: s.followedAt[follower][creator]})
		}
	}
	return events, s.activitySeen[creator], nil
}

// activityFor builds the creator's inbox, newest first: what other people
// did to games of theirs that are still public, and who followed them.
// People blocked in either direction are left out.
func (s *Server) activityFor(ctx context.Context, creator string) ([]activityItem, time.Time, error) {
	blocked, err := s.blockedCreatorIDs(ctx, creator)
	if err != nil {
		return nil, time.Time{}, err
	}
	games := s.store.ListGames()
	own := map[string]*model.Game{}
	gameIDs := []string{}
	for _, game := range games {
		if game.OwnerID == creator && socialGamePubliclyAvailable(game) {
			own[game.ID] = game
			gameIDs = append(gameIDs, game.ID)
		}
	}
	events, seen, err := s.storedActivity(ctx, creator, gameIDs)
	if err != nil {
		return nil, time.Time{}, err
	}

	s.socialMu.RLock()
	profiles := make(map[string]creatorProfile, len(s.profiles))
	for id, profile := range s.profiles {
		profiles[id] = profile
	}
	s.socialMu.RUnlock()

	items := make([]activityItem, 0, len(events))
	add := func(item activityItem, at time.Time) {
		if item.Actor.ID == "" || item.Actor.ID == creator || blocked[item.Actor.ID] {
			return
		}
		profile := profiles[item.Actor.ID]
		item.Actor.DisplayName, item.Actor.AvatarURL = profile.DisplayName, profile.AvatarURL
		if !at.IsZero() {
			at = at.UTC().Truncate(time.Microsecond)
			item.CreatedAt = &at
			item.Unread = at.After(seen)
		}
		items = append(items, item)
	}
	for _, event := range events {
		item := activityItem{Kind: event.Kind, Actor: feedCreator{ID: event.ActorID}}
		if event.Kind != socialgraph.ActivityFollow {
			game, ok := own[event.GameID]
			if !ok {
				continue
			}
			item.Game = activityGameRef(game)
		}
		switch event.Kind {
		case socialgraph.ActivityLike:
			item.ID = "like:" + event.GameID + ":" + event.ActorID
			item.Reaction = event.Reaction
		case socialgraph.ActivityComment:
			item.ID = "comment:" + event.CommentID
			item.Comment = &activityComment{ID: event.CommentID, Body: activityExcerpt(event.Body)}
		case socialgraph.ActivityFollow:
			item.ID = "follow:" + event.ActorID
		default:
			continue
		}
		add(item, event.CreatedAt)
	}
	for _, game := range games {
		parent := own[game.RemixParentID]
		if parent == nil || !socialGamePubliclyAvailable(game) {
			continue
		}
		at := game.CreatedAt
		if game.PublishedAt != nil {
			at = *game.PublishedAt
		}
		add(activityItem{ID: "remix:" + game.ID, Kind: activityRemix, Actor: feedCreator{ID: game.OwnerID},
			Game: activityGameRef(parent), Remix: activityGameRef(game)}, at)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].before(items[j].time(), items[j].ID) })
	if len(items) > activityWindow {
		items = items[:activityWindow]
	}
	return items, seen, nil
}

func activityGameRef(game *model.Game) *activityGame {
	return &activityGame{GameID: game.ID, Title: game.Title, OwnerID: game.OwnerID,
		Preview: safeFeedPreview(game, publishedGameVersion(game))}
}

func activityExcerpt(body string) string {
	runes := []rune(body)
	if len(runes) <= activityBodyRunes {
		return body
	}
	return strings.TrimSpace(string(runes[:activityBodyRunes-1])) + "…"
}

func unreadActivity(items []activityItem) int {
	n := 0
	for _, item := range items {
		if item.Unread {
			n++
		}
	}
	return n
}

// An activity cursor names the last row a client got by its place in the
// order, not by looking the row up, so paging goes on when that like or
// comment has been taken back since.
func encodeActivityCursor(item activityItem) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(item.time().UnixMicro(), 10) + "|" + item.ID))
}

func decodeActivityCursor(cursor string) (time.Time, string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", false
	}
	micros, id, ok := strings.Cut(string(raw), "|")
	at, err := strconv.ParseInt(micros, 10, 64)
	if !ok || err != nil || id == "" {
		return time.Time{}, "", false
	}
	return time.UnixMicro(at).UTC(), id, true
}

// GET /v1/users/me/activity — likes, comments and remixes of the caller's
// public games, and new followers, newest first.
func (s *Server) handleListActivity(w http.ResponseWriter, r *http.Request) {
	creator := strings.TrimSpace(userID(r))
	if creator == "" {
		writeErr(w, http.StatusUnauthorized, "authenticated user is required")
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 50 {
			writeErr(w, http.StatusBadRequest, "limit must be between 1 and 50")
			return
		}
		limit = n
	}
	items, _, err := s.activityFor(r.Context(), creator)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "could not read activity")
		return
	}
	unread := unreadActivity(items)
	if cursor := strings.TrimSpace(r.URL.Query().Get("cursor")); cursor != "" {
		at, id, ok := decodeActivityCursor(cursor)
		if !ok {
			writeErr(w, http.StatusBadRequest, "invalid cursor")
			return
		}
		start := sort.Search(len(items), func(i int) bool {
			return !items[i].before(at, id) && items[i].ID != id
		})
		items = items[start:]
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = encodeActivityCursor(items[limit-1])
	}
	writeJSON(w, http.StatusOK, map[string]any{"activity": items, "unread_count": unread, "next_cursor": next})
}

// POST /v1/users/me/activity/seen — the caller has seen their activity up
// to and including seen_through, the created_at of the newest row they
// were shown. Anything newer stays unread.
func (s *Server) handleMarkActivitySeen(w http.ResponseWriter, r *http.Request) {
	creator := strings.TrimSpace(userID(r))
	if creator == "" {
		writeErr(w, http.StatusUnauthorized, "authenticated user is required")
		return
	}
	var req struct {
		SeenThrough time.Time `json:"seen_through"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.SeenThrough.IsZero() {
		writeErr(w, http.StatusBadRequest, "seen_through is required")
		return
	}
	// A clock ahead of the server must not hide activity that has not
	// happened yet.
	through := req.SeenThrough.UTC()
	if now := time.Now().UTC(); through.After(now) {
		through = now
	}
	through = through.Truncate(time.Microsecond)
	if err := s.markActivitySeen(r.Context(), creator, through); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "could not save activity position")
		return
	}
	items, seen, err := s.activityFor(r.Context(), creator)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "could not read activity")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"seen_through": seen, "unread_count": unreadActivity(items)})
}

func (s *Server) markActivitySeen(ctx context.Context, creator string, through time.Time) error {
	if s.socialGraphErr != nil {
		return s.socialGraphErr
	}
	if s.socialGraph != nil {
		graph, ok := s.socialGraph.(socialgraph.ActivityStore)
		if !ok {
			return errActivityUnavailable
		}
		dbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		_, err := graph.MarkActivitySeen(dbCtx, creator, through)
		return err
	}
	s.socialMu.Lock()
	defer s.socialMu.Unlock()
	before, had := s.activitySeen[creator]
	if had && !through.After(before) {
		return nil
	}
	s.activitySeen[creator] = through
	if err := s.persistSocialStateLocked(); err != nil {
		if had {
			s.activitySeen[creator] = before
		} else {
			delete(s.activitySeen, creator)
		}
		return err
	}
	return nil
}
