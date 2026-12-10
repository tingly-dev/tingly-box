# Project deletion

> Status: **Implemented (r2), 2026-12-07; split 2026-12-10.** The user approved
> r2 with the recommended answers (§10). At the user's request the work is two
> stacked PRs: the basic soft delete (§3, §5 without the cleanup endpoint, the
> Danger zone, the confirmation, Restore and the Deleted tab), then the
> cleanup view (§4, `GET /projects/:id/cleanup`, "Clean up…"). Where the code
> differs from an earlier line of this design, §11 says so. r1 had the app remove files, worktrees and branches;
> the user changed that (2026-12-07): **Projects removes nothing on disk.**
> Delete is a soft delete that cuts the project off from the app, and the
> app shows the user the paths and the exact commands to clean up, to run or
> not as they decide.
> Related: [../../.design/thread-cleanup.md](../../.design/thread-cleanup.md)
> (thread Archive / Restore / Delete), [thread-lifecycle.md](thread-lifecycle.md),
> [mcp-tools.md](mcp-tools.md) ("never for a model: create, delete, pause or
> archive a project"), [library-tree.md](library-tree.md).

## 1. Today

A project is never deleted. `DELETE /api/v1/projects/:id` is an archive
(`server/module/project/handler.go` `delete` → `Service.SetArchived`): it stops
the threads and the coordinator, releases their processes and tools, and
unbinds the IM chats. Threads, worktrees, branches, the library and memory all
stay. The only caller of that DELETE is the folder sidebar's "remove"
(`WorkdirPage.tsx`); the settings dialog archives with `PATCH archived`.

`Store.DeleteProjectCascade` (rows only) exists for Fork's rollback; it misses
`coordinator_settings_deliveries` and bindings that name a thread
(`thread_id`) rather than the project (`target_project_id`). Not used by this
design except for the optional purge (§3.4).

## 2. Inventory

"Owned" = created by Projects for this project: hidden by Delete (rows) or listed
with a cleanup command (disk). "Never" = user data or shared state that gets
no command at all.

### 2.1 Database (`tingly-project.db`)

| What | Where | Owned? |
|---|---|---|
| Project row: settings, goal, instructions, repos list, profiles/models, GitHub groups (`github_auto`), limits | `projects` | owned |
| Main thread (the coordinator's conversation) and its events: messages, decision cards, tool calls, thread updates | `threads` (agent `llm`), `thread_events` | owned |
| Worker threads: rows, transcripts/events, PR/issue links (`links` JSON), grants (`grants` JSON), per-thread usage counters | `threads`, `thread_events` | owned |
| Coordinator input ledger | `worker_inputs` | owned |
| Coordinator settings delivery digest | `coordinator_settings_deliveries` (by main thread id) | owned — **missing from the cascade** |
| Schedules | `schedules` | owned |
| IM chat bindings | `channel_bindings` by `target_project_id`, or by `thread_id`/`target_thread_id` of one of its threads | owned (already removed on archive) |
| Per-project usage (Usage tab) | summed from thread rows | owned, goes with the threads |

Not in this DB and not keyed by project: Tingly Box's `usage_records` (provider,
model, scenario, rule, user — no project or thread id), global settings
(`settings` table), standalone Chats (`conversations`, `messages`).

### 2.2 Disk, inside the project directory `<projects>/<id>/` (all owned)

- `memory/` (MEMORY.md and memory files)
- `library/`: uploads, `outputs/<thread>/`, `.tmp/<thread>/` (scratch), `.cache/` (tool caches, can be GBs, read-only files)
- `threads/<thread>/` (working dir of a thread in a project without a repository), `threads/<thread>.settings.json`
- `.agents/skills/`, `.claude/skills/`, `.claude/commands/` (composer skills / commands)
- `coordinator.settings.json`, and anything else written there: the whole directory goes

### 2.3 Disk, outside the project directory

| What | Where | Owned? |
|---|---|---|
| Thread worktrees | `<repo>/.claude/worktrees/<slug>-<id6>` (older threads: `<projects>/<id>/threads/<thread>`), registered in the repository's `git worktree list` | owned — the directory and its registration only |
| Thread branches `tp/*` | the user's repository, local refs | owned, but may hold the only copy of work (§4.1) |
| Claude Code transcripts | `$CLAUDE_CONFIG_DIR` or `~/.claude` `/projects/<encoded cwd>/<session>.jsonl` (+ `<session>/` subagent files), one cwd per thread and the project dir for the coordinator; several sessions per cwd after `/clear` or `/new` | owned — by known session id, not by directory (§4.1) |
| The user's repositories (`repos`, `primary_repo_path`) | anywhere | **never** |
| Branches pushed to GitHub, remote-tracking refs, open or merged PRs, issues | GitHub | **never** |
| A branch checked out in a worktree Projects does not own (the user's main checkout, another tool's worktree) | the repository | **never** |
| `refs/tingly/trash/*` written by earlier thread deletes | the repository | left as is |
| remote's chat store: `Chat.ProjectPath`, `ProjectHistory`, `DefaultCwd` | remote bot store | paths, not ids; left (a stale path fails the same way a moved folder does) |

### 2.4 In memory

Running turns, background tasks, the coordinator session, MCP tool tokens,
queued messages, scheduler timers, live-update subscribers. `StopProject` +
`ReleaseProject` + `Coordinator.stop` already end all of them on archive.

### 2.5 Things that only look related

- **Forks** keep no link to their source (`fork.go` copies settings, memory and
  library files); deleting a source never touches a fork.
- **Shared libraries** across projects have not landed; each library is the
  project's own. If they land, a shared library is "never" while another
  project uses it (that design must add the reference count).
- **Coordinator system prompt override** and **GitHub tokens** are not stored
  per project (the token is the host's/gh's; the per-project GitHub settings are
  columns on the project row).
- **Pending IM prompts** (approval buttons in a chat) embed thread ids; after
  delete, pressing one must answer "this thread no longer exists", not crash
  (a test, §8).

## 3. Behaviour

### 3.1 States

| | Archived (today) | **Deleted (new)** |
|---|---|---|
| Mark | `archived_at` | `deleted_at` (new nullable column, alongside `archived_at`) |
| Seen in the app | the Archived list, readable | **nowhere**: lists, search, project pickers, Workspace, IM `/bind` and routing, fork source, the coordinator's and threads' tools; `GET /projects/:id` is 404 except on the deleted-project endpoints (§5) |
| Running work | stopped | stopped (same steps) |
| Schedules | do not fire | do not fire (the scheduler skips the project) |
| IM chats | unbound | unbound (same step; nothing is bound any more) |
| DB rows | kept | **kept** (§3.3) |
| Files, worktrees, branches, transcripts | kept | **kept** — the app lists them with cleanup commands (§4), never removes them |
| Undo | Unarchive | **Restore** (§3.5) |

### 3.2 What Delete does

In order, under the handler's update lock; every step idempotent:

1. Check `confirm_name` equals the project name (trimmed, exact).
2. If the project is not archived: the archive steps (`StopProject`,
   `Coordinator.stop`, save, `ReleaseProject`, `DeleteProjectChannelBindings`).
3. Set `deleted_at = now` (and `archived_at` if unset, so a restored project
   comes back archived and quiet).
4. Publish the change so open pages and the sidebar drop the project; the host
   fires `IM_BINDINGS_CHANGED` as it does on archive.

Nothing on disk is read or written by Delete itself. The cleanup report (§4)
is computed separately.

Delete is allowed from an active or an archived project (recommended):
nothing is lost, so the archive-first step r1 had is no longer needed as a
safety step; the typed name is the confirmation.

### 3.3 Rows are kept

The rows are what the cleanup report is built from (thread cwds, branches,
repositories, session ids). Purging them would lose the only map of what is
left on disk. They cost little (events dominate; a project's events are
typically a few MB).

### 3.4 Purge (optional, recommended as a later step)

On a deleted project, **Erase records** runs the fixed
`DeleteProjectCascade` (adds coordinator settings deliveries and thread-id
bindings). It is a second typed confirmation, says "after this, Projects can
no longer show what is left on disk", and is offered only after the user has
seen the cleanup view. Not needed for v1 (§10 Q3).

### 3.5 Restore

A deleted project can be restored (`POST /projects/:id/restore` clears
`deleted_at`); it comes back **archived** (nothing restarts), and the user
unarchives it as usual. If the cleanup view shows the project directory or
any worktree as gone, the restore dialog says so: the conversation and
threads come back, the removed files do not (the library and memory start
empty; a thread whose worktree is gone is a record only, as thread Restore
already says for a missing branch).

### 3.6 IM chats

Bindings are cut as on archive. New: each chat that loses its binding gets one
line through the Outbox — "Project <name> was archived/deleted; this chat is
no longer bound. /bind to pick another." — at archive or at delete of an
active project, whichever cuts it (recommended; §10 Q5). A pending approval
button in a chat that names one of its threads answers "this project was
deleted", never acts.

### 3.7 Usage

Tingly Box's dashboard usage records carry no project or thread id, so its
totals are untouched. The project's own Usage tab is read from its thread
rows; with the project hidden it is simply not shown (and comes back with a
restore).

### 3.8 Folders

A folder's `path` is the user's directory. v1: **projects only**; a folder
keeps "remove from sidebar" (archive). A folder delete would be the same soft
delete with a cleanup list of only transcripts and session settings files —
and the unique `projects(path)` index would have to ignore deleted rows so the
folder can be added again. Later, if wanted.

## 4. The cleanup view

Built per project from the rows plus a read-only look at the disk; **the app
executes nothing**. Shown right after Delete (the success dialog turns into
it) and any time later from **Projects → Deleted** (§6).

### 4.1 Items

Each item that **still exists** on disk is listed with its size (best effort,
capped time; "more than X" past the cap) and its command. Items already gone
are listed as "already removed" (collapsed), so the user sees the cleanup is
done. Order is the order the commands must run in:

| # | Item | Command (POSIX shell, paths shell-quoted) | Warnings |
|---|---|---|---|
| 1 | Each thread worktree registered with its repository | `git -C <repo> worktree remove <path>` | uncommitted changes → listed, and the command is `git -C <repo> worktree remove --force <path>` under a warning "discards uncommitted changes in <files>"; a worktree whose cwd git does not register gets **no command** ("not a worktree of <repo>; check it by hand") |
| 2 | Stale registrations (dir already gone) | `git -C <repo> worktree prune` | — |
| 3 | Each local `tp/*` branch of a thread | merged PR on record: `git -C <repo> branch -D <branch>`; otherwise the same command under a warning "N commits not pushed / no merged PR — this is the only copy", with an optional safer line first: `git -C <repo> update-ref refs/tingly/trash/<branch> <branch>` | checked out in a worktree Projects does not own → **no command** ("checked out in <dir>") |
| 4 | Older thread dirs outside the project dir (rare) | covered by 1 if registered, else no command | — |
| 5 | Claude Code transcripts, by known session id (current + those recorded by `/clear` / `/new`): `<claude config>/projects/<ProjectDirName(cwd)>/<id>.jsonl` and `<id>/` | `rm -f <file>` / `rm -rf <dir>`; never a whole encoded-cwd directory (the encoding is lossy: `/a/b-c` and `/a/b/c` collide) | — |
| 6 | The project directory `<projects>/<id>` (memory, library incl. `.tmp`/`.cache`, skills, thread settings, coordinator settings) | `chmod -R u+w <dir> && rm -rf <dir>` (the `chmod` is for read-only Go module caches) | the library has N files / X GB — "Download library (.zip)" link beside it |

Never in the list: a repository root or anything inside a repository other
than a registered thread worktree; any remote branch, `git push`, PR or issue;
a branch checked out elsewhere; another project's paths.

Guards in the generator (tested): a worktree path equal to its repository
root, or not under `<repo>/.claude/worktrees/` or `<projects>/<id>/threads/`,
gets no command even if git registers it; the project dir must be
`<projects root>/<uuid>`; every path is quoted with a single, tested quoting
function.

### 4.2 Presentation

- A summary line: "N items still on disk, X GB."
- Per item: path (mono), size, warning chips, a copy button for its command.
- **Copy all** puts a script in the clipboard: `set -e`, a header comment with
  the project name and date, the commands in order, risky ones (force, unmerged
  branches) **commented out** with their warning above, so running the script
  as pasted never loses unpushed work. The user un-comments what they want.
- A refresh button re-reads the disk.
- Windows: v1 shows POSIX commands only (Git Bash runs them); a PowerShell
  variant if asked (§10 Q6).

### 4.3 Later access and CLI

The view stays available for as long as the rows exist (§3.3), from
Projects → Deleted. A CLI that only prints — `tingly-box project
cleanup <id|name> [--deleted]` printing the same script, and
`tingly-project cleanup` for the standalone binary — is cheap on the same
generator, but the web view already covers "later"; recommended as a
follow-up, not v1 (§10 Q4).

## 5. API and permissions

| Method | Path | |
|---|---|---|
| DELETE | `/api/v1/projects/:id` | soft delete; body `{confirm_name}` required — 400 without it or on a mismatch; 200 `{ok}`. A bare DELETE (the old archive call) is a 400, never a delete. |
| GET | `/api/v1/projects/:id/cleanup` | the cleanup report: `items[]` `{kind, path, repo?, branch?, thread_id?, exists, bytes, bytes_capped, command, risky, warnings[]}`, `script`, `bytes_total`. Works for any project (a preview before deleting, the cleanup view after). |
| GET | `/api/v1/projects/deleted` | deleted projects (name, deleted_at), for Projects → Deleted |
| POST | `/api/v1/projects/:id/restore` | clears `deleted_at`; the project comes back archived |
| DELETE | `/api/v1/projects/:id/records` | purge (later; §3.4) |

The folder sidebar's "remove" moves to `PATCH archived=true` in the same PR.

Who may call these: the web UI / HTTP API only, under Tingly Box's existing
auth, like every project setting. **No MCP tool** for the coordinator or
threads (a test asserts no tool in either list deletes, restores or archives a
project) and **no IM command**. The app never deletes a file, a worktree, a
branch, a repository or anything on GitHub for this feature.

## 6. UX

- **Delete**: project settings → General, a new last card **Danger zone**
  (red outline) holding Archive/Unarchive (moved out of "Project management")
  and **Delete project…**.
- **Confirmation dialog** (`ConfirmDialog`): what happens — "The project
  disappears from Tingly Box: its conversation, threads, schedules and chat
  bindings. Nothing on disk is removed; next you'll see what is left and the
  commands to remove it yourself. You can restore it from Projects → Deleted." — then "Type **<name>** to confirm" and a red **Delete project**.
- **After delete**: the dialog becomes the cleanup view (§4.2) with a
  **Done** button that goes to the project list; a toast "Deleted <name>".
- **Deleted projects**: a **Deleted** tab on the Projects page, beside Your
  projects and Archived → each row has **Restore** and **Clean up…** (the cleanup view, with **Restore**
  (and later **Erase records**).
- Vocabulary fixed (Project, Thread, Library, Memory); both `en.ts` and `zh.ts`.

## 7. Code shape

- `db.Project.DeletedAt *time.Time` (indexed). Every query that serves the app
  filters `deleted_at IS NULL`: `ListProjects`, the project lookup used by
  handlers, routing (`bind.go`, `chat_commands.go`, `address.go`), the
  scheduler's due query, workspace/folder views, search. One store helper
  (`activeProjects()` scope) instead of scattered conditions; a test lists the
  entry points and asserts each hides a deleted project.
- `project.Service.DeleteProject(p)`, `RestoreProject(p)`.
- `project.CleanupPlan(store, layout, claudeConfigDir, projectID) (*CleanupReport, error)`:
  pure reads (`git worktree list --porcelain`, `git status --porcelain`,
  `rev-parse`, `stat`, sizes). Reuses `registeredWorktree`, `branchCheckedOut`,
  `branchPushed`, `hasMergedPR`, `dirSize`, `Stats`.
- `shellQuote` with table tests (spaces, quotes, `$`, newlines refused).

## 8. Tests

All with an isolated HOME and `CLAUDE_CONFIG_DIR` in temp dirs; fake
repositories made with `git init` in `t.TempDir()`; threads seeded with real
worktrees and branches.

- Delete: refuses missing / wrong `confirm_name`; stops a running thread and
  the coordinator; cuts bindings; schedules stop firing; the project is absent
  from every entry point (list, get, search, bind, address, schedules,
  workspace); **every file, worktree, branch and transcript is byte-for-byte
  still there** after delete.
- Restore: comes back archived; with the project dir removed by hand it
  still restores (records only) and the dialog note appears.
- Cleanup report: clean / dirty worktree (force + warning), unregistered cwd
  and a cwd equal to the repo root (no command), merged / unmerged / unpushed
  branch, branch checked out in the main checkout (no command), transcripts by
  session id with a neighbour's transcript in the same encoded dir not
  listed, project dir with read-only files; the generated script run in a test
  (`sh -c`) removes exactly the listed items and leaves the repository
  (other branches, main checkout, files) intact; risky lines commented out.
- Quoting: paths with spaces and quotes survive a round trip through `sh`.
- No MCP tool deletes / restores / archives a project (tool lists).
- `TestResponsesOfAnEmptyWorkspaceCarryNoNull` covers the new endpoints.
- Frontend: Delete enabled only on the typed name; cleanup view copy buttons;
  mocks; screenshots of the danger zone, the confirm dialog and the cleanup
  view.

## 9. Orphans from archive-only times

Old archived projects are deletable like any other and get the same cleanup
view; nothing migrates. Stray directories without a row (e.g. a failed fork)
are out of scope (thread-cleanup.md §3.9 Storage view).

## 10. Decisions (user, 2026-12-07: "按修订版开始实现", the recommended answers)

1. Delete straight from an active project (recommended, it archives first in
   the same step), or only from Archived?
2. Restore: offer it (recommended), or make delete one-way?
3. Purge ("Erase records"): later (recommended), in v1, or never?
4. CLI `project cleanup`: follow-up (recommended) or v1?
5. IM notice when a binding is cut (recommended), or silent as today?
6. Commands: POSIX only in v1 (recommended), or also PowerShell?
7. Folders: projects only in v1 (recommended)?

## 11. As built

- `projects.deleted_at` is read-only to GORM (`->`), like the thread-number
  watermark: only `Store.SetProjectDeleted` writes it, so a stale settings save
  can never undelete. `GetProject` hides deleted projects; `GetProjectAny` is
  for the cleanup report and Restore. `ListProjects`, the scheduler's due and
  wake queries, the thread HTTP lookup and the memory/library file endpoints
  all go through those, so a deleted project and its threads answer 404.
- The deleted-project list is `GET /api/v1/projects/deleted` (not a query on
  `/projects`), shown as a **Deleted** tab on the Projects page rather than in
  settings: Settings is standalone-only, the Projects page is where both the
  standalone app and Tingly Box show projects.
- After a delete the settings dialog closes and the app moves to the project
  list with `?cleanup=<id>`, which opens the cleanup view there: the project
  page itself is gone, so the view cannot live on it.
- The IM notice is `msgcat` `relay.unbound.archived` / `relay.unbound.deleted`
  (en/zh/ru), sent at archive and at delete to each chat whose binding is cut.
- The cleanup generator is `project.Service.CleanupPlan`
  (`internal/project/project_cleanup.go`); `DeleteProjectCascade` gained the
  two tables it missed (used by Fork's rollback, not by delete).
- Tests: `internal/project/project_delete_test.go` (byte-for-byte disk
  snapshots of the repo, the projects root and an isolated Claude config dir
  around delete and around the report; the generated script run with `sh`;
  guards; quoting; no project tool for any thread), `internal/db/project_delete_test.go`,
  the server end-to-end in `server_test.go`, and the frontend dialogs.
