package db

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/puresqlite/autodriver"
)

// Projects' database is opened with the same settings as Tingly Box's own
// SQLite files (internal/db.SQLiteDSN in the root module, pinned by
// internal/db/open_test.go there). See .design/sqlite-open.md.
func TestOpenAppliesStandardPragmas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.db")
	s, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	sqlDB, err := s.db.DB()
	require.NoError(t, err)

	for name, want := range map[string]string{
		"journal_mode": "wal",
		"foreign_keys": "1",
		"busy_timeout": "5000",
		"synchronous":  "1", // NORMAL
	} {
		var got string
		require.NoError(t, sqlDB.QueryRow("PRAGMA "+name).Scan(&got), name)
		require.Equal(t, want, got, "PRAGMA %s", name)
	}

	// Transactions begin as writers (_txlock=immediate): while one that has
	// only read is open, a connection that does not wait cannot write.
	tx, err := sqlDB.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	var one int
	require.NoError(t, tx.QueryRow("SELECT 1").Scan(&one))
	other, err := sql.Open(autodriver.Name, path+"?_busy_timeout=0")
	require.NoError(t, err)
	defer other.Close()
	_, err = other.Exec("CREATE TABLE IF NOT EXISTS writer_probe (x INTEGER)")
	require.Error(t, err, "transactions do not begin as writers; the DSN is missing _txlock=immediate")
	require.True(t, strings.Contains(err.Error(), "locked") || strings.Contains(err.Error(), "busy"), err.Error())
}
