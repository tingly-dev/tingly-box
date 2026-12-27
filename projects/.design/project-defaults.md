# Project defaults

> Status: **decided and built** (2026-12-09). The user approved every
> recommendation below (§5). It is built in four stacked PRs: #3091 (field
> classification, Fork), #3092 (storage, API, the defaults dialog), #3093 (Create
> copies the defaults, the New project line) and #3096 (per-tab reset / save as
> defaults). §6 lists where the build differs from the proposal.
> Related: [config-storage.md](./config-storage.md) (where a setting lives),
> [automation-settings.md](./automation-settings.md), [projects.md](./projects.md),
> `../../.design/ux-principles.md`.

## Problem

Every new project starts from the same built-in values: `auto` permissions, four
threads at once, the connection's default model, every automation switch off, no
GitHub approvals. A user who always works the same way (a stronger coordinator
model, six threads, auto-start on, "publish" approved, home skills off) changes
the same five tabs again for every project. The list of settings keeps growing
(Automation #3060, Skills #3073, System prompt #3027, output style next), so the
cost grows with it. There is no place to say "start my projects like this".

## 1. Inventory

What each per-project setting is today. **Built-in** is what `Service.Create`
gives a new project (`service_ops.go`; empty strings follow something else, see
"Already global"). **Fork** is whether `Service.Fork` (`fork.go`) copies it.
**Default?** is whether the setting belongs in the user's project defaults.

| Tab | Field (`db.Project` / storage) | Built-in | Already global? | Fork | Default? |
|---|---|---|---|---|---|
| Basic | `name` | (required) | – | `+ " (fork)"` | no: project-bound |
| Basic | `goal` | "" | – | yes | no: project-bound |
| Basic | `repos`, `primary_repo_path`, directory mode (`disable_worktree`) | none | – | yes | no: paths on disk |
| Basic | `thread_permission_mode` | `auto` (`db.DefaultThreadPermissionMode`, stamped at create) | constant in code | yes | **yes** |
| Basic | `coordinator_profile`, `thread_profile` | "" | "" = the host's Claude Code connection default (Tingly Box `config.json`, Claude Code scenario), followed live | yes | **yes** (checked at create, see §3) |
| Basic | `coordinator_model`, `thread_model` | "" | "" = `Host.ThreadEnv`'s default model, followed live | yes | **yes** |
| Basic | `coordinator_effort`, `thread_effort` | "" (endpoint default) | – | yes | **yes** |
| Basic | `max_running_threads` | 4 (`db.DefaultMaxRunningThreads`) | constant in code | yes | **yes** |
| Automation | `coordinator_auto_answer` (+ `_since`) | "" = off | – | yes (`since` = fork time) | **yes** (`since` = create time) |
| Automation | `thread_auto_answer` | "" = the thread kind's default (after 5 min) | – | yes | **yes** |
| Automation | `decision_expiry_hours` | 0 = never | – | yes | **yes** |
| Automation | `auto_start_requests` | false | – | **no**, on purpose ("granted per project") | **yes**, see open question Q2 |
| Automation | `prompt_suggestions` | false | – | yes | **yes** |
| Skills | `skills_repo_off`, `skills_home_off` | false (both read) | the skills themselves are global: `~/.claude/skills`, `~/.agents/skills` | yes (the field is a `FieldSetting`; this table said no before it was corrected, 2026-12-23) | **yes** |
| Skills | the project's own skills (`<project>/.agents/skills/…`) | none | `custom_commands` in Tingly Box `config.json` is the global fallback, followed live | **no** (`CopyAssets` copies memory and library only) | no: already global via `custom_commands`; project files are project content |
| GitHub | `github_auto` | `[]` (ask for everything) | – | **no**, on purpose | **yes**, see Q2 |
| GitHub | `notify_pr_conflicts` | false | – | yes (`FieldSetting`, corrected 2026-12-23) | **yes** |
| Automation | `config.notifications` (sparse JSON) | all on | – | yes | **yes** |
| Directories | `config.project_files` (reads the directories from the web) | off | – | **no**, a grant per project (`db.ConfigWithoutGrants`) | **no**: `PATCH /projects/defaults` answers 400, and a project made from the defaults drops it |
| GitHub | `thread_github_access` | legacy, read once to migrate | – | – | no |
| Sandbox | `thread_sandbox` | "" = host | sandbox registry is per machine | yes | **yes** (checked at create) |
| Sandbox | `thread_memory_bytes`, `thread_tasks`, `thread_cpu` | 0 = unlimited | – | yes | **yes** |
| Schedule | `schedules` rows | none | – | no | no: the message names the project's work; a later "template" could carry them (§2c) |
| Memory | `instructions` | "" | user-level `CLAUDE.md` already reaches every Claude Code session | yes | **open, Q3** |
| Memory | memory files (`<project>/memory/`) | `MEMORY.md` index | – | yes | no: project knowledge |
| Usage | – (derived from threads) | – | – | – | n/a |
| Files | – (the project's sent files, read-only) | – | – | – | n/a |
| System (#3027, open PR) | `coordinator_prompt` | "" = built-in prompt, followed live (updates included) | built-in text in code | yes (in the PR) | **yes** |
| Output style (in progress) | not yet defined | – | – | – | expected **yes**; the field must be classified in the same change (§3, the field test) |
| (state) | `paused`, `starred`, `archived_at`, `type`, `path`, `main_thread_id` | – | – | reset | no: state, not settings |

Other global settings near this, not project settings: `projects_dir` and
`custom_commands` in Tingly Box `config.json`; `TINGLY_PROJECT_HOME`,
`TINGLY_GITHUB_TOKEN/USER` env; the standalone app's `settings` row
`connection` (Chats); notification preferences (per browser, `localStorage`).

**What this shows**

- About 22 fields are copyable. Basic's thread-defaults card, Automation, the
  Skills switches, GitHub, Sandbox and Prompt are made almost entirely of them.
- Three settings already have a *live* global default, through "empty means
  follow": profile, model and coordinator prompt. They keep working; a user who
  leaves them empty in the defaults keeps following the host.
- Fork already is "copy settings from a project", but its field list is written
  by hand and has drifted (`skills_*_off`, `notify_pr_conflicts` missing). One
  shared classification fixes fork and defaults together (§3).
- Folders (`type = folder`) have their own sessions and no settings dialog for
  these tabs; they are out of scope (Q5).

## 2. Where the user sets defaults

| Option | Clarity | Effort | As settings grow |
|---|---|---|---|
| **(a) "Project defaults" mirroring the tabs** | High: one obvious place, same controls and words as a project's settings | Medium: one endpoint, the dialog in a defaults mode | Good **if** the dialog is reused: a new tab/field appears in both automatically |
| **(b) "Save as defaults" / "Reset to defaults" in each project** | Medium: fast for someone who just tuned a project; invisible to someone who never opens settings; what is the default is not visible anywhere | Low on its own | Good (works on whatever the tab holds) |
| **(c) Named templates at create time** | Medium: a picker in New project is a mode choice (ux §2); naming and managing templates is work most users do not want | High: list CRUD, picker, per-template edit | Good, but multiplies the surface |
| **(d) Copy from an existing project (Fork)** | Low for this need: fork also copies directories, memory and library, so it is "duplicate a project", not "start fresh like that one" | None (exists) | Needs the shared field list or it keeps drifting |

**Can the settings dialog run in "defaults mode"?** Yes, cheaply. Every tab is
already `({ project, patch })`: it reads a `Project` and sends a `Patch`. Defaults
mode passes a `Project`-shaped object built from the effective defaults and a
`patch` that writes the defaults instead of the project. What changes:

- **Tabs shown:** Basic, Prompt (including output style), Skills,
  GitHub, Sandbox. Same order as project settings, omitting Directories, Memory,
  Schedule, Files and Usage.
- **Basic:** the "Thread defaults" card (permissions, models, efforts,
  threads at once) and the Automation card. Name, goal, directories, runtime diagnostics and the
  project-management card are hidden.
- **Skills:** the two switches; the "sources" list needs a project, so it is
  hidden (or lists only the home sources).
- **GitHub:** the approval switches and presets are shown without the "applies
  to `<dirs>`" row and its "Change in Basic" link; the no-directory empty state
  does not apply.
- **Sandbox:** sandbox and quota as they are; a sandbox not available on this
  machine is offered as today.
- **Footer:** "Save defaults", with "Applies to projects created from now on".
- An info line under the tabs says what defaults do and do not touch (§3).

The prototype (screenshots in the PR thread) did this with a React context flag
and about 40 changed lines in `ProjectSettingsDialog.tsx`.

**Recommendation: (a) + (b), entry on the Projects page.**

- **Entry point:** a "Project defaults" button in the Projects page header,
  beside "New project", and an "Edit defaults" link in the New project dialog
  next to a one-line summary of what the new project will get (`auto ·
  claude-sonnet-4-5 · 6 threads at once · auto-start on`). That is where the user
  is when they create projects (ux §11, §12), and it works the same embedded in
  Tingly Box and in the standalone app. Tingly Box's System settings could link
  to it later; it should not be a second copy.
- **(b)** inside each project's settings: "Reset to defaults" on each card that has
  defaults (2026-12-23; was one per tab; fills that card's form from the defaults; nothing changes until Save, so it is reversible)
  and "Save tab as defaults" (writes this tab's values into the defaults, with a
  confirm naming the fields). Per tab, not per project: the tabs already have
  one Save each, and a whole-project reset would surprise on tabs the user is
  not looking at.
- **(c) not now.** Keep the storage shaped so the defaults can later become the
  template named "Default" in a list (§3) without a migration of meaning.
- **(d) stays as it is**, but moves onto the shared field classification.

## 3. Inheritance semantics

### Snapshot at create time (recommended)

A new project copies the effective defaults into its own columns when it is
created. Afterwards the project owns them; changing the defaults never changes
an existing project.

Why not live inheritance with per-field overrides:

- **It is already the model one level down.** A thread copies its project's
  model, effort, permission mode and auto-answer at start and does not follow
  later changes (`pinThreadDefaults`, `thread_defaults_snapshot_test.go`). Global
  → project → thread, each copied once, is one rule to learn.
- **Side effects stay on the surface the user is on (ux §12).** With live
  inheritance, raising "threads at once" or turning on `bypassPermissions` or
  GitHub "merge" in the defaults would change every running project at once,
  including ones the user forgot. Permission-like settings must not move under a
  running project.
- **Cost.** Live inheritance needs a tri-state (inherit / set) on every column:
  nullable columns or an overrides map, every control showing "inherited from
  defaults" vs "set here", and every reader resolving two layers. That cost is
  paid again for every new setting.

What stays live is what is already live by meaning: an **empty** profile, model
or coordinator prompt follows the host's connection default or the built-in
prompt. Leaving those empty in the defaults keeps that behaviour.

### What existing projects see when defaults change

Nothing. The defaults dialog says so ("Projects you already have keep theirs").
To pick up new defaults a user opens the project and uses "Reset to defaults"
on the cards they want.

**How a project shows it differs.** Each copyable tab's footer, when saved, says
"Same as your project defaults", or offers "Save tab as defaults"; each card
that differs shows its own "Reset to defaults" in its header. It is computed in the browser from the project and the defaults
(read when the dialog opens), so it needs no storage. It informs; it does not
suggest that differing is wrong. (Proposed first as a dot per field; the footer
line was built instead, see §6.)

A bulk "apply to all projects" is left out (Q4): it is the live-inheritance side
effect in one click.

### Storage

- **Where:** Projects' own database, the `settings` key/value table, key
  `project_defaults`. Not Tingly Box's `config.json`: the standalone binary has
  none, and `projects` must not import the host. The settings table already
  exists in both builds (the standalone `connection` row uses it). This follows
  `config-storage.md`: one global row, no cross-project query, no runtime state.
- **Shape:** a JSON object using the same field names as the project PATCH body
  (`thread_permission_mode`, `max_running_threads`, `github_auto`, …), plus a
  version:

  ```jsonc
  { "v": 1, "values": { "thread_permission_mode": "auto", "max_running_threads": 6, "auto_start_requests": true } }
  ```

  **Sparse:** only fields that differ from the built-in value are stored (a Save
  drops the rest). An untouched field therefore keeps following the built-in, so
  a later change of a built-in default (as `acceptEdits` → `auto` once was)
  still reaches the users who saved defaults for something else.
- **API:** `GET`, `PATCH` and `DELETE /api/v1/projects/defaults`, each
  answering `{ defaults, builtin }` (both complete and `Project`-shaped, so the
  dialog shows effective values and reuses its tabs). PATCH takes the settings
  part of a project's PATCH and runs the same checks (one function,
  `Service.applySettings`, behind `UpdateProject` and `UpdateDefaults`); DELETE ("Restore built-in") clears the row. The route is
  static and sits beside `/projects/{id}`.
- **One list of fields.** A table in `project/` classifies every `db.Project`
  field: `copyable` (defaults and fork), `fork-only` (directories, goal,
  instructions), `granted` (auto-start, GitHub: copied from defaults, where the
  user set them on purpose, not on fork), `state`. `Create`, `Fork`, the defaults
  API and the reset all read it. A test walks `db.Project`'s fields with
  reflection and fails on an unclassified one, so the next setting (output
  style) cannot be added without deciding this; it also stops fork drifting.
- **Applying at create:** `Create` = built-in ← stored defaults ← what the
  create request names. Values that may no longer be valid are checked then:
  a profile that was deleted or a sandbox missing on this machine falls back to
  the built-in and is logged (a notice on the new project is not built yet). An
  unknown key from a newer version is ignored and kept on save.

### Migrations

- **Upgrade:** no row → built-ins → every new project starts exactly as today.
  Existing projects are not touched.
- **New setting:** nothing to migrate: sparse storage means it reads its
  built-in until the user sets it.
- **Renamed or replaced setting** (like `thread_github_access` → `github_auto`):
  the same change adds a step to `db.migrateData` that rewrites the key inside
  `project_defaults` and bumps `v`. Reading tolerates the old key for one
  release.
- **Templates later (c):** `project_defaults` becomes the first entry of a
  `project_templates` list (`{ name: "Default", values }`); the values format is
  unchanged.

## 4. Plan

| Phase | What | Estimate |
|---|---|---|
| 1. Backend | Field classification + reflection test; fork reads it (fixes the three missing fields); `project_defaults` row; `GET/PATCH/DELETE /api/v1/projects/defaults` with shared validation; `Create` applies defaults with the fallback; codegen | ~1 day |
| 2. Defaults UI | Defaults mode of `ProjectSettingsDialog`; "Project defaults" on the Projects page; summary + "Edit defaults" in New project; en/zh/ru strings; mock handlers; tests | ~1.5–2 days |
| 3. Per-project actions | "Reset to defaults" per card, "Save tab as defaults" (with confirm), "same as defaults" in the footer | ~1 day |
| later | Named templates (c), only if asked for | ~2–3 days |

Phases 1 and 2 ship together (a backend without the UI helps nobody). The
System tab (#3027) and output style should land first or be classified in the
same PR as phase 1, whichever merges second.

## 5. Questions, decided

The user approved all six recommendations (2026-12-09, "lgtm each go ahead"):
Q1 entry on the Projects page, Q2 the defaults carry the grants, Q3 no
Instructions, Q4 existing projects never change (no bulk apply), Q5 folders
left out, Q6 one set of defaults now, templates later.

- **Q1. Entry point.** A "Project defaults" button on the Projects page (and a
  link in New project), as recommended, or a section in Tingly Box's global
  System settings?
- **Q2. Granted settings.** Fork deliberately does not copy `auto_start_requests`
  and `github_auto`, because they let work happen without the user. Should
  defaults carry them? Recommended: yes, since the user sets them on purpose in
  the defaults; New project's summary line names them when on.
- **Q3. Instructions.** Include project Instructions as a starting text in the
  defaults ("always open PRs as drafts")? The user-level `CLAUDE.md` already
  covers rules for every session; Instructions are usually about the project.
  Recommended: no for now.
- **Q4. Existing projects.** Confirm that changing the defaults never changes
  existing projects (per-tab Reset only, no bulk apply).
- **Q5. Folders.** Should working folders' sessions also start from the thread
  part of the defaults (permissions, model, effort)? Recommended: not in this
  change.
- **Q6. Templates.** Is one set of defaults enough for now, or are named
  presets (e.g. "careful" vs "autonomous") wanted soon?

## 6. As built

- **Classification** (`projects/internal/project/project_fields.go`): the kinds
  are `FieldSetting` (fork + defaults), `FieldGrant` (defaults only),
  `FieldContent` (fork only) and `FieldState`. `copyFields` copies by kind and
  panics on an unclassified field; `TestEveryProjectFieldIsClassified` catches
  one first. A new column needs its entry there. `CoordinatorPrompt` is a
  `FieldSetting`: the Prompt tab is a defaults tab, and the prompt has its own
  route, `GET`/`PUT /projects/defaults/coordinator-prompt`, like a project's.
- **API**: `GET`, `PATCH` and `DELETE /api/v1/projects/defaults`, each
  answering `{ defaults, builtin }` (both `Project`-shaped, so the dialog
  reuses its tabs unchanged). PATCH rather than PUT: it takes the settings part
  of a project's `UpdateProjectRequest` and runs the same checks through the
  shared `applySettings`; a project-only field (name, goal, instructions,
  directories, star, pause, archive) is a 400.
- **Storage**: as proposed (`project_defaults`, `{ v: 1, values }`, sparse,
  unknown keys kept, a value that no longer decodes skipped).
- **Create** (`Service.fromDefaults`): a removed profile or an unknown sandbox
  falls back to the built-in value and is logged; the project does not yet show
  a notice about it. Folders do not read the defaults.
- **Per-tab actions**: instead of per-field dots, a saved tab says "Same as your
  project defaults" in its footer, or offers "Save tab as defaults" (the tab's saved
  values, after a confirm); a card that differs has "Reset to defaults" in its
  header (fills only that card's form, saved only with Save). On Basic only the thread-defaults card is reset or
  saved, never the name or directories.
- **Entry points**: the "Project defaults" button on the Projects page, the
  link in New project, and a gear before the "+" in the sidebar's Projects
  header (2026-12-12), which opens the Projects page with `?defaults=1`. The
  Workdirs header has no gear, on purpose (the user's choice, 2026-12-12):
  folders have no defaults of their own and do not read the project defaults
  (Q5). A gear there waits for folder defaults to exist.
- **System tab and output style**: not yet in the defaults dialog. Each joins it
  when it merges, by its field's classification and a `DEFAULTS_TABS` entry.
