package socialgraph

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
)

// Kinds of activity the social graph records about a creator. Remixes are
// not here: they are published games, so the game store knows them.
const (
	ActivityLike    = "like"
	ActivityComment = "comment"
	ActivityFollow  = "follow"
)

// ActivityEvent is one thing another account did to a creator's games or
// profile: a reaction, a comment or a follow.
type ActivityEvent struct {
	Kind    string
	ActorID string
	// GameID is empty for a follow.
	GameID string
	// Reaction is set for a like: like, love, funny or wow.
	Reaction string
	// CommentID and Body are set for a comment.
	CommentID string
	Body      string
	CreatedAt time.Time
}

// ActivityStore is implemented by stores that can list a creator's
// activity and remember how far they have read. It is an optional
// interface, like the pagers.
type ActivityStore interface {
	// ListActivity returns the newest events on gameIDs and on creatorID's
	// profile, newest first, at most limit of them, leaving out what the
	// creator did themselves.
	ListActivity(ctx context.Context, creatorID string, gameIDs []string, limit int) ([]ActivityEvent, error)
	// ActivitySeenThrough is the time up to which userID has seen their
	// activity; zero when they never opened it.
	ActivitySeenThrough(ctx context.Context, userID string) (time.Time, error)
	// MarkActivitySeen moves that time forward, never back, and returns it.
	MarkActivitySeen(ctx context.Context, userID string, through time.Time) (time.Time, error)
}

// CommentCounter is implemented by stores that can count comments for
// many games in one query. It is an optional interface.
type CommentCounter interface {
	CountComments(ctx context.Context, gameIDs []string) (map[string]int, error)
}

// ActivitySeenRelation is one account's read position, for backups.
type ActivitySeenRelation struct {
	UserID      string
	SeenThrough time.Time
}

func (s *PostgresStore) ListActivity(ctx context.Context, creatorID string, gameIDs []string, limit int) ([]ActivityEvent, error) {
	creatorID = strings.TrimSpace(creatorID)
	if err := validateID(creatorID); err != nil {
		return nil, err
	}
	if limit < 1 {
		return nil, errors.New("activity limit must be positive")
	}
	// Each branch is limited on its own first, so one very popular game
	// cannot make the database sort every reaction it ever got.
	rows, err := s.db.QueryContext(ctx, `
SELECT kind, actor_id, game_id, reaction, comment_id, body, created_at FROM (
  (SELECT 'like' AS kind, viewer_id AS actor_id, game_id, reaction, '' AS comment_id, '' AS body, created_at
     FROM social_reactions WHERE game_id = ANY($2) AND viewer_id <> $1
     ORDER BY created_at DESC LIMIT $3)
  UNION ALL
  (SELECT 'comment', user_id, game_id, '', id, body, created_at
     FROM social_comments WHERE game_id = ANY($2) AND user_id <> $1
     ORDER BY created_at DESC LIMIT $3)
  UNION ALL
  (SELECT 'follow', viewer_id, '', '', '', '', created_at
     FROM social_follows WHERE creator_id = $1
     ORDER BY created_at DESC LIMIT $3)
) AS activity
ORDER BY created_at DESC LIMIT $3`, creatorID, pq.Array(gameIDs), limit)
	if err != nil {
		return nil, fmt.Errorf("query activity: %w", err)
	}
	defer rows.Close()
	events := []ActivityEvent{}
	for rows.Next() {
		var ev ActivityEvent
		if err := rows.Scan(&ev.Kind, &ev.ActorID, &ev.GameID, &ev.Reaction, &ev.CommentID, &ev.Body, &ev.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan activity: %w", err)
		}
		events = append(events, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate activity: %w", err)
	}
	return events, nil
}

func (s *PostgresStore) ActivitySeenThrough(ctx context.Context, userID string) (time.Time, error) {
	var through time.Time
	err := s.db.QueryRowContext(ctx, `SELECT seen_through FROM social_activity_seen WHERE user_id = $1`, strings.TrimSpace(userID)).Scan(&through)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("read activity position: %w", err)
	}
	return through, nil
}

func (s *PostgresStore) MarkActivitySeen(ctx context.Context, userID string, through time.Time) (time.Time, error) {
	userID = strings.TrimSpace(userID)
	if err := validateID(userID); err != nil {
		return time.Time{}, err
	}
	var saved time.Time
	err := s.db.QueryRowContext(ctx, `
INSERT INTO social_activity_seen (user_id, seen_through) VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE
SET seen_through = GREATEST(social_activity_seen.seen_through, EXCLUDED.seen_through)
RETURNING seen_through`, userID, through).Scan(&saved)
	if err != nil {
		return time.Time{}, fmt.Errorf("save activity position: %w", err)
	}
	return saved, nil
}

// CountComments returns how many comments each game has; a game with none
// is absent from the map.
func (s *PostgresStore) CountComments(ctx context.Context, gameIDs []string) (map[string]int, error) {
	counts := map[string]int{}
	if len(gameIDs) == 0 {
		return counts, nil
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT game_id, COUNT(*) FROM social_comments WHERE game_id = ANY($1) GROUP BY game_id`, pq.Array(gameIDs))
	if err != nil {
		return nil, fmt.Errorf("count comments: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("scan comment count: %w", err)
		}
		counts[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate comment counts: %w", err)
	}
	return counts, nil
}
