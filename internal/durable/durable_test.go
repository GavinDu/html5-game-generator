package durable_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"doodlequest/internal/durable"
	"doodlequest/internal/durable/durabletest"
	"doodlequest/internal/store"
)

func open(t *testing.T, dsn string) (*durable.DB, *durable.Keeper) {
	t.Helper()
	db, err := durable.Open(context.Background(), dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	k := db.Keep()
	t.Cleanup(func() { _ = k.Close(context.Background()); _ = db.Close() })
	return db, k
}

func flush(t *testing.T, k *durable.Keeper) {
	t.Helper()
	if err := k.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestLiveDataComesBackToTheNextServer(t *testing.T) {
	ctx, dsn := context.Background(), durabletest.Database(t)
	first, k := open(t, dsn)
	if filled, err := first.Filled(ctx); err != nil || filled {
		t.Fatalf("a new database is filled=%v, err=%v", filled, err)
	}
	picture := []byte{0, 1, 2, 0xff}
	k.Put(store.Record{Kind: store.KindArtifact, ID: "g", Name: "sprites/a.png", ContentType: "image/png", Body: picture})
	k.PutDocument("social-state", []byte(`{"likes":1}`))
	for i := range 5 {
		k.AddLine("runs", fmt.Appendf(nil, "run %d", i))
	}
	k.MarkFilled()
	flush(t, k)

	second, k2 := open(t, dsn)
	if filled, err := second.Filled(ctx); err != nil || !filled {
		t.Fatalf("filled=%v, err=%v", filled, err)
	}
	records, err := second.Records(ctx)
	if err != nil || len(records) != 1 || string(records[0].Body) != string(picture) || records[0].ContentType != "image/png" {
		t.Fatalf("records %+v, err=%v", records, err)
	}
	lines, err := second.Lines(ctx, "runs", 2)
	if err != nil || len(lines) != 2 || string(lines[0]) != "run 3" || string(lines[1]) != "run 4" {
		t.Fatalf("newest lines %q, err=%v", lines, err)
	}
	if all, _ := second.Lines(ctx, "runs", 0); len(all) != 5 {
		t.Fatalf("%d lines, want all 5", len(all))
	}

	// The server being replaced finishes a game: the new one sees it. Its
	// old copy of a whole document does not win over the new server's.
	k2.PutDocument("social-state", []byte(`{"likes":2}`))
	flush(t, k2)
	k.Put(store.Record{Kind: store.KindGame, ID: "late", Body: []byte(`{}`)})
	k.PutDocument("social-state", []byte(`{"likes":0}`))
	flush(t, k)
	late, err := second.FromOthers(ctx)
	if err != nil || len(late) != 2 {
		t.Fatalf("from the other server: %+v, err=%v", late, err)
	}
	if doc, err := second.Document(ctx, "social-state"); err != nil || string(doc) != `{"likes":2}` {
		t.Fatalf("document %s, err=%v", doc, err)
	}
	if doc, err := second.Document(ctx, "nothing"); err != nil || doc != nil {
		t.Fatalf("missing document %q, err=%v", doc, err)
	}
}

func TestNoDatabaseIsAnError(t *testing.T) {
	if _, err := durable.Open(context.Background(), "postgres://nobody:secret-word@127.0.0.1:1/none?sslmode=disable", time.Second); err == nil {
		t.Fatal("must not start without the database")
	}
}
