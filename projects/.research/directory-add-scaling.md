# Adding a directory to a project with many directories (2026-12)

Report: once a project has many directories, adding one more often hangs.

## Reproduction

`internal/server/directory_add_test.go` drives the real HTTP server (in-memory
DB, temp dirs, no real `~/.tingly-box`). It seeds directories the way projects
hold them (two Git repositories in worktree mode for each plain folder in shared
mode), puts a logging `git` shim on `PATH`, and sends what the settings dialog
sends to add one directory: `PATCH /projects/{id}` with the whole list plus the
new entry.

```bash
# from projects/; files per repository = 0 or 5000
DIRECTORY_ADD_TIMING=5000 go test -count=1 -run TestAddDirectoryTiming -v ./internal/server/
```

Latency is the best of three adds of a never-seen directory; CPU is
`getrusage` self + children (server and git) per add, averaged.

## Where the time went (before)

The add path (`handler.update` → `ResolveDirectories` → `SaveSettings`):

1. **Every configured directory was inspected again on every save.**
   `ResolveDirectories` called `InspectDirectory` for each entry of the list,
   and each inspection of a repository ran five git processes: `rev-parse
   --show-toplevel` twice (once in `InspectDirectory`, again in `InspectRepo`),
   `rev-parse --verify HEAD`, `rev-parse --abbrev-ref HEAD`, and `git status
   --porcelain` — a full work-tree walk whose result (`Dirty`) the save never
   used. 381 git processes to add the 101st directory. Cold caches or a large
   repository make each `git status` take seconds; that is the "hang".
2. **All of it ran under `Handler.updateMu`**, one mutex for every project's
   settings, archive and delete. While one save walked its repositories, any
   other project's save waited.
3. **A configured directory that had gone away (unmounted disk, deleted clone)
   failed every later save** with a stat error, so nothing could be added
   until it was removed. A directory on a slow mount added up to 60 s (the git
   timeout) per git call.
4. Matching against the previous list was O(N²) `db.PathKey` calls, each an
   `EvalSymlinks` (file-system walk) — small next to git, but it also touches a
   slow mount.
5. The settings dialog sent the full `directories` list on **every** save of the
   Basic tab (rename, model, limit), so each of those paid (1)–(3) too.

Not a cause: the DB write is one row (`Repos` JSON, ~10 KB at 100 dirs); the
event is one `EventProject` publish; the frontend makes one inspect POST for the
new directory and one PATCH on save — no N+1 requests.

## Fix

- `ResolveDirectories` keeps a configured directory named by its saved path in
  its saved mode as saved (kind, base branch, mode) without running git. Only
  new directories and ones whose mode changed are inspected, up to 4 at a time.
  Keys of stored (already canonical) paths are compared with `db.FoldPath`, no
  file-system access.
- Inspection for a save no longer runs `git status` (only the inspect endpoint,
  whose answer shows the dirty warning, does), and no longer runs
  `--show-toplevel` twice: 3 git calls for a new repository, 1 for a plain
  folder. Thread start (`checkWorkspace`) uses the same cheaper inspection.
- `handler.update` inspects before taking `updateMu`; under the lock it reuses
  the result if the project's directories did not change meanwhile, else
  resolves again.
- The settings dialog sends `directories` / `primary_repo_path` only when the
  list changed.

Behaviour for the new directory is unchanged (same checks and errors). Changed on
purpose: an existing directory that disappeared no longer blocks edits; a thread
that starts in it gets the existing "not available any more; select it again"
message.

## Numbers (this machine, warm page cache)

| dirs | files/repo | before: add | before: CPU | before: git calls | after: add | after: CPU | after: git calls |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 20 | 0 | 227 ms | 283 ms | 81 | 10.7 ms | 17.5 ms | 3 |
| 50 | 0 | 584 ms | 747 ms | 195 | 11.7 ms | 14.6 ms | 3 |
| 100 | 0 | 1.27 s | 1.61 s | 381 | 15.9 ms | 31.6 ms | 3 |
| 20 | 5000 | 301 ms | 498 ms | 81 | 11.6 ms | 16.9 ms | 3 |
| 50 | 5000 | 736 ms | 1.21 s | 195 | 11.5 ms | 18.4 ms | 3 |
| 100 | 5000 | 1.59 s | 2.56 s | 381 | 11.6 ms | 24.5 ms | 3 |

Warm cache understates the "before" column: each `git status` on a large or
cold repository is seconds, multiplied by the repository count.

Frontend: requests per add are unchanged (1 inspect POST when the directory is
picked, 1 PATCH on save, then the project list refresh). The PATCH body plus
response is still proportional to the list (≈10 KB at 20, 24 KB at 50, 46 KB
at 100 dirs with long temp paths) because the API replaces the list whole;
small next to the git cost, so the API shape was left as is. Saves that do not
touch directories no longer carry the list at all.

Lock: `TestSlowDirectoryDoesNotHoldOtherProjects` makes git sleep 2 s in one
directory; while project A adds it, a rename of project B took 1.73 s before
and returns at once after.

## Regression tests

- `TestAddDirectoryProbesOnlyTheNewOne`: git calls to add one directory are equal
  at 5 and 40 configured directories, and at most 3 (before: 26 vs 153).
- `TestAddDirectoryNextToAMissingOne`: a removed configured directory does not
  block adding another (before: 400).
- `TestChangingAModeStillChecksTheDirectory`: a changed mode is still checked.
- `TestSlowDirectoryDoesNotHoldOtherProjects`: inspection is outside the lock.
- Frontend: `leaves the directories out of a save that did not change them`.
