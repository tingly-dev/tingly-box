# Startup schema gate (skip migrations when current)

Status: implemented (2026-12-26).

## Context

`db.NewStoreManager` runs on every server start and on every CLI command that
loads config. It ran every store's schema migration each time: ~15
`AutoMigrate` calls, nine hand-written `CREATE TABLE IF NOT EXISTS`, five
quota `CREATE INDEX IF NOT EXISTS`, and the `HasTable`/`HasColumn`/`HasIndex`
probes (api_tokens rename, bot access alias, usage index drops, usage_daily
rebuild, usage time). On an already-migrated database that was ~117
statements and three quarters of the open time. `BenchmarkReopenStoreManager`
(`internal/db/store_manager_bench_test.go`) runs on one machine, interleaved
under the same load:

| | before | after |
|---|---|---|
| reopen, cgo (mattn) | ~25.6 ms | ~6.6 ms |
| reopen, `CGO_ENABLED=0` (puresqlite) | ~26.6 ms | ~7.3 ms |
| bare `OpenSQLite` + ping (floor) | ~1.1 ms | ~1.1 ms |

An isolated `tingly-box provider list` took ~85 ms end to end.

## Decision

1. **Skip the schema steps when a stored record proves them current.**
   `schema_meta` (one row) holds a fingerprint and the `PRAGMA schema_version`
   read just after migrating. `initStores` skips the schema steps only when
   both match (`internal/db/schema_gate.go`). The row is written only after
   every store initialised, so a failed or partial run migrates again.
2. **The fingerprint is computed at runtime from the code.** It is a SHA-256
   of each model in `schemaModels` as GORM parses it: table, every column's
   `FullDataTypeOf` (the same type, NOT NULL, DEFAULT and UNIQUE SQL
   AutoMigrate uses), primary key and auto-increment, sorted tag settings,
   every index, and each relationship's foreign-key constraint (columns,
   OnDelete/OnUpdate) and many2many join table. It also covers the hand-written DDL strings
   (`botAccessDDL`, `quotaIndexDDL`, `droppedUsageIndexes`, the usage time
   expression and version), the dialect name, and `schemaMigrationVersion`.
   Changing a model or a DDL string changes the hash with no extra step.
   `schemaMigrationVersion` is the manual part: bump it when a schema step
   the hash can't see changes (the api_tokens rename, the usage_daily rebuild
   condition) or a new one is added.
3. **The schema cookie catches DDL from anyone else.** SQLite bumps
   `schema_version` on every DDL. If an older binary recreates an index this
   one drops, or tables are edited by hand, the cookie no longer matches and
   the next start migrates again. Writing the record is DML, so it doesn't
   bump the cookie it stores. If another connection runs DDL in between, the
   check fails the safe way (one extra migration).
4. **Data backfills are not gated.** The default team row and its legacy name,
   the api_tokens team backfill, the default bot capabilities, and WeChat
   re-keying (`rekeyWeixinDirectPeers`, `rekeyWeixinChatOwners`) still run on
   every start. An older binary can write old-shaped rows without any DDL,
   which the cookie can't see. These steps are idempotent and cost a few
   statements. One-shot data steps that sit inside a schema step keep their
   own markers (`usage_migrations` for the UTC rollup reset).
5. **Only StoreManager gates.** Standalone `NewXStore(baseDir)` constructors
   (tests, tools) always migrate their own tables.

## Guards

`internal/db/schema_gate_test.go`:

- fresh → migrates and records; reopen → skips; the stores still work
- a changed model set reruns, even with the cookie forced to match (proves the
  fingerprint is what decides), and records the new hash
- the fingerprint changes with column size, index, new column and a
  relationship's constraint, and is
  deterministic
- DDL from an "older binary" (an old index, `model_capabilities`) reruns
- an old database (half-renamed api_tokens, pre-v2 usage_daily, old usage
  index, deprecated table) upgrades in one start
- partially migrated: some stores' tables and no record; or a stale record
- rows written without DDL are backfilled while the schema is skipped
- `TestSchemaModelsCoverMigratedTables`: every table a fresh start creates
  must come from `schemaModels` or fingerprinted DDL. A new AutoMigrate model
  that isn't added to the list fails this test.

## Rejected

- **A version constant only (`PRAGMA user_version = N`).** A model change
  without a bump would silently skip its migration. The hash removes that
  human step for everything GORM can see.
- **A generated fingerprint constant checked by a test.** Go tests don't run
  on PRs (`.design/ci.md`), so a stale constant could ship and skip a
  migration.
- **Hashing struct tags by reflection instead of the GORM parse.** It would
  be ~2 ms faster, but it would miss what GORM derives from methods and
  versions (`GormDataType`, dialect type mapping). The parse is the remaining
  main cost of a reopen, and it fills the same per-connection schema cache
  later queries use.
- **Gating the data backfills too.** It would save a few statements, but it
  would break the "older binary wrote rows" case above.

## Known pre-existing gap (unchanged)

An api_tokens table that has only `user_uuid` (no `user_id`) can't be
upgraded, before or after this change: `AutoMigrate(&APITokenRecord{})` adds
the NOT NULL `user_id` before `ensureAPITokenSchema` gets to rename.
