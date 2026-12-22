# Project schedules: a prompt sent to the coordinator at fixed times

> Status: implemented (v1). Settings tab **Schedule** of a project.

A schedule is a configured *cron expression + prompt*: when the time comes,
the prompt is sent to the project's coordinator as a normal user message.
It is a reminder/automation on top of the existing conversation, not a new
agent and not a thread.

## Data model

A new table `schedules` (one row per entry, project-scoped):

| field | meaning |
| --- | --- |
| `id`, `project_id` | identity |
| `prompt` | the message sent to the coordinator |
| `cron` | standard 5-field cron in the entry's zone |
| `timezone` | IANA zone the cron is interpreted in |
| `enabled` | paused entries keep their row but never fire |
| `next_run_at` | UTC instant of the next fire; the scheduler's index |
| `last_run_at`, `last_status`, `last_error` | last result (`ok`, `skipped`, `failed`) |
| `last_skipped` | occurrences collapsed into the last fire (missed catch-up) |
| `running_at` | lease of the instance executing it now; empty when idle |
| `created_at`, `updated_at` | |

Why a table instead of a JSON column on `projects` (the usual preference for
short per-thread lists): the scheduler is a cross-project query ("every enabled
row whose `next_run_at` is due"), and runtime state (`next_run_at`, `last_*`)
changes on every fire. A JSON column would make every instance read and rewrite
whole project rows on each tick and still need a scan. The scheduler's needs
justify the table.

Instants (`next_run_at`, `last_run_at`, `running_at`, `created_at`,
`updated_at`) are stored UTC per `.design/time-and-timezone.md`; comparisons in
SQL use `unixepoch(...)`, never text ordering.

## Cron and timezone

- Standard **5-field** cron: minute hour day-of-month month day-of-week.
  `*`, numbers, ranges, lists, steps, month/weekday names and the usual
  descriptors (`@hourly`, `@daily`, …) are accepted (robfig/cron's standard
  parser). Six-field (seconds) and `@every` are **not** in v1.
- Each entry has an explicit IANA `timezone`, and it is **required**: the
  settings API and the coordinator tool both reject an empty one, so the
  server's local zone is never an implicit input. The cron is evaluated in that
  zone; `next_run_at` is stored as UTC. The settings UI sends the browser's
  zone.
- **DST.** `schedule.Next(t.In(zone))` (robfig/cron) is used:
  - a wall time that does not exist (spring forward) is skipped — a `30 2 * * *`
    entry does not fire that day;
  - an ambiguous wall time (fall back) occurs twice in UTC. The scheduler fires
    the first (daylight) occurrence and passes the occurrence it just fired to
    `NextScheduleRunAfter`, which skips the repeated wall time, so a `30 1 * * *`
    entry runs once that day, not an hour apart twice.

## Scheduler

- Lives in the project runtime (`Service.Start`), one loop per process. It
  ticks **immediately** (the startup catch-up), then computes the earliest
  `next_run_at` among enabled, unleased entries and sleeps until it — capped at
  **60s**. The cap bounds how long an entry added or edited by another process
  (or a clock change) can hide, without making minute-granular schedules late.
  It recomputes the wait after every wake; cron stays at 1-minute grain, so an
  idle loop wakes at most once a minute rather than spinning.
- **Single instance even with several processes on one database:** before
  running a row the tick claims it with one conditional `UPDATE` of
  `running_at` (only if due, enabled and not currently leased). Only the
  winner runs it. The lease expires after 15 minutes, so a crashed run is
  retried later instead of being stuck; a `running_at` left behind is never
  treated as a success.
- Rows due in one tick run **serially**, ordered by project then due time. The
  coordinator takes one turn at a time per project anyway; serial keeps a burst
  of entries from interleaving.

### Missed runs

If the app was closed while one or more times passed, the entry fires **once**
at the next tick and `next_run_at` is recomputed from now. Earlier missed
occurrences are *not* replayed: repeating a stale instruction N times is worse
than sending it once. `last_skipped` records how many were collapsed (capped at
100 so a long downtime with a minute cron cannot stall a tick), and the card
shows it. This is the recommended policy; skipping everything until the next
future time is the alternative, rejected because a daily morning brief missed
by a reboot would stay silent for a whole day.

## Trigger semantics

- The prompt is posted with `Coordinator.Post`, exactly like a user typing in
  the conversation, with `Source=schedule` (and the schedule id in
  `SourceRef`). The coordinator sees it as a principal instruction and answers
  in the conversation; the event carries the schedule as its audit trail.
- **Coordinator busy: queue, do not skip.** `Post` already queues behind the
  running turn and the coordinator drains its queue in order. Dropping the
  prompt would lose the instruction silently; queueing is the coordinator's
  normal behavior. The recorded status is `ok` once the message is accepted
  into the queue.
- A paused or archived project is `skipped` (with a readable reason), because
  `Post` refuses it; a send failure is `failed` with the error.
- A fire never writes into a thread, only the coordinator conversation.

### Run now

Each entry in the Schedule tab has a **Run now** button
(`POST /projects/:id/schedules/:scheduleId/run`, `Scheduler.RunNow`). It fires
the entry once through the same runner as a scheduled fire, under the same
`running_at` lease (claimed whatever the entry's next run or switch, so a
paused entry can be run by hand too), and records the result as the last run.
Its next run, switch, cron and version stay as they are. A live lease (a
scheduled or manual run in flight) refuses it with 409, so the two cannot
overlap. An entry that is already due when it is run now is fired as that
occurrence and moves on to its next run, so the scheduler does not send the
same prompt again right after. The button is disabled while a run it started
is in flight, and the result shows as a toast and on the entry's last-run line.

## Coordinator tools

The coordinator gets three tools; there is deliberately **no delete tool** —
removing an entry stays a human action in the settings card.

- `schedule_list` (read-only): id, cron, timezone, prompt summary, enabled,
  next run and the current version.
- `schedule_create`: prompt, cron and timezone (all required), optional
  enabled; answers with the id, version and the next run in the entry's zone.
- `schedule_update`: id and version (required), optional prompt, cron, timezone
  and enabled. `enabled` *is* the on/off switch; there is no separate
  enable/disable tool, and the schema has no `action` or delete field.

All three are `CoordinatorOnly` (`tool_server.go` filters them out of every
worker and folder session), so a thread's model never sees them. They are
`Strict`, so an unlisted argument (such as `delete`) is rejected.

These tools are the coordinator's only way to schedule. Claude Code's own
schedulers (`CronCreate`, `CronDelete`, `CronList`, `ScheduleWakeup`,
`RemoteTrigger`) are disallowed in its session: a job made with them lives in
the session (or in a `.claude/scheduled_tasks.json` nothing reads), the
session exits after its turn so it never fires, and the Schedule settings tab
never shows it. Before they were blocked, a coordinator whose
`schedule_create` call was refused fell back to `CronCreate` and told the user
the schedule was set.

- **Permissions.** The local web (the app owner) may write. An **IM group**
  write needs a **privileged** sender: the IM bridge records the sender's role
  on the message event at delivery time (`SourceRole`), and the tool refuses
  unless it is `privileged`. A role that cannot be determined is stored as
  `unknown` and **fails closed**; a direct IM chat (the paired owner) is not
  treated as a group. The origin carries the event's **kind**, so a turn the
  coordinator runs because a thread reported or a system notice started can
  read schedules but not write them, even from the web: a thread's output or
  repository content must not be able to talk the model into adding a schedule.
  Denials are logged as `project.schedule.denied`.
- **Audit.** Message events carry `source_role`, `source_group` and
  `source_actor`; a schedule stores `created_by`/`updated_by` (for example
  `im:telegram/group-1 actor:Ann (u-1) source:evt-1`) and the tool logs the
  project, actor, source event and coordinator session.
- **Optimistic update.** `version` starts at 1 and advances on every settings
  edit (not on scheduler runtime writes). `schedule_update` and the settings
  PATCH require the version read (a value of 0 is refused, not treated as "no
  check"); a stale one is refused instead of overwriting a newer edit. When an
  entry is edited while its run is in flight, the run's completion records its
  result but leaves the edit's `next_run_at` alone (it advances it only while
  the stored cron and zone are still the ones the run started with).

## Limits, permissions and injection

- Settings (web) keeps the same authorization as the rest of project settings:
  the local, single-user app. Coordinator writes from a group follow the role
  rule above.
- Limits: prompt ≤ 8000 characters (counted as Unicode code points, as the UI
  counts them), 50 schedules per project (the count is checked in the same
  transaction as the insert), cron ≤ 120 characters, timezone ≤ 64 and
  required, minimum gap between runs 1 minute. An expression that parses but
  can never match (for example February 30) is refused, not stored with no
  next run. A folder (no coordinator) cannot have schedules.
- The prompt is a normal principal message; there is no template expansion or
  shell execution. The source marker is what tells it apart from a typed
  message.

## Observability

- The settings card lists each entry with next run, last run/status, collapsed
  missed count and an enable switch.
- Each fire also appears in the project conversation (source `schedule`), which
  is the audit trail; schedule edits are audited by `created_by`/`updated_by`
  and the tool's log line. No separate event log in v1.

## Deferred

- Six-field/seconds cron, `@every`, and multi-value timezone rules.
- Per-project default timezone (v1 is entry-level; the UI defaults to the
  browser's zone).
- Multi-user permissions beyond the settings owner and the IM group role rule
  (for example per-user editing in a future multi-user host).
- Retry with backoff after a failed send; choose skip-vs-queue as a setting.
- Catch-up replay of every missed occurrence, and per-schedule notification
  routing.
