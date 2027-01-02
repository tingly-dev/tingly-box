# Automation settings

> Status: **built** (2026-12-08). One **Automation** tab in project settings (after Basic;
> `ProjectSettingsDialog.tsx`, `AutomationTab`: the `AutomationCard`, then the
> Notifications card, under one save bar; 2026-12-23, moved out of Basic) groups
> what a project lets happen without the user and who is told. Related: [proposal-cards.md](./proposal-cards.md)
> (the card auto-start acts on), [thread-coordinator-channel.md](./thread-coordinator-channel.md)
> (`notify_coordinator`, the source of a request), [decision-card-source.md](./decision-card-source.md),
> [github-tools.md](./github-tools.md) (the GitHub approvals, which stay on their own tab).

## Why

The user asked for one place to switch automation: the coordinator and threads
answering their own questions, and new threads a thread asks for starting
without a click. Before, a thread's `notify_coordinator` ("this needs its own
thread") became a proposal card that waited until the user came back; a project
left to run overnight stalled on it. The existing automation was scattered: the
coordinator's auto-answer was only a picker in the conversation's composer
strip, the thread auto-answer only per thread, and the decision expiry sat in
"Thread defaults".

## The card

The tab follows Basic, including in project defaults (Automation and the
notification switches are both defaults, see [notification-settings.md](./notification-settings.md)).
`?settings=automation` and the old `?settings=notifications` select this tab. The two
answer selectors and decision expiry share one row on desktop and stack on
narrow screens. Save, discard and defaults actions apply to the whole tab.

One card, **Automation** ("自动化"), every row a short label (a few words,
2026-12-09: the user found a long label hard to read) with its explanation,
including when and how it acts, behind the ⓘ icon; one Save for the tab. Every switch that makes
something happen without the user is **off** for a new project and for a project
from before the setting.

| Row | Field | Values | Default |
|---|---|---|---|
| Coordinator auto-answer | `coordinator_auto_answer` (existing) | off, after 5 min, now, custom delay (1–60 min) | off |
| Thread auto-answer (new threads) | `thread_auto_answer` (new) | default (= after 5 min, what a project thread did before), off, after 5 min, now, custom | empty = before |
| Close unanswered decision cards | `decision_expiry_hours` (existing, moved here from Thread defaults) | 0 = never, 1–720 h | 0 |
| Auto-start suggested threads (自动启动建议的线程) | `auto_start_requests` (new) | a switch, nothing else to set | off |
| Auto-reopen resolved threads (自动重开已解决的线程) | `auto_reopen` (new) | a switch, nothing else to set; off, every reopen is a card ([thread-lifecycle-tools.md](./thread-lifecycle-tools.md)) | off |

The coordinator auto-answer is the same field the composer strip's picker
writes; both stay, the strip for a quick change while watching, the card for
setting the project up. Thread auto-answer is a default **copied** onto each new
thread (like model and permission mode, `pinThreadDefaults`); each thread's own
picker still changes it, and existing threads keep theirs. Its "default" keeps
today's behaviour rather than switching to off: changing what every project's
threads do on upgrade is not this change's call, and the row says what default
means.

## Auto-start of thread requests

### What the coordinator does

`propose_threads` takes an optional `requested_by`: the thread (#3 or id) whose
notify asked for the proposed threads. The prompt now says to pass it whenever a
thread asked, whether or not auto-start is on, so the card can always say who
asked ("Asked by #3"). With auto-start on, the settings block the coordinator
reads each changed turn says so and that the system decides; the coordinator is
not told to start anything itself. `start_thread` from a thread's words is still
refused by the prompt.

### What the server enforces (`autostart.go`)

After the card is posted, auto-start takes it only when all of these hold;
otherwise the card waits for the user as before, with the reason on it:

1. `auto_start_requests` is on.
2. `requested_by` names a thread of this project (not the conversation) that
   sent a `notify_coordinator` within the last two hours: the notify event in the
   conversation is the evidence, so the coordinator cannot attribute its own idea
   to a thread. A plan the coordinator makes up, or one the user asked to see
   first, never auto-starts.
3. The requesting thread was not itself auto-started (`origin = auto`): no chains.
   A thread started this way can still ask; its request waits on a card.

Then it fills free running slots (`max_running_threads`, the concurrency limit:
free = limit − running, and none while turns already wait in line) with the
card's proposals, in order (`fillFromCard`). It never queues a thread behind
others. What does not fit waits on the card (`held: busy`) and is tried again
in the next round:

- **When a slot frees.** The project's limiter calls `Threads.OnSlotFree` after a
  release (or a raised limit) leaves a slot free with nobody waiting; the
  coordinator gives its waiting cards a pass (`retryAutoStart`), oldest card
  first.
- **Every minute** (`Service.Start`'s tick, `RetryAutoStarts`), which also picks
  the waits up again after a restart and settles cards whose switch was turned
  off (`held: off`, left for the user).

One pass at a time (`Coordinator.startingAuto`), and a pass holds it until each
thread it started holds its slot (`Admission`), so two passes never count the same
slot. A waiting proposal the user dismissed, started by hand, or that a newer
instruction superseded is not started; once none is left the wait ends. A start that
fails (its base branch was deleted meanwhile, say) ends the wait too (`held:
failed`): it would fail on every pass, so the card goes to the user.

There is no daily cap (decided with the user, 2026-12-09: the switch is the whole
setting). What bounds it is the running limit, the notify the request needs, and
the no-chains rule.

A proposal that starts is started exactly like the user's Start (`startSuggestions`
with origin `auto`), and the card records it:

```jsonc
"requested_by": "<thread id>", "requested_by_seq": 3,
"auto_start": { "started": 1, "held": "" }   // held: busy (waiting for a slot) | chained | unverified | off | failed
```

The web card shows a line under its heading: "Started automatically — #3 asked,
and auto-start is on", "Waiting for a free running slot; it starts on its own",
or "Not started automatically: …" with the reason. Chats
get the usual settled restatement with "automatically" as the where (`msgcat.KeyRelayWhereAuto`). The tool
result tells the coordinator which proposals started and why the rest wait, so
its message to the user matches.

### What the new thread is told

Nothing extra is needed for approvals: the task reaches the thread as a message
from the coordinator (`fromThread(main)`), and a thread treats only the system's
quoted user words as approval. So an auto-started thread's task approves no
merge, push to a protected branch, delete or spend. Its transcript gets a system
line saying it was started automatically on #3's request, and its `origin` is
`auto` (the no-chains rule reads it).

## Considered and left out

| Candidate | Decision | Why |
|---|---|---|
| Auto-start the coordinator's own proposals | Out | `propose_threads` exists for "show me the plan first"; auto-starting it undoes the user's request. The coordinator already has `start_thread` for work it may start. |
| Auto-resolve a thread when its PR merges and nothing is left | Out | The prompt deliberately never resolves on a merge ("a merged PR alone does not mean the thread is done"); "nothing left" is a guess from git state, and resolving hides the thread. The coordinator already asks the user. |
| Auto-merge the base on PR conflicts | Out | It pushes to the user's branch; the GitHub approval groups and the conflict decision card are the place for it. `notify_pr_conflicts` and "threads may close PRs" stay on the GitHub tab, next to the approvals they belong to, instead of being duplicated here. |
| A daily or hourly cap | Out (first built, then removed with the user, 2026-12-09) | The running limit already bounds how much runs at once; a cap added a number to set and left requests stuck on cards once it was reached. |
| Notification settings | Out | No project-level notification switches exist beyond PR conflicts; IM delivery is the host's. |
