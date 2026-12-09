# Thread liveness: background work keeps a thread alive

> Related: `background-tasks.md` (how tasks are shown), `thread-lifecycle.md` (statuses), `worker-loop.md`.

## Current state (before this change)

- A turn that ends while its process still runs background work (`run_in_background`
  Bash, subagents, Workflow, Monitor) settles the thread as `working` and *holds* the
  worker's report (`background.go`). Folder sessions flip idle/ready → working on
  `background_tasks_changed`.
- But: the concurrency slot was released at turn end, so such a thread did not count as
  running; `CheckStalled` only looked at `Running()` threads (a turn in flight), so a
  background-only thread was never watched; the held report was released after a fixed
  `HoldMax` (10 min wall clock) and release also set the status to idle/ready while tasks
  still ran; the engine capped every turn at 2 h wall clock (`turnTimeout`) even while it
  streamed.

## Timeout inventory

| What | Measures | Does | Now |
|---|---|---|---|
| engine `turnTimeout` (2 h) | wall clock since turn start | cancels the turn (failure) | **inactivity**: `Config.TurnIdleTimeout`, default 2 h of silence, negative disables; paused while an approval/question awaits the user, whether the engine's own prompter or a host's (Projects' `threadPrompter`, counted by `countingPrompter`) holds it |
| pool `IdleTimeout` (65 min) | since last Touch, only while session Idle | closes the process | unchanged; `keepAlive` touches sessions with live tasks every minute, process output touches too |
| coordinator pool `Hold` | whether threads depend on it | keeps it | unchanged |
| `HoldMax` (10 min) | since turn end | releases held report | **silence**: re-armed while the process shows life; release no longer marks the thread resting while tasks run |
| `HoldGrace` (15 s) | since last task ended | releases held report | unchanged |
| `StallAfter` (20 min) | max(row update, last event) | reports `stalled` once per quiet spell (no kill) | also uses the engine activity clock and covers background-only threads |
| `approvalTimeout` (5 min) | wait for a human answer | denies | unchanged: a user wait, not liveness |
| `BackgroundSlotIdle` (1 h, new) | silence of tasks holding a slot | gives the slot back (thread stays working, process untouched) | new safety net so a silent dev server cannot block a project forever |

Nothing kills a process or turn that shows life. The only kills left are inactivity-based.

## Rules

1. **Activity clock** (`agentboot/engine/activity.go`): every message the process emits
   (stream, tool calls/results, task output and notifications — all go through `record`),
   every message sent to it (Start, Inject) and every answered approval refreshes
   `Engine.LastActivity(session)`.
2. **Status**: a thread with live background tasks is `working`. We do not add a status
   value: every consumer (db, API, coordinator prompt, cards, board) switches on the
   enum, and "working with N tasks" is already shown by `Thread.running_tasks`
   (`N tasks` tag, "N background tasks running" subtitle). A distinct state would only
   duplicate that and fork every switch.
3. **Slots**: when a turn ends with tasks running, its slot is parked in `bgSlots`
   instead of released. A new message to that thread takes the parked slot (no second
   slot, no waiting behind itself). Tasks ending (`background_tasks_changed` with an
   empty set, also emitted when the process dies) frees it; a follow-up turn in flight
   frees it at its end. Silent for `BackgroundSlotIdle`: freed by `CheckStalled`.
4. **Ending**: when the tasks end the thread settles to its resting status; a held report
   is released after `HoldGrace` unless the follow-up turn replaces it (late task
   notification still starts that turn: the engine's unsolicited-turn path is unchanged).
5. **Stalled** is the same clock and is information only.

## Edge cases decided in review

- **No recorded activity** (engine restarted) reads as silent, never as alive: the silent-slot sweep and the held-report timer must not be defeated by a missing clock.
- **Slot without tasks**: the periodic sweep also frees a parked slot whose tasks are gone (thread deleted, process died without an end event reaching us).
- **Tasks end while a message arrives**: the settle-to-resting write skips a thread whose session has a turn in flight.
- **Host prompters**: a Projects approval can wait for days by design (auto-answer timers); it must not count as silence, so the engine counts pending host prompts (`countingPrompter`) and pauses the idle limit for them. Answering refreshes the clock.
- **Activity map** entries are dropped when a session's process terminates.
