package db

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// reopen closes sm (if any) and opens dir again, returning the new manager.
func reopen(t *testing.T, sm *StoreManager, dir string) *StoreManager {
	t.Helper()
	if sm != nil {
		require.NoError(t, sm.Close())
	}
	sm, err := NewStoreManager(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sm.Close() })
	return sm
}

// withRawDB runs fn on a plain connection to dir's tingly.db, standing in for
// an older binary or a hand edit, and closes it before returning.
func withRawDB(t *testing.T, dir string, fn func(db *gorm.DB)) {
	t.Helper()
	db, err := openTinglyDB(dir)
	require.NoError(t, err)
	fn(db)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
}

func hasIndex(t *testing.T, db *gorm.DB, name string) bool {
	t.Helper()
	var n int64
	require.NoError(t, db.Raw("SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = ?", name).Scan(&n).Error)
	return n > 0
}

func TestSchemaGate_FreshThenCurrent(t *testing.T) {
	dir := t.TempDir()
	sm := reopen(t, nil, dir)
	require.False(t, sm.schemaWasCurrent, "a fresh database must migrate")

	var row struct {
		Fingerprint   string
		SchemaVersion int64
	}
	require.NoError(t, sm.db.Raw("SELECT fingerprint, schema_version FROM schema_meta WHERE id = 1").Scan(&row).Error)
	want, err := schemaFingerprint(sm.db, schemaModels)
	require.NoError(t, err)
	require.Equal(t, want, row.Fingerprint)

	sm = reopen(t, sm, dir)
	require.True(t, sm.schemaWasCurrent, "an unchanged database must skip the schema steps")
	// The stores still work over the skipped schema.
	require.NotEmpty(t, sm.Team().List(), "default team")
}

// TestSchemaGate_ModelChangeReruns proves the fingerprint, not just the
// schema cookie, guards the skip: with the cookie forced to match, an
// unchanged model set trusts the record, and a changed one migrates again.
func TestSchemaGate_ModelChangeReruns(t *testing.T) {
	dir := t.TempDir()
	sm := reopen(t, nil, dir)
	require.NoError(t, sm.Close())

	// Drop an AutoMigrate'd index, then make the record claim this schema
	// is current, so only the fingerprint can tell the gate to run.
	withRawDB(t, dir, func(db *gorm.DB) {
		require.NoError(t, db.Exec("DROP INDEX idx_api_token_team_id").Error)
		v, err := pragmaSchemaVersion(db)
		require.NoError(t, err)
		require.NoError(t, db.Exec("UPDATE schema_meta SET schema_version = ?", v).Error)
	})

	sm = reopen(t, nil, dir)
	require.True(t, sm.schemaWasCurrent)
	require.False(t, hasIndex(t, sm.db, "idx_api_token_team_id"), "same models: the record is trusted")

	type changedTeam struct {
		TeamRecord
		Extra string `gorm:"column:extra"`
	}
	orig := schemaModels
	schemaModels = append(slices.Clone(orig), &changedTeam{})
	t.Cleanup(func() { schemaModels = orig })

	sm = reopen(t, sm, dir)
	require.False(t, sm.schemaWasCurrent, "a changed model set must migrate again")
	require.True(t, hasIndex(t, sm.db, "idx_api_token_team_id"), "the rerun restores the index")

	sm = reopen(t, sm, dir)
	require.True(t, sm.schemaWasCurrent, "the new fingerprint is recorded")
}

func TestSchemaFingerprint_SensitiveToModelShape(t *testing.T) {
	db, err := openTinglyDB(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() })

	type v1 struct {
		ID   uint   `gorm:"primaryKey"`
		Name string `gorm:"size:32"`
	}
	type v2size struct {
		ID   uint   `gorm:"primaryKey"`
		Name string `gorm:"size:64"`
	}
	type v3index struct {
		ID   uint   `gorm:"primaryKey"`
		Name string `gorm:"size:32;index"`
	}
	type v4col struct {
		ID   uint   `gorm:"primaryKey"`
		Name string `gorm:"size:32"`
		More int
	}
	fp := func(m any) string {
		s, err := schemaFingerprint(db, []any{m})
		require.NoError(t, err)
		return s
	}
	base := fp(&v1{})
	require.Equal(t, base, fp(&v1{}), "deterministic")
	for name, m := range map[string]any{"size": &v2size{}, "index": &v3index{}, "column": &v4col{}} {
		require.NotEqual(t, base, fp(m), name)
	}

	// A foreign-key constraint has no column of its own, so it must still
	// reach the hash through the relationship.
	plain := fp(&fkParent{})
	require.NotEqual(t, plain, fp(&fkParentCascade{}), "constraint OnDelete")
}

type fkChild struct {
	ID       uint `gorm:"primaryKey"`
	ParentID uint
}

func (fkChild) TableName() string { return "fk_children" }

type fkParent struct {
	ID   uint      `gorm:"primaryKey"`
	Kids []fkChild `gorm:"foreignKey:ParentID"`
}

func (fkParent) TableName() string { return "fk_parents" }

type fkParentCascade struct {
	ID   uint      `gorm:"primaryKey"`
	Kids []fkChild `gorm:"foreignKey:ParentID;constraint:OnDelete:CASCADE"`
}

func (fkParentCascade) TableName() string { return "fk_parents" }

// TestSchemaGate_OlderBinaryDDLReruns: an older binary that recreates an
// index this version drops runs DDL, which bumps the schema cookie.
func TestSchemaGate_OlderBinaryDDLReruns(t *testing.T) {
	dir := t.TempDir()
	sm := reopen(t, nil, dir)
	require.NoError(t, sm.Close())

	withRawDB(t, dir, func(db *gorm.DB) {
		require.NoError(t, db.Exec("CREATE INDEX idx_scenario ON usage_records(scenario)").Error)
		require.NoError(t, db.Exec("CREATE TABLE model_capabilities (id INTEGER PRIMARY KEY)").Error)
	})

	sm = reopen(t, nil, dir)
	require.False(t, sm.schemaWasCurrent)
	require.False(t, hasIndex(t, sm.db, "idx_scenario"))
	require.False(t, sm.db.Migrator().HasTable("model_capabilities"))
}

// legacyAPIToken is api_tokens half way through the user_uuid -> user_id
// rename (both columns), before teams. A table with only user_uuid fails
// before and after the gate alike: AutoMigrate adds the NOT NULL user_id
// before ensureAPITokenSchema gets to rename.
type legacyAPIToken struct {
	ID       uint   `gorm:"primaryKey;autoIncrement"`
	TokenID  string `gorm:"uniqueIndex;not null;size:64"`
	UserUUID string `gorm:"column:user_uuid;index:idx_api_token_user_uuid"`
	UserID   string `gorm:"column:user_id;not null;default:''"`
}

func (legacyAPIToken) TableName() string { return "api_tokens" }

// legacyUsageDaily is usage_daily before the user_id dimension.
type legacyUsageDaily struct {
	ID    uint `gorm:"primaryKey"`
	Day   string
	Total int64
}

func (legacyUsageDaily) TableName() string { return "usage_daily" }

// TestSchemaGate_UpgradesOldDatabase starts from a database written before
// the gate existed, with several old shapes at once.
func TestSchemaGate_UpgradesOldDatabase(t *testing.T) {
	dir := t.TempDir()
	seedLegacyRows(t, dir, []legacyAPIToken{{TokenID: "tok-1", UserUUID: "u-1"}})
	seedLegacyRows(t, dir, []legacyUsageDaily{{Day: "2026-01-01", Total: 3}})
	withRawDB(t, dir, func(db *gorm.DB) {
		require.NoError(t, db.Exec("CREATE TABLE model_capabilities (id INTEGER PRIMARY KEY)").Error)
		require.NoError(t, db.Exec(`CREATE TABLE usage_records (id INTEGER PRIMARY KEY, scenario TEXT, timestamp DATETIME)`).Error)
		require.NoError(t, db.Exec("CREATE INDEX idx_scenario ON usage_records(scenario)").Error)
	})

	sm := reopen(t, nil, dir)
	require.False(t, sm.schemaWasCurrent)
	m := sm.db.Migrator()
	require.True(t, m.HasColumn(&APITokenRecord{}, "user_id"))
	require.False(t, m.HasColumn(&APITokenRecord{}, "user_uuid"))
	var tok APITokenRecord
	require.NoError(t, sm.db.Where("token_id = ?", "tok-1").First(&tok).Error)
	require.Equal(t, "u-1", tok.UserID, "rename keeps the value")
	require.Equal(t, DefaultTeamID, tok.TeamID, "backfill binds the legacy key to the default team")
	require.True(t, m.HasColumn(&UsageDailyRecord{}, "user_id"), "old usage_daily is rebuilt")
	require.False(t, m.HasTable("model_capabilities"))
	require.False(t, hasIndex(t, sm.db, "idx_scenario"))
	require.True(t, hasIndex(t, sm.db, "idx_timestamp_utc"))

	sm = reopen(t, sm, dir)
	require.True(t, sm.schemaWasCurrent)
}

// TestSchemaGate_PartiallyMigrated covers the two ways a migration can stop
// half way: before any record exists (some stores' tables only) and with a
// stale record from an earlier version.
func TestSchemaGate_PartiallyMigrated(t *testing.T) {
	t.Run("no record, some tables", func(t *testing.T) {
		dir := t.TempDir()
		ps, err := NewProviderStore(dir)
		require.NoError(t, err)
		require.NoError(t, ps.Close())
		ts, err := NewTeamStore(dir)
		require.NoError(t, err)
		require.NoError(t, ts.Close())

		sm := reopen(t, nil, dir)
		require.False(t, sm.schemaWasCurrent)
		require.True(t, sm.db.Migrator().HasTable(&APITokenRecord{}))
		require.True(t, sm.db.Migrator().HasTable("remote_routes"))
		sm = reopen(t, sm, dir)
		require.True(t, sm.schemaWasCurrent)
	})

	t.Run("stale record", func(t *testing.T) {
		dir := t.TempDir()
		sm := reopen(t, nil, dir)
		require.NoError(t, sm.Close())
		withRawDB(t, dir, func(db *gorm.DB) {
			// An earlier version's record, and its schema missing a table.
			require.NoError(t, db.Exec("UPDATE schema_meta SET fingerprint = 'older'").Error)
			require.NoError(t, db.Exec("DROP TABLE limit_policies").Error)
			v, err := pragmaSchemaVersion(db)
			require.NoError(t, err)
			require.NoError(t, db.Exec("UPDATE schema_meta SET schema_version = ?", v).Error)
		})
		sm = reopen(t, nil, dir)
		require.False(t, sm.schemaWasCurrent)
		require.True(t, sm.db.Migrator().HasTable(&LimitPolicyRecord{}))
	})
}

// TestSchemaGate_DataBackfillsStillRun: rows an older binary writes without
// touching the schema are fixed on the next start even though the schema
// steps are skipped.
func TestSchemaGate_DataBackfillsStillRun(t *testing.T) {
	dir := t.TempDir()
	sm := reopen(t, nil, dir)
	require.NoError(t, sm.Close())

	withRawDB(t, dir, func(db *gorm.DB) {
		require.NoError(t, db.Exec(`INSERT INTO api_tokens (token_id, user_id, team_id, created_at) VALUES ('tok-old', 'u', '', CURRENT_TIMESTAMP)`).Error)
		require.NoError(t, db.Exec(`INSERT INTO remote_chats (chat_id, platform, owner_id) VALUES ('wx-user', 'weixin', 'bot-id')`).Error)
	})

	sm = reopen(t, nil, dir)
	require.True(t, sm.schemaWasCurrent)
	var teamID, owner string
	require.NoError(t, sm.db.Raw("SELECT team_id FROM api_tokens WHERE token_id = 'tok-old'").Scan(&teamID).Error)
	require.Equal(t, DefaultTeamID, teamID)
	require.NoError(t, sm.db.Raw("SELECT owner_id FROM remote_chats WHERE chat_id = 'wx-user'").Scan(&owner).Error)
	require.Equal(t, "wx-user", owner)
}

// TestSchemaModelsCoverMigratedTables guards schemaModels: every table a
// fresh start creates must come from a fingerprinted model or from
// fingerprinted DDL, or a change to it could be skipped.
func TestSchemaModelsCoverMigratedTables(t *testing.T) {
	sm := reopen(t, nil, t.TempDir())

	covered := map[string]bool{"schema_meta": true, "usage_migrations": true}
	for _, m := range schemaModels {
		stmt := &gorm.Statement{DB: sm.db}
		require.NoError(t, stmt.Parse(m))
		covered[stmt.Schema.Table] = true
	}
	for _, ddl := range botAccessDDL {
		name := strings.Fields(strings.TrimPrefix(ddl, "CREATE TABLE IF NOT EXISTS "))[0]
		covered[name] = true
	}

	var tables []string
	require.NoError(t, sm.db.Raw("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'").Scan(&tables).Error)
	for _, name := range tables {
		require.Truef(t, covered[name], "table %q is created at startup but not covered by schemaModels or fingerprinted DDL", name)
	}
}
