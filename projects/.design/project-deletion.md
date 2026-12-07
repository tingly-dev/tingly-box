# Project deletion

> Status: **DRAFT, 2026-12-07 — waiting for the user's decisions (§9).** Nothing
> here is implemented. Related: [../../.design/thread-cleanup.md](../../.design/thread-cleanup.md)
> (thread Archive / Restore / Delete, the guards this design reuses),
> [thread-lifecycle.md](thread-lifecycle.md), [mcp-tools.md](mcp-tools.md)
> ("never for a model: create, delete, pause or archive a project"),
> [library-tree.md](library-tree.md).

## 1. Today

A project is never deleted. `DELETE /api/v1/projects/:id` is an archive
(`server/module/project/handler.go` `delete` → `Service.SetArchived`): it stops
the threads and the coordinator, releases their processes and tools, and
unbinds the IM chats. Threads, worktrees, branches, the library and memory all
stay. The only caller of that DELETE is the folder sidebar's "remove"
(`WorkdirPage.tsx`); the settings dialog archives with `PATCH archived`.

What already exists and is reused:

- `Threads.Archive` frees a thread's worktree (refuses running threads and
  uncommitted changes; `git worktree remove --force` only on a worktree git
  registers for the repository), keeps the branch.
- `Threads.Delete` removes an archived thread: its branch (merged PR = proof;
  otherwise force + typed branch name, commits kept under
  `refs/tingly/trash/<branch>`), scratch, settings files, rows.
- `Store.DeleteProjectCascade` deletes a project's rows; only Fork's rollback
  calls it. It misses `coordinator_settings_deliveries` and bindings that name
  a thread (`thread_id`) rather than the project (`target_project_id`).
- `makeWritable` + `RemoveAll` (the `cleanTmp` fix) removes read-only trees
  such as a Go module cache.

## 2. Inventory

"Owned" = created by Projects for this project and safe to delete. "Never" =
user data or shared state that deletion must not touch.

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
| Thread branches `tp/*` | the user's repository, local refs | owned, but may hold the only copy of work (§3.3) |
| Claude Code transcripts | `$CLAUDE_CONFIG_DIR` or `~/.claude` `/projects/<encoded cwd>/<session>.jsonl` (+ `<session>/` subagent files), one cwd per thread and the project dir for the coordinator; several sessions per cwd after `/clear` or `/new` | owned — by known session id, not by directory (§3.6) |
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
  (a test, §7).

## 3. Behaviour

### 3.1 Archive, then delete (recommended)

Delete is offered **only for an archived project**, as for threads. Archive is
the reversible "put it away"; delete is the permanent second step. This is
also what makes delete calm to implement: by the time it runs, nothing is
running and no chat is bound.

### 3.2 Order of work

1. **Preview** (read only): the report of §3.5, computed fresh.
2. **Execute** re-checks the report; any blocker the request did not
   explicitly override → 409 with the list. Then it marks the project
   `deleting_at = now` (new nullable column). A deleting project is hidden from
   every list, refuses every message, schedule fire, IM route and API write,
   and the scheduler skips it.
3. Stop and release again (idempotent; covers a schedule or IM message racing
   the archive).
4. For each worker thread: free the worktree (`Threads.Archive`'s path guard:
   only a registered worktree of the thread's repository, `--force` after the
   dirty check), delete or keep the branch (§3.3), remove its Claude Code
   transcripts (§3.6).
5. Coordinator: remove its transcripts.
6. Move the project directory aside: `rename(<projects>/<id>, <projects>/.trash/<id>)`
   (same filesystem, instant).
7. One DB transaction: the fixed cascade (adds coordinator settings deliveries
   and thread-id bindings) removes every row, then the project row.
8. Background: `makeWritable` + `RemoveAll` of `.trash/<id>`.

Every step is idempotent and safe to repeat. If a step fails (a worktree
directory busy, git error), the project stays `deleting_at` set with
`delete_error`, shows in the Archived list as "Deletion didn't finish:
<reason>" with **Retry**, and nothing after that step ran. On startup the
service resumes projects with `deleting_at` set and finishes sweeping
`.trash/`. No orphan rows: rows go last, in one transaction; no orphan files:
`.trash` is swept until empty.

Hard delete, no trash period (recommended): the two-step archive → delete
already is the "are you sure", the confirmation is typed, and a trash period
would mean a third state that every query must exclude while the library still
occupies its GBs. The `.trash/` directory is an implementation detail for
atomicity, not a recovery feature (it is emptied right away). The dialog
offers "Download library (.zip)" (the existing library archive endpoint)
before the button.

### 3.3 Worktrees and branches

| Case | Default | Override |
|---|---|---|
| Worktree with uncommitted changes | **blocker**, listed by thread and path | checkbox "Discard uncommitted changes in N worktrees" |
| Worktree not registered with git / not where the thread says | the directory is **not touched**; the thread row still goes | — (listed under "kept") |
| Branch with a merged PR (thread links) | deleted (`git branch -D`, as thread delete) | — |
| Branch without a merged PR (unmerged, maybe unpushed) | **kept**, listed under "kept" with its commit count and pushed/unpushed | checkbox "Also delete N unmerged branches" → each goes with a `refs/tingly/trash/<branch>` pointer, as thread delete does |
| Branch checked out in a worktree Projects does not own | kept, listed with where | — |
| Remote branch, PR on GitHub | never touched; an open PR is a **warning** ("PR #12 stays open on GitHub") | — |

Unmerged branches are kept by default because they cost nothing, live in the
user's repository and may be the only copy of work; deleting the project is
not a statement about them.

### 3.4 IM chats

Archive already unbinds them (and delete re-runs it for anything bound since).
New: when bindings are removed — at archive, which is when the chat actually
stops working — send each chat one line through the Outbox: "Project <name>
was archived; this chat is no longer bound. /bind to pick another." Delete
itself sends nothing more (no chat is bound by then).

### 3.5 The report

`ProjectDeletionReport`:

- `removes`: thread count (with conversation events), worktrees (count, bytes),
  merged branches to delete, library (files, bytes, incl. scratch and cache),
  memory files, schedules, the coordinator conversation, Claude Code
  transcripts (files, bytes).
- `keeps`: repositories (paths), unmerged branches (name, ahead, pushed),
  branches checked out elsewhere, remote branches and PRs ("everything on
  GitHub"), Tingly Box's usage totals, forks.
- `blockers`: not archived; dirty worktrees (thread, path); a deletion already
  running. `warnings`: open PRs, unpushed branches that stay.
- `bytes_total`. Sizes are measured best effort with a short time cap; past
  it the size reads "more than X" rather than blocking the dialog.

### 3.6 Claude Code transcripts

Delete them (recommended): the user deleted the project's conversations, and
the transcripts hold the same content. Only files Projects can name: for the
coordinator and every thread, the current `session_id` and the previous ones
recorded by `/clear` / `/new` command events, at
`<claude config>/projects/<ProjectDirName(cwd)>/<id>.jsonl` and `<id>/`; the
directory is removed only if it is then empty. Never a whole directory by
name: the cwd encoding is lossy (`/a/b-c` and `/a/b/c` collide).

### 3.7 Usage history

Nothing to anonymise: Tingly Box's dashboard usage records carry no project or
thread id, so its totals stay as they are. The project's own Usage tab is
computed from its thread rows and goes with them.

### 3.8 Folders

A folder (`type = folder`) has no worktrees or branches; its `path` is the
user's directory and is **never** touched. Recommended for v1: **projects
only**; a folder keeps "remove from sidebar" (archive). Deleting a folder's
records (sessions, events, `_sessions/settings`) can follow with the same
code minus §3.3.

## 4. UX

- **Where**: project settings → General, a new last card **Danger zone**
  (red-outlined, as GitHub does) holding Archive/Unarchive (moved out of
  "Project management") and **Delete project…**. While the project is active,
  the Delete row is shown disabled with "Archive the project first. Archiving
  stops everything and can be undone." The archived-project banner gets the
  same "Delete…" next to "Unarchive".
- **Dialog** (`ConfirmDialog` from `@tingly/ui`), filled from the preview:
  1. *Will be deleted* — the `removes` list with sizes.
  2. *Will be kept* — the `keeps` list; "your repositories and everything on
     GitHub" first.
  3. *Needs your attention* — blockers with their checkbox overrides; warnings.
  4. "Download library (.zip)" link.
  5. "Type **<project name>** to confirm", then a red **Delete project**
     button, enabled only when the name matches and no blocker is left
     un-overridden.
- **Progress**: the request returns once the project is marked deleting and
  the steps up to the DB transaction ran (seconds: worktree removals and git
  refs); the user lands on the project list with a toast "Deleted <name>". The
  library's bytes are freed in the background, so a 10 GB library does not
  hold the dialog. Failure keeps the dialog open with the error and a Retry;
  closing it leaves the project in Archived marked "Deletion didn't finish".
- Vocabulary stays fixed (Project, Thread, Library, Memory); no "worktree
  prune" in copy. Both `en.ts` and `zh.ts`.

## 5. API and permissions

| Method | Path | |
|---|---|---|
| GET | `/api/v1/projects/:id/deletion` | the report (§3.5); 404 for a folder in v1 |
| DELETE | `/api/v1/projects/:id` | body `{confirm_name, discard_uncommitted?, delete_unmerged_branches?}`; 400 without `confirm_name` or on a mismatch, 409 with `blockers`, 200 `{ok}` |

`DELETE /projects/:id` changes meaning from "archive" to "delete". It is safe
because the new one requires `confirm_name`: an old client sending a bare
DELETE gets a 400, never a deletion. The folder sidebar moves to
`PATCH archived=true` in the same PR.

Who may call it: the web UI / HTTP API only, under Tingly Box's existing auth,
like every project setting. **No MCP tool** for the coordinator or threads
(mcp-tools.md already forbids it; a test asserts no tool in either tool list
deletes or archives a project), and **no IM command**.

## 6. Code shape

- `project.Service.ProjectDeletion(id) (*DeletionReport, error)` and
  `Service.DeleteProject(id, spec)`; worktree and branch steps call into
  `Threads` (factor the per-thread "free worktree" and "delete branch" out of
  `Archive` / `Delete` so the project path does not go through the
  lifecycle states of a thread).
- `Layout.TrashDir()`; `db.Project.DeletingAt`, `DeleteError`; `ListProjects`
  and `GetProject` for routing skip `deleting_at` rows.
- `Store.DeleteProjectCascade` gains the two missing tables (also fixes Fork's
  rollback).
- `Service.Start` resumes deletions and sweeps `.trash/`.

## 7. Tests

All with an isolated HOME and `CLAUDE_CONFIG_DIR` in a temp dir; fake
repositories made with `git init` in `t.TempDir()`, threads seeded with real
worktrees and branches.

- Report: counts and sizes for a seeded project; repos and remote listed as kept.
- Refuses an active project; refuses a wrong / missing `confirm_name`.
- Dirty worktree blocks; with `discard_uncommitted` it goes.
- Merged-PR branch deleted; unmerged branch kept by default, deleted with a
  trash ref when asked; branch checked out in the main checkout kept.
- A non-registered `cwd` (pointing at the repository root, or any other dir) is
  never removed — the repository and its files survive byte for byte.
- After delete: no rows in any table for the project or its threads; project
  dir gone; transcripts of known sessions gone, a neighbour's transcript in
  the same encoded dir untouched; a fork untouched; Tingly Box usage untouched.
- Resume: fail a step (a read-only worktree parent), then Retry / restart
  finishes it; a crash between rename and DB commit is finished at Start.
- A schedule or IM message arriving during deletion is refused; a pending IM
  approval button for a deleted thread answers gracefully.
- No MCP tool deletes a project (tools golden list).
- `TestResponsesOfAnEmptyWorkspaceCarryNoNull` covers the report.
- Frontend: dialog enables only on the typed name; mock handlers; screenshots
  of the danger zone and the dialog.

## 8. Orphans from archive-only times (optional, not in v1)

Archived projects of the past keep everything, so they are simply deletable
with this feature; nothing has to migrate. Real orphans (a `<projects>/<id>`
directory with no row, e.g. after a failed fork; a registered worktree under
`.claude/worktrees/` whose thread row is gone) can be listed later in a
read-only "Storage" view (thread-cleanup.md §3.5) — never removed
automatically.

## 9. Open questions

1. Delete only from Archived (recommended), or also from an active project
   (archive + delete in one go)?
2. Unmerged local branches: keep by default with a "also delete" checkbox
   (recommended), or delete all with trash refs?
3. Dirty worktrees: block with a "discard" checkbox (recommended), or always
   block until the user commits?
4. Claude Code transcripts: delete the known session files (recommended) or keep them?
5. Hard delete with background byte freeing (recommended) vs a trash period
   (e.g. 7 days, restorable)?
6. v1 scope: projects only (recommended), or folders too?
7. Send the IM "unbound" notice at archive (recommended, a small change to
   archive itself), or not at all?
8. Reuse `DELETE /projects/:id` with a required `confirm_name` (recommended), or
   a new `POST /projects/:id/delete` and leave DELETE as archive?
