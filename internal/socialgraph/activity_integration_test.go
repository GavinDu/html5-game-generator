package socialgraph

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPostgresActivityAndItsBackup(t *testing.T) {
	dsn := os.Getenv("DQ_SOCIAL_DATABASE_URL")
	if dsn == "" {
		t.Skip("DQ_SOCIAL_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	graph, err := OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC().Format("20060102150405.000000000")
	creator, fan, game := "activity-creator-"+stamp, "activity-fan-"+stamp, "activity-game-"+stamp
	t.Cleanup(func() {
		_ = graph.DeleteUser(context.Background(), fan)
		_ = graph.DeleteUser(context.Background(), creator)
		_ = graph.Close()
	})
	followed := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Microsecond)
	if _, err := graph.ImportFollows(ctx, []Edge{{ViewerID: fan, CreatorID: creator, CreatedAt: followed}}); err != nil {
		t.Fatal(err)
	}
	if err := graph.SetReaction(ctx, fan, game, "like"); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{fan, creator} {
		if _, _, err := graph.CreateComment(ctx, Comment{ID: "c-" + user, GameID: game, UserID: user, Body: "hi", CreatedAt: time.Now().UTC()}, ""); err != nil {
			t.Fatal(err)
		}
	}
	if counts, err := graph.CountComments(ctx, []string{game, "no-such-game"}); err != nil || counts[game] != 2 || len(counts) != 1 {
		t.Fatalf("comment counts = %v %v", counts, err)
	}
	if counts, err := graph.CountComments(ctx, nil); err != nil || len(counts) != 0 {
		t.Fatalf("no games: %v %v", counts, err)
	}

	list := func(limit int) string {
		t.Helper()
		events, err := graph.ListActivity(ctx, creator, []string{game}, limit)
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, ev := range events {
			out += ev.Kind + " "
			if ev.ActorID != fan {
				t.Errorf("unexpected actor in %+v", ev)
			}
			if ev.Kind == ActivityFollow && !ev.CreatedAt.Equal(followed) {
				t.Errorf("follow time = %v, want %v", ev.CreatedAt, followed)
			}
		}
		return out
	}
	if got := list(10); got != "comment like follow " {
		t.Fatalf("activity = %q", got)
	}
	if got := list(2); got != "comment like " {
		t.Fatalf("limited activity = %q", got)
	}

	if at, err := graph.ActivitySeenThrough(ctx, creator); err != nil || !at.IsZero() {
		t.Fatalf("never opened: %v %v", at, err)
	}
	later := followed.Add(time.Hour)
	for _, step := range []time.Time{later, followed} {
		if at, err := graph.MarkActivitySeen(ctx, creator, step); err != nil || !at.Equal(later) {
			t.Fatalf("position after %v = %v %v, want %v", step, at, err, later)
		}
	}

	// A restore keeps when follows happened and what was read, so it does
	// not fill everybody's inbox with old follows marked new.
	backup := filepath.Join(t.TempDir(), "graph.json")
	if err := graph.BackupTo(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if err := graph.Unfollow(ctx, fan, creator); err != nil {
		t.Fatal(err)
	}
	if _, err := graph.db.ExecContext(ctx, `DELETE FROM social_activity_seen WHERE user_id = $1`, creator); err != nil {
		t.Fatal(err)
	}
	if err := graph.RestoreFrom(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if got := list(10); got != "comment like follow " {
		t.Fatalf("restored activity = %q", got)
	}
	if at, err := graph.ActivitySeenThrough(ctx, creator); err != nil || !at.Equal(later) {
		t.Fatalf("restored position = %v %v", at, err)
	}

	if err := graph.DeleteUser(ctx, creator); err != nil {
		t.Fatal(err)
	}
	if at, err := graph.ActivitySeenThrough(ctx, creator); err != nil || !at.IsZero() {
		t.Fatalf("a deleted account kept its position: %v %v", at, err)
	}
}
