# Output style

> Status: built (2026-12-09). Related: [coordinator-session.md](./coordinator-session.md)
> (the coordinator's system prompt, Prompt tab), [project-defaults.md](./project-defaults.md)
> (proposed, PR #3085), `../../.design/agentboot-primitives.md` (PR #3084),
> [launch signature](../../.design/agent-config.md#when-changes-take-effect).

## Problem

What an agent writes at the end of a turn is left to the model. Sometimes it writes
a lot, in a shape the user did not want. Claude Code has "output styles" for this.
A project had no way to say "keep it short" or "always end with a report".

## What Claude Code does (2.1.337, probed offline)

Sources: strings in the installed binary, plus a probe of the real CLI against a
logging mock Messages API. The probe ran under an isolated HOME with
`DISABLE_AUTOUPDATER=1`, using `claude -p --output-format stream-json` and
`--settings '{"outputStyle":…}'`.

- **Built-in styles:** `default` (none), `Concise`, `Proactive`, `Explanatory`
  and `Learning`. All of them have `keepCodingInstructions: true`, and every
  prompt starts "You are an interactive CLI tool that helps users with software
  engineering tasks". `Concise` is the only one about length. `Explanatory` and
  `Learning` add teaching asides and `TODO(human)` requests, and `Proactive` is
  about autonomy, not writing.
- **Custom styles:** `.md` files in `~/.claude/output-styles/` (user),
  `<project>/.claude/output-styles/` (project), policy dirs, and plugins'
  `output-styles/`. Their frontmatter has `name` (defaults to the file name),
  `description` and `keep-coding-instructions` (default false: drops the
  "Doing tasks" coding sections from the default system prompt). The body is the
  style prompt. The probe confirmed that project and user files are both picked up.
- **Selection:** the `outputStyle` setting (in any settings source, including
  `--settings` JSON), or `/output-style <name>` / `/config`, which writes it to
  `localSettings`. There is **no `--output-style` flag**. `system/init` reports
  `output_style`.
- **How it reaches the model:** not in the system prompt. The style body is sent
  as a `<system-reminder>` user message, `# Output Style: <name>\n<prompt>`, and
  every turn adds the reminder "<name> output style is active. <turnReminder>". The
  only change to the system prompt is its opening line ("You are an interactive
  agent that helps users according to your "Output Style"…"), plus the coding
  sections being dropped when `keep-coding-instructions` is false.
- **With `--system-prompt` (our coordinator) and `--append-system-prompt`
  (threads):** the style still applies. Both the style message and the per-turn
  reminder were sent in the probe. **In `-p` mode** it applies too.

## Decision

**One mechanism: our own style text at the end of the system prompt, for every
agent and every preset.** We do not use Claude Code's native `outputStyle`:

1. Custom native styles have to be files under the repository's
   `.claude/output-styles/` or the user's `~/.claude/output-styles/`. We must not
   write into the user's repo or their real home. A plugin dir would work, but it
   is a lot of machinery for a paragraph of text.
2. The built-in texts are written for coding sessions ("interactive CLI tool…
   software engineering tasks"). That is wrong for the coordinator and for
   research or writing threads. Only `Concise` matches a preset of ours.
3. A native style is a reminder message, not system prompt. Our text in the system
   prompt is present on every request, survives compaction and caches with the
   rest of the prompt.
4. Older CLIs and other agents (Codex later) understand "more system prompt", so
   this is agent-neutral.

What we give up is the per-turn reminder of native styles. If adherence turns out
to drift in long tool loops, the Claude adapter can add a native mapping for
`concise` later. The seam for that is already in place (below), and no Projects
code would change.

## Shape

**Capability (agentboot):** `ExecutionOptions.OutputStyle` holds instructions on
how the agent writes its replies. The adapter decides where they go. The Claude
adapter (`withOutputStyle`, `agentboot/claude/driver.go`) appends the text to
`--system-prompt` when the host replaced the prompt, and otherwise to
`--append-system-prompt`. The style is hashed into `launchSignature` together
with `CustomSystemPrompt`, so a change restarts the resident process at its next
turn, which resumes the same session. An empty style keeps the old signature, so
upgrading restarts nothing.

**Project (Projects):** three columns on `db.Project`:

| Field | JSON | Meaning |
|---|---|---|
| `OutputStyle` | `output_style` | `""` off (default), `concise`, `detailed`, `report`, `custom` |
| `OutputStyleText` | `-` (own route) | the custom text. It is kept while a preset is picked, so switching back does not lose it. At most 4000 characters. |
| `OutputStyleScope` | `output_style_scope` | `""` coordinator and threads, `threads`, `coordinator` |

- `OutputStyleFor(p, target)` builds the text an agent gets: the preset or custom
  text inside `<output_style>`, with a frame saying that the style decides length,
  structure and tone and wins over general guidance on those, while what the
  agent's other instructions say a message must contain still holds (a thread's
  report, `NEEDS_INPUT`, PR links). Off, the wrong scope, an unknown preset, or
  custom with no text all give `""`.
- Coordinator: `launchOptions` sets `OutputStyle` next to `CustomSystemPrompt`.
  Threads: `turnLaunch` sets it for project threads. Folder sessions have no
  project rules and get none.
- `GET`/`PUT /api/v1/projects/{id}/output-style` returns `{style, text, scope,
  presets[{id,text}], max_length}`. The presets come from the server, so the UI
  shows exactly what is sent. A change leaves the usual "Project settings
  changed: output style" notice in the conversation. It is only noted when what
  the agents get changes: editing the kept custom text while a preset is on does
  not count.
- **Copyable** in [project-defaults.md](./project-defaults.md)'s classification:
  `Service.Fork` copies all three fields, and the project defaults carry them
  (the Prompt tab is a defaults tab; `GET`/`PUT /projects/defaults/output-style`).

**Presets** (text in `project/output_style.go`; they say how to write, never what
to leave out):

- *Concise:* lead with the result, no preamble, narration or recap, about 150
  words, keep errors, risks and questions in full.
- *Detailed:* result first, then the why, the alternatives, the evidence (commands,
  paths, links), and the assumptions and risks.
- *Report:* the last message of a turn as **Outcome / Changes / Verification /
  Open items**, leaving out empty sections; earlier messages brief.

There is no "standard" preset: Off already is the agent's standard.

## UI

The Prompt tab is one **Prompt** card with two sections: **Output style** above the
coordinator system prompt. They share the tab's one SaveBar, and only what changed is PUT.

- *Style* select (Off · Concise · Detailed · Report · Custom) and *Applies to*
  select (Coordinator and threads · Threads only · Coordinator only; disabled when
  Off).
- Off shows one line on what the styles are for. A preset shows its exact text,
  read-only. **Customize** in the section header switches to Custom, starting from
  that text. Custom shows an editor with a character count. An empty or
  over-long custom text cannot be saved.

## Verification

- `agentboot/claude`: `TestOutputStyleEndsTheSystemPrompt`; `agentboot/engine`:
  `TestLaunchSignatureChangesWhenTheOutputStyleChanges`.
- `projects/internal/project/output_style_test.go`: off by default, presets and
  custom, scope, validation, coordinator from its next turn (plus notice), thread
  launch, folder session none, fork.
- `projects/internal/server/output_style_test.go`: the route, kept by PATCH, out
  of the project JSON, and errors.
- `ProjectSettingsDialog.test.tsx`: off → report saved, customize + scope, invalid
  custom.
