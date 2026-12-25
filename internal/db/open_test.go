package db

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tingly-dev/puresqlite/autodriver"
)

// The connection settings every tingly SQLite file is opened with
// (.design/sqlite-open.md). projects/internal/db pins the same values for
// Projects' database.
var wantPragmas = map[string]string{
	"journal_mode": "wal",
	"foreign_keys": "1",
	"busy_timeout": "5000",
	"synchronous":  "1", // NORMAL
}

func TestOpenSQLiteAppliesStandardPragmas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db", "tingly.db")
	g, err := OpenSQLite(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := g.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	assertPragmas(t, sqlDB, wantPragmas)
	assertWriterFirst(t, sqlDB, path)
}

func TestOpenSQLiteBusyTimeoutOverride(t *testing.T) {
	g, err := OpenSQLite(filepath.Join(t.TempDir(), "t.db"), 1234)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := g.DB()
	defer sqlDB.Close()
	assertPragmas(t, sqlDB, map[string]string{"busy_timeout": "1234"})
}

// ExternalSQLiteDSN keeps the lock behaviour but leaves foreign keys to the
// owning program.
func TestExternalSQLiteDSN(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.sqlite")
	conn, err := sql.Open(autodriver.Name, ExternalSQLiteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	assertPragmas(t, conn, map[string]string{
		"journal_mode": "wal",
		"foreign_keys": "0",
		"busy_timeout": "5000",
		"synchronous":  "1",
	})
	assertWriterFirst(t, conn, path)
}

// The probe in assertWriterFirst must tell the two modes apart, or the tests
// above would pass for a DSN without _txlock=immediate.
func TestWriterFirstProbeDetectsDeferredTransactions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deferred.db")
	conn, err := sql.Open(autodriver.Name, path+"?_journal_mode=WAL")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if holdsWriteLockAtBegin(t, conn, path) {
		t.Fatal("a deferred transaction should not hold the write lock before its first write")
	}
}

func assertPragmas(t *testing.T, conn *sql.DB, want map[string]string) {
	t.Helper()
	for name, value := range want {
		var got string
		if err := conn.QueryRow("PRAGMA " + name).Scan(&got); err != nil {
			t.Fatalf("PRAGMA %s: %v", name, err)
		}
		if got != value {
			t.Errorf("PRAGMA %s = %q, want %q", name, got, value)
		}
	}
}

// assertWriterFirst checks that conn's transactions begin as writers
// (_txlock=immediate), the property memory and the ADR explain: a deferred
// read-then-write transaction fails with "database is locked" when another
// writer commits first, whatever the busy timeout.
func assertWriterFirst(t *testing.T, conn *sql.DB, path string) {
	t.Helper()
	if !holdsWriteLockAtBegin(t, conn, path) {
		t.Fatal("transactions do not begin as writers; the DSN is missing _txlock=immediate")
	}
}

// holdsWriteLockAtBegin begins a transaction on conn that only reads, then
// tries to write from a second connection that does not wait. The write is
// refused only if the first transaction took the write lock at BEGIN.
func holdsWriteLockAtBegin(t *testing.T, conn *sql.DB, path string) bool {
	t.Helper()
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var one int
	if err := tx.QueryRow("SELECT 1").Scan(&one); err != nil {
		t.Fatal(err)
	}
	other, err := sql.Open(autodriver.Name, path+"?_busy_timeout=0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	_, err = other.Exec("CREATE TABLE IF NOT EXISTS writer_probe (x INTEGER)")
	if err == nil {
		return false
	}
	if !strings.Contains(err.Error(), "locked") && !strings.Contains(err.Error(), "busy") {
		t.Fatalf("probe write: %v", err)
	}
	return true
}
