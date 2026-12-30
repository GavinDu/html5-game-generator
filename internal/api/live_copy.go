package api

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"time"
)

// LiveCopy is where the server keeps a second copy of its social state and
// logs as it writes them, for when its disk does not last (internal/durable).
type LiveCopy interface {
	PutDocument(name string, body []byte)
	AddLine(log string, line []byte)
	Flush(context.Context) error
}

// LiveFile is one file of live data that is kept beside the game store.
type LiveFile struct {
	Name, Path string
	// Log files grow line by line; the others are written whole.
	Log bool
	// Newest is how many lines of a log the server reads back; 0 is all.
	Newest int
}

const (
	liveSocialState     = "social-state"
	liveSocialEvents    = "social-events"
	liveModerationAudit = "moderation-audit"
	liveRuns            = "runs"
)

// LiveFiles lists the files New reads and the server writes that hold what
// people did: likes, saves, follows, comments, reports, blocks, profiles,
// plays, scores and moderation. Runtime telemetry (events.jsonl and
// runtime-errors.jsonl) is left out: it is large, and only recent hours count.
func LiveFiles() []LiveFile {
	return []LiveFile{
		{Name: liveSocialState, Path: socialStatePath()},
		{Name: liveSocialEvents, Path: socialEventsPath(), Log: true, Newest: 20000},
		{Name: liveModerationAudit, Path: moderationAuditPath(), Log: true},
		{Name: liveRuns, Path: filepath.Join(telemetryDir(), "runs.jsonl"), Log: true},
	}
}

var liveCopy atomic.Pointer[LiveCopy]

// KeepLiveCopy sends every later write of a live file to c as well; nil stops
// that. The files themselves are written as before.
func KeepLiveCopy(c LiveCopy) {
	if c == nil {
		liveCopy.Store(nil)
		return
	}
	liveCopy.Store(&c)
}

func copyDocument(name string, body []byte) {
	if c := liveCopy.Load(); c != nil {
		(*c).PutDocument(name, body)
	}
}

func copyLine(log string, line []byte) {
	if c := liveCopy.Load(); c != nil {
		(*c).AddLine(log, line)
	}
}

// settleLiveCopy waits until the copy is made, for the writes that must fail
// when they cannot be kept.
func settleLiveCopy() error {
	c := liveCopy.Load()
	if c == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return (*c).Flush(ctx)
}
