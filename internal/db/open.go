package db

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/tingly-dev/puresqlite/gorm/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/tingly-dev/tingly-box/internal/constant"
)

// defaultBusyTimeoutMs is the SQLite busy_timeout applied to every connection
// this package opens. StoreManager makes it configurable; the standalone
// NewXStore constructors use the default.
const defaultBusyTimeoutMs = 5000

// OpenSQLite opens a GORM handle on dbPath with the canonical options for
// tingly's SQLite databases — WAL journaling (synchronous=NORMAL by default
// under both drivers), foreign keys on, and a busy timeout so concurrent
// connections back off instead of failing with SQLITE_BUSY — creating the
// parent directory first. A busyTimeoutMs of 0 takes the default.
//
// Transactions begin as writers (_txlock=immediate). A deferred transaction
// that reads and then writes cannot be upgraded once another connection has
// committed a write in between, and SQLite fails it at once with "database is
// locked" without consulting the busy timeout. tingly.db is written by every
// proxied request (usage) while IM chats run read-then-write transactions
// (RemoteChatStore.mutate, BotAccessStore), so that race was routine; beginning
// as a writer makes them queue instead (busy_test.go). Projects' database does
// the same.
//
// The option set is spelled out once, in SQLiteDSN. Everything on tingly.db
// should go through StoreManager, which opens it here; OpenSQLite is exported
// for tingly's own files that StoreManager does not hold.
func OpenSQLite(dbPath string, busyTimeoutMs int) (*gorm.DB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
		return nil, fmt.Errorf("failed to create db directory: %w", err)
	}
	db, err := gorm.Open(sqlite.Open(SQLiteDSN(dbPath, busyTimeoutMs)), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to open database %s: %w", dbPath, err)
	}
	return db, nil
}

// SQLiteDSN returns the DSN for one of tingly's own SQLite files: WAL,
// foreign keys on, a busy timeout of busyTimeoutMs (0 takes the default) and
// transactions that begin as writers. It uses the mattn/go-sqlite3 parameter
// syntax, which puresqlite also accepts (autodriver picks one or the other by
// cgo; open_test.go passes under both).
//
// OpenSQLite uses it, and so must anything that opens tingly's files through
// database/sql, so the option set cannot drift. Projects' database lives in a
// separate module that cannot import this one; projects/internal/db.Open
// spells out the same set and a test there pins it (.design/sqlite-open.md).
func SQLiteDSN(dbPath string, busyTimeoutMs int) string {
	if busyTimeoutMs <= 0 {
		busyTimeoutMs = defaultBusyTimeoutMs
	}
	return fmt.Sprintf("%s?_busy_timeout=%d&_journal_mode=WAL&_foreign_keys=1&_txlock=immediate", dbPath, busyTimeoutMs)
}

// ExternalSQLiteDSN returns the DSN for a SQLite file another program owns and
// may be writing at the same time (Codex's state database). It keeps
// SQLiteDSN's busy timeout, WAL and writer-first transactions, so a
// read-then-write transaction waits for the owner (up to the 5 s busy
// timeout, the same as before this DSN was shared) instead of failing at once
// with "database is locked". Foreign-key enforcement stays at SQLite's default
// (off): the schema and its integrity rules belong to the owner, and turning
// enforcement on for its file would be a behaviour change we have no say in.
func ExternalSQLiteDSN(dbPath string) string {
	return fmt.Sprintf("%s?_busy_timeout=%d&_journal_mode=WAL&_txlock=immediate", dbPath, defaultBusyTimeoutMs)
}

// openTinglyDB opens the shared tingly.db under baseDir for the standalone
// NewXStore constructors. StoreManager opens the same file itself so it can
// thread its configurable busy timeout through.
//
// Creating baseDir is left to OpenSQLite, which creates baseDir/db and so
// baseDir along with it.
func openTinglyDB(baseDir string) (*gorm.DB, error) {
	return OpenSQLite(constant.GetDBFile(baseDir), defaultBusyTimeoutMs)
}

// storeConn is the connection half every store embeds: the *gorm.DB it runs
// on, plus whether the store opened that connection itself (standalone
// NewXStore constructors) or borrowed StoreManager's shared handle. Close is
// a no-op for borrowed connections, so calling Close on a store can never
// tear down the shared database out from under the other stores — a real
// hazard in the previous per-store Close implementations.
type storeConn struct {
	db     *gorm.DB
	ownsDB bool
	// schemaCurrent is set by StoreManager when schema_meta shows the schema
	// is already current (schema_gate.go); stores then skip their schema
	// steps but still run their data backfills.
	schemaCurrent bool
}

// borrowedConn wraps a shared *gorm.DB the store must not close.
func borrowedConn(db *gorm.DB) storeConn {
	return storeConn{db: db}
}

// ownedConn wraps a *gorm.DB the store opened and is responsible for closing.
func ownedConn(db *gorm.DB) storeConn {
	return storeConn{db: db, ownsDB: true}
}

// Close closes the underlying connection if this store owns it; otherwise it
// is a no-op (the owner — usually StoreManager — closes it).
func (c *storeConn) Close() error {
	if !c.ownsDB || c.db == nil {
		return nil
	}
	sqlDB, err := c.db.DB()
	if err != nil {
		return err
	}
	// Leave c.db in place: GORM calls on a closed connection fail with a
	// clean "database is closed" error rather than a nil-pointer panic.
	return sqlDB.Close()
}
