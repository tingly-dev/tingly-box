# Workflows: run a saved Claude Code Workflow script in any directory

> Status: **DRAFT, round 3** (2026-12-06; storage decided, §9). Nothing is implemented. This round
> **replaces** the round 1–2 design with a smaller one. The round 1–2 text is
> kept at the end, collapsed, as a record. §8 lists the questions for the user,
> and decisions go into §9.
>
> Round 3 feedback (the user's words, paraphrased):
> - The design is too complex.
> - A loop task should not create a new folder every time. It loops in its own
>   directory, and the next task continues from the previous result.
> - It doesn't have to be the project's directory. Any directory should work:
>   a plain folder or a git repo, with no hard restriction.
> - What we constrain is the flow: whether a step passes. Passing has
>   standards. It is neither purely an agent's opinion nor purely hard-coded
>   checks. There should be goals, and an agent can make decisions.
>
> Related: [pipelines.md](pipelines.md) (PR #3015, §R3), `../../.design/custom-composer-commands.md`,
> [workspace.md](workspace.md). Evidence: the two experiment runs in the library
> (`outputs/run-tiny-native-workflow-experim/`, `outputs/run-novel-writing-workflow-loop/`).

## 0 The whole idea in five lines

```
 project data dir                         authoring thread
 .agents/skills/<name>/SKILL.md           "New / Change workflow: <plain words>"
 .agents/workflows/<name>.js  <──save──   write/edit script → smoke test → save_workflow
        │
        │ /workflow:<name> <new instructions>      (thread or folder session; any dir)
        ▼
 ┌──────────────────────── working dir ─────────────────────────────────┐
 │ intake: merge instructions into .workflow/<name>/goals.md            │
 │   ┌──────────────────────── round n (≤ cap) ───────────────────────┐ │
 │   │ worker edits the work in place                                 │ │
 │   │      ▼                                                         │ │
 │   │ measure [measure:] goals ∥ independent judges, per goal        │ │
 │   │ (raw value, code compares) (met / not met + evidence)          │ │
 │   │      ▼                                                         │ │
 │   │ all goals met? ──yes──> passed                                 │ │
 │   │      │ no                                                      │ │
 │   │      ▼                                                         │ │
 │   │ lead agent: revise ──> round n+1 │ ask_user │ stop             │ │
 │   │ (script: cap, no progress for 2 rounds → ask_user)             │ │
 │   └────────────────────────────────────────────────────────────────┘ │
 │ .workflow/<name>/ goals.md · log.md · state.json  ← next run resumes │
 └──────────────────────────────────────────────────────────────────────┘
        │ progress events
        ▼
 thread card:  novel-loop · round 3/4 · judging · goals 3/4 met
```

1. A **workflow** is a saved Claude Code Workflow script, stored with the
   project at `.agents/workflows/<name>.js` next to its skills. It is written
   and changed by an agent in a thread.
2. It runs **in a directory**: whatever directory the session works in. That
   can be a project thread's worktree, or any folder opened as a folder
   project. Projects adds no other restriction.
3. It **iterates in place**. The directory holds the work, the **goals** and a
   short **log**. Each run picks up where the last one stopped, and there are
   no per-run folders.
4. A round **passes** against the goals. Independent judge agents decide each
   goal (met / not met, with evidence), measurable goals are checked by
   measurement, and a lead agent decides what to do next from a fixed set of
   choices. The script enforces the round cap and the choices.
5. `/workflow:<name> [new instructions]` starts or continues it. Projects only
   makes sure the run really starts and shows its progress.

## 1 What a workflow is, and where it lives

- **One file**: a Workflow script whose `export const meta = {name,
  description, whenToUse, phases}` is its metadata. No sidecar, version index
  or summary store.
- **Stored with the project, next to its skills** (decided, m:08009039):

  ```
  <project data dir>/.agents/skills/<name>/SKILL.md   ← skills (today)
  <project data dir>/.agents/workflows/<name>.js      ← workflows
  ```

  The project data dir is `Layout.Dir(projectID)`. A new
  `Layout.WorkflowsDir` sits beside `SkillsDir` (`layout.go`). A folder
  project is a project too, with its own data dir, so a folder session gets
  its folder project's workflows exactly as it gets its skills.
  `<project>/.claude/workflows/*.js`, if present, is read for compatibility,
  the way `.claude/skills` is for skills. It's never written.
- **How it mirrors skills**:

  | | Skills (today) | Workflows |
  |---|---|---|
  | Canonical path | `.agents/skills/<name>/SKILL.md` | `.agents/workflows/<name>.js` |
  | Compatibility read | `.claude/skills`, `.claude/commands` | `.claude/workflows` |
  | Listing | per-project `agentskills.Loader` (mtime watch) → `commandSet` → `GET /threads/:id/commands` | same loader pattern; same endpoint, entries with `kind: "workflow"` |
  | Written by | the editor (`PUT /threads/:id/commands` → `SaveProjectSkills`) | the editor's code pane, and `save_workflow` from an authoring thread (§2) |
  | Reaches the session | never as files: the server expands the body into the message | never by name lookup: the server copies the script into the thread's temp dir (`library/.tmp/<thread>/`, already mounted read-write in the sandbox) and passes that `scriptPath` (§3.3) |

  So the project data dir is not mounted into the thread sandbox and isn't
  added to `additionalDirectories`, which matches how skills work today. The
  run's directory, wherever it is, is never written to with definitions.
  The workflow's state (§3.2) lives in that directory. The definition doesn't.
- **Changes:** saving overwrites the file. The previous file is kept as
  `<name>.prev.js` so one step can be undone. The authoring thread's
  transcript holds the diff and the reason. There is no version system.
- **Listed** in the Skills view as a second section, *Workflows*, and in the
  composer's `/` and `+` menus as `/workflow:<name>`. Skills and workflows
  share where you pick them and are kept apart by the prefix (§7).

## 2 Authoring: an agent writes it, in a thread

The user is right that this can't be avoided. It's code, it has to exist
before it can be used, and every change is an agent editing it. So authoring
is one action, and it's just a thread:

- **New workflow…** (name and the flow in plain words) or **Change…** (what to
  change) starts a thread, or messages the workflow's open authoring thread.
  The thread gets a short fixed brief:
  - read the `workflow-authoring` reference and the built-in template (§4.4);
  - write or edit the script following the conventions in §4;
  - test it once on a scratch folder with `args.smoke = true` (one round, low
    effort);
  - save it with `save_workflow` and report what it does in plain words, plus
    the test's cost.
- **Save from a run:** a script any thread wrote and ran inline can be saved
  from its `Workflow` row in the transcript (**Save as workflow…**).
- **Tools for threads:** `view_workflow` (read: list, or one script) and
  `save_workflow` (write: `name`, `script` or `script_path`, `note`). That's
  the only new Projects capability authoring needs. Threads can already write
  and run scripts; the two experiments did.
- **Most needs shouldn't need new code.** The built-in *iterate until goals
  pass* template (§4.4) takes its roles and round cap as parameters, and the
  goals live in the directory, not in the code. A new script is needed only
  for a new *shape* of process.

## 3 Running: in the session's directory, iterating in place

### 3.1 Where it runs

The run's directory is the session's working directory:

| Session | Directory |
|---|---|
| Thread in a project | the thread's worktree |
| Folder project session | that folder: any path the user chose when opening it |

Folder projects already let Claude Code work in any folder. So "any
directory" needs no new mount, option or check. To run in another folder, open
a session there. Projects passes the directory as `args.dir` and adds nothing
else.

### 3.2 State lives in the directory

```
<dir>/
  …the work itself (e.g. story.md, or the code)…
  .workflow/<name>/
    goals.md     ← the acceptance goals; the user and the intake step edit it
    log.md       ← one entry per round: what changed, each goal's verdict, the decision
    state.json   ← round count, last outcome, open question for the user (if any)
```

- There are **no per-run or per-round folders**. Each round improves the work
  in place, and history is `log.md`. Git is out of scope for now
  (m:2a0bb2de): the workflow neither commits nor manages `.gitignore`.
- **The next run continues** simply because the files are still there: it
  reads `state.json`, `goals.md` and the current work. Starting over = delete
  `.workflow/<name>/`, or run it in another directory. There's no
  continue/fresh switch.
- The script itself can't touch files. Agents read and write these, as in the
  experiments.

### 3.3 The command

`/workflow:<name> [new instructions]`, in a thread or a folder session:

1. Projects copies the current script into the session's temp folder (so an
   edit during the run doesn't affect it), allows the `Workflow` tool for this
   session, and sends a fixed message: "The user asked to run workflow
   `<name>` in `<dir>`; call `Workflow({scriptPath, args})` once; don't do
   the work yourself; report the outcome." This is the user's explicit
   request, which is what Workflow's opt-in rule requires.
2. The new instructions go in as `args.input`. The script's first step
   (*intake*) merges them into `goals.md` and logs the change, so the
   instructions persist for every later run, not just this one.
3. After the turn, Projects checks that a `Workflow` call with that script
   path really happened. If not, it says *"The workflow did not start"* and
   offers **Retry**.

In the **coordinator**, which has no Workflow tool, the command starts a
thread in the project that runs it. Plain chat with the thread works before,
between and during runs (a run is a background task). A second `/workflow:`
while one is running is refused.

## 4 The gate: goals, judges, a lead, and the cap

This is the part Projects standardises. The process is the constraint: a
round passes only by the rules below.

### 4.1 Goals

`goals.md` is a numbered list of plain-language goals, for example:

```
1. 3,000–4,500 Chinese characters.            [measure: character count of story.md]
2. The ending is ambiguous, not neat.
3. Lin Xiao's motive for returning the watches is believable.
4. No preachy summary paragraph.
```

- The user writes them, or the first run's intake drafts them from the
  request, and the user edits the file or asks the thread to change it.
- A goal tagged `[measure: …]` is checked by measurement (§4.2). The others
  are judged.

### 4.2 Judging a round

- **Measured goals:** a checker agent runs the measurement (a command, a
  count, the tests) and returns the **raw value** in a schema. The script
  compares it with the goal. The agent never says "pass" here: in the
  experiments, self-reported counts were wrong.
- **Judged goals:** N independent judge agents (fresh, reading only the work
  and `goals.md`) return, for **each goal**, `met | not_met | unsure` with
  evidence (quote and location). A goal is met when a majority says `met`.
  Per-goal verdicts replace the 1–10 score, which plateaued at 7/7 in the
  novel experiment and hid what was left to fix.
- **Round passes** = every goal met.

### 4.3 The lead decides the next step, from a fixed set

When a round doesn't pass, a **lead** agent reads the verdicts and the log and
picks exactly one of:

| Decision | What the script does |
|---|---|
| `revise` + a plan | a worker revises the work per the plan; next round |
| `ask_user` + a question | stop; the outcome is the question (e.g. two goals conflict) |
| `stop` + a reason | stop; e.g. a goal is impossible in this setting |

The script enforces the rest:
- the **round cap** (a parameter, default 4) and the token budget, if one was
  given;
- **no progress for two rounds** (same goals unmet) → stop with
  `ask_user`;
- a decision outside the set → treated as `ask_user`.

So control flow mixes all three, as the user said: **goals** set the target,
**agents** judge and decide within fixed choices, and **code** enforces the
rules, caps and measurements.

### 4.4 One built-in template

*Iterate until goals pass*: intake → (work → measure ∥ judges → lead) × up to
the cap. Its parameters are the work's role ("short-story writer"), the
judges' roles ("literary editor", "target reader"), the number of judges,
and the cap. Most workflows should be this template with parameters, or a
small change to it.

### 4.5 Outcome

The script returns a small object, `{status: passed | needs_user | stopped |
cap_reached, round, unmet: [goal numbers], question?}`, and writes the same
to `state.json`. The thread reports it, and `needs_user` ends the turn with
the question. The user answers, possibly edits the goals, and runs the
command again. The next run continues from there.

## 5 What Projects shows

- **Progress:** forward Claude Code's per-agent `workflow_progress` events
  (dropped today in `agentboot/engine/convert.go`). The thread card gets one
  line, `novel-loop · round 3/4 · judging · goals 3/4 met`, and the
  `Workflow` row in the transcript expands into the round, phase and agent
  list.
- **History** is `log.md` in the directory. There is no runs table and no run
  list in the UI.

## 6 Plan

**v1**
1. Storage (`.agents/workflows`, `Layout.WorkflowsDir`, a loader like the
   skills one), the Workflows section and menus,
   the `/workflow:` command with the start check and the coordinator → thread
   path.
2. Authoring: **New / Change** starting a thread, the `view_workflow` and
   `save_workflow` tools, and **Save as workflow…** in the transcript.
3. The built-in template with goals, measured goals, per-goal judges, the
   lead's decision set and the cap.
4. Progress forwarding and the card line.

**Later:** a **Resume** button after a crash (same session only); token or
time caps enforced by Projects; schedules or IM firing `/workflow:`.

Files touched in v1:
- `projects/internal/project`: new `workflows.go`, plus `commands.go`,
  `service_ops.go`, the session tools and `threads.go` (settings allow,
  start check);
- `agentboot/engine/convert.go`;
- the API and codegen;
- `frontend/packages/projects`: the Skills view section, `Composer.tsx`, the
  thread card, the transcript row.

## 7 Skills vs workflows (unchanged conclusion, shorter)

They are the same where they're picked: named, typed with `/`, expanded on the
server. They differ in how they run: a skill is guidance the model may follow;
a workflow is a process that must run, keeps state in a directory, and has a
pass gate. Recommendation: the same list and the same management view, with
separate files and the `/workflow:` prefix. Merging the storage (putting
workflows inside `.agents/skills`) would put a Claude-only script into the
cross-agent skills folder.

## 8 Open questions

1. ~~Where definitions live~~: decided, with the project's `.agents` (§9).
2. ~~Git handling~~: out of scope for now (§9).
3. **Goals:** is a plain `goals.md` with an optional `[measure: …]` tag the
   right level, or do you want a stricter format?
4. **Lead decisions:** are `revise | ask_user | stop` enough, or should the
   lead also be able to change the plan's scope, for example by proposing a
   new goal for the user to approve?

## 9 Decisions

- **2026-12-06, storage (m:08009039):** workflows go with the project's
  `.agents` directory, like Projects' skills: `.agents/workflows/<name>.js`
  in the project data dir. They are not global. Details are in §1.
- **2026-12-06, keep it simple (m:2a0bb2de):** no git handling for now: no
  commits per round, no `.gitignore` management. The core flow is the
  diagram in §0.

<details><summary>Rounds 1–2 (superseded by round 3; kept as a record)</summary>



> Status: **DRAFT, for discussion** (round 2, 2026-12-06). Nothing is
> implemented. §11 lists the questions for the user. Decisions go into §12
> after each round.
>
> The user's idea: the project should get a third configurable list next to
> Schedules and Skills, called **Workflow**. Picking one makes the work run
> through Claude Code's own Workflow tool: a JS script that orchestrates agents
> with `agent()` / `parallel()` / `pipeline()` / `phase()`. A composer command
> `/workflow:<name>` (for example `/workflow:novel-loop`) starts it. The user
> suspects this is really the same thing as Skills and should be merged into
> it.
>
> Round 2 feedback (m:77035025), paraphrased:
> - The most serious problem is that a workflow is code, so who writes it?
>   Creating one has a cost, and it must exist before it can be used. Changing
>   one also means having an agent open a thread to edit it and then update
>   the saved copy. This can't be avoided.
> - A workflow must be reusable inside one thread: the user runs a task with
>   a workflow, adds new instructions to the same thread, and runs the
>   workflow there again.
>
> Those two topics are §6 and §7 and change the v1 scope (§9).
>
> Builds on: [pipelines.md](pipelines.md) (draft PR #3015, §R3: reuse Claude Code
> Workflow with a thin Projects layer), `../../.design/custom-composer-commands.md`
> (skills as composer commands, v3), [project-schedules.md](project-schedules.md),
> [thread-runtime.md](thread-runtime.md), [config-storage.md](config-storage.md),
> [background-tasks.md](background-tasks.md), [mcp-tools.md](mcp-tools.md),
> `../../.design/ux-principles.md`.
> Evidence: two real runs inside Projects threads, in the project library under
> `outputs/run-tiny-native-workflow-experim/` and
> `outputs/run-novel-writing-workflow-loop/`.

## 0 Summary of the proposal

- **A workflow is one versioned file**: a Claude Code Workflow script
  (`<name>.js`). Its own `export const meta = {…}` is its metadata. It is
  stored per project in the project's data folder under
  `.claude/workflows/`, never in the user's repo. Every save is a new
  version, and older versions are kept.
- **Authoring is part of the feature (§6).** Workflows are written by
  agents. The card's **New** and **Change** actions start an *authoring
  thread*. That thread writes or edits the script from the user's
  plain-language description, test-runs it at small scale, and saves a new
  version through a Projects tool. A script a thread wrote and ran can be
  promoted to a saved workflow. Templates with parameters cover common shapes
  without new code. Every version shows a readable summary for people who
  don't read JS.
- **Running one never depends on Claude Code finding it.** Each run copies
  the current version into its own library folder and tells the thread to
  call `Workflow({scriptPath, args})`.
- **"Forced" means three things:** the command produces a fixed instruction
  (the user's explicit request, which satisfies Workflow's opt-in rule); the
  thread is allowed `Workflow`; and Projects **checks** after the turn that the
  call actually happened.
- **A thread can run workflows many times (§7).** Every run has its own number
  and folder. A re-run **continues** from the previous run's output by default,
  or starts **fresh**. The user's messages since the last run are handed to it.
  It uses the workflow's current version, and the card shows when that changed.
  Plain chat between runs works as usual.
- **`/workflow:<name> [args]`** runs in threads and folder sessions. Typed to
  the coordinator, it starts a thread.
- **Skills vs workflows (§5):** the same where they're picked and expanded,
  different in how they run. Recommendation: **one surface, two kinds**, with
  separate files and the `/workflow:` prefix.
- **v1 now includes authoring and re-runs** (§9), because without them there
  is nothing to run, and nothing to reuse.

## 1 What the experiments established

From the two runs (Claude Code 2.1.259, `-p`, through the Tingly Box gateway)
and the docs. See also pipelines.md §R3.1.

| Fact | Consequence for this design |
|---|---|
| Works end to end in a thread: schema verdicts, loop caps in the script, no stalls, no permission prompt | Reuse it, don't build an engine |
| **A thread wrote both scripts itself** from a plain-language brief, and they ran on the first try | An agent can do the authoring (§6). What's missing is saving the result into the project |
| Projects sees one opaque background task: agentboot's `task` entry keeps `task_*` events but drops `workflow_progress[]` (`agentboot/engine/convert.go`, `TaskEvent`) | Progress forwarding (§8.1) |
| Resume only works within the same Claude Code session, and only when the model calls `Workflow({scriptPath, resumeFromRunId})` itself | Capture the run id; resume is a button that sends a fixed message; after a session loss, offer "start over" instead (§8.2) |
| Scripts can't touch files; agents write artifacts | Projects gives every run an output folder and passes it in `args` (§7.3) |
| The launch returns at once; the result arrives later as a task notification that starts a new turn | Between launch and result the thread is idle with a background task, so chat in between works (§7.7) |
| Agents' self-reports are wrong (char counts, `all_match`) | Authoring guidance: measure in code, decide pass rules in the script (§6.6) |
| The Workflow tool needs explicit user opt-in (keyword or a direct request) | The command is the user's request; the coordinator can't opt in on the user's behalf (§3.3) |
| No mid-run human input | Gates go *between* runs (§8.5) |
| `meta` must be a pure literal; `whenToUse` and `phases` are optional fields | Projects can read the metadata straight from the script |
| `budget.total` comes only from a "+500k"-style directive in the user's turn, and then it's a hard ceiling | Possible cost lever (§8.4, **UNVERIFIED** in `-p`) |

## 2 What a workflow is in Projects

### 2.1 The file

```
<project data dir>/.claude/workflows/<name>.js                 ← current version
<project data dir>/.claude/workflows/.versions/<name>/v<N>.js  ← every saved version
<project data dir>/.claude/workflows/.versions/<name>/index.json
<primary repo>/.claude/workflows/<name>.js                     ← listed, read-only (source "repo")
```

- **Name** = the file stem, using the Agent Skills name rule
  (`agentskills.CheckName`). `meta.name` must equal it.
- **Description / when to use / phases** come from `meta`. Go reads the
  literal with a small JSON5-subset parser. That works because Claude Code
  already requires `meta` to be a pure literal. A file whose `meta` can't be
  read is shown as a problem, never dropped silently.
- **Parameters** (§6.5): declared in `meta.params`. Projects reads them to
  build the Run form, and the script reads `args.params`.
- **Limits** (max loops, thresholds, model/effort per agent) live **in the
  script**. Projects adds only the outer guards it can enforce: a token cap
  and a wall clock (§8.4).
- **Why `.claude/workflows`:** a workflow script only runs in Claude Code, so
  it goes in Claude Code's own layout, not in `.agents/` (the cross-agent
  skills standard). It sits in the project's data folder, so nothing touches
  the user's repo.

### 2.2 Versions

- Every save writes `v<N>.js` and then replaces the current file. Both writes
  are atomic. `index.json` holds one entry per version: `{version, saved_at,
  saved_by (person | thread id), note, summary, base_version, smoke: {agents,
  tokens, seconds, ok}}`. The `summary` and `smoke` fields are explained in
  §6.6 and §6.3.
- **Revert** = save an old version as a new one. Nothing is overwritten, so
  every change can be undone (UX principle 10).
- **Optimistic concurrency:** a save names its `base_version`. If the current
  version has moved on (someone else saved meanwhile), the save is refused
  with "v5 is current; you edited v4". The authoring thread then re-applies
  its change to the new version, or the user picks one.
- A run records the version it used (§7.5). Resume always uses the run's own
  copy.
- Repo-sourced workflows are versioned by the repo's git. "Copy into project"
  turns one into a project workflow at v1.

### 2.3 Alternatives rejected

- **DB table / JSON column:** the consumer is Claude Code, which reads files,
  and people will copy, diff and edit them. config-storage.md's rule ("files
  when the consumer is the user or Claude Code") applies. A short index file
  is enough for version metadata.
- **Library only:** the library is working output that any thread can
  overwrite. Configuration shouldn't live there.
- **Install into the thread's `.claude/workflows` so `Workflow({name})`
  works:** that would mean writing to the repo worktree. A user-level
  `$CLAUDE_CONFIG_DIR/workflows/` is **UNVERIFIED**. `scriptPath` avoids both.

## 3 The management surface and how a run is forced

### 3.1 Where it lives

What exists today: project settings has the tabs *Basic, GitHub, Runtime,
**Schedule**, Memory, Usage*. Skills are not a settings tab. They're edited in
`CustomCommandsDialog`, from **Manage skills…** in the composer's `+` menu.

Proposal: one **Skills** view with two sections, *Skills* and *Workflows*,
reachable from the `+` menu and from a new **Skills** tab in project settings
(§5, §11 Q1).

### 3.2 The Workflows section

```
 Workflows                                    [+ New from description] [Import ▾]
 ┌────────────────────────────────────────────────────────────────────────────┐
 │ novel-loop  v4   Short story: writer → editor ∥ reader → revise …        ▶ │
 │   Draft: 1 writer · Loop ×≤4: editor ∥ reader, then writer                  │
 │   stops when both judges ≥ 8 · last test: 7 agents, 210k tok, 4 min        │
 │                              [Change…] [Summary] [Versions] [Code] ⋯       │
 │ review-changes  repo, read-only  Review the diff across dimensions …   ▶ │
 │ ⚠ broken-one    meta is not a literal (line 3)            [Change…] [Code]│
 └────────────────────────────────────────────────────────────────────────────┘
```

- **Row:** name, version, description, and the **readable summary** (§6.6):
  phases with agent counts, the loop cap, the stop rule, and the cost measured
  by the last test run. ▶ = **Run** (opens the Run form: parameters, input
  text, caps; starts a thread `workflow: <name>`).
- **New from description / Change… / Save from a run / templates:** §6.
- **Code:** a monospace editor for people who want to edit by hand. Saving
  it creates a new version, like any other save.
- **Versions:** list with note, author (person or thread link), test cost,
  **Diff** against the previous version or against current, and **Revert**.

### 3.3 How a run is forced, and the opt-in rule

A thread runs a workflow only when a person asked: they typed
`/workflow:<name>`, pressed ▶ Run, asked for creation or a test (§6), or
approved a coordinator proposal. For each run:

1. **Snapshot:** copy the current version to the run folder (§7.3).
2. **Allow the tool:** the thread's settings file
   (`threads/<id>.settings.json`, `writeSettings`) carries
   `permissions.allow: ["Workflow"]` once the thread has run or is running a
   workflow. Other threads are unchanged.
3. **The message**, shown in the transcript as sent (UX principle 5):

   > The user asked to run the saved workflow **novel-loop** (v4, run 2) with the
   > Workflow tool. Call `Workflow({scriptPath: "<run>/script.js", args: <args.json>})`
   > now, exactly once, and do not do the work yourself. When it finishes, report
   > its result briefly and where the artifacts are. If it fails, report the error;
   > do not re-run it unless asked.

4. **Check after the turn:** Projects looks in that turn's transcript for a
   `Workflow` call with that `scriptPath`. If there's none, it adds the note
   *"The workflow did not start"* and shows **Retry**. If there is one, it
   stores the run id from the tool result.

**Rejected: a thread "workflow mode" that blocks other tools.** The
workflow's own agents share the session's permissions, so blocking tools in
the main loop would also take them away from the agents. It would also add a
mode picker (UX principle 2).

## 4 The `/workflow:<name> [args]` command

### 4.1 Grammar and autocomplete

- `commandRe` gains an optional `workflow:` prefix, giving a new kind
  `cmdWorkflow` beside `cmdCustom`. An unknown `/workflow:foo` is refused
  with "no workflow named foo". It isn't sent on as text.
- `GET /threads/:id/commands` returns workflows with `kind: "workflow"`. The
  `/` and `+` menus list them after skills, under a *Workflows* subheader,
  with the summary on hover. A skill and a workflow may share a name; the
  prefix keeps them apart.
- **Pick-time choices:** in a thread that has already run this workflow, the
  composer shows a chip *Continue from run 2 ▾ | Start fresh* above the box
  (§7.2). A workflow with parameters shows *Parameters…*, which opens the Run
  form pre-filled.

### 4.2 Arguments

Projects always passes one object. It is written to `args.json` in the run
folder and passed as-is:

```js
args = {
  input:  "<text after the name>",          // "" if none
  json:   {...} | undefined,                // when input parses as a JSON object/array
  params: {...},                            // meta.params defaults ⊕ the Run form / previous run
  outDir: "<library>/outputs/workflows/<thread>/run-<n>",
  mode:   "fresh" | "continue",
  prev:   { run: 2, outDir: "...", result: ".../result.json", version: 4 } | undefined,
  notes:  ".../notes.md" | undefined,       // the user's messages since the last run (§7.1)
  smoke:  false,                            // true in a test run (§6.3)
  project: "<name>", thread: "<title>",
}
```

### 4.3 Per surface

| Where it's typed | What happens |
|---|---|
| **Thread** | Runs in that thread as run N+1 (§7). While a run is in progress, a second `/workflow:` is refused ("run 2 is still running: stop it or wait"). Plain messages still go through. |
| **Folder session** | Same as a thread. It lists only the folder's `.claude/workflows/` (read-only); the run folders go in the session's temp dir. Authoring tools are unavailable, because there is no project to save into. |
| **Coordinator** | The coordinator has no Workflow tool or file access (`coordinator_session.go`). The server **starts a thread** `workflow: <name>` directly; the user's command is the approval. The coordinator gets a one-line note. |
| **Coordinator relays "run it again"** | The coordinator can't run it, and a thread can't treat a relay as the user's opt-in. `message_thread` gains optional `workflow` + `args` + `mode`, which requires `cite` of the user's message, like `stop_thread`. Projects then performs §3.3 itself. Without a citation it becomes a decision card. |
| **IM chat / Schedule** (later) | IM: commands already parse for IM people (`byPerson`). Schedule: a prompt `/workflow:x …` fires into the coordinator, which starts the thread (§11 Q5). |

## 5 Skills vs workflows

### 5.1 Comparison

| | Skill (as Projects uses it today) | Workflow |
|---|---|---|
| What it is | Instructions the model reads and follows as it sees fit | A deterministic JS orchestration that must run as written |
| Who writes it | A person, in a text box | **An agent, in a thread** (§6). It is code, with test runs and versions |
| Who decides control flow | The model | The script |
| Activation in Projects | Server expands the body into a user message | Server expands a fixed "run this" message, plus a snapshot and a permission |
| Did it really happen? | Unknowable | Checkable (a `Workflow` call with that `scriptPath`) |
| Reuse in one thread | Re-send it; no state | Numbered runs, continue/fresh, per-run folders (§7) |
| Format | Agent Skills (`SKILL.md`), any agent | Claude Code Workflow JS, Claude Code only |
| Cost | One turn | Tens of agents and hundreds of k tokens (novel loop: 13 agents, ~460k tokens) |

They are the same where they're picked and expanded. Round 2 makes the
difference underneath larger: a workflow has an authoring lifecycle, versions
and runs, and a skill has none of these.

### 5.2 Options and recommendation

- **(a) A separate card.** Clear, but two places to look for "what can I
  invoke".
- **(b) One surface, two kinds (recommended).** Shared: the Skills view, the
  `/` list, the commands API (`kind`), server-side expansion, name rules.
  Separate: file format and location, the `/workflow:` prefix (it tells the
  user this is a forced, costly run, UX principles 3 and 5), the authoring
  actions, versions, and runs. The Workflows section is richer than the
  Skills one, and that's fine: it reflects the real difference.
- **(b′) Stored as a skill** (`.agents/skills/<name>/` with `kind:
  workflow`). This would put a Claude-only runtime file into the cross-agent
  folder, and skills' versionless storage would have to grow versions just
  for this.
- **(c) A skill that wraps a workflow.** The model "may" load it, which is
  the opposite of forced. It also still needs everything in §3.3, §6 and §7.

## 6 Authoring and editing

The user is right that this can't be avoided. A workflow is code. Someone
has to write it before it can run, and every change is an edit, a test and
a save. Realistically, that someone is an agent in a thread. So the design
treats authoring as a guided thread with a fixed result: a new saved version.

### 6.1 What exists today and what Projects must add

| Needed | Today | Projects adds |
|---|---|---|
| Write a script from a plain-language flow | **Yes.** Any thread can, and the experiment threads did. Claude Code ships the `workflow-authoring` skill, and the Workflow tool's description tells the model to load it (whether it's auto-loaded in our `-p` threads is **UNVERIFIED**; the brief tells the thread to read it) | A standard authoring brief (§6.2) that bakes in the experiments' lessons |
| Test-run it | **Yes.** The thread calls Workflow with the inline script | The `args.smoke` convention, and recording the measured cost |
| Save it into the project | **No.** The project data folder isn't mounted in the thread sandbox, and there's no tool | MCP tools `view_workflow` (read) and `save_workflow` (write) (§6.4) |
| Start the work from the card | No | **New from description**, **Change…**, **Save from a run** actions that start or address a thread |
| Versions, diff, revert | No | §2.2 and the Versions view |
| Reviewable by non-programmers | No | The readable summary (§6.6) |

### 6.2 New from description

The user opens **New from description** and gives:
- a name;
- the flow in plain words, e.g. "writer drafts; an editor and a reader judge
  independently; the writer revises; stop when both give 8 or more, at most 4
  rounds";
- optionally, sample input for the test run and a token cap for it;
- optionally, a template to start from (§6.5).

Projects starts an **authoring thread** titled `author workflow: <name>`, in
the project's default repo (it may need to read the code the workflow will
work on). The thread gets a fixed brief that tells it to:

1. Read the `workflow-authoring` reference, plus the project's existing
   workflows and templates (`view_workflow`).
2. Write the script with the Projects conventions:
   - `meta` with `name`, `description`, `whenToUse`, `phases`, `params`;
   - outputs written by agents under `args.outDir`;
   - `args.prev` and `args.notes` honoured when continuing (§7);
   - loop caps and pass rules decided in code, and counts and lengths measured
     in code, never taken from an agent's self-report;
   - judges are fresh agents that read only the artifact;
   - small return values, with details written to files (§7.6);
   - `args.smoke` reduces the run to one loop and one item, at low effort.
3. **Smoke-test it:** run it with `smoke: true` and the sample input. If it
   fails, fix it and re-run, up to a small number of attempts.
4. Call `save_workflow` with the script, a version note, the readable
   summary, and the smoke result.
5. Report: what the workflow does, the summary, the smoke cost, and the
   estimated cost of a full run.

The authoring thread is a normal thread. The user can chat with it ("make the
reader a teenager instead"), and it saves again as v2, v3, and so on. When
the workflow is right, the user resolves the thread. Its cost is one thread
plus the smoke runs, and the card shows it.

### 6.3 Change…

**Change…** on a row asks "what should change?" (and offers *include the
last run's results*, so the thread can see what went wrong). Projects then
either:
- **messages the workflow's open authoring thread** if one exists, so the
  context and history of earlier edits carry over; or
- **starts a new authoring thread**, seeded with the current version (as
  `base_version`), the request, and optionally the last run's `result.json`
  and journal path.

The thread edits a copy in its temp folder, smoke-tests, and saves with
`base_version`. Its report shows a **diff** (Projects renders it from the two
versions; the thread doesn't paste it) and the new summary next to the old
one. If the save conflicts (§2.2), the thread re-applies its change.

**Hand edit:** the Code pane saves a new version directly. It does not run a
smoke test; the version is marked *not tested*.

### 6.4 The tools

Following the MCP tool shape (one read tool, writes split by input; see the
project's mcp-tool-granularity note):

| Tool | Args | Does |
|---|---|---|
| `view_workflow` | `name?`, `version?` | no name: list (name, version, description, summary); with name: the script and its version index |
| `save_workflow` | `name`, `script` *or* `script_path`, `base_version` (absent = create), `note`, `summary`, `smoke?` | validates (name, `meta` literal, size, syntax §11 Q7), writes a version, and returns `v<N>`. `script_path` lets a thread save the script Claude Code persisted for an inline run without pasting it again |

Who may save: the project setting for GitHub-style writes applies. The
default: an **authoring thread** saves its own workflow directly, because the
user started it for exactly this and the save can be reverted. Any **other
thread** saving or creating a workflow gets a decision card *"Thread X wants to
save novel-loop v5"* with the summary and the diff (§11 Q3).

### 6.5 Templates and parameters

Most needs should be met by **parameters on an existing workflow**, not new
code:

- `meta.params` declares them as a pure literal, for example `{ maxLoops:
  {type: 'integer', default: 4, min: 1, max: 8, label: 'Max rounds'},
  threshold: {…}, judges: {type: 'string[]', default: ['editor',
  'reader']} }`. Claude Code accepting extra `meta` keys is **UNVERIFIED**.
  If it rejects them, the fallback is `const PARAMS = {...}` as the first
  statement, which Projects parses the same way.
- The Run form renders the params. A run's params are saved in `args.json`,
  and a re-run pre-fills them from the previous run.
- **Built-in templates** ship with Projects as read-only workflows (source
  "template"): *write → judge(s) → revise loop* (the novel loop,
  generalised), *fan out over items → process → check*, and *review →
  adversarially verify*. **Use template** copies one into the project as v1.
  It can be run as-is with parameters, or adapted by **Change…**.

### 6.6 Reviewing a script without reading JS

Each version carries a **readable summary** from two sources, kept visibly
apart (UX principle 5, concrete values):

- **Facts Projects extracts mechanically:** phases (from `meta`); the
  `agent()` call sites with their `label`, `phase`, schema yes/no, `model` /
  `effort` overrides and `isolation`; numeric constants named like caps
  (`MAX_*`, `THRESHOLD`); `params` and their defaults; whether it reads
  `args.prev` (supports continue). This is a light scan of the source, not
  execution, and it is labelled "from the code".
- **The author's description:** the `summary` the authoring thread wrote:
  the flow in one sentence per phase, the loop and stop rule, what goes into
  `outDir`. It is labelled "written by thread X".
- **Measured cost:** the smoke test, and later the average of real runs
  (agents, tokens, minutes).

The row shows a compact form of this, and **Summary** opens all of it. A
non-programmer reviews a change by comparing two summaries plus the diff.

### 6.7 Save from a run

Any thread may write and run an inline workflow. That's how the two
experiments started. The transcript's `Workflow` tool row offers **Save as
workflow…**. It asks for a name, pre-filled from `meta.name`, and calls the
same save path with the script from the tool call. The new workflow is v1,
marked *not adapted*. Its summary shows the Projects conventions it lacks
(e.g. "doesn't use `args.outDir`; can't continue"). **Change… → adapt to
Projects** fixes them in an authoring thread.

## 7 Reuse and continuation in one thread

The user's scenario: run a task with a workflow in thread T, read the result,
tell T something new ("the ending is too neat; make it 4,000 characters"),
and run the workflow again in T.

### 7.1 How new instructions reach the next run

Three channels, all visible in `args.json`:

1. **The command text:** `/workflow:novel-loop make the ending ambiguous` →
   `args.input`.
2. **Messages in between:** when a run starts in a thread that has had
   earlier runs, Projects writes the person's messages since the previous run
   (verbatim, with times) to `<run>/notes.md` and passes `args.notes`. The
   composer chip shows *"carries 2 messages since run 1"* with a toggle, so
   nothing is passed silently.
3. **The previous output:** `args.prev` points to run N-1's folder and
   `result.json` (§7.3).

Projects does not ask the thread's model to rewrite the instructions into
args. The handover is mechanical and can be shown. The script's agents read
`notes.md` themselves.

### 7.2 Continue or fresh

- **Continue (default when the thread already has a run of this workflow):**
  `mode: "continue"`, `args.prev` set. A script that supports it (the summary
  shows "supports continue") picks up from the previous output. For example,
  the novel loop skips drafting and its first round judges and revises
  `prev`'s `final.md`.
- **Fresh:** `mode: "fresh"` and no `prev`. Notes are still passed, because
  they are the user's instructions.
- **Picking:** the composer chip *Continue from run 2 ▾ | Start fresh*. The
  menu also lists older runs ("continue from run 1"). Typed text with no chip
  (IM, API) uses the default. A workflow without continue support offers only
  *Start fresh*, and the chip says why.
- Projects can't make a script continue: that's the script's job, which is why
  continue support is part of the authoring brief and the summary.

### 7.3 Run folders

```
library/outputs/workflows/<thread-slug>/
  run-1/  script.js  args.json  notes.md?  <agents' files>  result.json  journal.jsonl
  run-2/  …                                       ← reads run-1 via args.prev
```

- One folder per run, never reused. Run N reads N-1 only through the paths
  in `args.prev`. A run's folder is not changed after it ends; this is a
  convention, not enforced.
- `result.json` is the workflow's return value (from the task notification's
  output file). `journal.jsonl` is copied when the run ends.
- The library tree shows them, so other threads and the coordinator can read
  any run.

### 7.4 Thread state

The `threads.workflow` column becomes `threads.workflow_runs`, a short JSON
list (per the prefer-column note: the per-thread list is written by one
transactional method and omitted from `SaveThread`):

```
{n, name, version, mode, from_run, args_path, run_id, task_id, session_id,
 status: starting|running|done|failed|stopped|not_started,
 agents, tokens, started_at, ended_at}
```

### 7.5 Which version a re-run uses

- **Default: the current version** at the time of the run, so a fix made with
  **Change…** applies to the next run. When it differs from the previous run's
  version, the chip says *"uses v5 (changed since run 2: …note…)"*, with a
  link to the diff.
- **Pin:** the chip menu offers *same version as run 2* (for example, to
  repeat a run exactly with new notes).
- **Resume** (§7.8) always uses the run's own `script.js`.
- A continue across versions works, because the contract between runs is
  files and `args`, not script internals.

### 7.6 Context growth across runs

Each run adds to the thread's Claude Code session: the generated instruction,
the `Workflow` call, the "launched in background" result, and the
notification with the return value. Measures:

- **The script isn't in the context.** The call uses `scriptPath`, never an
  inline `script`.
- **Small return values:** the authoring brief and the templates return a
  summary (status, scores, file paths), not full histories. The novel loop's
  `history` of full verdicts would be several k tokens per run. Projects
  shows the size of the return on the run row, so a bloated one is visible.
- **Agents' work never enters it.** Agents run in their own contexts, and only
  the return value comes back.
- **Compaction:** before starting run N+1, if the session's context is above
  a threshold (we know it from the last turn's usage), Projects runs the
  existing `/compact` first, with a fixed instruction to keep the run list
  and the last run's result. This is only done **between** runs, never during
  one: compaction during a run could drop the pending notification.
- **A fresh session per run** (`/clear` first) keeps the context flat but
  loses the chat's thread of thought. Projects doesn't do it by default. It
  is available as the user's own `/clear` between runs, and §8.2 applies
  (a finished run needs no resume).

### 7.7 Plain messages between and during runs

- **Between runs:** normal chat. The thread answers using its context and
  can read any run folder ("which judge complained about the ending?").
  These messages become the next run's `notes.md` (§7.1).
- **During a run:** the run is a background task, and the thread's turn
  ended at launch. A message starts a normal turn, so the user can ask
  questions while it runs. The run row stays *running*. A second
  `/workflow:` is refused. If the model tries to call `Workflow` again
  during a run, Projects flags it in the transcript; it does not block it
  (§11 Q6).

### 7.8 Resume vs re-run

| | Resume | Re-run |
|---|---|---|
| When | A run that didn't finish (thread stopped, Projects restarted, agent errors) | Any time after a run ended |
| Run number | Same run N | New run N+1 |
| Script | Run N's `script.js` | Current version (or pinned) |
| Args | Run N's `args.json` | New: input, notes, prev |
| Needs | The same Claude Code session (`session_id` unchanged) | Nothing |
| Button | **Resume run N**, or **Restart run N** if the session is gone | **Run again** (opens the chip) |

### 7.9 Progress and history on the thread card

- **Header line:** the current or last run,
  `novel-loop · run 3 · v5 · Loop · 9/13 agents · 310k tok`, or
  `run 3 done · 7/7`.
- **Runs list** (expandable on the card and in the thread panel): one row per
  run, with number, version, mode (fresh / continued from N), status,
  agents, tokens, minutes and a link to the folder. A failed or stopped run
  shows Resume or Restart.
- **Transcript:** each `Workflow` call row is labelled "run N" and expands
  into its phase/agent tree (§8.1).

## 8 Visibility and reliability

### 8.1 Per-agent progress

- **agentboot:** `TaskEvent` gains `Workflow []WorkflowAgent` from
  `task_progress.workflow_progress[]`: `label`, `phase`, `state`, `model`,
  `tokens`, `resultPreview`. The field names are from the 2.1.259 probe, **except
  `phase`, which needs re-checking**. Only the latest snapshot is kept per
  task.
- **Transcript tree, card line, runs list:** §7.9. The coordinator's status
  line gains `workflow=<name> run <n> <phase> <done>/<total>`.

### 8.2 Run id, resume, session loss

- `run_id`, `task_id` and `session_id` are stored per run (§7.4).
- **Interrupted:** the banner shows **Resume run N**, which sends the fixed
  message `Workflow({scriptPath: <run>/script.js, resumeFromRunId})`. It is
  never automatic: agents that were running restart from scratch, and their
  side effects could repeat. The check from §3.3 applies again.
- **Session gone** (`/clear`, a profile change, or a missing journal): the
  banner says resume is impossible and offers **Restart run N** (same script
  and args, fresh run id, same folder cleared after confirmation).
- **CLI older than 2.1.305:** resume re-runs completed agents inside
  `parallel()`/`pipeline()`. Projects warns on the Resume button.

### 8.3 Artifacts

§7.3.

### 8.4 Cost guardrails

- **In the script:** loop caps, agent counts, `effort: 'low'` for mechanical
  stages, enforced by the authoring brief and the templates.
- **Projects-side:** per-project defaults *max tokens per run* and *max
  minutes per run*, shown and overridable in the Run form. Projects sums
  `tokens` from §8.1 and stops the thread's turn at the cap. The run is then
  resumable with a higher cap. This needs §8.1.
- **Possibly in Claude Code:** a "+<N>k" budget directive in the generated
  message would make `budget.total` a hard ceiling. **UNVERIFIED** in `-p`;
  probe it before relying on it.
- The smoke cost and the average real-run cost appear on the row, so the user
  sees the price before pressing Run.
- Agents run inside one thread and don't count against
  `max_running_threads`. The live agent count on the card makes this visible.

### 8.5 Human gates

There is no mid-run input, so a gate splits the flow into runs. A script that
needs a person returns `{needs_user: "<question>", next: "<workflow>",
next_args}`. Later, Projects turns this into a decision card. A yes starts
the next run in the same thread, in continue mode, with `args.prev` set
(§7). v1 relies on the thread's normal report or `NEEDS_INPUT:`.

## 9 Versions and the code each step touches

The round-2 feedback moves authoring and re-runs **into v1**: without
authoring there is nothing to run, and without re-runs the user's main
scenario fails. Progress moves up as well, because with several runs per
thread an opaque task is unusable.

**v1: author, save, run, and re-run**

| Piece | Files |
|---|---|
| Storage, versions index, `meta`/`params` literal reader, mechanical summary scan, repo/template sources | `projects/internal/project/layout.go` (`WorkflowsDir`), new `workflows.go`, `workflow_summary.go` + tests |
| `view_workflow` / `save_workflow` MCP tools (version check, decision card for non-authoring threads) | `projects/internal/project/*_tools.go` (session tools), `mcp-tools.md` |
| Authoring brief; **New from description**, **Change…**, **Save as workflow…** starting or messaging threads | `workflows.go` (brief text), `service_ops.go`, thread start path |
| `/workflow:` grammar, `cmdWorkflow`, args/notes/prev, continue/fresh, coordinator → start thread | `commands.go`, `service_ops.go` (`runCommand`), `coordinator*.go`, tests |
| Run folders, `threads.workflow_runs` column, `Workflow` allow in thread settings, start check, compact between runs | `threads.go` (`writeSettings`, settle hook), `db` migration (one column), `compact.go` |
| Per-agent progress | `agentboot/engine/convert.go` (`TaskEvent`) + a recorded-stream test |
| API: list/view/save/revert/diff, Run, runs per thread | `internal/server/module/thread` and the project module, swagger, `task codegen` |
| UI: Workflows section (rows with summary, Versions with diff, Code), New/Change dialogs, Run form, composer chip, runs list on the card, transcript tree and **Save as workflow…** | `CustomCommandsDialog.tsx` (or a sibling), `ProjectSettingsDialog.tsx`, `Composer.tsx`, `hooks/useCustomCommands.ts`, thread card/panel, `transcript/…`, i18n en/zh/ru |

**v1.1: guard and recover**
- Resume / Restart banners, journal and result copy, CLI version warning.
- Token and minute caps (needs v1's progress tokens).
- Built-in templates and the params form (v1 ships with `params` parsing,
  and one template if time allows).

**v2: stages and automation**
- `needs_user` / `next` → decision card → next run.
- `message_thread` with `workflow` (cited relay); schedules firing
  `/workflow:`; IM listing.
- If gates or session loss hurt in real use: pipelines.md §R3.4's option C (a
  Projects-owned stage driver around these workflows).

v1 is now a large feature. A natural PR split: (1) storage + versions +
tools + authoring threads; (2) command + runs + continue/fresh + start
check; (3) progress + card/transcript UI.

## 10 Risks

- **Research preview:** the Workflow tool's API and events can change. The
  parsing is isolated in one converter with a recorded-stream test.
- **Authoring quality:** an agent-written script can be wrong in ways a
  smoke run doesn't show (lenient judges, plateauing scores; see the novel
  loop). The summary, diff and measured costs help, but the user still
  judges the first real runs. Templates reduce how often new code is needed.
- **Gateway / other models:** whether Workflow works with a non-Anthropic
  model through the gateway is **UNVERIFIED**. The start check reports it if
  the tool is missing.
- **Cost:** one command can spend hundreds of k tokens. The prefix, the
  summary's measured cost, caps and live tokens make this visible.

## 11 Open questions for the user

1. **Where:** one **Skills** view with a Workflows section (recommended, also
   a settings tab), or a separate **Workflows** tab?
2. **Merge depth:** (b) shared surface with separate files and the
   `/workflow:` prefix (recommended), or (b′) stored inside
   `.agents/skills/`?
3. **Saving:** may an authoring thread save its workflow directly (versioned
   and revertible; recommended), with other threads going through a decision
   card? Or should every save be a card?
4. **Re-run default:** should a re-run in the same thread **continue** from
   the previous run by default (recommended), and carry the messages since
   then as notes by default?
5. **Version on re-run:** the current version (recommended, with the change
   shown), or the version the thread first used unless the user chooses?
6. **During a run:** allow chat with the thread (recommended), or hold
   messages until the run ends?
7. **Coordinator:** `/workflow:x` typed to the coordinator starts a thread
   directly (recommended), or goes through a proposal card?
8. **Schedules:** does a schedule the user wrote that fires `/workflow:x`
   count as their opt-in (recommended yes)?
9. **Syntax check on save:** use `node --check` when Node is installed and
   skip it otherwise?
10. **PR split:** OK to ship v1 as the three PRs in §9?

## 12 Decisions

_None yet._

</details>
