package sqlite

import (
	"testing"

	"github.com/tingly-dev/puresqlite/autodriver"
	"gorm.io/gorm"
)

func TestOpen(t *testing.T) {
	db, err := gorm.Open(Open(":memory:?_foreign_keys=on"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var enabled int
	if err := sqlDB.QueryRow("PRAGMA foreign_keys").Scan(&enabled); err != nil {
		t.Fatal(err)
	}
	if enabled != 1 {
		t.Fatalf("%s ignored _foreign_keys=on", autodriver.Name)
	}
}
