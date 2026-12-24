// Package sqlite opens GORM SQLite databases with the driver selected by cgo.
package sqlite

import (
	"github.com/tingly-dev/puresqlite/autodriver"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// Open has the same signature as gorm.io/driver/sqlite.Open.
func Open(dsn string) gorm.Dialector {
	// GORM defaults to sqlite3, which is a stub when cgo is disabled.
	return sqlite.New(sqlite.Config{DriverName: autodriver.Name, DSN: dsn})
}
