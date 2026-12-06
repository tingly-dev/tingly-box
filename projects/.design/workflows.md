# Workflows: run a saved Claude Code Workflow script from a project

> Status: **DRAFT, for discussion** (2026-12-06). Nothing is implemented. §9
> lists the questions for the user. Decisions go into §10 after each round.
>
> The user's idea: the project should get a third configurable list next to
> Schedules and Skills, called **Workflow**. Picking one makes the work run
> through Claude Code's own Workflow tool: a JS script that orchestrates agents
> with `agent()` / `parallel()` / `pipeline()` / `phase()`. A composer command
> `/workflow:<name>` (for example `/workflow:novel-loop`) starts it. The user
> suspects this is really the same thing as Skills and should be merged into
> it.
>
> Builds on: [pipelines.md](pipelines.md) (draft PR #3015, §R3: reuse Claude Code
> Workflow with a thin Projects layer), `../../.design/custom-composer-commands.md`
> (skills as composer commands, v3), [project-schedules.md](project-schedules.md),
> [thread-runtime.md](thread-runtime.md), [config-storage.md](config-storage.md),
> [background-tasks.md](background-tasks.md), `../../.design/ux-principles.md`.
> Evidence: two real runs inside Projects threads, in the project library under
> `outputs/run-tiny-native-workflow-experim/` and
> `outputs/run-novel-writing-workflow-loop/`.

## 0 Summary of the proposal

- **A workflow is one file**: a Claude Code Workflow script (`<name>.js`). The
  script's own `export const meta = {name, description, whenToUse, phases}`
  is its metadata, so there is no sidecar to keep in sync. It is stored
  per project in the project's data directory at
  `.claude/workflows/<name>.js`, which is the same layout Claude Code uses in
  a repo, so the file can be copied into any repo and run there by name.
  Workflows already in the primary repo's `.claude/workflows/` are listed
  read-only.
- **Running one never depends on Claude Code finding it.** When a run starts,
  Projects copies the script into a run folder in the library and tells the
  thread to call `Workflow({scriptPath, args})`. The copy pins the version
  for that run. The repo is never written to, and nothing needs mounting.
- **"Forced" means three things:** the command produces a fixed instruction
  (the user's explicit request, which satisfies Workflow's opt-in rule); the
  thread is allowed `Workflow` for that run; and Projects **checks** after the
  turn that a `Workflow` call with that `scriptPath` actually happened. If it
  didn't, the thread says so and offers a retry. We do not trust the model to
  comply.
- **`/workflow:<name> [args]`** works in threads and folder sessions (they run
  it themselves). In the coordinator it **starts a thread** that runs it,
  because the coordinator has no Workflow tool and no file access.
- **Skills vs workflows (§5):** they are the same at the *activation* layer
  (a named per-project item, typed with `/`, expanded on the server) and
  different at the *execution* layer (forced run, deterministic script,
  progress, artifacts, resume, Claude-Code-only). Recommendation: **one
  surface, two kinds.** One management place and one `/` list, but workflows
  keep their own file format and a `/workflow:` prefix. They are not stored
  inside SKILL.md, and we don't build a second separate system.
- **First version:** storage, list/edit, the command, and the run-start check.
  **Right after:** per-agent progress on the thread card, a resume button, and
  a token cap. Gates between stages come later.

## 1 What the experiments established

From the two runs (Claude Code 2.1.259, `-p`, through the Tingly Box gateway)
and the docs. See also pipelines.md §R3.1.

| Fact | Consequence for this design |
|---|---|
| Works end to end in a thread: schema verdicts, loop caps in the script, no stalls, no permission prompt | Reuse it, don't build an engine |
| Projects sees one opaque background task: agentboot's `task` entry keeps `task_*` events but drops `workflow_progress[]` (`agentboot/engine/convert.go`, `TaskEvent`) | Progress forwarding is the first follow-up (§6.1) |
| Resume only works within the same Claude Code session, and only when the model calls `Workflow({scriptPath, resumeFromRunId})` itself | Capture the run id; resume is a button that sends a fixed message; after a session loss, offer "start over" instead (§6.2) |
| Scripts can't touch files; agents write artifacts | Projects gives every run an output folder and passes it in `args` (§6.3) |
| Agents' self-reports are wrong (char counts, `all_match`) | Authoring guidance: measure in code, decide pass rules in the script. Not a Projects mechanism |
| The Workflow tool needs explicit user opt-in (keyword or a direct request) | The command text is the user's direct request; the coordinator can't opt in on the user's behalf (§3.3) |
| No mid-run human input | Gates go *between* workflows (§6.5) |
| `meta` must be a pure literal; `whenToUse` and `phases` are optional fields | Projects can read the metadata straight from the script |
| `budget.total` comes only from a "+500k"-style directive in the user's turn, and then it's a hard ceiling | Possible cost lever (§6.4, **UNVERIFIED** in `-p`) |

## 2 What a workflow is in Projects

### 2.1 The file

```
<project data dir>/.claude/workflows/<name>.js      ← written by the editor
<primary repo>/.claude/workflows/<name>.js          ← listed, read-only (source "repo")
```

- **Name** = the file stem. It follows the Agent Skills name rule
  (`agentskills.CheckName`: `a-z0-9-`, ≤ 64 characters) so the composer
  grammar stays the same. `meta.name` must equal the stem. The editor writes
  both.
- **Description / when to use / phases** are read from `meta`. Go parses the
  literal with a small JSON5-subset reader: identifiers as keys, single or
  double quotes, trailing commas, no expressions. This works because Claude
  Code already requires `meta` to be a pure literal. A file whose `meta`
  can't be read is listed as a problem, like a bad SKILL.md, and is never
  dropped silently.
- **Inputs:** the script reads `args`. Projects always passes an object (§4.2).
  A script documents what it expects in `whenToUse` / `description`. No
  separate input schema in v1.
- **Limits** (max loops, thresholds, model/effort per agent) live **in the
  script**, where the experiments showed they're enforced. Projects adds only
  outer guards it can enforce itself: a token cap and a wall clock (§6.4).
- **Why `.claude/workflows` and not `.agents/…`:** the skills editor writes
  the neutral `.agents/skills` because SKILL.md is a cross-agent standard. A
  workflow script is Claude-Code-only, so its honest home is Claude Code's own
  layout. It's in the project's data directory, not the repo, so nothing
  pollutes the user's repo.

### 2.2 Versioning

- **Per run:** the script is copied into the run folder (§6.3) when the run
  starts. A run always has the exact script it ran, edits after that don't
  affect it, and resume uses the copy (`resumeFromRunId` caches only an
  unchanged prefix, so editing mid-run would re-run work anyway).
- **Edit history:** none in v1. The repo-sourced ones are versioned by the
  repo's git. If wanted later: keep the last N copies next to the file, or
  "Save to repo" to commit it through a thread (§9 Q6).

### 2.3 Alternatives rejected

- **DB table / JSON column:** the consumer is Claude Code, which reads files,
  and users will want to copy, diff and edit them with other tools.
  config-storage.md's rule ("files when the consumer is the user or Claude
  Code") applies.
- **Library only:** the library is the project's working output, not its
  configuration. A workflow there would show up as just another file to
  threads and could be overwritten by any thread.
- **Install into a per-thread `.claude/workflows` so `Workflow({name})`
  works:** Claude Code resolves names from the cwd's `.claude/workflows/`
  (the repo worktree, which we don't want to write to). Whether it also reads
  a user-level `$CLAUDE_CONFIG_DIR/workflows/` is **UNVERIFIED**. `scriptPath`
  works today without either, so we don't need to find out.

## 3 The management surface ("the card") and how a thread gets a workflow

### 3.1 Where it lives today, and where it should go

What exists now: project settings has tabs *Basic, GitHub, Runtime,
**Schedule**, Memory, Usage* (`ProjectSettingsDialog.tsx`). Skills aren't a
settings tab. They're edited in `CustomCommandsDialog`, which opens from
**Manage skills…** at the bottom of the composer's `+` menu.

Proposal (depends on §5's recommendation): one **Skills** management view
with two sections, *Skills* and *Workflows*. It opens from both the `+` menu
and a new **Skills** tab in project settings. Users ask one question ("what
can I invoke in this project?"), so the answer is one place (UX principle 1).
The two kinds have different editors because their content differs. If the
user prefers a separate **Workflows** tab, nothing below changes except where
the list is shown (§9 Q1).

### 3.2 The Workflows section

```
 Workflows                                               [+ New] [Import ▾]
 ┌──────────────────────────────────────────────────────────────────────┐
 │ novel-loop      Short story: writer → editor ∥ reader → revise …   ▶ │
 │                 phases: Draft · Loop          project      [Edit] ⋯ │
 │ review-changes  Review the diff across dimensions, verify each …   ▶ │
 │                 phases: Review · Verify       repo (read-only)  ⋯   │
 │ ⚠ broken-one   meta is not a literal (line 3)                 [Edit]│
 └──────────────────────────────────────────────────────────────────────┘
```

- **List:** name, description, phases, source (*project* / *repo, read-only*),
  and problems inline. ▶ = **Run** (§3.4).
- **Create / edit:** a monospace code editor (the dialog's existing
  textarea style; no new editor dependency in v1). New files start from a
  template: `meta`, one `phase`, one `agent` with a schema, and
  `args.outDir` used for output. On save Projects checks name rules, that
  `meta` is a readable literal with `name` equal to the file name, size
  ≤ 200 KB, and that the code is syntactically valid (§9 Q7: run
  `node --check` if Node is present, otherwise skip that check). It doesn't
  check what the script does.
- **Import:**
  - *from a run*: every `Workflow` tool call in a transcript carries its
    inline `script`. The tool-call row gets **Save as workflow…** with the
    name pre-filled from `meta.name`. That's the natural path: ask a thread
    to write and run a workflow, keep the one that worked.
  - *from a file*: upload a `.js`.
  - *from the repo*: copy a read-only repo workflow into the project to edit
    it.
- **Test run:** there's no dry run in Claude Code. ▶ **Run** opens a small
  dialog with an args box and starts a real run in a new thread titled
  `workflow: <name>` (§4.3). "Test" is just a run the user watches.

### 3.3 How a run is forced, and the opt-in rule

A thread runs a workflow when, and only when, a person asked for it: they
typed `/workflow:<name>`, pressed ▶ Run, or approved a coordinator's
proposal (§4.3). The steps:

1. **Snapshot:** copy the script to the run folder
   `library/outputs/workflows/<thread-slug>/run-<n>/script.js`. The library
   is already mounted read-write in the thread sandbox
   (`sandbox.go` → `LibraryDir`), so no new mount.
2. **Allow the tool for this thread:** the thread's settings file
   (`threads/<id>.settings.json`, written by `writeSettings`) gets
   `permissions.allow: ["Workflow"]` while the thread has a workflow attached.
   Other threads are unchanged. The experiments ran with no prompt anyway, but
   in `default`/`plan` mode it would be an approval card, and the user has
   already approved by asking.
3. **The message** (what the transcript shows, per the skills rule "show what
   the model received"):

   > The user asked to run the saved workflow **novel-loop** with the Workflow
   > tool. Call `Workflow({scriptPath: "<run>/script.js", args: {…}})` now,
   > exactly once, and do not do the work yourself. When it finishes, report its
   > result and where the artifacts are. If it fails, report the error; do not
   > re-run it unless asked.

   This is the "user directly asked" opt-in in the user's own name.
4. **Check after the turn:** when the turn settles, Projects looks in that
   turn's transcript for a `tool_use` named `Workflow` whose `scriptPath` is
   the snapshot. If there's none, it adds a system note *"The workflow did not
   start"* and shows **Retry** on the thread. Then the thread waits on the
   user and doesn't continue on its own. The `runId` / task id from the tool
   result is stored on the thread (§6.2).

**Rejected: a thread "workflow mode" that blocks other tools.** Disallowing
Bash/Edit/Write in the main loop would also take them away from the
workflow's own agents, because they share the session's permissions. It
would also add a mode picker (UX principle 2). The check in step 4 gives the
same guarantee, that the run happened, without that cost.

**State:** one JSON column `threads.workflow`
`{name, source, args, snapshot, run_id, task_id, status, started_at, ended_at}`
(see the memory note *prefer-column-over-new-table*). A thread can run more
than one workflow over its life (stages, §6.5). The column holds the current
one, and earlier ones are in the transcript and the run folders.

## 4 The `/workflow:<name> [args]` command

### 4.1 Grammar and autocomplete

- `commandRe` gains an optional `workflow:` prefix:
  `^/(workflow:)?([a-z0-9][a-z0-9-]*)(?:\s+(.*))?$`. A new kind `cmdWorkflow`
  sits next to `cmdCustom`. Unknown `/workflow:foo` is refused with
  "no workflow named foo". It isn't sent as text, because the prefix makes the
  intent clear.
- `GET /threads/:id/commands` returns workflows too, with `kind: "workflow"`.
  The `/` menu and the `+` menu list them after skills, under a small
  *Workflows* subheader, written as `/workflow:novel-loop`, with
  `description` and a hover preview of `meta.phases`. Typing `/wor…` filters
  to them. The composer's filter regex widens to allow the `:`.
- A skill and a workflow may share a name (`/review` vs `/workflow:review`).
  Each prefix is its own namespace, so there's no collision rule to explain.

### 4.2 Arguments

Projects always passes an **object**:

```js
args = {
  input: "<text after the name, trimmed>",   // "" if none
  json:  {...} | undefined,                  // set when input parses as a JSON object/array
  outDir: "<library>/outputs/workflows/<thread>/run-<n>",
  project: "<project name>", thread: "<thread title>",
}
```

This is one stable shape: a script never has to guess whether `args` is a
string. `outDir` is the artifact convention from the experiments (`args.root`
there). The Run dialog has the same single text box.

### 4.3 Per surface

| Where it's typed | What happens |
|---|---|
| **Thread** | Runs in that thread (§3.3). If the thread is busy, it's queued like any message. |
| **Folder session** | Same as a thread: it has its own Claude Code. A folder session has no project, so it only lists the folder's `.claude/workflows/` (read-only, source "repo"), and the run folder is the session's temp dir. |
| **Coordinator** | The coordinator can't run Workflow: its tools are only `mcp__tingly-projects`, and Bash/Read/Agent… are disallowed (`coordinator_session.go`). So the server **starts a thread directly**, titled `workflow: <name>`, in the project's default repo, without asking the model. The user's command is the approval. The coordinator gets a one-line note so it knows the thread exists, and the thread reports back as usual. |
| **Coordinator proposes one** (later) | `start_thread` gains an optional `workflow` + `args`. Because of the opt-in rule this always goes through a proposal card that the user approves, never automatically. |
| **IM chat** | Commands from IM people already parse (`byPerson` includes `SourceIM`). The same rules apply once the chat's target supports it (later; it needs `remote/agent` command listing). |
| **Schedule** (later) | A schedule's prompt may be `/workflow:<name> …`. It fires into the coordinator, which starts the thread. Does a user-authored schedule count as opt-in? We propose yes, because the person wrote it. (§9 Q5) |

## 5 Skills vs workflows

### 5.1 Comparison

| | Skill (as Projects uses it today) | Workflow |
|---|---|---|
| What it is | Instructions (SKILL.md body) the model reads and follows as it sees fit | A deterministic JS orchestration that must run as written |
| Who decides control flow | The model | The script (`for`, `if`, schema-checked verdicts) |
| Activation in Projects | Server expands the body into a user message (`cmdCustom`) | Server expands a fixed "run this" message, plus a snapshot and a permission |
| Did it really happen? | Unknowable; it's guidance | Checkable: a `Workflow` tool call with that `scriptPath` |
| Format / standard | Agent Skills (`SKILL.md`), any agent | Claude Code Workflow JS, Claude Code only |
| Runtime needs | Nothing | The `Workflow` tool allowed; research-preview feature; possibly not on every gateway model (**UNVERIFIED**) |
| Output | A turn's reply | Many agents, artifacts in a run folder, a run id, resumable |
| Progress UI | A normal turn | Phase/agent tree (§6.1) |
| Cost | One turn | Tens of agents, hundreds of k tokens (the novel loop used 13 agents and ~460k tokens) |

They are the same **at the top** (a named, per-project, `/`-invoked item
that the server expands) and different **underneath** (a guaranteed,
observable, costly run). The user's suspicion is half right.

### 5.2 Options

- **(a) Separate Workflow card and `/workflow:` prefix.** Clear, but it
  duplicates the list/edit/menu plumbing, and the user gets two places to
  look for "things I can invoke" (against UX principle 1).
- **(b) One surface, two kinds.** Workflows are a second kind inside the
  Skills view and the same `/` list. They share the server path
  (`commandSet` → `runCommand`), the API, the menu and the editor shell, but
  keep their own file (`.claude/workflows/<name>.js`), their own editor pane,
  and the `/workflow:` prefix as their **only** name, not an alias.
- **(b′) Same as (b) but stored as a skill** (`.agents/skills/<name>/SKILL.md`
  with `kind: workflow` plus `workflow.js`). We'd be putting a Claude-only
  runtime file into the cross-agent standard's folder. Other agents that read
  `.agents/skills` would see a "skill" they can't use, and the SKILL.md body
  would be redundant.
- **(c) A skill that wraps a workflow** (the body says "call Workflow with
  ./workflow.js"). This is portable to plain Claude Code, where the model may
  load the skill on its own. But "may load" is the opposite of "forced", the
  bundled-file layout needs resource editing the skills editor doesn't have,
  and Projects would still need the snapshot, permission and check to make it
  dependable. So it's (b) with extra indirection.

### 5.3 Recommendation: (b)

- **Shared:** where you manage them, where you find them (`/` and `+`), the
  `GET/PUT …/commands` API family (with `kind`), server-side expansion, the
  name rules, and the per-project scope. That's where they really are the
  same.
- **Kept separate:** the file format and location (each format's honest
  home), the prefix (it tells the user this is a forced, costly run, which is
  UX principle 5: show the concrete thing, and principle 3: don't let one word
  mean two things), and everything after activation (§3.3, §6).
- If the user would rather fully merge them: (b′) is the version that keeps
  one storage folder. Its cost is the standard-pollution problem above.

## 6 Visibility and reliability

### 6.1 Progress on the thread card and transcript

- **agentboot:** `TaskEvent` gains `Workflow []WorkflowAgent` parsed from
  `task_progress.workflow_progress[]`: `label`, `phase`, `state`, `model`,
  `tokens`, `resultPreview`. The field names come from the 2.1.259 probe,
  **except `phase`, which needs re-checking** against a real stream. Only the
  latest snapshot is kept per task, replacing the previous one, so the
  transcript doesn't grow with every tick.
- **Transcript:** the `Workflow` tool call row expands into phases → agents
  with state chips (running / done / failed / skipped), tokens and the result
  preview. `log()` lines are shown as narrator lines if the stream carries
  them (**UNVERIFIED**).
- **Thread card / Overview row:** one line,
  `workflow novel-loop · Loop · 9/13 agents · 310k tokens`. This replaces
  today's generic "1 background task".
- **Coordinator:** the thread's status line it already reads
  (`background_tasks=N`) gains `workflow=<name> <phase> <done>/<total>`, so
  it stops asking a busy thread for a report.

### 6.2 Run id, resume, session loss

- `run_id` (`wf_…`) and the task id come from the tool result and are stored in
  `threads.workflow`.
- **The thread stopped or Projects restarted mid-run:** the thread follows its
  existing rules (waiting). The banner gets **Resume workflow**, which sends a
  fixed message: "Resume with `Workflow({scriptPath: <snapshot>,
  resumeFromRunId: <run_id>})`". Never automatic: agents that were running
  restart from scratch, and agents with side effects could repeat their work.
  The check in §3.3 applies again to the resumed call.
- **Session lost** (`/clear`, a new session after a profile change, or a
  missing journal): resume is impossible because the journal lives in the
  session directory. The banner then says so and offers **Start over** with
  the same snapshot and args. When a run ends, Projects copies `journal.jsonl`
  into the run folder, which gives an audit trail, and a later version could
  write a continuation script from it.
- **Claude Code version:** resume before 2.1.305 re-runs completed agents
  inside `parallel()`/`pipeline()` (pipelines.md §R3.1). Projects warns on the
  Resume button when the CLI is older.

### 6.3 Artifacts

`library/outputs/workflows/<thread-slug>/run-<n>/` holds `script.js` (the
snapshot), `args.json`, whatever the agents write under `args.outDir`,
`journal.jsonl` (copied at the end) and `result.json` (the workflow's return
value, from the task notification's output file). It's in the library, so it
shows in the library tree, and other threads and the coordinator can read it.

### 6.4 Cost guardrails

- **In the script** (authoring guidance and the editor template): loop caps,
  agent counts, `effort: 'low'` for mechanical stages.
- **Projects-side, enforced by Projects:** per-project defaults *max tokens
  per run* and *max wall-clock per run* (shown in the Run dialog and
  overridable there). Projects sums `tokens` from §6.1's snapshots and stops
  the thread's turn when either cap is hit. The run is then resumable with a
  higher cap. This needs §6.1, so it ships with or after it.
- **Possibly in Claude Code:** add a "+<N>k" budget directive to the
  generated message, so the script's `budget.total` is a hard ceiling and
  `agent()` throws past it. Whether the directive is honoured in `-p` is
  **UNVERIFIED**. Probe it before relying on it. It also only helps scripts
  that read `budget`.
- Concurrent agents run inside one thread and don't count against the
  project's `max_running_threads`. The card shows the live agent count so this
  is visible, not hidden.

### 6.5 Human gates

There's no mid-run input, so a gate splits the flow into separate workflows
(the stages). The convention: a script that needs a person returns
`{needs_user: "<question>", next: "<workflow name>", next_args: {...}}`.
Later, Projects reads `result.json` and turns this into a decision card
*"novel-loop finished: <question>. Run `<next>`?"*. Answering yes sends
`/workflow:<next>` with `next_args` into the same thread. v1 relies on the
thread's normal report / `NEEDS_INPUT:`, which already works.

## 7 Versions and the code each step touches

**v1: run a saved workflow, guaranteed to start**

| Piece | Files |
|---|---|
| Layout and list/parse (`meta` literal reader, repo + project sources, problems) | `projects/internal/project/layout.go` (`WorkflowsDir`), new `workflows.go` + test |
| Save/delete (atomic write, name and syntax checks) | `projects/internal/project/workflows.go`; `command_files.go` pattern |
| `/workflow:` grammar, `cmdWorkflow`, expansion, coordinator → start thread | `commands.go`, `service_ops.go` (`runCommand`), `coordinator*.go` (note), tests |
| Snapshot + run folder, `threads.workflow` column, `Workflow` allow in thread settings | `threads.go` (`writeSettings`), `db` migration (one column), `library` paths |
| Start check after the turn + Retry | the turn-settle hook in `threads.go` / `worker` loop, transcript scan |
| API: list with `kind`, save/delete workflows, Run | `internal/server/module/thread/handler.go` (+ project module), swagger, `task codegen` |
| UI: Workflows section, code pane, Run dialog, `/workflow:` in menus, "Save as workflow…" on the tool row | `CustomCommandsDialog.tsx` (or a sibling), `ProjectSettingsDialog.tsx` (Skills tab), `Composer.tsx`, `hooks/useCustomCommands.ts`, transcript tool row, i18n en/zh/ru |
| Doc | this file; a short note in `custom-composer-commands.md` |

**v1.1: see it and survive restarts** (recommended to ship right after v1)
- `workflow_progress` parsing: `agentboot/engine/convert.go` (`TaskEvent`) + test
  with a recorded stream; transcript tree and thread card line
  (`frontend/packages/projects/src/transcript/…`, thread card).
- Resume / Start over banner, journal + result copy into the run folder,
  version warning.
- Token / wall-clock caps (needs the progress tokens).

**v2: stages and automation**
- `needs_user` / `next` result → decision card → next stage
  (`decision.go`, proposal-cards).
- `start_thread` `workflow` param for the coordinator (proposal card only).
- Schedules firing `/workflow:`; IM listing.
- If gates or session loss hurt in real use: pipelines.md §R3.4's option C (a
  Projects-owned stage driver around these workflows).

## 8 Risks

- **Research preview:** the Workflow tool's API and events can change between
  CLI versions. The parsing is isolated in one converter with a recorded-stream
  test.
- **Gateway / other models:** whether Workflow works when a thread runs a
  non-Anthropic model through the gateway is **UNVERIFIED**. If the tool is
  missing, the start check (§3.3) catches it and reports it, and nothing pretends
  to run.
- **Cost surprises:** one command can spend hundreds of k tokens. The prefix,
  the phase preview, the Run dialog's caps, and the live token count on the
  card are what make this visible.

## 9 Open questions for the user

1. **Where:** one **Skills** view with a Workflows section (recommended, and
   also reachable as a project-settings tab), or a separate **Workflows**
   settings tab?
2. **Merge depth:** (b) shared surface with separate files and a
   `/workflow:` prefix (recommended), or (b′) stored inside
   `.agents/skills/<name>/` with `kind: workflow`?
3. **Coordinator:** should `/workflow:x` typed to the coordinator start the
   thread directly (recommended), or go through the coordinator as a proposal
   card?
4. **v1 scope:** ship progress, resume and caps (v1.1) together with v1, or
   in a second PR?
5. **Schedules:** does a user-written schedule that fires `/workflow:x` count
   as the user's opt-in (recommended yes), or should each fire need approval?
6. **Versioning:** is "snapshot per run, no edit history" enough for now?
7. **Syntax check on save:** OK to use `node` when it's installed and skip
   the check otherwise?

## 10 Decisions

_None yet._
