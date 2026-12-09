# AgentBoot: injecting messages and changing a session live (TEP #2114)

Two questions about a persistent Claude Code session, answered by running the
real CLI (`agentboot/claude/ref/live-control.md`, `.research/mid-turn-injection.md`):

1. Can a message join a turn that is already running? **Yes.**
2. Can model / mode / directories change without restarting? **Model and
   permission mode yes; directories only together with an approval.**

## 1. Message injection

`PersistentSession.Inject(ctx, prompt)` writes a user message while a turn is
Running. The CLI queues it and takes it up after the current tool call, in the
same turn: one `TurnCompleteEvent`, session state untouched.

- Idle → `ErrNoTurnInFlight` (it is a new turn: use `Send`). Closed →
  `ErrSessionClosed`. `Send` during a turn still returns `ErrTurnInFlight`;
  injecting is a different, explicit act, not a relaxation of turn-taking.
- A turn ending between the state check and the write leaves the message to
  start a turn of the agent's own; the pump already tracks those
  (`TurnStartDetector`), so nothing is lost or stuck.
- Returning means "written", not "read". `--replay-user-messages` would give a
  "taken up" marker but also echoes every message into the transcript, so it
  is left off; a UI should show an injected message as sent and let the
  model's next step make it visible.
- `Engine.Inject(id, prompt)` injects into the live turn and records the
  user message; `ErrNotInjectable` tells the host to `Start` a turn instead.
  Hosts that today refuse a message while busy can call it first.
- **When the model reads it** (measured against a request-logging mock,
  CLI 2.1.259, `.research/mid-turn-injection.md`): in the first model
  request that starts after the write, in the same turn. That is after the
  running tool call, after a pending approval is answered, after a
  foreground subagent returns; a request already streaming cannot change.
  Two messages written close together arrive as one.
- **Capability, declared by the agent.** A transport that reads input
  mid-turn implements `MidTurnInputEncoder` (Claude does). Without it
  `Inject` returns `ErrInjectUnsupported`, which `Engine.Inject` reports as
  `ErrAgentReadsBetweenTurns` (an `ErrNotInjectable`), so a host can say why
  the message waits. `Engine.Injectable(id)` says up front whether a
  message sent now would join the running turn.

## 2. Live control

`PersistentSession.SetModel` / `SetPermissionMode` send `set_model` /
`set_permission_mode` and **wait for the `control_response`**
(`ControlTimeout`, 10s). Mechanism: the transport implements
`ControlResponseDecoder`; the pump hands each response to the caller waiting
under its `request_id` and drops the ones nobody waits for (`Interrupt`,
`StopTask` stay fire-and-forget). A refusal is `*ControlRejectedError`; an
agent without the capability gives `ErrControlUnsupported`.

`ApprovalResponse.AddDirectories` answers a permission prompt with an
`addDirectories` permission update, scoped to the session. This is the only
live way to widen accessible directories; elsewhere it is `--add-dir` and a
restart.

### Engine: what restarts and what does not

`launchSignature` now covers every launch-time setting a resident process reads
once and cannot change afterwards. On each turn the engine compares the
signature the process was started with against the turn's options; a
difference evicts the process and reopens it with `--resume`, so the next turn
runs with the new settings and the conversation is kept. An unchanged
configuration never restarts it. Model, permission mode and the settings
file's permission rules are the exception: they are applied to the live
process (`applyLive`), and a change to them must never restart a process that
may be running background tasks. Any refused live change (refused, timeout,
no capability, or "back to the launch default mode", which has no name to
send) falls back to a restart, which picks the value up at launch: a failed
live change costs a restart, never a stale setting.

The signature (`agentboot/engine/turn.go`, `launchSignature`) is a
deterministic hash: env and tool lists are sorted, JSON object keys and struct
fields are ordered by `encoding/json`, and no time or randomness enters it. A
settings or MCP file is hashed by content, not only by path, because a profile
edit keeps the path.

Every `ExecutionOptions` field is classified below, and
`TestLaunchSignatureCoversEveryOption` (`agentboot/engine`) enumerates the
struct with reflection so a new field cannot be added without being classified.
`claude.CommonOptions` (what `Driver.buildArgs` hands the CLI) is checked the
same way.

| `ExecutionOptions` field | Effect of a change | Mechanism |
|---|---|---|
| `Env` | restart before next turn | signature (sorted) |
| `Entrypoint` | restart | signature |
| `Effort` | restart | signature (`--effort`) |
| `FallbackModel` | restart | signature (`--fallback-model`) |
| `MaxTurns` | restart | signature (`--max-turns`) |
| `AllowedTools`, `DisallowedTools` | restart | signature (sorted; `--allowedTools` / `--disallowedTools`) |
| `CustomSystemPrompt`, `AppendSystemPrompt` | restart | signature (`--system-prompt` / `--append-system-prompt`) |
| `MCPServers`, `MCPConfigPath`, `AdditionalMCPConfigPaths`, `StrictMcpConfig` | restart | signature (content hashed + `--mcp-config` / `--strict-mcp-config`) |
| `SettingsPath` | restart for the file's non-permission content | signature hashes everything except the live keys |
| `Sandbox` | restart | signature (mounts, runtime) |
| `PermissionPromptTool` | restart | signature; the engine fixes it to `stdio` for its web prompter |
| `Model` | live (`set_model`) | `launchState.model`, `applyLive` |
| `PermissionMode` | live (`set_permission_mode`); an empty mode (back to the launch default) restarts | `launchState.mode`, `applyLive` |
| settings `permissions` / `autoMode` | live (`apply_flag_settings`) | `liveSettingsKeys`, `applyLive`, `RefreshSettings` |
| `ProjectPath` | not a resident setting | the session's working directory, fixed for a thread; a different directory is a different session |
| `OutputFormat` | not a resident setting | `Runner.Open` normalizes it and rejects anything but `stream-json` instead of ignoring it |
| `Timeout` | per turn | bounds one turn, re-read every turn |
| `SessionID`, `Resume` | per turn | choose the session and how a turn relates to its history |
| `ControlMetadata` | not a resident setting | per-execution transport metadata read at Open |
| `Stderr`, `Store` | not a resident setting | output / lifecycle sinks |

`claude.CommonOptions` has two fields that do not come from `ExecutionOptions`:
`ContinueConversation` is per-agent config, and `Resume` is derived from
`SessionID`/`Resume`; both are per turn and not in the signature.

### A mode Claude Code cannot run (auto)

### A mode Claude Code cannot run (auto)

Claude Code runs `--permission-mode auto` as **default** mode, silently, when
the model has no auto mode (checked with CLI 2.1.259: `claude-sonnet-4-5`,
`claude-haiku-4-5`, `claude-opus-4-5` and older; the aliases `sonnet` / `opus` /
`haiku`, `claude-sonnet-4-6`, `claude-opus-4-6` and gateway names such as
`tingly/cc` have it). The only sign is `permissionMode` in the turn's
`system/init`. A live `set_permission_mode auto` is refused with
"auto mode unavailable for this model". Default mode asks for every edit, so a
thread set to auto looked as if its mode had no effect, and the refused switch
cost a restart that came back in default mode again.

The engine therefore treats this as a fallback, not a failure
(`modeFallback`, `checkInitMode`, `fallBack`): an init that reports `default`
for a launch in auto, or a refusal that says "unavailable", moves the process
to `acceptEdits` live, adds a system note to the transcript, and remembers
mode and model in `launchState.refused`. Later turns do not ask again, restart,
or repeat the note; a different model asks for auto again. Only the two named
conditions are handled: any other refusal still restarts, and a mode the
process reports differently on its own (plan mode left through ExitPlanMode,
the classifier's prompt fallback after repeated blocks) is left alone.
`permissions.disableAutoMode: "disable"` in any settings layer (the user's
`~/.claude/settings.json` included) has the same effect as an unsupported
model, so the transcript note names both causes.

Why Claude Code asks is on the prompt itself: `can_use_tool` carries
`decision_reason` (the classifier's words, e.g. "3 consecutive actions were
blocked") or `decision_reason_type: "rule"` (an ask rule matched); neither
means the mode itself requires the prompt. `ApprovalRequestEvent.Reason`
carries it, and Projects stores it in the approval event's `reason` (the web
card does not show it yet).

## 3. Composer: insert and next turn

What the two tools do when a message is sent mid-turn:

| | Claude Code | Codex |
| --- | --- | --- |
| Default | queue, drained into the model request at the next step boundary (after the running tool call); leftovers run as the next turn | queue as a follow-up for the next turn |
| Into the running turn | the default path itself (§1) | explicit per-message **Steer** (`turn/steer` with `expectedTurnId`), at the next step boundary |
| Edit before it goes | up-arrow edits queued messages | queued chip, can be promoted or removed |

Neither can cut a running tool call short: "now" always means "at the next
step". Only Stop does that. So there are two real intents, not three:
*change course in this turn* (insert) and *do this afterwards* (next turn).

Decided (YZ, 2026-10-19): the default is Claude Code's behaviour; the user can
choose the other at send time. Revised (2026-11-20): the two modes are named
for what they do, **insert** (default) and **next_turn**; "stop and send" is
dropped as a send mode (interrupting is the Stop button, which also hands
held messages back to the box). Decided by the user the same day: every
sender inserts by default, not only the web composer.

### Two axes: the message and the session

A message's state and the session's state are separate. "Stop and send" is not
a message state: it changes both axes at once.

**Message axis — which turn the message belongs to**

| Message state | Where it is | Actions |
| --- | --- | --- |
| Waiting | a chip above the composer (worker); a queue row above the composer, the event already in the transcript (coordinator) | Insert into this turn; Stop the current turn and send in a new turn; Edit and Remove (worker) |
| Current turn | written into the running turn (`injected: true`); a note "In the current turn — read at its next step (cannot be withdrawn)" until it is read | Send now (worker, only while the note shows) |
| New turn | starts a new turn of its own (stop-and-send, the turn ended before it was read, or a queued message's delivery) | — |
| Removed | worker only; the chip is marked removed and the text returns to the box | — |

"Unread/read" is the note, not a state: it disappears when a later tool result
or reply appears, and the user has nothing to do with it.

**Session axis — the current turn**

| Session state | Meaning |
| --- | --- |
| running | a turn is in flight |
| stopping | Stop requested; the turn ends keeping its partial reply and completed tool results |
| new turn / idle | the queue or the CLI carries on |

**Actions across the two axes**

| Action | Message axis | Session axis |
| --- | --- | --- |
| Insert into this turn | Waiting → Current turn | unchanged (running) |
| Stop the current turn and send in a new turn | Waiting → New turn | running → stopping → new turn |
| Send now | Current turn → New turn | running → stopping (Stop only; the message is not resent) |
| Remove | Waiting → Removed | unchanged |
| Stop button | Waiting → Removed / back to the box | running → stopping |

### What the actions do

- **Insert into this turn**: written into the running turn; the model reads it
  at its next step (after the running tool call). It never interrupts and
  cannot be withdrawn or moved to a new turn. If the turn cannot take it (the
  agent reads only between turns, no resident process, no turn), 409
  `ErrNotInsertable` and the message stays Waiting.
- **Stop the current turn and send in a new turn**: the same Stop (partial
  reply and completed tool results kept), then the message starts the new
  turn. If the turn already ended it starts one anyway (nothing to stop). A
  second click is 409 `ErrNotQueued`. If the new turn cannot start after the
  stop (the thread starts restarting in between), the stop stands and the
  clicked message is held again; the other held messages were never dropped
  (Stop keeps the queue since projects/.design/worker-loop.md Q3), so nothing
  needs handing back.
- **Send now** (worker, on a Current turn message while its note still shows):
  the plain Stop, no resend. Claude Code ends the interrupted turn and starts
  a new one with the queued message, which is read exactly once. The note is
  an approximation — it may have been read in a request the page has not seen
  — and the tooltip says so. Measured with CLI 2.1.259
  (`.research/mid-turn-injection.md`, `stop`): written at t=3.0 during a tool
  call, interrupted at t=4.0; a new `system/init` at 4.05, and the request at
  4.08 carried the message once. Host side:
  `TestStopAfterAnInsertLetsTheMessageBeReadInTheNewTurn`.
- Both Waiting actions are a single click with no confirmation; the tooltips
  state the consequence (no interrupt / cannot be withdrawn; interrupts /
  output kept).

### As built

- `POST /threads/{id}/messages` takes `mode` (`insert` default,
  `next_turn`). The old names `send` / `queue` are accepted as aliases (a
  page loaded before the rename); `stop_and_send` is refused (400).
  `DELETE /threads/{id}/queue/{qid}` takes a held message back.
- **Every sender inserts by default**: the web composer, IM chats
  (`Service.Send`, including bound chats) and the coordinator's
  `message_thread` all go through `SendWith` with insert; a relay keeps its
  coordinator note. `message_thread` tells the coordinator how it went
  ("sent into the thread's running turn" / "queued").
- Threads carry `insertable` (read live from `Engine.Injectable`, never
  stored, like `running_tasks`).
- **Fallback is honest.** An insert that cannot join (agent without the
  capability, turn still waiting for a project slot, one-shot turn, failed
  write) is held like next_turn. When the turn runs but the agent reads
  input only between turns, a transcript note says so. `insertable === false`
  only picks Enter's default (`next_turn`): the menu still offers **Insert**,
  and choosing it sends `insert`, which the server holds for the next turn —
  the frontend never disables the choice itself (revised 2026-12-02: the
  previous design greyed Insert out, which read as "cannot insert at all").
- A held message is a `queued` thread event (`held`, then `sent` or
  `removed`); it becomes a `user` event only when its turn starts. A thread's
  queue is saved in the worker inputs ledger whenever it changes, so held
  chips survive an app restart and are sent, in order, after the next start
  (Projects `worker-loop.md` Q2); stray chips with no saved entry are marked
  removed (`Recover`).
- **Forcing a held message in now.** `POST /threads/{id}/queue/{qid}/insert`
  takes a held message out of the queue and writes it into the running turn
  with the same `Engine.Inject` a send-now insert uses, records it as
  `injected`, and marks the chip `sent`. It is idempotent: a second click
  finds nothing and answers 409 (`ErrNotQueued`). When the turn cannot take it
  (an agent that reads only between turns, no resident process yet, no turn)
  it answers 409 (`ErrNotInsertable`) and the message stays held; the page
  shows why on the chip and lets the user retry. The chip offers the button
  only while the turn runs and is `insertable`. It never stops the turn:
  "now" is still the model's next step, and only Stop cuts a running request
  short. A held `/compact` is not a message (it runs as a turn of its own), so
  its chip carries `compact: true` and offers no Insert.
- A message that joined a running turn is a `user` event with
  `injected: true`; the page shows "In the current turn — read at its next
  step (cannot be withdrawn)" until a later tool result or reply of the main
  conversation appears. On a worker thread that note also offers **Move to a
  new turn** (below); the coordinator does not yet.
- **Stopping the current turn and sending in a new turn.** `POST /threads/{id}/queue/{qid}/interrupt`
  takes the chip out of the queue, stops the running turn with the same Stop
  path (the partial reply and completed tool results stay), and enqueues the
  message as an ordinary new turn, so it is answered right away; the chip
  becomes `sent`. It is idempotent (the chip can be taken once, then 409
  `ErrNotQueued`), and when the turn ends on its own first the message still
  starts a turn. The clicked message is taken before the stop and goes ahead
  of the other held messages, which keep waiting behind it (Stop keeps the
  queue since projects/.design/worker-loop.md Q3; **Clear** in the Waiting
  heading takes them all back into the box). Both chip actions are a single
  click; the tooltips carry the consequence.
- **Sending a current-turn worker message now.** While its "read at its
  next step" note still shows, the page offers **Send now**.
  It calls the ordinary Stop and does not resend: Claude Code ends the
  interrupted turn and starts a new one with the queued message, which was
  measured to be read once (`.research/mid-turn-injection.md`, `stop`, CLI
  2.1.259). The host records that unsolicited turn through the engine's turn
  tracking (`TestStopAfterAnInsertLetsTheMessageBeReadInTheNewTurn`). The note
  is an approximation — the message may have been read in a request the page
  has not seen yet — and its tooltip says so.
- **Coordinator (main thread).** Same two modes. `Coordinator.PostWith`
  with insert writes the message into the coordinator turn in flight
  (`coordinatorSessions.insert`, in the same trust envelope the queue uses,
  event id allocated first so the model can cite it) and records it as
  `injected`; no durable input is created, because the turn answers it. It
  falls back to the ordinary input queue when no turn has reached the model,
  for a compaction, a slash command, a paused/archived project, a turn that
  already ended itself with `no_update`, or an agent that cannot take it.
  - An insert makes the run a user turn (`adoptUser`): `no_update` is
    refused from then on and the reply streams, so a check-in started by a
    thread's report cannot swallow the user's message.
  - If the turn ends before reading it, Claude Code answers in a turn of its
    own with no run registered: `answerOutsideRun` keeps that reply as an
    assistant event (and hands it to `OnFinal`). The flag is cleared when
    that turn ends, when the insert fails, and when our next turn starts (a
    coordinator has no background tools, so it starts no other turn).
  - The page knows whether an insert would land: `coordinator_insertable` in
    the project detail and `insertable` in the `coordinator` event. It is
    republished when the turn starts, when the engine's resident process is
    actually registered (`Engine.Config.OnLive`, the moment `Inject` can
    land), and when the turn ends. Without the `OnLive` republish the event
    carried a stale `insertable=false` for a fresh process's whole first
    turn, so "Insert" looked impossible until a page reload re-read the
    live value; worker threads republish the same way.
  - Decision answers (`Choose`) still go through the input queue.
  - **Forcing a queued coordinator input in now.**
    `POST /projects/{id}/coordinator/queue/{eid}/insert` writes a waiting
    user message into the running turn with the same `insertEvent` a send-now
    insert uses, marks its `coordinator_input` done so the queue does not run
    it again, and republishes `coordinator` with the remaining queued event
    ids. It is idempotent (a second click is 409 `ErrNotQueued`) and honest
    when the turn cannot take it (409 `ErrNotInsertable`; the message stays
    queued). A per-project lock serialises it with the queue's claim, so a
    message is never delivered twice. The page lists the queued user messages
    above the composer (from `coordinator_queue` on the project and `queued`
    on the `coordinator` event), each with Insert into this turn while the turn is
    `insertable`.
  - **Interrupting the coordinator turn for a queued input.**
    `POST /projects/{id}/coordinator/queue/{eid}/interrupt` stops the running
    turn with the user's own stop (`StopTurn`: the partial reply and completed
    tool results stay, nothing needs recovery) and promotes the input ahead of
    earlier ones, so the queue answers *this* message in the fresh turn
    instead of the next message sent before it. It is idempotent (409
    `ErrNotQueued` once the input is claimed or handled) and falls back to
    just waking the queue when no turn runs. The promotion is a `created_at`
    update on the pending input, done under the same per-project lock the
    queue claims under.
- Composer: Enter = insert (button tooltip says so while a turn runs); a
  menu on the send button and Alt+Enter give "send after this turn"; with no
  choice `mode` is left off (insert), except that `insertable=false` makes
  Enter send `next_turn` directly. The menu itself always offers both modes.

## Not done

- **Reply to an insert the turn never read** (narrow race: the turn ends
  between the write and its next request). Claude Code answers in a turn of
  its own with no run and no tool turn: its text is kept, but coordinator
  tools refuse ("No coordinator turn is active") and usage is not tallied.
  Fix: register that unsolicited turn as a run with a tool turn.
- **Stop-and-send for an inserted coordinator message.** The action exists for
  worker threads only. In the coordinator the same Stop leaves the queued
  message answered in an unsolicited turn with no Projects tools (the item
  above), so offering it there would be half-working. Add it once that turn is
  registered with a tool turn.
- **Inserted coordinator messages are not durable inputs.** If the turn
  fails or the app restarts, the turn's input is recovered but the inserted
  message is not replayed. Fix: record it as a coordinator input marked
  handled by the turn it joined, recovered with it.
- **Repeated "cannot take a message" notes.** For an agent that reads input
  only between turns, every insert (the default for chats and relays too)
  adds the note again. Fix: once per turn. No production agent has this today.
- Directories chosen outside a permission prompt still restart.
- `set_max_thinking_tokens`, MCP control requests: the CLI has them, nothing
  in AgentBoot needs them yet.
