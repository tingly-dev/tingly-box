# Projects MCP tools: grow the surface one action at a time

> Status: **in progress**: steps 1–4 are built (`stop_thread`, `reopen_thread`); reopen asks on a proposal card and has an auto-reopen switch ([thread-lifecycle-tools.md](thread-lifecycle-tools.md), [TEP-3151](https://github.com/tingly-dev/tingly-box/issues/3151)). Narrowed on 2026-11-07. Tracking issue: [TEP-2462](https://github.com/tingly-dev/tingly-box/issues/2462).
> Builds on [coordinator-session.md](./coordinator-session.md) (how the coordinator's MCP server is scoped and serialised) and [message-channel.md](./message-channel.md).
> Related, not on `main` yet: `pr-issue-awareness.md`, `branch-tracking.md`.
> `file:line` references were taken on `main` at `d7b849ccc`, before steps 1–3 moved some code; search by name when a line number is off.

## Approach

The coordinator and every thread are Claude Code sessions, so MCP tools are the only way they can act on Projects. Today the coordinator has 14 business tools plus 2 shared-file readers, and a thread has `send_file`. The web UI and IM commands reach many more actions.

We do **not** design the whole surface up front. The order, each step small and shipped before the next:

1. **Creation, done well** (built): `start_thread` can choose the base and the branch name.
2. **A thread state-management API** in the service layer (stop, reopen), guarded and with an actor (built).
3. **One table of tools**, with the one boundary that exists today (the coordinator's tools go to the coordinator only), `send_file` unchanged for every thread, and typed handlers (built; no new tool).
4. **The tools** on top (`stop_thread`, `reopen_thread`, then the rest).

 Each step moves one small group of actions behind a proper service method and exposes it as a tool. The architecture changes only as far as that group needs, and every step leaves HTTP, IM and MCP calling the same code. A step is done when it has shipped, not when the catalogue is complete.

The rule that carries over every step: **an action is a method on `Threads` or `Service` that validates, persists, publishes and records the system event; HTTP handlers, IM commands and MCP tools only parse input and map the result and the error.** Guards that make an action safe belong in the method, because a model will call it in states a button would never offer (see Reopen below for a real example).

## What exists

Tools today: one table. The coordinator's 14 tools are `Coordinator.coordinatorTools()` (`coordinator_tools.go`); `read_shared_file`, `list_shared_files` and `send_file` are added in `sessionToolsMCP.tools` (`tool_server.go`); `sessionToolsMCP.buildFor` makes the server of one session. They are `start_thread`, `propose_threads`, `request_decision`, `message_thread`, `stop_thread`, `get_thread`, `read_conversation`, `list_threads`, `resolve_thread`, `rename_thread`, `no_update`, `remember`, `forget`, `update_instructions`, `read_shared_file`, `list_shared_files`, and `send_file` (every thread). `sessionToolsMCP.config` starts one loopback listener and gives each thread a random capability URL; the thread id is bound to the URL and the project id is never taken from the model. The URL is issued once per thread and kept for the life of the process, so every turn and resume of a thread uses the same one. It is **revoked** (path unserved, config file removed) when the thread is resolved, when a session is archived, and when its project is paused or archived (`Threads.ReleaseProject`, called once the project refuses messages; it also closes the threads' resident processes, since a process keeps the URL it started with). For a thread the revocation comes after its new status is saved, not before: the interrupted turn's own bookkeeping runs after the engine reports the turn done, so it races that save, and doing it earlier made that race flip about one run in five in the golden test. Resolve and archive stop the turn with `Threads.stopEnding`, so whichever wins, the interrupted turn writes no "Stopped." note: the resolved or archived status says it. A paused or archived project answers nothing. The next turn of a reopened, restored, resumed or unarchived thread gets a fresh URL and a fresh process. A project's main thread is not revoked: the coordinator's tools already refuse a paused or archived project, and its turn state lives with the URL.

Gates every coordinator call passes (`coordinatorToolTurn.run`): schema validation, an active turn, project not paused or archived, project settings unchanged since the turn began, `no_update` refused on a user-triggered turn. Trust: text from others is wrapped in `envelope(trustRelay, …)`; `message_thread`, `start_thread` and `propose_threads` take `cite` (ids of the user's own messages) checked by `quoteUser` and quoted after the text (`report-citations.md`).

Actions only the web UI or HTTP can do (a selection, with the method they end in): stop (`Threads.Stop`), retry (`Retry`), reopen (`Reopen`), permission mode / model / effort / auto-answer (`sessions.go:166`, `launch.go`), a PR's diff (`PRDiff`), merge (`Merge`, `threads.go:1340`), project settings such as the concurrency limit (inline in `project/handler.go:448`, no service method), library delete (`Layout.RemoveLibraryFile`), channel bindings, usage. Not in Projects at all: push and PR. Most thread actions are already clean `Threads` methods; the project `PATCH` handler is the exception.

## The thread lifecycle, and why stop + reopen come before the other thread tools

A thread has two independent things going on:

| Axis | Values | Changed by |
| --- | --- | --- |
| **Activity** (transient) | a turn is running, waiting on a question, or nothing | a message starts a turn; **stop** ends it |
| **Lifecycle** (durable) | open, **resolved** (`ResolvedAt`); a folder session also has an independent archive flag | **resolve** closes it; **reopen** opens it again |

The displayed `status` (`working / waiting / failed / ready / idle / resolved`) is derived from both plus the branch (`restingStatus`, `background.go:151`: commits ahead → `ready`, else `idle`). So the three actions are not the same kind of thing:

- **Create** (`Threads.Start`) makes a thread and runs its first turn. It is already a tool (`start_thread`) and is also what a suggestion card calls (`coordinator.go:764`). There is nothing to add for a user, so it is **not a new tool**. It is only worth touching as the first tool moved onto the new plumbing (below). Worker creation has no HTTP route; folder sessions have a separate `StartFolderThread` (`sessions.go:93`) because they are created in place, not on a branch. The two methods differ for a good reason, so we do not merge them now.
- **Stop** is not a state. It interrupts the turn (`end.Stopped` → status `idle`, the resident process and its background tasks survive). Since worker-loop.md Q3 the user's Stop keeps the queued messages, which run after the stopped turn (`Threads.Stop`); `stop_thread`, pause, archive and IM `/clear` still drop them (`Threads.StopAndClear`). A Stop that lands before the turn launched (waiting for a project slot) settles the thread the same way (`Threads.stoppedBeforeTurn`), since no turn ends to do it. A durable `stopped` state would be invented: the next message simply starts a new turn. It is an activity command whose result is a derived status.
- **Resolve / reopen** are the real state change. `resolve_thread` now checks its authorization (the user's words in `cite`, or a finished handoff); `reopen_thread` finishes the loop, on a card the user acts on (or at once with `auto_reopen`).

Why not one `set_thread_state(stopped | resolved | open)`: it is a mode picker over three operations with different preconditions and side effects (stop drops queued messages and may drop a pending question; resolve also evicts the process, hands IM chats back to the parent and cleans the tmp dir; reopen restores). It would also force renaming the existing `resolve_thread`. Three verbs stay clearer to the model and to the audit trail. What we keep from the "state change" view: the three service methods are shaped alike (thread id, who is acting, the thread back) and each says in its result what the thread's status is now.

## Step 1: creation with base and branch (built)

Problem: a new thread always branched from the repository's base branch (the branch that was checked out when the repository was added, usually `main`), with a generated name `tp/<title>-<id>`. Work that has to build on a release or feature branch could not be started from the coordinator.

`start_thread` and `propose_threads` take two optional fields; `StartSpec` carries them (`threads.go`), and so does a stored suggestion, so a proposal started from its card keeps them:

| Field | Meaning | Rules |
| --- | --- | --- |
| `base` | the local branch the thread's branch starts from, and that its work is merged back into (`Thread.BaseBranch`; diff and merge already use it) | must be an existing local branch; default is the repository's base branch |
| `branch` | name of the new branch (`Thread.Branch`) | must be a valid ref name and must not exist yet; default is generated |

Both need a Git directory in worktree mode: with no directory, a plain (non-Git) directory, or a directory whose threads share the checkout (`WorkspaceShared`), they are refused with `ErrNoOwnBranch` instead of being ignored.

Decisions, small on purpose:

- **Validate before anything is created.** A bad `base` or `branch` fails before the thread row, the worktree or the branch exist, so a refused start leaves nothing to clean up. The coordinator gets the reason as the tool error.
- **A branch the thread did not create is never deleted.** A failed `git worktree add` used to run `git branch -D <branch>`; with a caller-chosen name that would have deleted the user's own branch. The failure path now leaves the branch alone (the fallback uses a fresh name), and `AddWorktree` also refuses an existing branch first.
- **`propose_threads` checks the same things when it proposes.** A suggestion card cannot be edited, so a card with a bad base or a taken branch could never start; the model is told at proposal time, and two cards naming the same branch are refused (`checkProposals`).
- **Local branches only.** `origin/x` or a tag is not accepted as `base` yet; the error names the repository so the coordinator can say so.
- **No taking over an existing branch** (continue work on a branch or PR that exists). That is a different intent (the branch is not new, and its base must be found), and belongs with the `set_branch` / PR-awareness designs.
- **Not merged into one creation method.** `Threads.Start` (branch-based worker) and `StartFolderThread` (in-place session) stay apart.
- **No UI change.** The suggestion card does not show base or branch yet; the thread's badges already show both once it exists.

Tests (`thread_branch_test.go`): the worktree starts at the chosen base's commit and not at `main`; the default is unchanged; a missing base, a taken, invalid or option-like branch name are refused and leave no thread; `DisableWorktree` and `repo: "none"` refuse; `AddWorktree` keeps an existing branch (mutation-checked: removing the guard fails the test); through the real MCP tool and through a proposal card.

## Step 2: the thread state-management API (built)

The service-layer part of stop and reopen, without any new tool.

- `Reopen(threadID, by Source)` acts only on a resolved thread. Before, it set `ResolvedAt = nil` and `Status = idle/ready` whatever the status, so calling it on a running thread flipped it to idle while a turn ran (reproduced; the new test fails when the guard is removed). On a thread that is not resolved it returns the thread as it is and writes nothing. A main thread is refused with `ErrNotWorker`.
- `Stop(threadID, by Source)` interrupts the running turn; the queued messages stay and run after it (worker-loop.md Q3; `StopAndClear` drops them). With nothing running it does nothing. It returns nothing: no caller needed a result yet, and a tool that wants to say how many messages it dropped can add that when it exists.
- `by` is the existing `Source`. The thread's note names it: "Stopped." (web), "Stopped from a chat." (IM), "Stopped by the coordinator." (a thread source, which today is only the coordinator); the same for "Reopened". Pause and archive stop every thread with a system source.
- The HTTP handlers and the IM `/stop` / `/clear` pass their own source and are otherwise unchanged. `findThread` already excludes the main thread (checked by a test), so the coordinator's thread tools cannot reach it.

## Step 3: the tool table (built)

One table replaces three separate registrations (the coordinator's list, the two shared-file readers, `send_file`) and the gate code that was copied into each of them.

`tools.go`: `Tool{Name, Description, Properties, Required, CoordinatorOnly, ThreadOnly, Strict, ReadOnly, Output, EditsProject, Handle}`.

- **Who is offered a tool**: `CoordinatorOnly` tools (the 14 business tools and the two shared-file readers) go to a project's main thread; every other thread gets the rest, today `send_file`. `sessionToolsMCP.buildFor` decides from the thread and its project, never from the model, and fails if either cannot be read; a worker's server cannot contain a coordinator tool.
- **One gate** (`coordinatorToolTurn.run`): active turn, not ended with `no_update` (a repeated `no_update` is a success, not an error), project not paused or archived, settings unchanged, `no_update` refused on a user turn. Every tool on the coordinator's server passes it, `send_file` included.
- **All tools are in the table.** The 13 coordinator tools used to run in one `switch` (`Coordinator.runTool`); each is now a method with a typed input struct (`coordinator_tools.go`: `startThread`, `messageThread`, ...) bound to its definition with `textTool`, which decodes the input, calls the method and turns an error into a failed result. `runTool` is gone. A new tool is one definition and one method.
- **Migration was checked, not trusted.** Before moving anything, two golden files pinned the current behaviour (`testdata/tool_list.golden`: every tool's name, description and schema in each scope; `testdata/tool_calls.golden`: the exact answer of all 16 tools on a fixed script of about 60 calls, with ids, paths and times normalised). They are byte-identical after the move. Mutation check: changing one answer or one description fails the matching golden test. Regenerate on purpose with `UPDATE_GOLDEN=1` and read the diff.
- **Tests** (`tools_test.go`): the exact tool list of each kind of session (a tool added to the coordinator's server has to be added to the test, so it cannot reach a worker by accident); no tool takes `project_id`, and no worker tool takes `thread_id`; the coordinator's tool list stays under 15500 bytes (about 15.1 KB now, with the schedule tools, `cite` and the read-only annotations; each tool costs tokens on every turn, so descriptions stay short, and a growing list is trimmed before the limit is raised).
- **`send_file` keeps its old contract**: a strict input schema (`additionalProperties: false`), an output schema (`message_id`) and a structured result next to the text. These were checked against the pre-table implementation, not assumed (`Strict` and `Output` on `Tool`).
- **Read-only tools run in parallel**: Claude Code runs an MCP tool alongside the others of the same response only when the tool says `readOnlyHint: true`; without it every call waits for the one before. A tool that changes nothing sets `ReadOnly` (`get_thread`, `list_threads`, `read_conversation`, `read_shared_file`, `list_shared_files`, `schedule_list`, and the threads' `view`), which `register` sends as that annotation; the tool list golden pins which ones. The coordinator's turn gate still runs its calls one at a time on the server, which costs reads little; the model no longer waits for one read to come back before sending the next.

Cut after a code review, because nothing used them yet and unused machinery rots: a risk class on every tool, the `approved_by` approval gate for irreversible tools, and a three-way scope (coordinator / worker / folder session; the last two were never different). The approval rule is designed when the first irreversible tool exists (see Later). Also from the review: a stop-and-send keeps its plain "Stopped." note, `Reopen` re-checks the status under the row lock, and a suggestion card keeps the threads it started when a later one fails to start.

Three problems found while pinning the behaviour, all fixed afterwards (the golden file diff was exactly these):

- **`update_instructions` locked its own turn.** It changes the project's settings, so the "settings changed" guard refused every later tool call of that turn. A tool now declares `EditsProject`; after it succeeds the turn adopts the project as the tool left it (it must apply the change to the project it is given and save that value). A change made anywhere else still stops the turn, and a refused edit adopts nothing. Every future settings tool (`set_project_settings`) needs this.
- **`list_shared_files` was in file-system order**, and cut the first 200 of that order. It now reads all names, sorts them, then caps, so the same listing is the same every time. Since 2026-12-06 it pages instead of dropping the rest (`offset`; the last line says how many are left and the next offset) and shows a symlink as `name -> target` without following it.
- **A memory topic with no ASCII letters or digits got a time-based file name** (`note-<unix time>.md`). That is any Chinese topic, not only an empty one: the same topic written twice made two files, so "reuse the topic to update it" did not work. The name is now `note-` plus eight hex digits of a hash of the topic, stable across calls. A blank topic is refused (`topic is required`) instead of saved under a time stamp.

Tests: `tools_fixes_test.go` (each fix has a direct test; reversing the sort, making the name vary with time, or skipping the snapshot refresh each fails one) and the two golden files.

Not changed: the tools' names, schemas (apart from `base` / `branch`) and behaviour; the real-CLI probe is not rerun.

## Step 4: stop + reopen tools (both built)

The service side is Step 2, the table is Step 3. Each tool is one entry in `coordinatorTools()` and one method.

### The two tools

| Tool | Input | Does | Result |
| --- | --- | --- | --- |
| `stop_thread` (built) | `thread_id`, `cite` (required, at least one) | interrupt the thread's running turn, drop its queued messages (`StopAndClear`: the user asked to stop the thread, not one turn) | one line: "stopped; the thread is now <status>", or "not running; nothing to stop" (not an error) |
| `reopen_thread` (built) | `thread_id`, `message`, optional `cite`, `new_thread`, `reason` | asks on a proposal card: reopen the thread and send the message, or start the new thread offered; with `auto_reopen` it reopens at once | one line: asked, or reopened (and the status) |

`stop_thread` needs `cite`; `reopen_thread` is card-gated (the user's click is the approval) and recorded in the thread. `message_thread` to a resolved thread keeps refusing, and its text now names `reopen_thread`. Archived threads are hidden from the coordinator and answered as archived when named.

`stop_thread` takes `cite` like `message_thread` and checks it the same way (`quoteUser`): the coordinator may stop a thread only because the user asked, so a call with no citation, or one that is not the user's own message, is refused and stops nothing. The thread's note reads "Stopped by the coordinator." The main thread and other projects' threads are not found (`findThread`). The tool waits for the stopped turn to settle before it reads the status, so the answer is the new status (idle, or ready when the branch has commits).

**Verified: stopping a `waiting` thread.** A thread waiting on an approval or a question has its turn in flight, so `stop_thread` stops it: the wait ends with the turn's context, the card's event is rewritten as `"state":"expired"` (the same state shutdown uses), the pending request is forgotten (`PendingRequests` is empty, and answering it later fails with `ErrNoPrompt`), and the thread goes from `waiting` to idle with no wait reason. Nothing is answered on the user's behalf. The tool's description says the card expires; to get the work going again the coordinator sends a message (`message_thread`), which starts a new turn. Test: `TestStopThreadExpiresAPendingApproval`.

### Tests

- In-memory MCP client (as `coordinator_mcp_test.go`; `stop_thread` is in `stop_thread_test.go`: running, idle, waiting, cross-project and main thread, refusal without a valid cite); each tool on a running, idle, resolved and cross-project thread; the not-an-error no-op paths; the `ErrResolved` hint.
- One parity test per action: the same fixture through the service, the HTTP route and the MCP tool ends in the same thread state and the same system event, apart from the actor wording.
- `Reopen` on a working thread leaves it working.
- `coordtest` flow: stop a running thread, message it, resolve it, reopen it, message it.

## Step 5: issue and PR tools for threads (built)

The first tools a thread calls on itself, and the first `ThreadOnly` tools (the counterpart of `CoordinatorOnly`: `buildFor` keeps them from a project's main thread, and `TestToolsOfEachScope` pins who gets what). `create_issue`, `create_pr`, `update`, `comment`, `view` (issues and PRs addressed by their shared number, one read tool and four write tools so permissions stay per tool; `create_pr` takes an optional local `head` and a `base`, so a thread can open a stack of PRs); design, authorization rules and the refresh policy are in [github-tools.md](./github-tools.md). The tool list golden has them for the worker and the folder session; the coordinator's list and golden outputs are unchanged, and the coordinator reads the records through `get_thread` and `list_threads`.

## Later (only when asked for, each its own change)

Listed so the direction is visible, not as a commitment. Each needs its own small decision first.

- **More thread actions:** `retry_thread`, `get_thread_diff`, `set_thread_settings` (permission mode, model, effort, auto-answer). Widening a session's permissions should not be silent; that is the first case where an approval rule is needed.
- **Merge** (`merge_thread`, the coordinator's): irreversible. (A thread's own `merge` tool exists since the GitHub merge: see `github-tools.md`, where it always asks through an `ask` rule rather than this gate.) This is when to add an approval rule: the call carries the ids of the user's own messages, checked with `quoteUser` like `cite`, and an audit event quotes them (an earlier version of the table had this gate; it was cut as unused). A stronger form binds approval to an answered decision card. Decide then, not now.
- **Project settings** (`set_project_settings` for the concurrency limit and similar): needs `Service.UpdateProject` extracted from the handler, and the tool sets `EditsProject` so the turn adopts its own change.
- **Worker and folder-session tools** (`set_branch`, `link`, `set_progress`, from the awareness and message-channel designs): `set_branch`, `link` are still ahead (the GitHub tools above were the first ones a thread calls on itself, with the `ThreadOnly` field this line asked for and the test that no worker tool takes a thread id).
- **Resources:** library delete, channel bindings (read-only first), usage.
- **Session control:** `compact_thread` after the slash-command PRs land.

Never for a model: create, delete, pause or archive a project; `repos`; the coordinator's own profile, model or effort; answering a worker's permission request; choosing a decision card; uploads and downloads.

Push and PR creation, issues and the record of them are in [github-tools.md](./github-tools.md): thread-only tools that act on the thread's own repository and branch with the host's `gh` login. Force exists only as `create_pr`'s leased `force` (beyond the thread's own branches the user is asked); merge and close exist only as the thread's `merge` and `close` tools, which always ask (close on its own card, for any issue or PR of the repository).

Every tool of this server runs in a thread without an approval card: the thread's settings file allows the whole `mcp__tingly-projects` server and the thread's approval prompt answers any call that still reaches it (the coordinator's prompter does the same). Only the four tools that publish on GitHub can be opted out, per project; the reasoning and the probe are under Authorization in `github-tools.md`. A future tool that is irreversible must not rely on this blanket allow: it needs the approval rule above, and its own `ask` rule so that it wins over the allow.

## Decisions taken here and why

- **Service methods, not "MCP calls the local HTTP API".** An extra hop, an auth path and a second error mapping, and the standalone and embedded hosts mount routes differently. The `Threads` methods are already the implementation.
- **Three verbs, not a state picker** (above).
- **Move all tools at once, with golden files as the safety net** (Step 3), instead of a piecemeal migration: the model sees the same schemas and answers, which two golden files prove.
- **Leave the two creation methods apart:** in-place folder sessions and branch-based worker threads are different enough that one entry point would hide the difference.
