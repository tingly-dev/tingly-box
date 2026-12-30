package codeximport

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tingly-dev/puresqlite/autodriver"
)

// Regression: the Codex state database used to be opened without
// _txlock=immediate, unlike every other SQLite file tingly opens. Its
// transactions must begin as writers so that one waits for Codex (busy
// timeout) instead of failing with "database is locked" after Codex commits
// in between (.design/sqlite-open.md).
func TestOpenCodexSQLiteBeginsTransactionsAsWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state_5.sqlite")
	if err := createThreadsDB(path, []string{"openai"}); err != nil {
		t.Fatal(err)
	}
	conn, err := openCodexSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	for name, want := range map[string]string{
		"journal_mode": "wal",
		"busy_timeout": "5000",
		// Codex's schema, Codex's rules: enforcement stays at SQLite's default.
		"foreign_keys": "0",
	} {
		var got string
		if err := conn.QueryRow("PRAGMA " + name).Scan(&got); err != nil {
			t.Fatalf("PRAGMA %s: %v", name, err)
		}
		if got != want {
			t.Errorf("PRAGMA %s = %q, want %q", name, got, want)
		}
	}

	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM threads`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	// A second connection that does not wait stands in for Codex: it may not
	// write while our transaction, which has only read so far, is open.
	codex, err := sql.Open(autodriver.Name, path+"?_busy_timeout=0")
	if err != nil {
		t.Fatal(err)
	}
	defer codex.Close()
	_, err = codex.Exec(`UPDATE threads SET model_provider = 'x'`)
	if err == nil {
		t.Fatal("Codex wrote inside our read-only-so-far transaction; it did not begin as a writer (_txlock=immediate missing)")
	}
	if !strings.Contains(err.Error(), "locked") && !strings.Contains(err.Error(), "busy") {
		t.Fatalf("unexpected error: %v", err)
	}
}
