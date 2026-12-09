# AgentBoot primitives: from what we built to an agent runtime server

> Status: **accepted** (2026-12-09, decisions in §10); P1 in progress in
> stacked PRs. This document itself changes no product code.
>
> The user's request: sort out the primitives around agentboot and shape them
> into a server-like mode. It must support Claude Code and be able to plug in
> other agents later; the primitive design is the important part.
>
> The user's steer while this was being written (m:c5dfb6f4, m:36c1f392):
> "What matters is not copying, e.g. copying ACP. It is distilling the
> primitives from our own hands-on experience, and extending them, e.g. /btw,
> /next, skills and so on", "and the ones we may add in the future".
>
> So the document goes **bottom up**: §2 takes every primitive and extension
> we built and actually use, and says what problem it solved, what its
> contract is today and whether it is core or an extension. §3 reads the
> extension model off that inventory. §4 defines the small core. §7 tests the
> model against primitives we are likely to add. External protocols (ACP,
> MCP, the Agent SDK, Codex app-server) appear only in §6, to check for gaps
> and to describe a later bridge; they are not the base of the design.
>
> Related: [agentboot-refactor.md](./agentboot-refactor.md) (how the module
> got here), [agentboot-live-control.md](./agentboot-live-control.md)
> (insert, live model/mode), [slash-commands.md](./slash-commands.md)
> (`/compact`, context usage, `/btw`: where the capability pattern started),
> [claude-code-session.md](./claude-code-session.md) (persistent sessions,
> pool), [composer-skills.md](./composer-skills.md),
> [custom-composer-commands.md](./custom-composer-commands.md),
> [composer-input-history.md](./composer-input-history.md),
> `projects/.design/worker-loop.md` (one turn loop with role plugins),
> `projects/.design/thread-liveness.md` (#3062),
> `projects/.design/next-prompt-suggestions.md` (#3076),
> `projects/.design/automation-settings.md` (#3060),
> `projects/.design/thread-runtime.md` (sandbox).

## 0 Summary

1. **We already have a primitive-extension pattern; it is just not named.**
   Every live feature added since the refactor followed the same recipe: a
   neutral method on the session or engine, an *optional capability
   interface* on the agent's transport, an `Err…Unsupported` when the agent
   lacks it, the Claude mapping inside `agentboot/claude`, and a neutral
   transcript entry kind. `/compact`, context usage, `/btw`, insert, live
   model/mode, stop-task and prompt suggestions were all built this way
   (§2). The proposal makes that recipe the explicit extension model: one
   **extension descriptor** per feature, a **capability set** per agent, a
   **typed, open event log** (§3).
2. **The core is small and every piece of it was earned by a bug or a
   feature:** Session, Input, Turn, Event, Request (approval/question),
   Control, Task, Capability, Liveness (§4). Everything else (`/btw`, next
   prompt, skills, compact, cards, notify/report/cite, schedules,
   auto-answer, auto-start, held reports, input history) is an extension or a
   host feature on top.
3. **Our experience gave us six axes that describe any primitive** (§3.1):
   relation to the turn (claims / joins / beside / between / outside),
   persistence (durable / snapshot / ephemeral), direction, launch-time vs
   live vs restart, who answers, and fallback when unsupported. An extension
   descriptor is exactly a point on those axes, which is why new features
   plug in without touching the core.
4. **The biggest leak** is that `agentboot/engine` (the agent-neutral host
   API) imports `agentboot/claude` and type-switches on Claude messages
   (`engine/convert.go`, `engine/turn.go`). Moving that conversion into the
   Claude adapter, so the engine consumes neutral events, is the first real
   migration step and unblocks a second agent (§8). Projects itself never
   type-switches on Claude types but knows Claude through event-name
   strings, settings files, env, built-in tool names and session files
   (§1.7). The worst duplication is approvals: the engine's own pending
   requests are unused, and Projects rebuilt them with persistence, policy
   and timers; the core adopts Projects' shape.
5. **Only Projects hosts the runtime today.** IM chats reach agents as
   Projects threads; nothing else calls `Run`/`Open`/`Conductor`. So
   "server mode" has one real client now, which keeps the migration cheap.
6. **Transport:** keep the in-process Go API as the primary binding (it is
   what Projects uses, and through it IM). Define every core type as
   JSON-serializable with ids and a per-session sequence, so a local daemon
   with HTTP + SSE (the shape Projects' own live updates already use) is a
   thin binding, not a redesign. JSON-RPC over stdio only if we bridge to
   ACP (§5).
7. **ACP is a reference, not a base.** ACP v2 (fetched 2026-12-09) converged
   on several things we found the hard way (prompts accepted during active
   work, agent-initiated work, a background snapshot, compaction as an
   entity), which is good evidence our core is right. We have primitives it
   does not (side question, held vs inserted input, launch-signature restart,
   liveness clock, host tools with a trust envelope). A bridge (ACP agent
   behind our adapter, or our server exposed as an ACP agent) is a later,
   optional phase (§6, §8).
8. **Recommendation:** six phases, each shippable on its own; the first
   three change no behaviour (§9). Decisions and the one open question in §10.

## 1 Current state map

### 1.1 Layers today

```
 Hosts      Projects: threads, folder sessions, coordinator (Worker loop + Role);
            IM chats reach agents only as Projects workspace threads (remote/agent port)
            tingly-box cc / profile, cli/harness: find the binary, then exec claude themselves
               │ engine.Engine (two instances: threads, coordinator)
 ──────────────┼────────────────────────────────────────────────────────────────────
 agentboot/engine   sessions keyed by id; Start / Inject / Stop / Respond / Restart /
                    Release / Compact / SideQuestion / ContextUsage / StopTask;
                    transcript Entry → host Store; webPrompter or host Prompter;
                    background tasks; activity clock; launch signature + live apply
 agentboot/pool     resident processes: capacity, idle eviction, Hold
 agentboot (root)   AgentService (registry), Agent / PersistentAgent, Runner,
                    ExecutionHandle, PersistentSession, Conductor, StreamEvent,
                    ControlRequest + optional capability interfaces, session_control
 agentboot/claude   Driver (argv, env, settings, discovery), Transport (stream-json,
                    control_request/response), accumulator, Claude message model,
                    claude/session (~/.claude/projects JSONL, copy, "still open")
 process / protocol / history   exec or sandbox, JSONL codec, history reader
```

`agentboot/README.md` lists the public surface. The engine (`agentboot/engine/engine.go`
header) says it "drives Claude Code sessions for a host that shows them on a
page"; it owns no storage, writes to a host `Store` and never reads from it.

### 1.2 Lifecycle

| Operation | Today | Notes |
|---|---|---|
| start | `Engine.Start(id, dir, prompt, resume, launch)` → `begin` claims, records the user entry, `SetRunning`, runs the turn on a goroutine (`engine/turn.go:51`) | returns `false` when busy; no error value, the host requeues |
| one-shot | `AgentService.Execute` / `Run` → `ExecutionHandle` | inside the engine only: the fallback when the pool cannot open. No host calls `Run`/`Open`/`Conductor` directly any more (checked 2026-12-09; claude-code-session.md's `@cc` wiring is historical) |
| resident | `AgentService.Open` → `PersistentSession`, `pool.Pool`, `Conductor` reads for the process's life (`engine/resident.go`) | first turn goes through the driver's `InitialInput` |
| resume | `ExecutionOptions{SessionID, Resume}` → `--resume`; `NoInitialTurn` opens idle (side question); `EnvResumeInterruptedTurn` for a turn the app died in (`engine/turn.go:414`) | the agent owns the conversation file; we pin its id |
| fork / import | `claude/session.CopyLocalSession` (new id, rewrites `sessionId`, like `--fork-session`); `Engine.Release` frees a session for a terminal | Claude-file level, not an agent primitive |
| stop | `Engine.Stop` (cancel + `Interrupt` for unsolicited), `PersistentSession.Interrupt` | partial reply and finished tool results kept |
| restart | `Engine.Restart`, `Evict`; launch-signature change → evict + reopen with `--resume` | |
| settle | `TurnEnd{Err, Stopped, NotStarted, NotSent, Unsolicited}` via `OnTurnEnd`; Projects maps it to `outcome` (`projects/internal/project/worker_turn.go`) | NotSent = the agent started its own turn first |
| close | `Engine.Shutdown`, pool idle sweep, `SessionStateEvent{Terminated}` | |

### 1.3 Turns and events

- Wire: `protocol.Event` (JSONL) → `AgentTransport.Classify` → Message /
  Control / Terminal → `AccumulateMessage` → `MessageEvent{Raw: claude.*}`.
- `MessageEvent.Raw` is Claude's concrete type, by decision
  (refactor §8: "Claude-honest").
- `engine/convert.go` turns `claude.*` messages into `engine.Entry`:
  `""` (chat), `thinking`, `tool_use`, `tool_result`, `approval_request`/
  `_response`, `ask_request`/`_response`, `task`, `usage`, `compact`,
  `system`, `error`, `prompt_suggestion`. It dedupes tool uses, drops
  replayed assistant messages after compaction, attributes subagent entries
  (`Parent`), tallies usage per API call.
- `Entry` has no id and no sequence: the host Store assigns them (Projects'
  `thread_events`, `projects/internal/db/models.go:363`, kinds `user`, `assistant`,
  `tool_use`, …, `task`, `usage`, `command`, plus host-only kinds
  `decision`, `suggestions`, `report`, `thread_update`, `queued`, `file`).

### 1.4 Approvals and questions: two prompter paths

- **Engine prompter** (`engine/prompter.go`, `webPrompter`): records
  `approval_request` in the transcript and blocks until `Engine.Respond`
  (5 min). **No production host uses it**: only agentboot tests do.
- **Host prompter** (`Config.Prompter(id)`): the host answers in place of the
  engine, and every Projects turn uses this path. `threadPrompter`
  (`projects/internal/project/threads.go`) auto-allows Projects MCP tools and
  thread-scoped grants, decides `SendMessage` inline, and turns anything else
  into a persisted `EvApproval`/`EvAsk` card with auto-answer deadlines,
  answered by `Threads.Respond` from web, IM or relay. The same `wait` also
  serves approvals that are not Claude's: GitHub boundary crossings
  (`approval.go`) and the `request_permission` tool. The coordinator's
  `coordinatorPrompter` is static: MCP tools yes, everything else no,
  `AskUserQuestion` refused in favour of `request_decision`. With a host
  prompter, `Engine.Respond`/`AwaitingInput` have nothing to act on.
- Both are wrapped by `autoApprovePrompter` (only `bypassPermissions`) and
  `countingPrompter` (pauses the idle clock while a person is being asked,
  #3062).
- IM: Projects pushes its cards to bound chats through `agent.Outbox.Prompt`
  and takes answers through `agent.Chat.Answer`. Remote's `IMPrompter`
  still implements `agentboot.Prompter`, but nothing passes it to agentboot
  any more (it is used through `Prompt`/`SubmitDecision`): probably vestigial.
- Answer shape: `ApprovalResponse{Approved, UpdatedInput, Reason,
  AddDirectories}`, `AskResponse{…, Response, Selection}`.

### 1.5 Background tasks, liveness, suggestions

- Tasks: Claude `system/task_*` and `background_tasks_changed` → `TaskEvent`
  entries; `Engine.BackgroundTasks` (live set), `StopTask`,
  `ReadTaskOutput` (reads Claude's `/tasks/<id>.output` file).
- Liveness (#3062): one activity clock (`engine/activity.go`): process
  output, sent messages and answered approvals refresh it; turns end only
  after `TurnIdleTimeout` of silence; `keepAlive` touches pooled processes
  with live tasks. Projects parks slots and holds reports on the same clock.
- Prompt suggestions (#3076): `ExecutionOptions.PromptSuggestions` →
  `--prompt-suggestions` (probed with `--help`); `PromptSuggestionMessage` →
  `KindPromptSuggestion`; dropped when read inside a later turn.

### 1.6 Launch materialisation

`engine.Launch` (a host callback) returns `ExecutionOptions` per turn:
model, effort, permission mode, env (gateway base URL/key), settings path,
MCP config paths (the Projects MCP server's capability URL), allowed /
disallowed tools (CC built-ins that shadow Projects tools), system-prompt
append, `Sandbox` (`process.Sandbox`, bubblewrap today), `Entrypoint`,
`PromptSuggestions`. The engine splits settings into a restart part and a
live part (`launchSignature`, `liveSettings`, `applyLive`).

### 1.7 Where Claude leaks and what is duplicated

Gathered by reading the consumers on 2026-12-09 (paths under `projects/internal/project/` unless stated).

**Inside agentboot.** The host-facing `engine` imports `agentboot/claude`:
`engine/convert.go` type-switches on `*claude.AssistantMessage`,
`ToolUseMessage`, `ToolResultMessage`, `SystemMessage` (task subtypes),
`ResultMessage` (usage via `anthropic.Usage`); `engine/turn.go` reads
`claude.SystemSubtypeInit` (`checkInitMode`) and sets
`claude.EnvResumeInterruptedTurn`; `autoApproves` compares to
`"bypassPermissions"`; `TaskOutputFile`/`ReadTaskOutput` know Claude's
`/tasks/<id>.output` path. The neutral layer stops at `Runner`/`Transport`.

**In Projects** (no type-switches on `claude.*`; it switches on
`engine.Kind*`, but knows Claude through strings, files and flags):

| Area | Where | What Projects knows about Claude |
|---|---|---|
| Event names | `transcript.go:203,224`, `projects/internal/db/subagents.go:32,91-103`, `clip.go:33` | `task_notification`, `background_tasks_changed`, `task_started`…; tool names `Agent`, `Task`, `TodoWrite`, `Bash` |
| Session-id sniffing | `coordinator_session.go:127`, `transcript.go:42` | the `"claude code session "` prefix of a system note |
| Question answers | `threads.go:2765` | AskUserQuestion's `updated["answers"]` shape |
| Settings files | `threads.go:910-966,1373,1399`, `library_access.go`, `native_channel.go`, `git_access.go`, `permission_tool.go` | `permissions.allow/deny/ask`, `additionalDirectories`, `autoMemoryDirectory`, `autoMode.*`, `crossSessionInbound` |
| Env | `coordinator_session.go:344`, `sandbox.go:174`, settings handlers | `ENABLE_TOOL_SEARCH`, `CLAUDE_CODE_*`, `CLAUDE_CONFIG_DIR`, `ANTHROPIC_*` |
| Built-in tools | `coordinator_session.go:308,351`, `commands.go:68` | `CronCreate`, `ScheduleWakeup`, `SendMessage`, `ListAgents`, … denied; CC slash commands refused |
| Session files | `local_sessions.go:91`, `sandbox.go:208-245`, `layout.go`, `git.go:151` | parses CC JSONL itself; mounts `~/.claude/projects/<dir>`, `CLAUDE.md`, `.claude/skills|commands|worktrees` |
| Permission modes | `sessions.go:24`, `chat_commands.go:46`, `projects/internal/db/models.go:189` | the six mode strings, `/yolo` = `bypassPermissions` |
| Handoff to a terminal | `launch.go:224-236` | builds `claude --resume <sid> --model --effort` |
| Compaction | `commands.go:474`, `queue.go:128` | spells `/compact` (the engine call itself is neutral) |

**Elsewhere.** `tingly-box cc` (`internal/command/profile_launch.go`) and
`cli/harness/agent_exec.go` use only `claude.FindClaudeCLI`, then build
`--settings`/`--mcp-config` argv and exec `claude` themselves.

**Duplicated primitives.**

| Primitive | Copies |
|---|---|
| Pending approvals/questions | engine `webPrompter` + `Engine.Respond` (unused in production) vs `threadPrompter.wait` (pending map, persisted cards, timers, allow-for-thread memory) |
| Prompter implementations | `webPrompter`, `autoApprovePrompter`, `countingPrompter` (agentboot); `threadPrompter`, `coordinatorPrompter` (Projects); `IMPrompter` (Remote, unwired) |
| Turn outcome / status | engine `Store.SetCompleted/SetFailed/SetInterrupted` are no-ops in both Projects stores; outcome is re-derived from `TurnEnd` (`worker_turn.go`) |
| Usage tally | engine converter tallies per call; Projects `turnTally` tallies again |
| Session ↔ thread id | `sessionOfThread`/`threadOfSession` (`threads.go:458`) |
| Stall / idle | engine `TurnIdleTimeout` vs Projects `CheckStalled` (same clock since #3062, two consumers) |
| CC JSONL parsing | `claude/session` vs `local_sessions.go` |
| Claude settings assembly | three builders in `threads.go`, plus `profile_launch.go`, `cli/harness` |
| Input queue | thread queue vs coordinator ledger (worker-loop.md: being unified) |

**Takeaway.** The duplication is concentrated where the engine offers a
primitive whose shape did not fit the host (approvals: Projects needed
persistence, policy, timers and non-Claude approvals on the same card; turn
status: Projects needed the five-way outcome). The core in §4 adopts the
host's shape for both instead of keeping the engine's unused one.

## 2 Inventory: what we built, bottom up

Each row: the problem it solved in practice, its contract today, and the
verdict. **Core** = every agent backend must provide it for our hosts to
work. **Ext** = optional capability; hosts degrade when it is absent.
**Host** = lives entirely above the agent runtime (no agent involvement).

### 2.1 Session and turn

| Primitive | Problem it solved | Contract today | Verdict |
|---|---|---|---|
| Session with a pinned id, resumable | per-message CLI startup cost (claude-code-session.md §1); "session file in use" races | engine keyed by our id; `SessionID` + `Resume`; pool keeps one process per id | **Core** (Session) |
| Turn start / busy / requeue | messages lost or doubled when a turn was running | `Start` returns false if busy; host requeues | **Core** (Turn) |
| NotSent / unsolicited turns | coordinator stuck "interrupted/busy" (#2965/#2966): Claude starts its own turn after a background task, and our message never went in | `TurnStartEvent{Unsolicited}`, `TurnEnd.NotSent`, `OnUnsolicitedTurn` | **Core**: the agent may start work by itself |
| Stop / interrupt | users need to stop without losing the partial reply | `Stop` → cancel + `Interrupt`; turn ends `Stopped` | **Core** |
| Restart / evict / release | settings changes ignored by a resident process; terminal takeover of a session | `Restart`, `Evict`, `Release` (refuses while busy or tasks live) | **Core** (Session close/reopen) |
| Resume an interrupted turn after app restart | work silently lost or replayed twice | `EnvResumeInterruptedTurn`; host never replays an input whose result is unknown (`uncertain`) | Core rule: **never silently replay**; mechanism is Ext |
| Retry | failed turns | `Retry` (engine remembers last prompt) | Host |

### 2.2 Input into a running conversation

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| **Insert** (message joins the running turn) | users want to steer without stopping; Claude reads it at its next step | `PersistentSession.Inject`, `Engine.Inject`/`Injectable`; `MidTurnInputEncoder`; `ErrAgentReadsBetweenTurns` | **Core input mode** with a capability flag (`insert` may degrade to `next_turn`) |
| **Next turn** (held / queued chip) | "do this afterwards" | host queue, `EvQueued` (held → sent/removed), survives restart | Core input mode; queue is host |
| Stop-and-send, force-insert of a held message | change course now | `POST …/queue/{qid}/interrupt`, `/insert` | Host composition of Stop + Insert |
| **`/btw` side question** | ask beside the conversation without polluting it or waiting for the turn | `SideQuestionRequest` control (`side_question`), `SideQuestionProvider`, cancel via `ControlCancelRequestEncoder`; never claims a turn; reopens an idle process if needed | **Ext** (control op "beside the turn", ephemeral answer) |
| Attachments | send files and images | stored in the project's uploads dir, path referenced in the prompt text | today Host; future core needs typed input parts (§7) |

### 2.3 Session control

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Live model / permission mode | changing them restarted the process | `SetModel`, `SetPermissionMode`, wait for `control_response`; failure → restart fallback | **Ext** (live) with core fallback "restart with resume" |
| Live settings (permission rules) | GitHub grants without a restart | `ApplySettings` (`apply_flag_settings`, a bag of Claude keys) | Ext; should become `SetPermissionRules` |
| Auto mode unavailable | thread set to auto silently ran default | `checkInitMode`, `modeFallback` → acceptEdits + note | Claude adapter detail |
| `/compact` + context usage | long threads hit the window; users want to see fill | `Engine.Compact`, `CompactEvent`, `ContextUsage`; `Compactor`, `ContextUsageReader` | **Ext** (claims a turn; durable event) |
| `/clear` new session | fresh start keeping the thread | host rotates `SessionID` (`RotateThreadSession`) | Host (Session create) |
| Stop one background task | runaway dev servers | `StopTask` → `stop_task` | Ext (Task) |

### 2.4 Output beyond messages

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Tool call / result, thinking, subagent parent | a readable transcript; subagent output grouped | `Entry` kinds, `Parent` | **Core events** |
| Usage per turn, context fill | cost per thread; Claude's own cost is wrong behind a gateway | `KindUsage` / `TurnUsage` (tokens only) | **Core event** |
| Background tasks + live set | "is it still doing something?" | `TaskEvent`, `BackgroundTasks()` | **Core** (Task), since the agent can keep working after a turn |
| Liveness clock (#3062) | 2 h wall-clock kills of streaming turns; background-only threads never watched | `LastActivity`, `TurnIdleTimeout`, `countingPrompter` | **Core** (Liveness) |
| **`/next` prompt suggestion** (#3076) | the user's next step is often obvious ("run the tests") | launch flag; `KindPromptSuggestion`; ephemeral; dropped if a turn started since | **Ext** (between turns, ephemeral, launch-time, costs a model call) |
| Compaction entity | the transcript lost track of what was summarised | `KindCompact` | Ext event |

### 2.5 Approvals, questions, decisions

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Approval request / answer | tool permission | `ApprovalRequestEvent` → `Respond(ApprovalResponse)` | **Core** (Request) |
| Question (AskUserQuestion) | the model asks the user to choose | `AskRequestEvent` → `AskResponse` | **Core** (Request, kind question) |
| Engine vs host prompter | web needs a pending card; Projects needs policy (grants, auto-answer); the coordinator must deny all but MCP | §1.4 | Core: **Request answering is a policy chain** (host policy → timer → human) |
| `AddDirectories` with an approval | the only live way to widen access | `ApprovalResponse.AddDirectories` | Ext (answer extension) |
| Decision cards (`request_decision`) | the coordinator needs a structured choice, with a source (#2728/#2682 mix-up) | Projects MCP tool; answer comes back as a user message with a system-written envelope | **Host** (host tool + card) |
| `request_permission` tool | native permission prompts unreliable under auto mode | Projects MCP tool, executes on approval | Host |
| Auto-answer (#3060) | projects left overnight stalled on questions | host timer over the same Request (`thread_auto_answer`, `coordinator_auto_answer`) | Host policy on a core Request |
| Decision expiry | stale cards | `decision_expiry_hours` | Host |

### 2.6 Host-to-agent capabilities (tools) and channels

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Host tools via MCP | the agent must act through the host (GitHub, send_file, notify) with authorization | `MCPConfigPath` per session, capability URL bound to the thread; `DisallowedTools` for CC built-ins that shadow them | **Core** (tool injection) — MCP is the neutral seam all CLI agents share |
| notify / report / cite | threads need a channel to the coordinator with trust labels; reports must cite the user's words verbatim | `notify_coordinator` tool; report = last text + `NEEDS_INPUT:` trailer; system-attached quotes | Host (on tool injection + turn result) |
| Native cross-session messaging | — | disabled: no trust label, invisible turns (thread-coordinator-channel.md) | rejected; agent-to-agent goes through host tools |

### 2.7 Composer-side extensions

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Skills and the "/" menu (#3067/#3073) | users want `/review`, repo skills | host reads `SKILL.md` (project, repo, home, config), expands the body into the message; reserved names; per-project switches | **Host command** (prompt template); agent sees plain text — which makes it agent-neutral for free |
| Built-in commands `/compact`, `/clear`, `/btw`, IM `/stop`, `/yolo`, … | one vocabulary in web and IM | `parseCommand`, `remote/agent.Commands()` | Host command registry binding to core/ext ops |
| Input history (#3075) | recall earlier messages | pure client, derived from `user` events with web source | Host (needs events to carry `source`) |

### 2.8 Scheduling and automation

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Schedules | recurring prompts | cron row → coordinator input | Host (an Input with `source=schedule`) |
| Auto-start (#3060) | thread-requested threads waited for a click | host switch over proposal cards | Host |
| Held reports | a thread's report arrived while its background work still ran | host holds the report on the liveness clock | Host on core Task + Liveness |
| Slots | project concurrency | host limiter; parked while tasks run | Host |

### 2.9 Runtime binding

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Workspace (cwd, worktree, add-dirs) | threads in their own worktrees | `ProjectPath`; host builds worktrees | Core field (Session.workspace); building it is Host |
| Sandbox | untrusted agent | `process.Sandbox` → `sandbox/` runtime (bubblewrap) | Core field; runtime is pluggable already |
| Settings / env | gateway routing, profiles | `Launch` → env, settings file | Agent-specific *launch profile* (Ext per agent) |
| Session history files | list, import, "still open" | `history.SessionReader`, `claude/session` | Ext (agent-owned storage) |

### 2.10 What the inventory says

- The **core** is what every row above leans on: a session we name, inputs
  that either start a turn, join one or wait, turns that can also start on
  their own, a typed event stream, requests that block the agent until
  answered, controls, tasks that outlive turns, and one liveness clock.
- Every **extension** we added sits at a distinct point on a handful of
  axes (§3.1). That regularity is what the extension model formalises.
- Many features people think of as "agent features" are **host features**
  (skills, decision cards, notify/report/cite, schedules, auto-answer,
  auto-start, input history). They need nothing from the agent beyond the
  core plus host tools; a second agent gets them for free. Keep them out of
  the runtime.

## 3 The extension model

### 3.1 Six axes, read off the inventory

| Axis | Values | Examples |
|---|---|---|
| **Turn relation** | *claims* a turn · *joins* the running turn · *beside* (any time, no turn) · *between* turns · *outside* (no session needed) | Start, Compact · Insert · `/btw`, ContextUsage, StopTask · prompt suggestion · schedule, skills listing |
| **Persistence** | *durable* (transcript, replayed) · *snapshot* (latest value wins: task set, insertable, liveness) · *ephemeral* (live only: suggestion, btw answer, notice) | |
| **Direction** | host→agent control · agent→host event · agent→host request (blocks until answered) · agent→host tool call (MCP) | |
| **Change time** | launch-time (part of the launch signature) · live (control) · live-with-restart-fallback | `PromptSuggestions` · `StopTask` · `SetModel` |
| **Who answers** (requests only) | host policy · timer · human · engine default | grants · auto-answer · card · webPrompter |
| **When unsupported** | error (`Err…Unsupported`) · degrade (insert → next turn, live → restart) · emulate in host · hide in UI | |

These six cover every row in §2 and every candidate in §7. If a future
feature needs a seventh value on an axis, that is the moment to change the
core; a new feature that is a new *point* on the existing axes is an
extension.

### 3.2 Extension descriptor

One descriptor per extension, registered once, read by the engine (routing,
fallback), by hosts (UI, commands) and by a server binding (schema,
capability list):

```go
// Package agentboot/ext (proposed). Pure data plus codecs; no IO.
type Extension struct {
    Name    string // "side_question", "prompt_suggestion", "compact", …
    Version int    // bumped on an incompatible payload change

    Controls []ControlSpec   // host → agent operations it adds
    Events   []EventSpec     // event kinds it adds
    Launch   *LaunchSpec     // options it needs at process start, if any
    Commands []CommandSpec   // user-facing bindings (/btw, /compact, IM menu)
}

type ControlSpec struct {
    Name     string       // "side_question"
    Turn     TurnRelation // Claims | Joins | Beside | Between | Outside
    Request  any          // Go type; JSON schema derived for the server binding
    Answer   any
    Timeout  time.Duration
    Cancel   bool         // can the host withdraw it
    Fallback Fallback     // Error | Degrade(to) | RestartWithResume | Emulate
}

type EventSpec struct {
    Kind        string      // "prompt_suggestion"
    Payload     any
    Persistence Persistence // Durable | Snapshot | Ephemeral
    Scope       Scope       // InTurn | BetweenTurns | Session
    StaleWhen   StaleRule   // e.g. DropIfTurnStartedSince (suggestion)
}

type LaunchSpec struct {
    Option      string // key in ExecutionOptions.Extensions
    Signature   bool   // changing it restarts the resident process
    Probe       bool   // the adapter must check the binary supports it
}

type CommandSpec struct {
    Name     string   // "btw" — reserved; skills cannot shadow it
    Binds    string   // control or input mode it calls
    Surfaces []string // "web", "im"
}
```

The descriptor is **data about** a feature, not a plugin that runs inside
the engine: the behaviour stays in the agent adapter (wire mapping) and in
the host (UI, policy). That keeps the engine's turn rules (the hard part,
§2.1) in one place.

### 3.3 Capabilities

An agent adapter declares what it supports, per extension and per core
option:

```go
type Capabilities struct {
    Protocol   int                    // core protocol version the adapter speaks
    Core       CoreCaps               // Resume, Fork, Insert, AgentInitiatedTurns, Interrupt, Tasks, ToolInjection(MCP), Sandbox
    Extensions map[string]ExtSupport  // "side_question": {Version:1, Level: Native}
}
type ExtSupport struct {
    Version int
    Level   Level // Native | Emulated | Unsupported
}
```

Today this information is spread over Go interface assertions
(`MidTurnInputEncoder`, `ControlResponseDecoder`, `SideQuestionReader`,
`Compactor`, …) and a `--help` probe. Keep the interfaces as the
*implementation* mechanism inside the module; add `Capabilities()` as the
*reported* view so hosts and a server client can ask once (today the
coordinator learns `insertable` only by polling `Engine.Injectable`).
Capabilities can depend on the binary version and the model (auto mode
exists for some models only), so they are per session, refreshed at launch
and when the agent reports a change (`system/init`).

### 3.4 Typed, open events

- The event union is **open by kind**: core kinds are fixed; extension kinds
  are namespaced by the extension name (`prompt_suggestion`,
  `compact`, later `plan`, `checkpoint`). A client that does not know a kind
  ignores it; a durable unknown kind is still stored and replayed.
- Each event carries `persistence`, so the server knows whether to log it,
  keep only the latest per key (snapshot), or fan it out live only.
- Payloads are additive within an extension version.

### 3.5 Commands registry

Users reach primitives through commands. One registry, shared by web and IM
(today: `parseCommand` in Projects and `remote/agent.Commands()`), with
three kinds of entries:

| Kind | Example | Resolves to |
|---|---|---|
| built-in | `/btw`, `/compact`, `/stop`, `/clear` | a core or extension control (`CommandSpec.Binds`) |
| skill / custom | `/review`, repo skills | a prompt template, expanded by the host, sent as a normal input |
| agent-native | Claude's own `/model`, `/init` | refused or passed through per `unsupportedCommands` |

Built-ins are reserved names; skills cannot shadow them. A command whose
extension the session's agent lacks is hidden (or shown disabled with the
reason, per the UX rule "say why").

## 4 The core

Nine primitives. Each line says what earned it a place.

```
 Session ── has ──> Inputs (queue)       Turns ──> Events (ordered log)
    │                    │ mode: start|insert|next_turn         │
    │                    v                                       ├─ Requests (approval|question) ── answer
    ├─ Capabilities      Turn (solicited | agent-initiated)     ├─ Tasks (outlive turns) ── snapshot
    ├─ Workspace+Sandbox                                         └─ Liveness ── snapshot
    └─ Controls (interrupt, stop_task, close, + extensions)
```

| Primitive | Operations | Earned by |
|---|---|---|
| **Session** | create(agent, workspace, sandbox, launch profile) · resume(agent_session_ref) · fork(optional cap) · close · release | pinned ids, resume, release-to-terminal |
| **Input** | submit(parts, mode, source, idempotency_key) → accepted(input_id, disposition) · withdraw (held only) | insert vs next turn; NotSent; never-replay rule; input history needs `source` |
| **Turn** | (started by an Input or by the agent) · interrupt · outcome | unsolicited turns, NotSent, stopped-with-partial |
| **Event** | ordered per session: `seq`, `turn_id`, `kind`, `persistence`, payload | transcript, replay, background output between turns |
| **Request** | agent→host (or host-raised: a host tool's own approval): `request_id`, kind approval/question, payload, deadline, state pending/answered/expired (persisted, survives reconnect) · answer(request_id, answer, by: policy/timer/human) | approvals, AskUserQuestion, auto-answer, AddDirectories; Projects' `threadPrompter` already has this shape and the engine's `webPrompter` did not, which is why the engine's went unused |
| **Control** | host→agent: name, args → answer or `unsupported`/`rejected`/`timeout` | interrupt, stop_task, set_model, side_question, compact, context_usage |
| **Task** | snapshot of background work: id, type, parent call, status, last activity · stop | `background_tasks_changed`, held reports, slots |
| **Capability** | §3.3 | insertable, mode fallback, probed flags |
| **Liveness** | last_activity, idle limit, waiting_on_human | #3062 |

### 4.1 Input dispositions

`submit` answers with exactly one disposition, so a host never has to guess:

| Disposition | Meaning | Today |
|---|---|---|
| `started` | it started a turn | `Start` true |
| `inserted` | joined the running turn (read at the agent's next step; cannot be withdrawn) | `Inject` ok |
| `held` | waits for the next turn (asked for, or insert not possible; `reason` says why) | `EvQueued`, `ErrAgentReadsBetweenTurns` |
| `not_sent` | the agent started its own turn first; the server holds it, does not drop it | `TurnEnd.NotSent` |
| `rejected` | refused (session closed, invalid) | errors |

The held queue lives in the server (today: Projects' queue and the
coordinator ledger, two copies per worker-loop.md). The inbox's *policy*
(slots, roles, which inputs to coalesce) stays in the host.

### 4.2 IDs and ordering

- `session_id`: ours, stable across processes and restarts. The agent's own
  conversation id (`agent_session_ref`, Claude's `--resume` id) is a
  separate field: `/clear` and import rotate it, not ours.
- `turn_id`: server-assigned at turn start (also for agent-initiated turns).
- `input_id`: server-assigned; the client may add `idempotency_key` so a
  retried submit never inserts twice (the "never silently replay" rule).
- `request_id`: the agent's id, namespaced by session.
- `seq`: one monotonic counter per session over *all* events, durable and
  snapshot. It is the only ordering clients rely on. Wall-clock timestamps
  are informational (`server-clock.md`).
- Message ids: assistant/tool events carry the agent's message id and tool
  call id when it has them (needed for checkpoints and rewind, §7).

### 4.3 Persistence: what the server stores, what the agent owns

| Owner | Data |
|---|---|
| Agent | its conversation (Claude's JSONL), prompt cache, task output files, compaction summaries |
| Server (runtime) | session record (ids, workspace, launch profile, capabilities), the event log (durable kinds), the latest snapshots, held inputs, pending requests |
| Host | everything product-shaped: threads, projects, cards, reports, schedules, settings, policies |

Today the engine stores nothing and the host Store does everything; in
server mode the runtime keeps the log so a client can reconnect without the
host. Phase P3 adds a runtime log behind the existing `Store` interface, so
Projects can keep its `thread_events` as the store (no second copy) while
other hosts get a default SQLite one.

The server **never** replays the log into the agent. Continuity across a
process restart is the agent's resume; if the agent cannot resume
(capability absent), the session is closed with that reason rather than
replayed as text.

### 4.4 Reconnect and replay

- `subscribe(session_id, after_seq)` returns: current snapshots (tasks,
  liveness, capabilities, pending requests, held inputs, turn state), then
  durable events with `seq > after_seq`, then live events.
- Ephemeral events are never replayed (a suggestion after a reload is
  phase-2 in #3076 for this reason); if one must survive a reload it is a
  snapshot (latest per key), not a durable event.
- Pending requests are part of the snapshot, so an approval survives a
  reconnect (today Projects re-reads `approval` events with no answer).

### 4.5 Backpressure

- The agent's stdout is always read at full speed into the log (a stalled
  reader blocks the CLI: the Conductor exists for this, `conductor.go`).
- Each subscriber has a bounded buffer. A slow subscriber is dropped with a
  `resync(after_seq)` marker and reconnects from its cursor; the log is the
  buffer, so nothing is lost and no subscriber slows the agent.
- Text deltas may be coalesced for slow subscribers; durable events never.

### 4.6 Error model

Errors are codes, not strings. Today's sentinel errors map one to one:

| Code | Today |
|---|---|
| `busy` | `engine.ErrBusy`, `ErrTurnInFlight` |
| `no_turn` | `ErrNoTurn`, `ErrNoTurnInFlight` |
| `not_insertable` (+ `reason`) | `ErrNotInjectable`, `ErrAgentReadsBetweenTurns` |
| `unsupported` (+ capability) | `ErrControlUnsupported`, `ErrInjectUnsupported`, `ErrSideQuestionUnsupported`, `ErrCompactUnsupported`, `ErrContextUnsupported` |
| `rejected` (+ agent message) | `*ControlRejectedError`, `*CompactFailedError` |
| `unknown_request` | `ErrUnknownRequest`, `ErrUnknownRequestID` |
| `session_closed` / `terminated` (+ process failure, stderr tail) | `ErrSessionClosed`, `SessionTerminatedError` |
| `not_sent` | `ErrNotSent` |
| `timeout` | `ControlTimeout`, `SideQuestionTimeout` |

A turn's **outcome** is separate from errors: `done`, `stopped`,
`failed(error)`, `not_sent`, `not_started` (today `TurnEnd` +
`worker_turn.go` `outcome`).

### 4.7 Versioning

- One integer core protocol version; adapters and clients state theirs.
- Each extension has its own version (§3.2). A client asks for the versions
  it understands; the server only emits kinds the client accepted or marks
  them `unknown` (client ignores).
- Agent binary versions are an adapter concern (Claude `--help` probe,
  `agentboot/claude/cli_flags.go`), surfaced through Capabilities, never through the core
  version.

## 5 Transport and shape

| Shape | Fit | Cost | Verdict |
|---|---|---|---|
| **In-process Go** (today: `engine.Engine`) | all current hosts are in the same binary; lowest latency; tests via `enginetest` | none | **Primary.** Keep. |
| **Local daemon, HTTP + SSE** | `tingly-box` already serves HTTP and Projects already streams over SSE (`live-updates.md`); browsers and IM bridges reach it; OpenAPI/swagger codegen exists | a binding layer, auth (reuse the server's), cursors | **Second binding (P4)**, when a consumer outside the process needs it |
| WebSocket | bidirectional; one connection | another stack beside SSE; proxies (Caddy lab) | Not needed: requests are answered with POST, events flow by SSE |
| JSON-RPC 2.0 over stdio | how ACP, MCP and Codex app-server talk to editors | a second framing | Only for an ACP bridge (P6) |

Rule for all bindings: the Go types are the source of truth, JSON-serializable,
with the ids of §4.2; a binding adds framing and auth, never semantics.

## 6 External protocols: reference only

Used to check for gaps and to plan a bridge. Facts about ACP were fetched
from agentclientprotocol.com on 2026-12-09 (v1 overview, the `llms.txt`
index, v2 prompt lifecycle); Codex app-server facts come from
agentboot-live-control.md §3 and agentboot-refactor.md §12. Treat details as
"to be re-checked before a bridge".

| Our primitive | Claude stream-json (today) | ACP (v1 stable, v2 preview) | Codex app-server | MCP |
|---|---|---|---|---|
| Session create / resume | `--session-id` / `--resume` | `session/new`, `session/load` (v1), `session/resume` (stabilized), `session/close`, `session/list`, `session/delete` | `thread/start`, `thread/resume` | — |
| Fork | `--fork-session` | RFD only | `thread/fork` | — |
| Input start / insert / held | user message; mid-turn write is read at the next step | v2: `session/prompt` accepted any time, returns on *insertion*; held prompts inserted in order; `idempotencyKey` | `turn/start`; `turn/steer` (`expectedTurnId`) | — |
| Agent-initiated turn | `system/init` without our message | v2: foreground work may start with no prompt | — (to check) | — |
| Turn end | `result` | v2: `state_update{idle, stopReason}` | `turn.completed` | — |
| Approval | `can_use_tool` control request | `session/request_permission` (allow/reject once/always) | `…/requestApproval` | elicitation |
| Question | AskUserQuestion via `can_use_tool` | `elicitation/create` | — | elicitation |
| Background tasks | `task_*`, `background_tasks_changed` | v2: `background` list in `state_update`; `tool_call/cancel`, `terminal/cancel` | — | — |
| Subagents | `parent_tool_use_id` | v2: `subagent_update`, child sessions | — | — |
| Compaction | `compact_boundary`, `status` | v2: `compaction_update` entity | compaction (Responses) | — |
| Usage | `result.usage` | v2: `usage_update{used,size,cost}` | `turn.completed` usage | — |
| Side question (`/btw`) | `side_question` control | **none** | none | — |
| Prompt suggestion (`/next`) | `prompt_suggestion` | RFD only | — | — |
| Liveness / idle clock | — (we derive it) | v2 `state_update` snapshot (no clock) | — | — |
| Host tools | `--mcp-config` | `mcpServers` in `session/new`; MCP-over-ACP RFD | MCP config | **is** the tool protocol |
| Client-side fs / terminal | — | `fs/*`, `terminal/*` (client capabilities) | — | — |
| Plan | TodoWrite tool, plan mode | `plan` / `plan_update` | plan updates | — |
| Live model / mode | `set_model`, `set_permission_mode` | `session/set_mode`, config options (`model_config`) | per turn | — |

What this says:

- **Our core holds up.** ACP v2 moved to the same model we arrived at:
  prompts accepted while work runs (our insert/held), agent-initiated work
  (our unsolicited turns), a background snapshot (our task set), compaction
  as a timeline entity, a state snapshot on resume. We should not reshape
  anything to match ACP.
- **Gaps on our side worth taking as ideas** (not shapes): an idempotency
  key on submit (§4.2), `replay_complete` after a resume replay (our
  subscribe returns snapshots then log; same idea), session list/delete as
  runtime ops, plan as an event kind (§7).
- **Gaps on their side** are exactly our extensions: side question,
  next-prompt suggestion (RFD), launch-signature restart, liveness, held vs
  inserted dispositions, the trust envelope on host tools. A bridge carries
  them as `_meta` / `_`-prefixed custom methods, which ACP allows.
- **Bridge direction**, if we ever do one: (a) *ACP agent behind our
  adapter* lets us run Gemini CLI or any ACP agent as a second backend
  (adapter maps `session/update` → our events); (b) *our server exposed as an
  ACP agent* lets editors like Zed drive our sessions. (a) is the useful one
  for "other agents later"; (b) has no user asking for it.

## 7 Future primitives: does the core hold?

For each likely addition: how it plugs in (axes of §3.1), and whether the
core changes. Two candidates force core decisions, and they are taken now so
nothing changes later: **typed input parts** and **stable message ids**.

| Candidate | Plugs in as | Core change? |
|---|---|---|
| **Workflow / pipeline runs** (CC Workflow, multi-step scripts) | Task with `type=workflow`, child tasks by `parent`; progress as task events (snapshot); stop = `stop_task`; no mid-run human input today (cc-workflow-in-threads-probe) — if it gains one, it is a Request | No: Task already has type + parent |
| **Plan mode** | permission mode value (exists); `plan` event kind (snapshot per session: the current plan); `ExitPlanMode` is an approval Request with `kind=plan` and the plan as payload | No |
| **Checkpoints and rewind** | control `rewind{to_message_id, files|conversation}` (Claude `rewind_files`); event `checkpoint` (durable); Fallback: unsupported | Needs **stable message ids in events** (§4.2) — decided now |
| **Multi-agent handoff** (thread → new thread with context, coordinator → specialist) | Session `fork` (optional cap) + `create` with seeded Input; or host tool (`start_thread`) — the handoff policy is host | No, given Fork as an optional Session op |
| **Memory read/write** | host tools over MCP (read/write a memory store) + a launch contribution (memory dir or system-prompt append); event `memory_write` (durable) if we want it in the transcript | No: tool injection + launch profile |
| **Scheduled / cron turns** | an Input with `source=schedule`; host owns the cron (project-schedules.md); for agent-native schedulers (CC `CronCreate`) we keep them disabled and offer the host tool | No: `source` is already an Input field |
| **IM-native actions** (buttons, reactions, quick replies from suggestions) | Requests and suggestions render as IM prompts via `agent.Outbox.Prompt`; a button answers a Request or submits an Input; capability on the *client* side (can show buttons) | No: client capabilities live in the host binding (Outbox `ErrNoButtons`) |
| **Voice and images** | images: **typed input parts** (`text`, `image`, `file_ref`); voice in: client STT → text part (or `audio` part when an agent takes audio); voice out: host TTS over message events | Needs **Input = parts** — decided now; today attachments ride in prompt text |
| **Cost and quota guards** | pre-turn: host admission (Worker `Admit`); in-turn: usage events per API call (exists as tally) + host policy issuing `interrupt`; per-tool: Request policy chain denies; gateway-side limits stay in the gateway | No: needs usage events *during* the turn, which the adapter can emit (Claude reports per-call usage) |
| **Agent-to-agent messages** | host tools (`notify_coordinator`, `message_thread`) with the trust envelope; delivery is an Input with `source=agent:<session>`; native cross-session messaging stays off | No |
| **Elicitation / forms** (structured question) | Request `kind=question` with a schema payload (AskUserQuestion already has options) | No |
| **Reload skills / plugins** | control `reload` (Claude `reload_skills`), Beside, unsupported → restart | No |
| **Session titles, rename** | control `set_title` + snapshot `title` | No |

The test passes: every candidate is a new point on the axes, a new kind or
control in an extension, or a host feature. The two items that would have
forced a core change later (input parts, message ids) go into the core
types now (P1/P3), while their *use* stays in extensions.

## 8 Compatibility and migration

### 8.1 Claude Code as the first adapter

Nothing about Claude changes; it becomes "the adapter":

| Core / ext | Claude mapping (exists) |
|---|---|
| Session create/resume | `--session-id` / `--resume`; `NoInitialTurn`; `EnvResumeInterruptedTurn` |
| Input start / insert | stream-json user message; mid-turn write (`MidTurnInputEncoder`) |
| Agent-initiated turn | `system/init` without our message (`TurnStartDetector`) |
| Events | accumulator + **converter (moves from `engine/convert.go` into `claude/`)** |
| Requests | `can_use_tool` ↔ `ApprovalResponse` / `AskResponse` |
| Controls | `interrupt`, `stop_task`, `set_model`, `set_permission_mode`, `apply_flag_settings`, `get_context_usage`, `side_question`, `control_cancel_request` |
| Tasks | `task_*`, `background_tasks_changed`, output file tail |
| Launch profile | argv, env, settings split (restart part / live part), MCP config, disallowed built-ins, `--prompt-suggestions` probe |
| History | `claude/session` (list, copy, still-open) |

### 8.2 What a second agent needs

Minimum to run under Projects: Session create + resume, Input start,
Events (message, tool call/result, usage, error), Requests (approval) or a
declared "never asks" mode, Interrupt, tool injection (MCP). Everything else
degrades through Capabilities: no insert → held; no side question → `/btw`
hidden; no tasks → no held reports; no live control → restart with resume.

| Candidate | Path | Expected gaps |
|---|---|---|
| **Codex CLI** | `codex app-server` (JSON-RPC: `thread/start|resume|fork`, `turn/start|steer|interrupt`, item events, approval requests); `codex exec --json` for one-shot | no side question; agent-initiated turns unknown; approvals shape differs; transport is JSON-RPC, so `AgentTransport` gains a request/response codec (the persistent session already correlates `control_response` by id) |
| **Gemini CLI** | via ACP (Gemini speaks it natively) | gets everything ACP has; no side question / suggestion |
| **Any ACP agent** | one generic ACP adapter | as above; one adapter, many agents — the cheapest way to "other agents later" once the core is neutral |

### 8.3 Incremental migration for `projects/`

No big bang: each phase keeps the engine's API working and Projects' tests
green (`enginetest`, worker conformance suite).

1. Engine consumes neutral events: the Claude adapter emits them, the
   engine's converter disappears; `engine.Entry` gains `Seq`/`TurnID`/
   message ids (the host Store may ignore them at first).
2. Capabilities replace scattered probes: `Engine.Injectable` and the
   prompt-suggestion probe read from Capabilities; the UI's `insertable`
   comes from there.
3. Held queue moves into the runtime: both the thread queue and the
   coordinator ledger become the runtime's Input queue (worker-loop.md Q2
   already picked a persistent ledger); Projects keeps Role/Admit/Slot.
4. Hosts switch from `Engine` methods to the core verbs one call site at a
   time (`Start` → `Submit{mode:start}`, `Inject` → `Submit{mode:insert}`).
5. Approvals: `threadPrompter`'s pending/persist/timer logic becomes the
   runtime's Request store (its shape, §4); `webPrompter` and
   `Engine.Respond` go; Projects keeps only the policy (grants, auto-answer
   delays, MCP allow-list) as the first links of the answer chain.
6. Claude knowledge in Projects (§1.7) moves behind the adapter's **launch
   profile**: permission rules, additional directories, denied built-ins,
   memory dir, sandbox mounts and the task-event names become neutral
   fields the Claude adapter writes into settings/env/argv. Projects stops
   writing `settings.json` itself. This is the largest step for Projects
   and can go file by file; it is what a second agent needs to run threads.

### 8.4 Risks, first first

1. **Turn-race semantics regress** (unsolicited turns, NotSent, takeOver,
   settle ordering): the subtlest code we have, behind three past incidents.
   Mitigation: move code, not rules; the worker conformance suite and the
   `-cpu 1,2` flake hunt (engine-settles-cancelled-turn-early) gate every
   step.
2. **Claude stream drift** (the CLI changes event shapes; auto mode per
   model): already absorbed in the adapter; the neutral event layer makes it
   one place instead of two.
3. **Double storage** during P3 (runtime log vs `thread_events`): avoid by
   making the log a `Store` implementation, with Projects' store as the one
   used in Projects.
4. **Over-generalising before a second agent exists**: the descriptor and
   capabilities are data over code we already have; the Codex adapter (P5)
   is the real test, and anything it does not need gets cut.

## 9 Recommendation: phases

Estimates are guesses for one thread working with agent help, including
tests; they assume no surprises in the turn-race code.

| Phase | Scope | Behaviour change | Estimate |
|---|---|---|---|
| **P0** | This document; agree on the core and the axes | none | done |
| **P1** | Neutral event types in `agentboot` (core kinds + `Seq`, `TurnID`, message ids, input parts type); move `engine/convert.go` and `checkInitMode` into `agentboot/claude`; engine no longer imports `claude` | none (golden transcripts identical) | 3–5 days |
| **P2** | `ext` descriptors and `Capabilities()`; re-express side question, compact, context usage, prompt suggestion, live model/mode/settings, stop task as descriptors; one command registry for web and IM built-ins | none visible; `insertable` sourced from capabilities | 3–5 days |
| **P3** | Runtime-owned Input queue with dispositions and idempotency key; Request store in Projects' shape (replaces `webPrompter`); per-session `seq` log behind `Store`; `subscribe(after_seq)` in Go | Projects' two queues become one (worker-loop.md); approvals unchanged for users | 6–9 days |
| **P3b** | Neutral launch profile: Projects stops writing Claude `settings.json`/env/denied built-ins itself (§1.7, §8.3 step 6) | none | 4–6 days |
| **P4** | HTTP + SSE binding of the core (OpenAPI via the existing codegen) | new API, opt-in | 3–5 days |
| **P5** | Second adapter: Codex app-server (probe first, like the Claude research) | Codex threads behind a flag | 8–12 days |
| **P6** | Optional: generic ACP adapter (Gemini CLI and other ACP agents) | more agents behind a flag | 5–8 days |

P1–P2 are worth doing even if no second agent ever arrives: they remove the
engine's Claude dependency and make every future `/btw`-like feature a
descriptor plus an adapter mapping. P4–P6 should wait for a concrete
consumer.

## 10 Decisions and open questions

Decided by the user on 2026-12-09 (m:8c076106, "lgtm each go ahead": the
recommendations of this document, as proposed):

1. **Scope**: in-process first. P1–P3b come before any HTTP binding; P4
   waits for a consumer outside the process.
2. **Second agent**: a **Codex app-server adapter first** (P5), then a
   generic ACP adapter (P6). Codex is the confirmed near-term second backend
   (agentboot-refactor.md §12) and exercises the JSON-RPC request/response
   codec the ACP adapter will reuse.
3. **Held queue and approval store move into agentboot** (P3): the runtime
   owns the Input queue with dispositions and the Request store (Projects'
   `threadPrompter` shape); Projects keeps roles, slots and approval policy.
4. **Event log**: Projects keeps `thread_events` as the store, behind the
   runtime's `Store` interface; other hosts get a default store.
5. **ACP server side**: not built until someone asks.

Still open:

6. **Naming**: keep "engine" for the runtime, or rename the layer (e.g.
   `agentboot/runtime`) when it becomes the server core? Deferred to P3,
   where the answer matters.

Rule for the implementation phases: each PR changes no user-visible
behaviour unless the phase table says so; a step that would is stopped and
put to the user.
