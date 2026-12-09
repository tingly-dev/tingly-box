# Skills in the composer, and loading them in Projects

Tracking issue: #3063. Builds on `custom-composer-commands.md` (the project's
own skills, PR #2914) and `slash-commands.md`.

## What the composer offers

A thread's composer ("+" menu and a typed `/`) lists `GET /threads/{id}/commands`.
`commandSet` (projects/internal/project/commands.go) merges these sources, the
nearest winning by name:

1. the project's own `.agents/skills` and `.claude/skills`/`.claude/commands`
   (inside the project's data directory) — `scope: project`, the only scope the
   editor writes;
2. the thread's working directory (`Thread.Cwd`: worktree, folder or scratch
   dir): `.agents/skills`, `.claude/skills`, `.claude/commands` — `scope: repo`;
3. the user's home: the same three — `scope: user`;
4. `config.json` commands — `scope: global`.

`agentskills.StandardDirs` defines the order inside 2 and 3. A skill with
`user-invocable: false` is background knowledge for the model, so the menu hides
it (and it hides a same-named lower one). Reserved names (`/compact`, `/clear`,
`/btw`, Claude Code's own) are ignored as before. The menu tags `repo` and `user`
rows ("in this repository", "in your home folder"); the editor lists only
`project`-scope skills so saving never copies a repo or home skill into the
project. Picking a skill expands its body into the message (`$ARGUMENTS`
replaced), exactly as a project skill does.

Precedence note: Claude Code ranks a personal skill over a project one; here
the project and repo win, because the nearest definition of a name is the one a
person editing that repo expects.

## Proposal: loading skills inside a Projects thread (not built)

Today a skill only acts when a person picks it. Two ways for the agent to use
skills itself, to decide before building:

- **Claude Code threads.** Claude Code already discovers `.claude/skills` in its
  cwd and `~/.claude/skills`. First step: probe whether it does so in
  `claude -p` runs with Projects' custom base URL (an isolated HOME,
  `DISABLE_AUTOUPDATER=1`; MCP-delivered skills are known to be ignored there,
  see `.research/mcp-2026-12-tingly-box.md`). If it does, nothing to build for
  repo and user skills; Projects only needs to mirror the project's own skills
  into the thread's worktree (or `--add-dir`) so they are found too.
- **LLM-agent threads and the coordinator.** Add an `activate_skill` tool on the
  existing tool server, the way `afk/skill.ActivateSkillTool` does: the tool
  description carries each skill's name and description (bodies load on
  activation), built from the same `commandSet` so the model and the menu agree.
  Names must be sorted so the tool list stays byte-stable (prompt cache).

Open questions: should a thread's model see user-scope skills by default or only
repo/project ones; and whether `allowed-tools` from a skill should narrow the
thread's permissions (proposal: no, display only).
