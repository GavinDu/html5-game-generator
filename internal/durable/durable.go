// Package durable keeps the live server's data in PostgreSQL, so that it
// outlives the server's disk. A published Replit app gets a fresh disk, filled
// from the workspace, at every publish: anything the live server wrote to a
// file since the last publish is gone (docs/LIVE_DATA.md).
//
// The server still works from memory. This package loads that memory when the
// server starts and writes each change behind it: game records one by one,
// small documents whole, and logs line by line.
package durable

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"doodlequest/internal/store"

	"github.com/lib/pq"
)

// The tables have a schema of their own. Replit's publish makes the live
// database's public schema match the workspace's, and can drop tables there;
// it leaves other schemas alone.
const schemaSQL = `
CREATE SCHEMA IF NOT EXISTS live_data;
CREATE TABLE IF NOT EXISTS live_data.records (
  kind TEXT NOT NULL,
  id TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  content_type TEXT NOT NULL DEFAULT '',
  body BYTEA NOT NULL,
  writer TEXT NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (kind, id, name)
);
CREATE TABLE IF NOT EXISTS live_data.documents (
  name TEXT PRIMARY KEY,
  body BYTEA NOT NULL,
  start_number BIGINT NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE IF NOT EXISTS live_data.log_lines (
  seq BIGSERIAL PRIMARY KEY,
  log TEXT NOT NULL,
  line BYTEA NOT NULL,
  added_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS log_lines_by_log ON live_data.log_lines (log, seq);
CREATE TABLE IF NOT EXISTS live_data.server_starts (
  number BIGSERIAL PRIMARY KEY,
  writer TEXT NOT NULL,
  started_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE IF NOT EXISTS live_data.settings (
  name TEXT PRIMARY KEY,
  value TEXT NOT NULL
);`

// DB is the database that holds the live data.
type DB struct {
	db *sql.DB
	// writer names this process, and start counts server starts, so that a
	// server being replaced can be told from the one replacing it.
	writer  string
	start   int64
	started time.Time
}

// Open connects, waiting up to patience for a database that is waking up,
// and makes the tables when they are missing.
func Open(ctx context.Context, dsn string, patience time.Duration) (*DB, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("no database address")
	}
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	var last error
	for wait := 250 * time.Millisecond; ; wait = min(2*wait, 5*time.Second) {
		d, err := open(ctx, dsn)
		if errors.Is(err, pq.ErrSSLNotSupported) {
			if plain, ok := withoutTLS(dsn); ok {
				dsn = plain
				d, err = open(ctx, dsn)
			}
		}
		if err == nil {
			return d, nil
		}
		// The driver's errors name hosts and roles but never a password.
		last = err
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("live data database: %w", last)
		case <-time.After(wait):
		}
	}
}

// withoutTLS turns encryption off for a database inside the same private
// network, as Replit's workspace database is. An address that asks for a
// mode, or has a public host name, keeps it.
func withoutTLS(dsn string) (string, bool) {
	u, err := url.Parse(dsn)
	if err != nil || u.Host == "" || u.Query().Has("sslmode") || strings.Contains(u.Hostname(), ".") {
		return "", false
	}
	q := u.Query()
	q.Set("sslmode", "disable")
	u.RawQuery = q.Encode()
	return u.String(), true
}

func open(ctx context.Context, dsn string) (*DB, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, errors.New("the database address is not valid")
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(1)
	db.SetConnMaxIdleTime(time.Minute)
	raw := make([]byte, 8)
	_, _ = rand.Read(raw)
	d := &DB{db: db, writer: hex.EncodeToString(raw)}
	err = d.tx(ctx, func(tx *sql.Tx) error {
		// Two servers starting together must not both make the tables.
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7212019)`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `INSERT INTO live_data.server_starts (writer) VALUES ($1) RETURNING number, started_at`, d.writer).
			Scan(&d.start, &d.started)
	})
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return d, nil
}

func (d *DB) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (d *DB) Close() error { return d.db.Close() }

// Filled reports whether the live data was ever put here. Until then the
// server's files are the only copy.
func (d *DB) Filled(ctx context.Context) (bool, error) {
	var n int
	err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM live_data.settings WHERE name = 'filled'`).Scan(&n)
	return n > 0, err
}

// Records returns every kept record.
func (d *DB) Records(ctx context.Context) ([]store.Record, error) {
	return d.records(ctx, `SELECT kind, id, name, content_type, body FROM live_data.records`)
}

// FromOthers returns the records another server wrote since shortly before
// this one started: a server being replaced can still finish a game.
func (d *DB) FromOthers(ctx context.Context) ([]store.Record, error) {
	return d.records(ctx, `SELECT kind, id, name, content_type, body FROM live_data.records
		WHERE writer <> $1 AND updated_at >= $2 ORDER BY updated_at`, d.writer, d.started.Add(-time.Minute))
}

func (d *DB) records(ctx context.Context, query string, args ...any) ([]store.Record, error) {
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []store.Record
	for rows.Next() {
		var r store.Record
		if err := rows.Scan(&r.Kind, &r.ID, &r.Name, &r.ContentType, &r.Body); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Document returns a kept document, or nil when there is none.
func (d *DB) Document(ctx context.Context, name string) ([]byte, error) {
	var body []byte
	err := d.db.QueryRowContext(ctx, `SELECT body FROM live_data.documents WHERE name = $1`, name).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return body, err
}

// Lines returns the newest lines of a log, oldest first. A limit of 0 means
// all of them.
func (d *DB) Lines(ctx context.Context, log string, limit int) ([][]byte, error) {
	var max any
	if limit > 0 {
		max = limit
	}
	rows, err := d.db.QueryContext(ctx, `SELECT line FROM (
		SELECT seq, line FROM live_data.log_lines WHERE log = $1 ORDER BY seq DESC LIMIT $2) newest ORDER BY seq`, log, max)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var line []byte
		if err := rows.Scan(&line); err != nil {
			return nil, err
		}
		out = append(out, line)
	}
	return out, rows.Err()
}

// ForgetLines deletes a log's lines that were added before cutoff.
func (d *DB) ForgetLines(ctx context.Context, log string, cutoff time.Time) error {
	_, err := d.db.ExecContext(ctx, `DELETE FROM live_data.log_lines WHERE log = $1 AND added_at < $2`, log, cutoff)
	return err
}

// batch is what one write puts in the database, all of it or nothing.
type batch struct {
	records   map[recordKey]store.Record
	documents map[string][]byte
	lines     []logLine
	filled    bool
}

type recordKey struct{ kind, id, name string }

type logLine struct {
	log  string
	line []byte
}

func (b *batch) empty() bool {
	return len(b.records) == 0 && len(b.documents) == 0 && len(b.lines) == 0 && !b.filled
}

func (d *DB) write(ctx context.Context, b batch) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		for _, r := range b.records {
			body := r.Body
			if body == nil {
				body = []byte{}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO live_data.records (kind, id, name, content_type, body, writer)
				VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (kind, id, name) DO UPDATE SET content_type = EXCLUDED.content_type, body = EXCLUDED.body,
					writer = EXCLUDED.writer, updated_at = clock_timestamp()`,
				r.Kind, r.ID, r.Name, r.ContentType, body, d.writer); err != nil {
				return fmt.Errorf("save %s: %w", r.Kind, err)
			}
		}
		for name, body := range b.documents {
			// A document is written whole, so a server that is being replaced
			// must not put its older copy over the newer server's.
			if _, err := tx.ExecContext(ctx, `INSERT INTO live_data.documents (name, body, start_number) VALUES ($1, $2, $3)
				ON CONFLICT (name) DO UPDATE SET body = EXCLUDED.body, start_number = EXCLUDED.start_number, updated_at = clock_timestamp()
				WHERE live_data.documents.start_number <= EXCLUDED.start_number`, name, body, d.start); err != nil {
				return fmt.Errorf("save %s: %w", name, err)
			}
		}
		for _, l := range b.lines {
			if _, err := tx.ExecContext(ctx, `INSERT INTO live_data.log_lines (log, line) VALUES ($1, $2)`, l.log, l.line); err != nil {
				return fmt.Errorf("save %s: %w", l.log, err)
			}
		}
		if b.filled {
			if _, err := tx.ExecContext(ctx, `INSERT INTO live_data.settings (name, value) VALUES ('filled', 'yes') ON CONFLICT (name) DO NOTHING`); err != nil {
				return err
			}
		}
		return nil
	})
}
