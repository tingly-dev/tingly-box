package db

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// Startup schema gate (.design/db-schema-gate.md).
//
// StoreManager used to run every store's schema migration -- about fifteen
// AutoMigrate calls plus hand-written DDL, ~120 statements -- on every start,
// even when nothing had changed. It now records what it migrated to in
// schema_meta and skips the schema steps when both of these still hold:
//
//   - the fingerprint matches: a hash of every GORM model's columns and
//     indexes as this binary's dialect would create them, the hand-written
//     DDL below, and schemaMigrationVersion. Changing a model or a DDL
//     string changes the hash, so a migration can never be skipped silently.
//   - PRAGMA schema_version matches: SQLite bumps that cookie on every DDL,
//     whoever runs it. An older binary that re-adds an index this one drops,
//     or a hand edit, makes the next start migrate again.
//
// Data backfills (default team, sharing-key team IDs, default bot
// capabilities, WeChat re-keying) are not gated: an older binary can write
// rows in an old shape without touching the schema, and those steps are cheap
// and idempotent.

// schemaMigrationVersion covers schema steps the fingerprint cannot see, such
// as ensureAPITokenSchema's column rename or ensureUsageDailySchema's
// condition. Bump it whenever such a step changes or a new one is added.
const schemaMigrationVersion = 1

// schemaModels lists every model a store passes to AutoMigrate or
// Migrator().AddColumn. TestSchemaModelsCoverMigratedTables fails when a
// table created at startup is missing here.
var schemaModels = []any{
	&ServiceStatsRecord{},
	&UsageRecord{}, &UsageHourlyRecord{}, &UsageHourlyScenarioRecord{},
	&UsageDailyRecord{}, &UsageDailyScenarioRecord{},
	&ProviderRecord{},
	&RuleRecord{},
	&ImBotSettingsRecord{},
	&remoteDirectChatRecord{}, &remoteGroupRecord{},
	&ProviderModelRecord{},
	&TeamRecord{},
	&APITokenRecord{},
	&LimitPolicyRecord{},
	&ProviderUsageRecord{}, &ProviderUsageHistoryRecord{},
	&RemoteChatRecord{},
}

const schemaMetaDDL = `CREATE TABLE IF NOT EXISTS schema_meta (id INTEGER PRIMARY KEY CHECK (id = 1), fingerprint TEXT NOT NULL, schema_version INTEGER NOT NULL)`

// schemaFingerprint hashes everything the gated schema steps depend on. It
// writes raw values separated by NUL into one buffer and hashes that once:
// fmt with %q made it cost more than a millisecond per start.
func schemaFingerprint(db *gorm.DB, models []any) (string, error) {
	var b strings.Builder
	b.Grow(16 << 10)
	put := func(parts ...string) {
		for _, p := range parts {
			b.WriteString(p)
			b.WriteByte(0)
		}
		b.WriteByte('\n')
	}
	put("manual", strconv.Itoa(schemaMigrationVersion), "dialect", db.Dialector.Name())
	m := db.Migrator()
	for _, model := range models {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return "", fmt.Errorf("parse %T: %w", model, err)
		}
		s := stmt.Schema
		put("table", s.Table)
		for _, f := range s.Fields {
			if f.DBName == "" {
				continue
			}
			expr := m.FullDataTypeOf(f)
			put("col", f.DBName, expr.SQL, strconv.FormatBool(f.PrimaryKey), strconv.FormatBool(f.AutoIncrement))
			if len(expr.Vars) > 0 {
				put(fmt.Sprint(expr.Vars...))
			}
			keys := make([]string, 0, len(f.TagSettings))
			for k := range f.TagSettings {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				put("tag", k, f.TagSettings[k])
			}
		}
		for _, idx := range s.ParseIndexes() {
			put("idx", idx.Name, idx.Class, idx.Type, idx.Where, idx.Option)
			for _, o := range idx.Fields {
				name := ""
				if o.Field != nil {
					name = o.DBName
				}
				put("on", name, o.Expression, o.Sort, o.Collate, strconv.Itoa(o.Length))
			}
		}
		// AutoMigrate also creates foreign-key constraints and many2many join
		// tables from relationships, which have no column of their own above.
		relNames := make([]string, 0, len(s.Relationships.Relations))
		for name := range s.Relationships.Relations {
			relNames = append(relNames, name)
		}
		sort.Strings(relNames)
		for _, name := range relNames {
			rel := s.Relationships.Relations[name]
			put("rel", name, string(rel.Type))
			if c := rel.ParseConstraint(); c != nil {
				put("fk", c.Name, c.OnDelete, c.OnUpdate, c.Schema.Table, c.ReferenceSchema.Table)
				for i, f := range c.ForeignKeys {
					put("fkcol", f.DBName, c.References[i].DBName)
				}
			}
			if rel.JoinTable != nil {
				put("join", rel.JoinTable.Table)
				for _, f := range rel.JoinTable.Fields {
					put("joincol", f.DBName, m.FullDataTypeOf(f).SQL)
				}
			}
		}
	}
	for _, group := range [][]string{botAccessDDL, quotaIndexDDL, droppedUsageIndexes, {usageTimeSQL, usageTimeVersion, schemaMetaDDL}} {
		for _, ddl := range group {
			put("ddl", ddl)
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:]), nil
}

// schemaIsCurrent reports whether db was last migrated to fingerprint and no
// DDL has run since. Any doubt (no row, unreadable row) answers false, which
// only costs a full migration.
func schemaIsCurrent(db *gorm.DB, fingerprint string) bool {
	var row struct {
		Fingerprint   string
		SchemaVersion int64
	}
	if err := db.Raw("SELECT fingerprint, schema_version FROM schema_meta WHERE id = 1").Scan(&row).Error; err != nil {
		return false
	}
	if row.Fingerprint == "" || row.Fingerprint != fingerprint {
		return false
	}
	v, err := pragmaSchemaVersion(db)
	return err == nil && v == row.SchemaVersion
}

// recordSchema stores fingerprint with the current schema cookie. It runs
// after every gated step succeeded; the row write is DML, so it doesn't bump
// the cookie it records. If another connection runs DDL in between, the
// cookie no longer matches and the next start migrates again.
func recordSchema(db *gorm.DB, fingerprint string) error {
	if err := db.Exec(schemaMetaDDL).Error; err != nil {
		return err
	}
	v, err := pragmaSchemaVersion(db)
	if err != nil {
		return err
	}
	return db.Exec(`INSERT INTO schema_meta (id, fingerprint, schema_version) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET fingerprint = excluded.fingerprint, schema_version = excluded.schema_version`,
		fingerprint, v).Error
}

func pragmaSchemaVersion(db *gorm.DB) (int64, error) {
	var v int64
	if err := db.Raw("PRAGMA schema_version").Scan(&v).Error; err != nil {
		return 0, err
	}
	return v, nil
}

// autoMigrate runs AutoMigrate unless StoreManager found the schema current.
func (c storeConn) autoMigrate(models ...any) error {
	if c.schemaCurrent {
		return nil
	}
	return c.db.AutoMigrate(models...)
}
