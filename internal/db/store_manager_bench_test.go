package db

import (
	"testing"

	"github.com/tingly-dev/tingly-box/internal/constant"
)

// BenchmarkReopenStoreManager measures a restart: NewStoreManager over a
// database an earlier NewStoreManager already migrated. Compare with
// BenchmarkOpenSQLiteOnly (the connection alone) to see what startup
// migrations and cache loads cost.
func BenchmarkReopenStoreManager(b *testing.B) {
	dir := b.TempDir()
	sm, err := NewStoreManager(dir)
	if err != nil {
		b.Fatal(err)
	}
	_ = sm.Close()

	for b.Loop() {
		sm, err := NewStoreManager(dir)
		if err != nil {
			b.Fatal(err)
		}
		_ = sm.Close()
	}
}

// BenchmarkOpenSQLiteOnly is the floor for BenchmarkReopenStoreManager: open
// and ping the same migrated database without touching the stores.
func BenchmarkOpenSQLiteOnly(b *testing.B) {
	dir := b.TempDir()
	sm, err := NewStoreManager(dir)
	if err != nil {
		b.Fatal(err)
	}
	_ = sm.Close()

	for b.Loop() {
		db, err := OpenSQLite(constant.GetDBFile(dir), 0)
		if err != nil {
			b.Fatal(err)
		}
		sqlDB, _ := db.DB()
		if err := sqlDB.Ping(); err != nil {
			b.Fatal(err)
		}
		_ = sqlDB.Close()
	}
}
