# Custom composer commands (config-defined `/commands`)

> Status: **implemented**, now **per-project** (v2, 2026-12-03). v1 (global
> `config.json` only) shipped in PR #2908; v2 stores a project's commands as
> `.claude/commands/*.md` in the project's data directory and edits them from
> the composer. Builds on [slash-commands.md](./slash-commands.md)
> (`/compact`, `/clear`, `/btw`) and
> [projects-sessions.md](./projects-sessions.md). Related: skills
> (`afk/skill`, `/api/v2/skill-*`, `.claude/commands/*.md`) — see
> "[v2](#v2--per-project-claudecommands-files-and-the-command-editor)".

## Problem

The Projects composer offers three slash commands — `/compact`, `/clear`,
`/btw` — and they are **hard-coded**: `SLASH_COMMANDS` in
`frontend/packages/projects/src/components/Composer.tsx` mirrors the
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
2. **A command button** in the composer's left cluster, beside `+`: a small
   **Command (⌘) icon** (not a text `/`). Clicking it opens a proper dropdown menu
   of the same list. Clicking a command in the menu inserts `/name ` into the
   box (so arguments can be added) and closes the menu; the user sends as
   usual. Hovering a custom command shows its full prompt in a tooltip.
   **`+` stays "attach files"** (one click preserved).

Both buttons are `IconButton size="small"` in the same cluster, so they align.
The command button shows in every `ThreadComposer` (project conversation,
threads, folder sessions) — the same surfaces where typing `/` works today;
standalone Chats / new-session composers do not pass `slashCommands` and keep
no command button.

```
       ┌───────────────────────────────────────────────────────┐
menu → │ /compact  optional instructions   Summarise …         │
from   │ /btw                              Ask beside …         │
⌘      │ /review  optional arguments       Review the diff …   │
       └───────────────────────────────────────────────────────┘
         ┌───────────────────────────────────────────────────┐
         │  +   ⌘   Write a message…                     ⬆   │
         └───────────────────────────────────────────────────┘
```

- **Picking a command** inserts `/name ` in the box; the user adds arguments
  and sends. The transcript shows the expanded prompt the model received.
- **Hover** on a custom command row shows its configured prompt (the exact
  template that will be sent), so the user knows what the command does before
  picking it. The endpoint therefore returns the prompt; expansion still
  happens on the server.
- **Accessibility**: both buttons are `IconButton`s with `aria-label`s; the
  command menu is a standard `role="menu"` / `MenuItem` list; the typing menu
  is the existing `role="listbox"`/`role="option"` list.
- **i18n**: `composer.commands` (the button's label and the menu title),
  `composer.commandsArgsHint` ("optional arguments"). Built-in descriptions
  already exist; custom descriptions and prompts are user text (not
  translated).

**Alternative considered and rejected by the design owner:** turn `+` into a
menu with "Attach files" / "Commands" entries (one button, two-step). It is a
familiar chat-app pattern but taxes the most frequent action (attaching) and
the owner found one extra button in the header acceptable. Two aligned icon
buttons were chosen.

> Earlier iteration used a text `/` glyph as the second button; it looked
> misaligned beside the `+` icon and inserted a literal `/` before the user
> picked anything. Replaced by the Command (⌘) icon + dropdown menu.

## Transcript

The user turn is the **expanded prompt** (see expansion). No badge in v1. If a
"from `/review`" affordance is later wanted, the smallest change is an optional
`command` field on the message event so a chip can render above the text; that
is a separate, additive change and is not part of this proposal.

## Relationship to skills (and to `.claude/commands`)

| | Custom composer command | Skill |
| --- | --- | --- |
| Shape | `name + description + prompt` in config | directory + `SKILL.md` + resources |
| Who runs it | Projects, as a plain user message | the agent, via progressive disclosure / tools |
| Lifecycle | one-shot prompt template | loaded capability, may add tools |
| Storage | `config.json` `custom_commands` | `.claude/skills`, `.agents/skills`, `/api/v2/skill-*` |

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
5. **Docs/rollout**: this doc stays the contract; `slash-commands.md`'s "Not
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
  `components/project/CustomCommandsDialog.tsx`, `components/Composer.tsx`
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
  and adds a **Command (⌘) icon button** beside `+`. It opens a dropdown menu of
  commands; picking one inserts `/name `, and hovering a custom command shows
  its prompt. Typing `/` still opens the floating list. `+` stays attach.
  i18n `composer.commands` (button/menu label) and `composer.commandsArgsHint`
  in en/zh/ru.
- **Transcript**: the expanded prompt, as proposed; no badge.
- **Tests**: config validation; parser recognition; reserved/duplicate drop;
  `$ARGUMENTS` replace vs append; a service-level send that asserts the agent
  receives the expanded text; composer menu composition, digit filtering,
  insert-on-pick and the command button menu; the two existing assertions that
  counted every `api.GET` in `ModelPicker.test.tsx` now count the model-list
  calls specifically (the commands read is a second, unrelated GET).

## Open questions

Most were settled by v2; kept with their resolution so the reasoning is not
lost.

1. **Scope.** ~~Global config only vs. per-project~~ → **per project** (v2):
   project `.claude/commands` files, with global config as a read-only
   fallback. Per-project was the owner's call; a global file was "蛋疼".
2. **Storage.** ~~`config.json` vs. a sibling file~~ → **`.claude/commands/*.md`
   in the project's data directory** (v2), matching Claude Code's shape so
   skills/native execution can follow without a data migration.
3. **Expansion location.** Server (recommended, still) vs. browser-side
   insert-and-send.
4. **Arguments.** `$ARGUMENTS` only (recommended) vs. positional `$1…$9` and/or
   `{{args}}`.
5. **Transcript.** Expanded prompt only (recommended) vs. a `⚡ /name` badge
   (needs a message-event field).
6. **Sources.** Project files + global config (v2). Skills are a later
   source/step, not merged here.
7. **IM.** Should a typed `/review` in a bound chat run it too? Out of scope
   here; it would extend `remote/agent.Commands()` and `ChannelCommand`.
8. **Editing.** ~~Config file only vs. a management UI~~ → **a management
   dialog** (v2) that writes the project's command files; skills get the same
   editor later, under `.claude/skills`.
