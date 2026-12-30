package durable

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"doodlequest/internal/store"
)

// maxWaitingLines bounds the log lines held while the database is away.
const maxWaitingLines = 50000

// writer is what a Keeper writes through to; DB is the real one.
type writer interface {
	write(context.Context, batch) error
}

// Keeper writes changes to the database behind the server's back. Changes
// made close together go in one write, in one transaction, and a change that
// cannot be written yet is kept and tried again.
type Keeper struct {
	to writer

	mu      sync.Mutex
	next    batch
	failing bool
	wake    chan struct{}
	// writing serialises writes, so an older copy never lands after a newer.
	writing sync.Mutex
	stop    chan struct{}
	stopped chan struct{}
	once    sync.Once
}

const (
	gatherFor = 50 * time.Millisecond
	writeFor  = 30 * time.Second
)

// Keep starts writing changes to the database.
func (d *DB) Keep() *Keeper { return newKeeper(d) }

func newKeeper(to writer) *Keeper {
	k := &Keeper{to: to, wake: make(chan struct{}, 1), stop: make(chan struct{}), stopped: make(chan struct{})}
	go k.run()
	return k
}

// Put keeps a game-store record (store.Sink).
func (k *Keeper) Put(r store.Record) {
	k.change(func(b *batch) {
		if b.records == nil {
			b.records = map[recordKey]store.Record{}
		}
		b.records[recordKey{r.Kind, r.ID, r.Name}] = r
	})
}

// PutDocument keeps a small document whole.
func (k *Keeper) PutDocument(name string, body []byte) {
	k.change(func(b *batch) {
		if b.documents == nil {
			b.documents = map[string][]byte{}
		}
		b.documents[name] = body
	})
}

// AddLine adds one line to a log.
func (k *Keeper) AddLine(name string, line []byte) {
	k.change(func(b *batch) { b.lines = append(b.lines, logLine{name, line}) })
}

// MarkFilled records, with the changes before it, that the database now
// holds the live data.
func (k *Keeper) MarkFilled() { k.change(func(b *batch) { b.filled = true }) }

func (k *Keeper) change(fn func(*batch)) {
	k.mu.Lock()
	fn(&k.next)
	k.trimLocked()
	k.mu.Unlock()
	select {
	case k.wake <- struct{}{}:
	default:
	}
}

func (k *Keeper) trimLocked() {
	if over := len(k.next.lines) - maxWaitingLines; over > 0 {
		k.next.lines = append([]logLine(nil), k.next.lines[over:]...)
	}
}

// Waiting reports whether a record has a change that is not written yet.
func (k *Keeper) Waiting(r store.Record) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	_, ok := k.next.records[recordKey{r.Kind, r.ID, r.Name}]
	return ok
}

// Healthy reports whether the latest write worked.
func (k *Keeper) Healthy() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return !k.failing
}

// Flush writes everything that waits and returns once it is kept.
func (k *Keeper) Flush(ctx context.Context) error {
	k.writing.Lock()
	defer k.writing.Unlock()
	k.mu.Lock()
	now := k.next
	k.next = batch{}
	k.mu.Unlock()
	if now.empty() {
		return nil
	}
	err := k.to.write(ctx, now)
	k.mu.Lock()
	defer k.mu.Unlock()
	if err != nil {
		k.next = now.under(k.next)
		k.trimLocked()
		if !k.failing {
			log.Printf("live data: could not be saved, will try again: %v", err)
		}
		k.failing = true
		return err
	}
	if k.failing {
		log.Printf("live data: saved again")
	}
	k.failing = false
	return nil
}

// under puts an unwritten batch beneath the changes made since.
func (b batch) under(newer batch) batch {
	for key, r := range newer.records {
		if b.records == nil {
			b.records = map[recordKey]store.Record{}
		}
		b.records[key] = r
	}
	for name, body := range newer.documents {
		if b.documents == nil {
			b.documents = map[string][]byte{}
		}
		b.documents[name] = body
	}
	b.lines = append(b.lines, newer.lines...)
	b.filled = b.filled || newer.filled
	return b
}

func (k *Keeper) run() {
	defer close(k.stopped)
	retry := time.Second
	for {
		select {
		case <-k.stop:
			return
		case <-k.wake:
		}
		if !k.pause(gatherFor) {
			return
		}
		for {
			ctx, cancel := context.WithTimeout(context.Background(), writeFor)
			err := k.Flush(ctx)
			cancel()
			if err == nil {
				retry = time.Second
				break
			}
			if !k.pause(retry) {
				return
			}
			retry = min(2*retry, 30*time.Second)
		}
	}
}

func (k *Keeper) pause(d time.Duration) bool {
	select {
	case <-k.stop:
		return false
	case <-time.After(d):
		return true
	}
}

// Close stops the background writes and makes a last one.
func (k *Keeper) Close(ctx context.Context) error {
	k.once.Do(func() { close(k.stop) })
	select {
	case <-k.stopped:
	case <-ctx.Done():
		return errors.Join(errors.New("live data: stopped before the last save"), ctx.Err())
	}
	return k.Flush(ctx)
}
