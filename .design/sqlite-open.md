# Opening SQLite databases

Status: implemented (2026-12-24).

## Context

Tingly Box keeps its state in SQLite (gorm for its own files, database/sql for
Codex's). The driver is chosen at build time by puresqlite's `autodriver`:
puresqlite without cgo (the default for CLI builds, `build/nocgo.md`), mattn
with cgo. Both accept the same DSN parameters (`_busy_timeout`,
`_journal_mode`, `_foreign_keys`, `_txlock`), and the tests below pass under
`CGO_ENABLED=0` and `=1`.

Before this change and #3396 (which moved the quota store out of `ai/quota`),
the DSN was written out in four places, which had drifted:

| Where | Module | File | Before |
|---|---|---|---|
| `internal/db.OpenSQLite` (StoreManager, `NewXStore`) | root | `tingly.db` | WAL, FK, busy 5000 (configurable), `_txlock=immediate` |
| `ai/quota.NewGormStore` (`tingly-box quota` CLI) | ai | `tingly.db` | same string, copied |
| `projects/internal/db.Open` | projects | `projects.db` | same set, own spelling (`_foreign_keys=on`); `:memory:` pinned to one connection |
| `codeximport.updateSQLiteThreads` | root | Codex's `state_*.sqlite` | WAL, busy 5000, **no `_txlock`** |

No other Go module (imbot, remote, agentboot, afk, agentskills, sandbox,
swagger, gui) opens a database. Nothing sets pool limits except Projects'
in-memory case. Transactions are gorm `Transaction(...)` everywhere except
codeximport's single `db.Begin()`; nobody retries on a lock error. Lock errors
surface as errors (codeximport turns them into a "close Codex and retry"
hint).

`_txlock=immediate` matters because SQLite fails a deferred transaction that
reads and then writes with "database is locked" as soon as another connection
has committed in between, without consulting `busy_timeout`. That was the IM
"my message did nothing" bug (#3299).

## Decision

1. **One option set**: `_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=1&_txlock=immediate`.
   `synchronous` is NORMAL under both drivers. No pool settings:
   the defaults have worked, and WAL + busy timeout + writer-first
   transactions handle concurrency.
2. **The root module spells it out once**, in `internal/db.SQLiteDSN`;
   `OpenSQLite` is the gorm opener built on it. Root-module code opening
   tingly's files goes through these.
3. **`ai/` opens no databases.** The quota store moved to
   `internal/db.QuotaStore`, owned by StoreManager (#3396), under the rule in
   [db.md](./db.md) "Who owns a database". That leaves two openers of tingly's
   files: root `internal/db` and Projects.
4. **Projects keeps its own opener** (`projects/internal/db.Open`, constant
   `sqliteOptions`) with the same option set. Projects cannot import the root
   module (`boundary-projects.sh`).
5. **Another program's database** (Codex's state DB) uses
   `internal/db.ExternalSQLiteDSN`: the same busy timeout, WAL and
   `_txlock=immediate`, but foreign-key enforcement left at SQLite's default
   (off). The schema and its integrity rules belong to Codex, so it is not our
   place to turn enforcement on. WAL was already set before this change.
6. **Tests pin the settings, not the string.** `internal/db/open_test.go` and
   `projects/internal/db/store_open_test.go` read the pragmas back from an
   opened handle (`journal_mode`, `foreign_keys`, `busy_timeout`,
   `synchronous`). They also check writer-first transactions by behaviour: a
   transaction that has only read must block a second, non-waiting
   connection's write. A control test shows the probe fails for a deferred
   DSN. `codeximport/sqlite_open_test.go` is the regression test for the
   missing `_txlock`.

## Alternatives considered

- **A shared leaf module (e.g. `sqlitedb/`) imported by root and projects.**
  This would really be a single definition. The cost is a new go.mod,
  go.work entry, `replace` lines, and its own CI check and daily job, all for
  one format string. Not worth it while there are only two openers (root,
  projects). Revisit if a third module needs to open tingly's files.

## Rules for new code

- Opening one of tingly's SQLite files in the root module: use
  `internal/db.OpenSQLite`, or `internal/db.SQLiteDSN` for database/sql. In
  the server, borrow StoreManager's handle instead.
- Opening someone else's SQLite file: use `internal/db.ExternalSQLiteDSN`.
- Library modules (`ai/...`) define a store interface; the implementation
  lives in `internal/db` (db.md, "Who owns a database").
- Changing the option set: change `internal/db.SQLiteDSN` and
  `projects/internal/db.sqliteOptions` together, and update the expected
  pragmas in both tests.
