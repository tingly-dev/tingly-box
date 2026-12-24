// Package sqlite opens GORM SQLite databases with the driver selected by cgo.
package sqlite

import (
	"github.com/tingly-dev/puresqlite/autodriver"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// Open overrides GORM's default sqlite3 driver, which is a stub without cgo.
func Open(dsn string) gorm.Dialector {
	return sqlite.New(sqlite.Config{DriverName: autodriver.Name, DSN: dsn})
}
