package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
)

// The kinds of record a store is made of.
const (
	KindIngest   = "ingest"
	KindGame     = "game"
	KindJob      = "job"
	KindJobIndex = "job_index" // ID is a game's, Body is its newest job's ID
	KindGroup    = "group"
	KindArtifact = "artifact" // ID is the game's, Name the file's
)

// Record is one piece of the store, as a Sink keeps it.
type Record struct {
	Kind, ID, Name string
	ContentType    string
	Body           []byte
}

// Sink keeps the store's records somewhere that outlives this process and its
// disk. Put must not block on the outside world or call the store: it runs
// under the store's lock.
type Sink interface{ Put(Record) }

// AttachSink fills an empty store with the records a sink already keeps, and
// from then on hands the sink every record that changes. It takes the place
// of the snapshot file (EnablePersistence): a store has one or the other.
func (s *MemoryStore) AttachSink(sink Sink, kept []Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.persistenceConfigured {
		return fmt.Errorf("the store already keeps itself in a file")
	}
	for _, r := range kept {
		if err := s.applyLocked(r); err != nil {
			return err
		}
	}
	s.sink = sink
	return nil
}

// Merge takes in a record that another process wrote to the sink. It is not
// handed back to the sink.
func (s *MemoryStore) Merge(r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applyLocked(r)
}

func (s *MemoryStore) applyLocked(r Record) error {
	var err error
	switch r.Kind {
	case KindIngest:
		err = decodeInto(s.ingests, r)
	case KindGame:
		err = decodeInto(s.games, r)
	case KindJob:
		err = decodeInto(s.jobs, r)
	case KindGroup:
		err = decodeInto(s.groups, r)
	case KindJobIndex:
		s.jobsByGame[r.ID] = string(r.Body)
	case KindArtifact:
		if s.artifacts[r.ID] == nil {
			s.artifacts[r.ID] = make(map[string]Artifact)
		}
		s.artifacts[r.ID][r.Name] = Artifact{Data: r.Body, ContentType: r.ContentType}
	default:
		err = fmt.Errorf("unknown kind")
	}
	if err != nil {
		return fmt.Errorf("saved %s %q: %w", r.Kind, r.ID, err)
	}
	return nil
}

func decodeInto[T any](into map[string]*T, r Record) error {
	v := new(T)
	if err := json.Unmarshal(r.Body, v); err != nil {
		return err
	}
	into[r.ID] = v
	return nil
}

// AddMissingFrom adds the games of another store that this one does not
// have, each with its files and jobs, exactly as they are there: same IDs,
// authors and visibility. A game this store has is never touched, so doing it
// again changes nothing. It returns the IDs of the games it added.
func (s *MemoryStore) AddMissingFrom(other *MemoryStore) []string {
	other.mu.RLock()
	defer other.mu.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	var added []string
	for id, g := range other.games {
		if _, have := s.games[id]; have || g == nil {
			continue
		}
		s.games[id] = clone(g)
		s.changedLocked(KindGame, id)
		for name, a := range other.artifacts[id] {
			if s.artifacts[id] == nil {
				s.artifacts[id] = make(map[string]Artifact)
			}
			s.artifacts[id][name] = a
			s.artifactChangedLocked(id, name)
		}
		added = append(added, id)
	}
	for id, j := range other.jobs {
		if _, have := s.jobs[id]; !have && j != nil && contains(added, j.GameID) {
			s.jobs[id] = clone(j)
			s.changedLocked(KindJob, id)
		}
	}
	for gameID, jobID := range other.jobsByGame {
		if _, have := s.jobsByGame[gameID]; !have && contains(added, gameID) {
			s.jobsByGame[gameID] = jobID
			s.changedLocked(KindJobIndex, gameID)
		}
	}
	for id, gr := range other.groups {
		if _, have := s.groups[id]; !have && gr != nil {
			s.groups[id] = clone(gr)
			s.changedLocked(KindGroup, id)
		}
	}
	for id, in := range other.ingests {
		if _, have := s.ingests[id]; !have && in != nil {
			s.ingests[id] = clone(in)
			s.changedLocked(KindIngest, id)
			// An ingest's pictures are kept under its own name.
			for ns, files := range other.artifacts {
				if ns != "ingest:"+id || s.artifacts[ns] != nil {
					continue
				}
				s.artifacts[ns] = make(map[string]Artifact, len(files))
				for name, a := range files {
					s.artifacts[ns][name] = a
					s.artifactChangedLocked(ns, name)
				}
			}
		}
	}
	sort.Strings(added)
	s.persistLocked()
	return added
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// changedLocked hands one record to the sink; callers hold s.mu.
func (s *MemoryStore) changedLocked(kind, id string) {
	if s.sink == nil {
		return
	}
	var v any
	switch kind {
	case KindIngest:
		v = s.ingests[id]
	case KindGame:
		v = s.games[id]
	case KindJob:
		v = s.jobs[id]
	case KindGroup:
		v = s.groups[id]
	case KindJobIndex:
		s.sink.Put(Record{Kind: kind, ID: id, Body: []byte(s.jobsByGame[id])})
		return
	}
	body, err := json.Marshal(v)
	if err != nil {
		s.persistenceErr = err.Error()
		return
	}
	s.sink.Put(Record{Kind: kind, ID: id, Body: body})
}

func (s *MemoryStore) artifactChangedLocked(gameID, name string) {
	if s.sink == nil {
		return
	}
	a := s.artifacts[gameID][name]
	s.sink.Put(Record{Kind: KindArtifact, ID: gameID, Name: name, ContentType: a.ContentType, Body: a.Data})
}

func (a Artifact) same(b Artifact) bool {
	return a.ContentType == b.ContentType && bytes.Equal(a.Data, b.Data)
}
