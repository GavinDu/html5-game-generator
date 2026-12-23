package socialgraph

import (
	"context"
	"os"
	"testing"
	"time"
)

// A migration that stops partway (here, a row the database refuses in the
// middle of the batch) must leave nothing half-written, and running the
// same import again must finish it; a third run must change nothing.
func TestPostgresFollowAndBlockImportsResumeAfterAnInterruptedRun(t *testing.T) {
	dsn := os.Getenv("DQ_SOCIAL_DATABASE_URL")
	if dsn == "" {
		t.Skip("DQ_SOCIAL_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	graph, err := OpenPostgres(ctx, dsn)
	if err != nil {
		t.Fatalf("open graph store: %v", err)
	}
	stamp := time.Now().UTC().Format("20060102150405.000000000")
	viewer := "integration-resume-viewer-" + stamp
	creators := []string{"integration-resume-a-" + stamp, "integration-resume-b-" + stamp, "integration-resume-c-" + stamp}
	blocked := []string{"integration-resume-x-" + stamp, "integration-resume-y-" + stamp}
	t.Cleanup(func() {
		for _, c := range creators {
			_ = graph.Unfollow(context.Background(), viewer, c)
		}
		for _, b := range blocked {
			_ = graph.Unblock(context.Background(), viewer, b)
		}
		_ = graph.Close()
	})

	edges := []Edge{{ViewerID: viewer, CreatorID: creators[0]}, {ViewerID: viewer, CreatorID: creators[1]}, {ViewerID: viewer, CreatorID: creators[2]}}
	// PostgreSQL refuses a NUL byte in text, so the second row fails after
	// the first was already sent inside the transaction.
	interrupted := []Edge{edges[0], {ViewerID: viewer, CreatorID: "integration-resume-bad\x00-" + stamp}, edges[1]}
	if _, err := graph.ImportFollows(ctx, interrupted); err == nil {
		t.Fatal("the interrupted follow import must fail")
	}
	if got, err := graph.ListFollowing(ctx, viewer); err != nil || len(got) != 0 {
		t.Fatalf("an interrupted follow import left rows behind: %v %v", got, err)
	}
	if n, err := graph.ImportFollows(ctx, edges); err != nil || n != len(edges) {
		t.Fatalf("resumed follow import inserted %d, err %v", n, err)
	}
	if n, err := graph.ImportFollows(ctx, edges); err != nil || n != 0 {
		t.Fatalf("a repeated follow import must change nothing: inserted %d, err %v", n, err)
	}
	if got, err := graph.ListFollowing(ctx, viewer); err != nil || len(got) != len(creators) {
		t.Fatalf("following after resume = %v, %v", got, err)
	}

	relations := []BlockRelation{{viewer, blocked[0]}, {viewer, blocked[1]}}
	if _, err := graph.ImportBlocks(ctx, []BlockRelation{relations[0], {viewer, "integration-resume-bad\x00-" + stamp}}); err == nil {
		t.Fatal("the interrupted block import must fail")
	}
	if got, err := graph.ListBlocked(ctx, viewer); err != nil || len(got) != 0 {
		t.Fatalf("an interrupted block import left rows behind: %v %v", got, err)
	}
	if n, err := graph.ImportBlocks(ctx, relations); err != nil || n != len(relations) {
		t.Fatalf("resumed block import inserted %d, err %v", n, err)
	}
	if n, err := graph.ImportBlocks(ctx, relations); err != nil || n != 0 {
		t.Fatalf("a repeated block import must change nothing: inserted %d, err %v", n, err)
	}
	if got, err := graph.ListBlocked(ctx, viewer); err != nil || len(got) != len(blocked) {
		t.Fatalf("blocked after resume = %v, %v", got, err)
	}
}
