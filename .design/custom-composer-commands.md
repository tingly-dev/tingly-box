# Custom composer commands (config-defined `/commands`)

> Status: **implemented**; **v3 (2026-12-03)** adopts the
> [Agent Skills](https://agentskills.io/specification) standard (`SKILL.md`)
> as the canonical format and puts discovery/parsing/validation in its own
> module. v1 (global `config.json` only) shipped in PR #2908; v2 (per-project
> `.claude/commands` files + editor) is superseded by v3's neutral
> `.agents/skills` storage. Builds on
> [`session-commands.md`](../projects/.design/session-commands.md) (`/compact`, `/clear`, `/btw`).
> Related: skills (`afk/skill`, `/api/v2/skill-*`) and
> [`projects.md`](./projects.md).

## Problem

The Projects composer offers three slash commands — `/compact`, `/clear`,
`/btw` — and they are **hard-coded**: the built-in list in
`frontend/packages/projects/src/components/Composer.tsx` (Projects' wrapper of
@tingly/composer, see [composer-package.md](./composer-package.md)) mirrors the
`parseCommand` switch in `projects/internal/project/commands.go`. A user who
wants `/review`, `/test`, `/explain` or a project-specific `/deploy-check`
has no way to add one without editing the source.

Claude Code already has the concept: a **custom slash command** is a
`name + prompt template` (in `.claude/commands/*.md`), and a **skill** is a
larger `SKILL.md` package. Projects copies the user's `.claude/commands` into
the sandbox (`projects/internal/project/sandbox.go`), but they do **not** work
from the web composer: the parser sends any unknown `/word` on as literal text
with a leading space (`literalPrompt`), so the CLI never sees it as a command.
The gap this design closes is: *a user-defined `name → prompt` pair, usable as
`/name` in the Projects composer.*

## Goals

- A user can define a command as a `name + description + prompt` triple in
  config, without rebuilding.
- Typing `/name` (or picking it from the menu) sends the configured prompt to
  the thread, with the user's optional arguments folded in.
- Built-ins keep working and cannot be shadowed; a bad config entry never
  breaks the app or silently turns into a different command.

## Non-goals (v1; some superseded by v2)

- ~~No command management UI; no per-project scope~~ — **v2 adds both**: a
  per-project command editor opened from the composer, stored as project files.
- No skill merge or skill editing in v2 (skills stay a later step; the same
  directory layout leaves room for `.claude/skills`).
- No IM command-menu integration (the session is web-only in this proposal).
- No positional arguments (`$1…$9`), no default/required-argument metadata.
- No new transcript card/badge; the expanded prompt is the transcript.

## Config: schema and location

**Location.** Tingly Box's config file, `~/.tingly-box/config.json` — the same
file that already holds `ui_prefs`, `default_max_tokens`, etc. It is
human-editable, backed up and synced with the rest of the config. A **new
top-level key** `custom_commands`:

> **v2 change.** `custom_commands` in `config.json` is now a **global,
> read-only fallback**: it still loads (and keeps the same rules below), but a
> project's own `.claude/commands` files override it by name, and the composer
> editor does not write to `config.json`. See
> "[v2](#v2--per-project-claudecommands-files-and-the-command-editor)" for the
> per-project model that is the default now.

```json
{
  "custom_commands": [
    {
      "name": "review",
      "description": "Review the working diff and report bugs",
      "prompt": "Review the working-tree diff. Report correctness bugs and missing tests only.\n\n$ARGUMENTS"
    },
    {
      "name": "explain",
      "description": "Explain a file or symbol",
      "prompt": "Explain what the following does, for a new contributor, in a short numbered list: $ARGUMENTS"
    }
  ]
}
```

| Field | Required | Rules |
| --- | --- | --- |
| `name` | yes | Lowercase `^[a-z][a-z0-9-]{0,31}$`; unique (case-insensitive); **must not** equal a built-in (`compact`, `clear`, `btw`) or a name in `unsupportedCommands` (`model`, `help`, `init`, …). |
| `description` | yes | One line, ≤ 120 chars. Shown in the `/` and `+` menus. User-authored (not translated). |
| `prompt` | yes | Non-empty, ≤ 50 000 chars. `$ARGUMENTS` is the one placeholder (optional); any other `$word` is literal. |

**Validation is split by what each side knows.**

- **Structure** (`internal/config`, at load): name shape, duplicates,
  description/prompt presence and length. An entry that fails is skipped with
  a `logrus.Warn` naming it and the reason; the file keeps it, so a typo is
  reported and fixed rather than silently rewritten. One typo must not brick
  startup.
- **Reserved names** (`projects/internal/project`, when the host's commands
  are read at `NewService`): a name that equals a built-in (`compact`, `clear`,
  `btw`) or a name in `unsupportedCommands` (`model`, `help`, `init`, …) is
  dropped with a warning. Projects owns both lists, so the knowledge stays in
  one place. Duplicate names are checked here too, defensively.
- The commands are read **once per Projects start**; a `config.json` change
  applies on the next restart. (The host reopens Projects then.)

**Why snake_case** `custom_commands`: matches the surrounding JSON keys
(`default_max_tokens`, `ui_prefs`, `multi_tenant`).

## How the commands reach the composer (the backend need)

The browser cannot read `config.json`, so discovery needs a small backend path.
It also lets expansion live in one place rather than in the client.

1. **Host capability (optional, like `Launcher` / `MCPLauncher`).** In the
   `projects` package, beside the `Host` interface:

   ```go
   // CommandSource lets an embedding host supply user-defined composer
   // commands. Absent (standalone tingly-project) means "built-ins only".
   type CommandSource interface {
       CustomCommands(ctx context.Context) ([]project.CustomCommand, error)
   }

   // CustomCommand is one config-defined command as the composer sees it.
   // The prompt is included for the picker's hover preview; the server still
   // expands it on send.
   type CustomCommand struct {
       Name        string `json:"name"`
       Description string `json:"description"`
       Arguments   bool   `json:"arguments"` // prompt has $ARGUMENTS
       Prompt      string `json:"prompt,omitempty"`
   }
   ```

   Tingly Box's `internal/server/module/projects/host.go` implements it from
   `cfg.CustomCommands()`. Nothing changes for the standalone binary: no
   source → empty list.

2. **Endpoint.** `GET /api/v1/threads/:id/commands` on the thread module
   (`projects/internal/server/module/thread/handler.go`, next to `/btw`) →
   `{ "commands": [{name, description, arguments}] }`. Thread-scoped (not
   global) so a future per-project scope can filter here without an API
   change. **Built-ins are not returned**: the frontend already owns their
   i18n strings; the endpoint returns custom commands only. No prompt is sent
   to the browser (see below).

3. **Parser learns custom names.** `projects/internal/project/commands.go`
   gains `cmdCustom` and a command registry (`map[string]CustomCommand`)
   supplied by the service from the host. Resolution order in `parseCommand`:

   ```
   compact | clear | btw  →  unsupportedCommands  →  custom registry  →  text
   ```

   Config validation forbids a custom name from colliding with the first or
   third groups, so the last two never both match; unsupported is checked
   first anyway, so a stray reserved name can never be run as a custom
   command. The regex is unchanged (whole message, case-insensitive, optional
   argument). `personCommand` still refuses a message that carries
   attachments.

## Expansion semantics (the core decision)

**Selecting a command inserts its token; sending expands it on the server.**

- In the menu, picking `/review` inserts `/review ` into the composer (exactly
  like `/compact` does today). The user may type arguments, then Enter.
- `POST /threads/{id}/messages` carries `/review <args>` as ordinary text.
  `Service.SendWith` → `parseCommand` → `cmdCustom` → `runCommand` builds the
  prompt and **re-enters the normal send path with the expanded text** (source
  still "person", so it is a normal user message):

  ```
  expand(prompt, args):
    args = trim(text after "/name")
    if prompt contains "$ARGUMENTS":  replace every "$ARGUMENTS" with args
    else if args != "":               prompt + "\n\n" + args
    else:                             prompt (trim trailing whitespace)
  ```

- The transcript shows the **expanded prompt** as the user's message. This is
  honest (UX principle 5: show the concrete value, not the alias): the model
  received that text, so that is what the transcript shows. No new event kind.

**Why not the other two options?**

- *Insert the expanded prompt into the composer* leaks a long template into the
  box on a single pick, makes arguments awkward, and offers no advantage when
  the prompt is not meant to be edited. It is still a valid future mode if a
  "commands as editable snippets" need appears.
- *Expand in the browser and send plain text* avoids server work, but then a
  `/name` typed in any other client (or a retry, or IM) is sent on literally as
  `/name …` and the model sees a meaningless token. Since the list already has
  to come from the server, expanding there is nearly free and is the single
  interpreter.

**Safety.** A custom command is a normal user message through the thread's own
profile and gateway; it inherits the thread's sandbox, permissions and quotas.
`runCommand` refuses `cmdCustom` for a message that somehow carries attachments
(defence in depth). A custom name that collides with a built-in is rejected at
load, so it can never bypass `/clear`/`/compact` handling.

## Conflicts and resolution

| Situation | Behaviour |
| --- | --- |
| Custom name equals `compact` / `clear` / `btw` | rejected at config load (warn, skipped). |
| Custom name in `unsupportedCommands` (`model`, `help`, `init`, …) | rejected at config load (warn, skipped). |
| Custom name equals another custom name | first wins; later warns and is skipped. |
| `/reviewfoo` (prefix of `review`) | not a command → ordinary text (regex has no partial match). |
| `please /review` | not a command → ordinary text. |
| `/Review` | command (case-insensitive, like built-ins). |
| `/review` with an attachment | not a command → ordinary message (personCommand rule). |
| `/review` after a custom command is removed from config | falls through to text (`literalPrompt` prefixes a space) — no orphaned behaviour. |

## Composer UX

Two entry points, one list:

1. **Typing `/`** at the start of the message opens the floating menu (today's
   behaviour); custom commands join it, sorted by name after the built-ins.
   The filter is the text after `/` (widened from `^/[a-z-]*$` to
   `^/[a-z0-9-]*$` so digits filter too). If nothing matches, the menu closes
   (no "no results" noise for a 1–10 item list).
2. **One `+` button** in the composer's left cluster opens a dropdown. The
   commands — built-ins and custom, sorted by name — come first, because they
   are the list's content; below a divider sits a fixed **action area** with
   **Attach files** (when the host takes files). Picking a command inserts
   `/name ` into the box (so arguments can be added) and closes the menu;
   hovering a custom command shows its full prompt in a tooltip. Every
   composer has this same `+` and menu (`ComposerPlusMenu`); one without slash
   commands shows only the action area (see `composer-plus.md`).

```
       ┌───────────────────────────────────────────────────────┐
menu → │ /compact  optional instructions   Summarise …         │
from   │ /btw                              Ask beside …         │
+      │ /review  optional arguments       Review the diff …   │
       │ ───────────────────────────────────────────────────── │
       │ 📎 Attach files                                        │
       └───────────────────────────────────────────────────────┘
         ┌───────────────────────────────────────────────────┐
         │  +   Write a message…                         ⬆   │
         └───────────────────────────────────────────────────┘
```

- **Picking a command** inserts `/name ` in the box; the user adds arguments
  and sends. The transcript shows the expanded prompt the model received.
- **Hover** on a custom command row shows its configured prompt (the exact
  template that will be sent), so the user knows what the command does before
  picking it. The endpoint therefore returns the prompt; expansion still
  happens on the server.
- **Accessibility**: the button is an `IconButton` with `aria-label`; the
  dropdown is a standard `role="menu"` / `MenuItem` list; the typing menu is
  the existing `role="listbox"`/`role="option"` list.
- **Flat, one level**: no "Commands ▸" submenu. The commands are the menu's
  main content, so a submenu would add a hover/click to reach it, has no
  hover on the phone composer, and buys nothing at this list size; if the list
  grows, add type-to-filter in the menu (the `/` floating list already does
  it) rather than nesting.
- **i18n**: `composer.add` (the button's label), `composer.attach` (the file
  row), `composer.commandsArgsHint` ("optional arguments"). Built-in
  descriptions already exist; custom descriptions and prompts are user text
  (not translated).

> **History.** The first iteration used a text `/` button; it looked
> misaligned beside `+` and inserted a literal `/`. That became a Command (⌘)
> icon button beside `+`, with `+` kept as a one-click attach. After using it,
> the design owner chose the single `+` menu above (2026-12-03): two buttons
> crowded the box, and "只有一个加号在 composer 才更合理". The ⌘ button is gone.

## Transcript

The user turn is the **expanded prompt** (see expansion). No badge in v1. If a
"from `/review`" affordance is later wanted, the smallest change is an optional
`command` field on the message event so a chip can render above the text; that
is a separate, additive change and is not part of this proposal.

## Relationship to skills (and to `.claude/commands`)

> **v3 supersedes this section.** The owner's decision is that a composer
> command *is* a skill under the Agent Skills standard: the canonical form is
> `.agents/skills/<name>/SKILL.md`, and the composer is one activation surface
> for it (it expands the body into a user message). The table below records the
> earlier v1/v2 reasoning; keep it for history. What still holds: an activation
> is a one-shot prompt expansion, not a loaded capability with tools — the body
> is sent as the message, and the agent is not told a skill was involved.

| | Custom composer command (v1/v2) | Skill (Agent Skills) |
| --- | --- | --- |
| Shape | `name + description + prompt` in config or `.claude/commands/<name>.md` | directory + `SKILL.md` + resources |
| Who runs it | Projects, as a plain user message | the agent, via progressive disclosure / tools |
| Lifecycle | one-shot prompt template | loaded capability, may add tools |
| Storage (v3) | `.agents/skills/<name>/SKILL.md` | `.agents/skills/<name>/SKILL.md` |
| Storage (v1/v2) | `config.json` `custom_commands`; `.claude/commands` | `.claude/skills`, `/api/v2/skill-*` |

They share the mental model ("a named prompt"), and that is where the sharing
stops. Do **not** merge the systems: a command is not a capability and a skill
is not a macro. A future source adapter could feed the **same
`CustomCommand` shape** from `.claude/commands/*.md` (so a Claude Code user's
existing commands appear in the composer) and, separately, a skill could offer
a "run as command" shortcut. Both are follow-ups, not v1 — called out so the
seam is visible and the config format is not confused with skills.

## Phases

1. **Config + validation** (`internal/config`): `CustomCommand` type,
   `CustomCommands []CustomCommand` on `Config` (`json:"custom_commands"`),
   load-time validation with warnings, a `CustomCommands()` accessor returning a
   validated copy. Tests: reserved/duplicate/bad-name/empty-prompt skipped with
   warnings; good entries survive; config round-trips.
2. **Exposure** (`projects`): `CommandSource` capability + `CustomCommand`
   type; `thread` module `GET /threads/:id/commands`; root `Host` implements
   the source from `cfg`. Tests: endpoint returns names/descriptions only, no
   prompt; no source → empty; standalone build unaffected.
3. **Parser + expansion** (`projects/internal/project`): `cmdCustom`, registry
   on the service, `parseCommand` order, `runCommand` expansion + re-send.
   Tests: `/review`, `/review args`, `/Review`, `/reviewfoo` not a command,
   `$ARGUMENTS` substitution, append-when-no-placeholder, empty-args, reserved
   names never reach the custom branch, attachments gate.
4. **Composer** (`frontend/packages/projects`): fetch the list once per page
   (`GET /threads/:id/commands`; a small `useCustomCommands(threadId)` hook,
   cached), merge into the menu, widen the filter regex, add the command icon
   button + dropdown, i18n en/zh/ru. Component tests: built-ins + custom
   listed; digits filter; picking inserts `/name `; the command button opens
   the menu; send still hits the normal endpoint; no command button when
   `slashCommands` is off.
5. **Docs/rollout**: this doc stays the contract; `session-commands.md`'s "Not
   built" list points here. No feature flag: commands appear only if the user
   adds them to config, so an empty config is a no-op.

## Tests (summary)

- Config: every validation rule, one bad entry among good ones, round-trip
  through `Save()`.
- API: custom-only payload with the prompt for the hover preview, `arguments`
  flag derived from `$ARGUMENTS`, thread not found.
- Parser/expansion: the table above plus argument substitution.
- UI: menu composition, filtering with digits, insert-on-pick, the command
  button menu, slashCommands-off surfaces unchanged, en/zh/ru key parity.
- Regression: `/btw` and `/compact`/`/clear` unchanged; unknown `/foo` still
  sent as literal text (unless it matches a configured name).

## v2 — per-project `.claude/commands` files and the command editor

> **Superseded by [v3](#v3--agent-skills-neutral-storage-and-an-independent-module)**:
> storage moved to the neutral `.agents/skills/<name>/SKILL.md`; `.claude/commands`
> is now read-only compatibility. Kept for history.

Decision (owner): commands belong to a project, not to a global config file —
"全局 config 会很蛋疼", and managing one `.claude` directory per project keeps
the mental model simple. v2 edits **commands only**; skills follow the same
layout later.

### Where the files live

`<data dir>/<projectID>/.claude/commands/<name>.md`, i.e.
`Layout.CommandsDir(projectID)` beside `memory/`, `library/` and `threads/`
(`projects/internal/project/layout.go`).

- **Project data dir, not the worktree.** Every thread runs in its own
  worktree (or a scratch dir), so a `.claude` folder in a repository checkout
  would be absent for exactly the threads that need it, differ per branch, and
  need committing. The project's data directory is the same for all of its
  threads and is where the rest of the project's state already lives.
- **Claude Code's own shape.** `<name>.md` with a YAML frontmatter
  `description:` and the prompt as the body is what `.claude/commands` means
  upstream. If a later version executes these natively (or adds
  `.claude/skills`), the data migrates by moving the directory, not by
  rewriting entries.
- **v1 reads them server-side** (expansion unchanged: the prompt is sent as a
  message). The files are not copied into a thread's worktree.

### File format

```markdown
---
description: "Review the working diff"
---

Review the working-tree diff. Report correctness bugs and missing tests only.

$ARGUMENTS
```

The file stem is the command name; `description` is one line; the body is the
prompt; `$ARGUMENTS` keeps its meaning. Reading tolerates a file without
frontmatter (first non-empty line is the description) and skips file names the
name rule rejects, so hand-added files behave sensibly. A missing directory is
"no commands".

### Merge and precedence

`commandSet(t)` merges two sources, last one winning by name:

| Source | Where | Editable |
| --- | --- | --- |
| `global` | `config.json` `custom_commands`, loaded at `NewService` | no (file is the editor) |
| `project` | `<project>/.claude/commands/*.md` | yes (composer editor) |

The list is sorted by name. `CustomCommandInfo` gained `source`
(`"project"` / `"global"`) so the editor knows what it owns.

### Saving

`PUT /api/v1/threads/:id/commands` replaces the **project's own** set:

- every entry is normalized, checked with the strict `CheckCustomCommands`
  (same name rule, reserved built-ins/`unsupportedCommands`, duplicates,
  description ≤ 120, prompt ≤ 50 000) and only then written — a refused save
  writes nothing;
- each command becomes/updates `<name>.md` atomically (`writeFileIfChanged`,
  temp + rename); `.md` files not in the set are removed;
- the response is the thread's fresh merged list, so the client updates at once.

A bad entry is a **400** with `CommandInvalidError`'s message, which the dialog
shows. The endpoint is thread-scoped only to resolve the project; the file set
belongs to the project.

### The editor

The ⌘ command menu gets a divider and **“Manage commands…”** at the bottom
(`Composer` prop `onManageCommands`; shown when the host says commands are
editable). It opens `CustomCommandsDialog`:

- lists the project's own commands (`source === 'project'`); global ones are
  not listed, and the dialog's help says a project command overrides one;
- **New command** / pencil / delete per row; a form with name, description and
  prompt (client checks name shape, length and duplicate before the server);
- **Save** sends the whole set (`useCustomCommands().save`), closes on success
  and shows the server's message on failure; Cancel discards.

`useCustomCommands(threadId)` now returns `{commands, editable, save}` and
publishes saves to every mounted composer through a module-level listener set,
so the other pane's menu updates without a reload.

### Code map

- `projects/internal/project/command_files.go` — `ListProjectCommands`,
  `SaveProjectCommands`, `parseCommandFile` (`Layout.CommandsDir`).
- `projects/internal/project/commands.go` — `commandSet`, `CommandsForThread`,
  `SetProjectCommands`, `CheckCustomCommands`; `Service.globalCommands`.
- `projects/internal/server/module/thread/handler.go` — GET returns the merged
  list with `source` and `editable: true`; PUT calls `SetProjectCommands`.
- `frontend/packages/projects/src/hooks/useCustomCommands.ts`,
  `components/project/conversation/CustomCommandsDialog.tsx`, `components/Composer.tsx`
  (menu entry + `onManageCommands`).

## As built (v1)

- **Config** (`internal/config/custom_commands.go`): `CustomCommand`
  (`name`, `description`, `prompt`) on `Config.CustomCommands`
  (`json:"custom_commands,omitempty"`), `ValidateCustomCommands`, and
  `Config.GetCustomCommands` (validated copy). Structural problems are logged
  at load; the file is not rewritten.
- **Projects runtime** (`projects/internal/project/commands.go`): `cmdCustom`,
  `CustomCommand`/`CommandSource`/`CustomCommandInfo`, `ValidateCustomCommands`
  (reserved + duplicate filtering), `expandCustomCommand`, and
  `parseCommandWith`/`personCommandWith`. `Service` reads the host's commands
  once at `NewService` and exposes `Service.CustomCommands()`.
  `SendWith` was split so a custom command's expanded text goes through the
  same `deliver` path as any message (it does not re-enter command parsing, so
  a prompt that starts with `/` cannot loop).
- **Host** (`projects/projects.go`, `internal/server/module/projects/host.go`):
  optional `CommandSource` alias, implemented by Tingly Box's `Host` from
  `cfg.GetCustomCommands()`. The standalone binary has no source → built-ins
  only.
- **API** (`projects/internal/server/module/thread`): `GET
  /api/v1/threads/:id/commands` → `CommandsResponse{commands:
  CustomCommandInfo[]}` (custom only; includes the prompt for the hover
  preview); `projects/openapi.json` and the projects client `schema.d.ts`
  regenerated. The empty-workspace no-null test covers it.
- **Composer** (`frontend/packages/projects`): `useCustomCommands(threadId)`
  reads the list once per page (module cache; a failed read leaves built-ins
  only). `Composer` merges built-ins then custom (sorted by name), accepts
  digits in the `/` filter, renders a literal description for custom commands,
  and puts the commands in the **one `+` menu** with Attach files (the ⌘
  button was removed after use; see Composer UX). Picking a command inserts
  `/name `, and hovering a custom command shows its prompt. Typing `/` still
  opens the floating list. i18n `composer.add` and
  `composer.commandsArgsHint` in en/zh/ru.
- **Transcript**: the expanded prompt, as proposed; no badge.
- **Tests**: config validation; parser recognition; reserved/duplicate drop;
  `$ARGUMENTS` replace vs append; a service-level send that asserts the agent
  receives the expanded text; composer menu composition, digit filtering,
  insert-on-pick and the command button menu; the two existing assertions that
  counted every `api.GET` in `ModelPicker.test.tsx` now count the model-list
  calls specifically (the commands read is a second, unrelated GET).

## v3 — Agent Skills: neutral storage and an independent module

Decision (owner): adopt the **AAIF Agent Skills standard** instead of staying
Claude-specific. A composer command is a skill; the canonical file is
`SKILL.md`; the composer is one activation surface. This supersedes #2911.

### What the standard says (confirmed against agentskills.io, 2026-12-03)

A skill is a directory with `SKILL.md`: YAML frontmatter plus a Markdown body.

| Field | Required | Rules |
| --- | --- | --- |
| `name` | yes | 1–64 chars, lowercase `a-z0-9` and `-`, no leading/trailing/doubled hyphen, **must match the parent directory name** |
| `description` | yes | 1–1024 chars; what the skill does and when to use it |
| `license` | no | license name or reference |
| `compatibility` | no | ≤ 500 chars, environment requirements |
| `metadata` | no | map of string→string |
| `allowed-tools` | no | space-separated pre-approved tools (experimental) |

Activation is **client-defined** (progressive disclosure: name+description at
startup, body when activated, resources on demand). A slash form `/<name>` is
the usual UI, which is what the composer already does.

### Library decision (per the user's "prefer a mature library" ask)

Evaluated 2026-12-03; none fits the independent-module boundary and the
composer's activation model, so this PR keeps a small, tested parser:

- **`github.com/flexigpt/agentskills-go`** (MIT; v0.22.x) — the most complete
  Go runtime (`document.ParseSkillDocument`, a filesystem provider). But it is
  pre-1.0 ("not stable", API may shift), has **no watching**, and its document
  model takes the display name from the first `# H1` rather than the frontmatter
  `name`; adopting it would mean bending it to this spec rule and still writing
  the watcher and precedence ourselves.
- **`github.com/majorcontext/harness` / `internal/skill`** — spec-first and
  zero-dependency, but it is an `internal` package: **not importable**.
- **`v0lka/sp4rk/skills`, `hung12ct/gopheragent`** — hobby/early projects, no
  activity evidence or license/API stability to depend on.
- **In-repo `afk/skill`** — already parses `SKILL.md`, but it lives in the
  `afk` Go module (an extra inter-module edge Projects does not otherwise
  have), its `Loader` filters skills by an `agents:` field unless
  `EnableDefaultSkills` is set, and its parse helpers are unexported. Reusing it
  would couple two large modules for ~200 lines.
- **TS side** — none needed: the UI consumes the server's typed API; there is
  no client-side SKILL.md parsing.

The result is a **public module of its own**: `agentskills/` at the repo root,
module `github.com/tingly-dev/tingly-box/agentskills` (a top-level module like
`afk/`, `remote/`, `agentboot/`, listed in `go.work` — not under `libs/`, which
holds forked SDK git submodules). It is **standard library only**: the small
YAML subset in SKILL.md frontmatter is read and written by `parse.go`, so the
module has no dependency at all. Its README documents the API and the supported
fields.

### The module boundary

`agentskills` (public) owns **discovery, parsing, validation and watching** of
Agent Skills and nothing else:

- It knows no Claude paths (`Callers pass directories`), no composer, no
  built-in command names and no Projects types. Its whole surface is
  `Skill`, `Dir{Path, Source, Flat}`, `Loader{List, Get, SetDirs}`,
  `ParseSkill`, `ParseCommandFile`, `SplitFrontmatter`,
  `CheckName/CheckDescription/CheckCompatibility`, `Validate`,
  `Skill.Markdown`, and the `ArgumentsToken`/`Max*` constants.
- The loader is order-based: callers choose precedence by the order of `Dir`s.
  It deduplicates by name (first wins) and reports duplicates/bad files as
  problems instead of failing the whole list.
- **Watch**: `List` re-stats every candidate and re-parses only files whose
  size/mtime changed. An edit on disk is visible on the next read without a
  restart; the Service keeps one `Loader` per project for this.
- It is importable by anything; `projects` requires it through `go.mod`
  (`replace … => ../agentskills`, like the other sibling modules).

Projects keeps the policy that is *not* the standard's: which names are
reserved (`compact`/`clear`/`btw`, `unsupportedCommands`), and how an
activation expands (`$ARGUMENTS`, server-side). The composer and the parser
consume the loader through `Service.commandSet`.

### Storage and precedence

Canonical (written by the editor):

```
<project data dir>/.agents/skills/<name>/SKILL.md
```

Read for compatibility (never written by the editor):

```
<project data dir>/.claude/skills/<name>/SKILL.md      → source "claude-skill"
<project data dir>/.claude/commands/<name>.md          → source "claude-command"
```

Global fallback (read-only): `config.json` `custom_commands` → source
`"global"`.

Precedence, highest first: **`.agents/skills` → `.claude/skills` →
`.claude/commands` → `config.json`**. A higher source overrides a lower one by
name; a duplicate within or across the file sources is reported and the first
(sorted path / higher directory) wins. `.claude/commands` keeps its older
format (file stem is the name, frontmatter `description:` or the first line,
body is the instructions) and is read through `skills.ParseCommandFile`.
`.claude/skills` uses the same `SKILL.md` parser.

Because the editor only lists `source: "skill"`, moving off v2 is explicit:
existing `.claude/commands` keep working and appear in the composer menu, but
must be re-created in the editor to become `.agents/skills` (a one-time move,
documented; no file is deleted behind the user's back).

### Validation

- **Standard** (in `skills`): name shape/length, description presence/length,
  non-empty body, `compatibility` length. `ParseSkill` skips a file whose
  frontmatter is unreadable or whose description/name is invalid, with a logged
  problem; other files still load.
- **Project policy** (in `project.CheckCustomCommands`): the reserved names
  above, duplicates, and Project's 50 000-char body guard. A refused save
  writes nothing (400 `CommandInvalidError`).
- The editor mirrors the standard's name/description limits before saving
  (`CustomCommandsDialog`), so the common mistakes are caught without a round
  trip.

### Activation and expansion (unchanged semantics)

Picking a skill inserts `/name ` (arguments allowed); Enter sends it. The
server (`Service.SendWith` → `parseCommandWith` → `cmdCustom`) is the single
interpreter and expands the **body**:

```
expand(body, args):
  args = trim(text after "/name")
  if body contains "$ARGUMENTS":  replace every "$ARGUMENTS" with args
  else if args != "":             body + "\n\n" + args
  else:                           body
```

The transcript shows the expanded body (what the model received). No new event
kind. `$ARGUMENTS` is this project's addition; the standard leaves activation
to the client, so this is not incompatible with it.

### API, UI and code map

- **API**: `GET/PUT /api/v1/threads/:id/commands` keep their shape. `source`
  now carries `"skill" | "claude-skill" | "claude-command" | "global"`;
  `editable` stays true (there is always the neutral location). PUT writes
  `.agents/skills` only; optional frontmatter fields of a skill being edited
  (license, compatibility, allowed-tools, metadata) are preserved.
- **UI**: the single `+` menu (#2919) lists every source (so legacy/global
  keep working); "Manage skills…" sits in its bottom action area and opens the
  editor, which lists **only** `source: "skill"` and saves the whole neutral
  set. Copy moved from “commands” to “skills” (en/zh/ru), and the
  name/description validation follows the standard.
- **Code map**:
  - `agentskills/` — the public, stdlib-only module:
    `skills.go` (types, validation, rendering), `parse.go` (SKILL.md / legacy
    command parsers and the small YAML subset), `load.go` (dirs, precedence,
    mtime watch), plus `README.md`.
  - `projects/internal/project/layout.go` — `SkillsDir`, `ClaudeSkillsDir`,
    `CommandsDir`.
  - `projects/internal/project/command_files.go` — `SaveProjectSkills`
    (atomic write, removes skill dirs no longer in the set).
  - `projects/internal/project/commands.go` — `skillLoader`, `commandSet`
    (precedence + reserved filter), `SetProjectCommands`, `CheckCustomCommands`.
  - `projects/go.mod` — requires `github.com/tingly-dev/tingly-box/agentskills`
    with a local `replace`; the root `go.work` lists `./agentskills`.
  - `projects/internal/server/module/thread/handler.go` — route descriptions.
  - `frontend/packages/projects/.../CustomCommandsDialog.tsx`,
    `hooks/useCustomCommands.ts`, `Composer.tsx`.

### Tests (v3)

- `agentskills`: name rules, frontmatter/legacy parsing, loose `description:
  Use when:` fallback, Markdown round-trip (optional fields kept), precedence
  (neutral > claude-skill > claude-command), duplicate/bad-file reporting,
  watch (edit seen without a new loader), missing directory.
- `project`: saves `.agents/skills/<name>/SKILL.md` and removes dropped ones;
  a legacy `.claude/commands` file is read (`claude-command`) and a canonical
  skill with the same name overrides it without deleting the file; reserved
  names refused.
- `frontend`: only `source: "skill"` rows are listed/edited; spec name
  validation; existing menu/insertion tests unchanged.

## Open questions

Most were settled by v2; kept with their resolution so the reasoning is not
lost.

1. **Scope.** ~~Global config only vs. per-project~~ → **per project** (v2):
   project files, with global config as a read-only fallback.
2. **Storage.** ~~`config.json` vs. a sibling file~~ → **`.agents/skills`
   `SKILL.md`** (v3, the Agent Skills standard), reading `.claude/skills` and
   `.claude/commands` for compatibility.
3. **Expansion location.** Server (recommended, still) vs. browser-side
   insert-and-send.
4. **Arguments.** `$ARGUMENTS` only (recommended) vs. positional `$1…$9` and/or
   `{{args}}`. The standard does not define activation placeholders; this stays
   a client convention.
5. **Transcript.** Expanded prompt only (recommended) vs. a `⚡ /name` badge
   (needs a message-event field).
6. **Sources.** Project skills + Claude compatibility + global config (v3).
7. **IM.** Should a typed `/review` in a bound chat run it too? Out of scope
   here; it would extend `remote/agent.Commands()` and `ChannelCommand`.
8. **Editing.** **A management dialog** (v2/v3) that writes the project's
   neutral skills. Legacy `.claude` files stay read-only until re-created.
