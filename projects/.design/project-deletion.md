# Project deletion

> Status: **Implemented, 2026-12-07; revised 2026-12-10.** The user approved
> r2 with the recommended answers (§10). Projects removes nothing on disk:
> delete is a soft delete, and the app then **lists** what is left (paths,
> sizes, warnings) for the user to remove by hand. It gives **no commands**
> (user, 2026-12-10, "B：只列路径，不给命令": a generated command looks safe
> but is not — it goes stale, it is pasted blindly, it is shell-specific —
> and it costs most of the code). Shipped as two PRs: the soft delete, then
> the leftovers view (§4). §11 says where the code differs from earlier text.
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
in the leftovers list (disk). "Never" = user data or shared state that is
never listed for removal.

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
- `tool-images/` (images tool results showed the agents, by content hash; [tool-images.md](tool-images.md))
- `library/`: uploads, `outputs/<thread>/`, `.tmp/<thread>/` (scratch), `.cache/` (tool caches, can be GBs, read-only files)
- `threads/<thread>/` (working dir of a thread in a project without a repository), `threads/<thread>.settings.json`
- `.agents/skills/`, `.claude/skills/`, `.claude/commands/` (composer skills / commands)
- `coordinator.settings.json`, and anything else written there: the whole directory goes

### 2.3 Disk, outside the project directory

| What | Where | Owned? |
|---|---|---|
| Thread worktrees | `<repo>/.claude/worktrees/<slug>-<id6>` (older threads: `<projects>/<id>/threads/<thread>`), registered in the repository's `git worktree list` | owned — the directory and its registration only |
| Thread branches `tp/*` | the user's repository, local refs | owned, but may hold the only copy of work (§4.1) |
| Claude Code transcripts | `$CLAUDE_CONFIG_DIR` or `~/.claude` `/projects/<encoded cwd>/<session>.jsonl` (+ `<session>/` subagent files), one cwd per thread and the project dir for the coordinator; several sessions per cwd after `/clear` or `/new` | owned, but not listed (Claude Code's own territory, §4) |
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
| Files, worktrees, branches, transcripts | kept | **kept** — the app lists what is left (§4), never removes it |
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

Nothing on disk is read or written by Delete itself. The leftovers list (§4)
is computed separately.

Delete is allowed from an active or an archived project (recommended):
nothing is lost, so the archive-first step r1 had is no longer needed as a
safety step; the typed name is the confirmation.

### 3.3 Rows are kept

The rows are what the leftovers list is built from (thread cwds, branches,
repositories). Purging them would lose the only map of what is
left on disk. They cost little (events dominate; a project's events are
typically a few MB).

### 3.4 Purge (optional, recommended as a later step)

On a deleted project, **Erase records** runs the fixed
`DeleteProjectCascade` (adds coordinator settings deliveries and thread-id
bindings). It is a second typed confirmation, says "after this, Projects can
no longer show what is left on disk", and is offered only after the user has
seen the leftovers list. Not needed for v1 (§10 Q3).

### 3.5 Restore

A deleted project can be restored (`POST /projects/:id/restore` clears
`deleted_at`); it comes back **archived** (nothing restarts), and the user
unarchives it as usual. If the leftovers list shows the project directory or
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
delete with nothing to list but session settings files —
and the unique `projects(path)` index would have to ignore deleted rows so the
folder can be added again. Later, if wanted.

## 4. What is left on disk

Listed right after a delete and from Projects → Deleted ("What is left…"),
read fresh each time; **the app removes none of it and generates no
commands or script**. Only what still exists is listed:

| Item | What | Size | Warning |
|---|---|---|---|
| Project folder | `<projects>/<id>`: memory, library (uploads, outputs, scratch, caches), skills, settings | yes | — |
| Thread worktree | a thread's `cwd` that git registers as a worktree of its repository, never the repository itself (a shared checkout) | yes | **有未提交的改动** (`git status --porcelain`) |
| Local branch | a thread's `tp/*` branch that still exists | — | **有未推送的提交** (commits no remote has: `rev-list <branch> --not --remotes`) |

Each row has a copy button (the path, or the branch name). Not listed:
Claude Code's transcripts under `~/.claude` (small, and Claude Code's own
territory), anything on GitHub, a directory git does not register as the
thread's worktree.

## 5. API and permissions

| Method | Path | |
|---|---|---|
| DELETE | `/api/v1/projects/:id` | soft delete; body `{confirm_name}` required — 400 without it or on a mismatch; 200 `{ok}`. A bare DELETE (the old archive call) is a 400, never a delete. |
| GET | `/api/v1/projects/:id/leftovers` | what is left on disk (§4): `items[]` `{kind, path?, repo?, branch?, thread_title?, thread_seq?, bytes, uncommitted?, unpushed?}`, `bytes_total`. Works for any project. |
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
  bindings. Nothing on disk is removed; next you'll see what is left, to
  remove yourself if you want. You can restore it from Projects → Deleted." — then "Type **<name>** to confirm" and a red **Delete project**.
- **After delete**: the leftovers list (§4) opens with a **Done** button that goes to the project list; a toast "Deleted <name>".
- **Deleted projects**: a **Deleted** tab on the Projects page, beside Your
  projects and Archived → each row has **Restore** and **What is left…** (§4).
- Vocabulary fixed (Project, Thread, Library, Memory); both `en.ts` and `zh.ts`.

## 7. Code shape

- `db.Project.DeletedAt *time.Time` (indexed). Every query that serves the app
  filters `deleted_at IS NULL`: `ListProjects`, the project lookup used by
  handlers, routing (`bind.go`, `chat_commands.go`, `address.go`), the
  scheduler's due query, workspace/folder views, search. One store helper
  (`activeProjects()` scope) instead of scattered conditions; a test lists the
  entry points and asserts each hides a deleted project.
- `project.Service.DeleteProject(p)`, `RestoreProject(p)`.
- `project.Service.Leftovers(ctx, projectID)`: pure reads (`git worktree list
  --porcelain`, `git status --porcelain`, `rev-list --not --remotes`, `stat`,
  sizes), reusing `registeredWorktree`, `BranchExists` and `dirSize`.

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
- Leftovers: only reads (disk snapshot); project folder, dirty worktree and
  unpushed branch listed with their warnings; clean and pushed ones without;
  the repository itself and an unregistered directory never listed;
  transcripts not listed.
- No MCP tool deletes / restores / archives a project (tool lists).
- `TestResponsesOfAnEmptyWorkspaceCarryNoNull` covers the new endpoints.
- Frontend: Delete enabled only on the typed name; the leftovers list shows
  paths, sizes, warnings and copy buttons and no command; mocks; screenshots.

## 9. Orphans from archive-only times

Old archived projects are deletable like any other and get the same cleanup
view; nothing migrates. Stray directories without a row (e.g. a failed fork)
are out of scope (thread-cleanup.md §3.9 Storage view).

## 10. Decisions (user, 2026-12-07: "按修订版开始实现", the recommended answers)

1. Delete straight from an active project (recommended, it archives first in
   the same step), or only from Archived?
2. Restore: offer it (recommended), or make delete one-way?
3. Purge ("Erase records"): later (recommended), in v1, or never?
4. CLI `project cleanup`: follow-up (recommended) or v1? *(moot: no commands, §4)*
5. IM notice when a binding is cut (recommended), or silent as today?
6. Commands: POSIX only in v1 (recommended), or also PowerShell? *(superseded 2026-12-10: no commands at all)*
7. Folders: projects only in v1 (recommended)?

## 11. As built

- `projects.deleted_at` is read-only to GORM (`->`), like the thread-number
  watermark: only `Store.SetProjectDeleted` writes it, so a stale settings save
  can never undelete. `GetProject` hides deleted projects; `GetProjectAny` is
  for the leftovers list and Restore. `ListProjects`, the scheduler's due and
  wake queries, the thread HTTP lookup and the memory/library file endpoints
  all go through those, so a deleted project and its threads answer 404.
- The deleted-project list is `GET /api/v1/projects/deleted` (not a query on
  `/projects`), shown as a **Deleted** tab on the Projects page rather than in
  settings: Settings is standalone-only, the Projects page is where both the
  standalone app and Tingly Box show projects.
- After a delete the settings dialog closes and the app moves to the project
  list with `?leftovers=<id>`, which opens the leftovers list there: the
  project page itself is gone, so the list cannot live on it.
- The IM notice is `msgcat` `relay.unbound.archived` / `relay.unbound.deleted`
  (en/zh/ru), sent at archive and at delete to each chat whose binding is cut.
- The leftovers list is `project.Service.Leftovers`
  (`internal/project/project_leftovers.go`); `DeleteProjectCascade` gained the
  two tables it missed (used by Fork's rollback, not by delete).
- Tests: `internal/project/project_delete_test.go` (byte-for-byte disk
  snapshots of the repo, the projects root and an isolated Claude config dir
  around delete and around the leftovers list; guards; no project tool for
  any thread), `internal/db/project_delete_test.go`,
  the server end-to-end in `server_test.go`, and the frontend dialogs.
