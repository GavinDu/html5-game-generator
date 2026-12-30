// Package durabletest gives a test an empty database of its own.
package durabletest

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"testing"

	_ "github.com/lib/pq"
)

// Database makes a database that is dropped when the test ends. It needs
// DQ_TEST_DATABASE_URL, a server where the test may make databases, and
// skips the test without it.
func Database(t *testing.T) string {
	t.Helper()
	base := os.Getenv("DQ_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("DQ_TEST_DATABASE_URL is not set")
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal("DQ_TEST_DATABASE_URL is not an address")
	}
	admin, err := sql.Open("postgres", base)
	if err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, 6)
	_, _ = rand.Read(raw)
	name := "live_test_" + hex.EncodeToString(raw)
	if _, err := admin.Exec(`CREATE DATABASE ` + name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`)
		_ = admin.Close()
	})
	u.Path = "/" + name
	return u.String()
}
