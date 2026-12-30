package durable

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"doodlequest/internal/store"
)

type fakeDB struct {
	mu     sync.Mutex
	fail   bool
	got    []batch
	during func()
}

func (f *fakeDB) write(_ context.Context, b batch) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.during != nil {
		f.during()
		f.during = nil
	}
	if f.fail {
		return errors.New("asleep")
	}
	f.got = append(f.got, b)
	return nil
}

func game(id, body string) store.Record {
	return store.Record{Kind: store.KindGame, ID: id, Body: []byte(body)}
}

func TestAChangeThatCouldNotBeSavedIsKeptUnderNewerOnes(t *testing.T) {
	db := &fakeDB{fail: true}
	k := &Keeper{to: db, wake: make(chan struct{}, 1)}
	k.Put(game("a", "old"))
	k.Put(game("b", "only"))
	k.AddLine("log", []byte("1"))
	db.during = func() {
		k.Put(game("a", "new"))
		k.AddLine("log", []byte("2"))
	}
	if err := k.Flush(context.Background()); err == nil {
		t.Fatal("the failure must reach the caller")
	}
	if k.Healthy() {
		t.Fatal("a failed save must show")
	}
	if !k.Waiting(game("b", "")) {
		t.Fatal("the unsaved record must still wait")
	}
	db.fail = false
	if err := k.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !k.Healthy() || len(db.got) != 1 {
		t.Fatalf("healthy=%v writes=%d", k.Healthy(), len(db.got))
	}
	b := db.got[0]
	if got := string(b.records[recordKey{store.KindGame, "a", ""}].Body); got != "new" {
		t.Fatalf("game a saved as %q, want the newest", got)
	}
	if len(b.records) != 2 || len(b.lines) != 2 || string(b.lines[0].line) != "1" {
		t.Fatalf("saved %+v", b)
	}
}

func TestChangesAreSavedWithoutAsking(t *testing.T) {
	db := &fakeDB{}
	k := newKeeper(db)
	k.Put(game("a", "1"))
	deadline := time.Now().Add(5 * time.Second)
	for {
		db.mu.Lock()
		n := len(db.got)
		db.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("never saved")
		}
		time.Sleep(5 * time.Millisecond)
	}
	k.Put(game("a", "2"))
	if err := k.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	last := db.got[len(db.got)-1]
	if string(last.records[recordKey{store.KindGame, "a", ""}].Body) != "2" {
		t.Fatal("closing must save what waits")
	}
}

func TestPrivateNetworkDatabaseWithoutTLS(t *testing.T) {
	for dsn, want := range map[string]bool{
		"postgres://u:p@helium/db":                 true,
		"postgres://u:p@helium/db?sslmode=require": false,
		"postgres://u:p@db.example.com/db":         false,
	} {
		if _, ok := withoutTLS(dsn); ok != want {
			t.Errorf("withoutTLS(%q) = %v, want %v", dsn, ok, want)
		}
	}
}
