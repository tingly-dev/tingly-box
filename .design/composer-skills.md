# Skills in the composer, and loading them in Projects

Tracking issue: #3063. Builds on `custom-composer-commands.md` (the project's
own skills, PR #2914) and `projects/.design/session-commands.md`.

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
project. Each row has two fixed-width columns so names and sources line up: on the
left the kind (blank = built-in, `skill` = anything loaded), on the right the
source of a skill (`project` for the project's own and the repository's, `global`
for the home directory's and `config.json`'s; blank for built-ins). A long name is
cut with an ellipsis (full name in the tooltip) instead of pushing a column out.
There is no `system` tag: nothing in the data maps to it. The tooltip says where
the skill came from in a sentence.

Picking a skill expands its body into the message (`$ARGUMENTS`
replaced), exactly as a project skill does.

Precedence note: Claude Code ranks a personal skill over a project one; here
the project and repo win, because the nearest definition of a name is the one a
person editing that repo expects.

## Project settings: the Skills tab

Project settings has a Skills tab (`SkillsTab` in ProjectSettingsDialog). Two
switches, "Read the repository's skills" and "Read my global skills", are the
project columns `skills_repo_off` and `skills_home_off` (both false, so on, for
existing projects; `PATCH /projects/{id}`). `commandSet` skips the repo tier or
the home tier when its switch is off, so a typed `/name` of a switched-off skill
is no longer a command. The project's own skills are always read. Below the
switches the tab lists every place skills come from with how many it holds
(`GET /projects/{id}/skill-sources`: the project's folders, the primary
repository's, the user's home); a switched-off place reads "off" and follows the
switch before it is saved. A thread reads its own working directory, which is the
repository or a worktree of it, so the repository rows show the primary
repository as the representative.

## Skills the agent itself uses in a Projects thread

Decision (user, 2026-12-09): no `activate_skill` tool for now. Claude Code
threads rely on Claude Code's own skill loading, which includes the user's
global `~/.claude/skills` as well as the repo's `.claude/skills`. So home skills
are visible to the agent too, not only to the composer menu; nothing in this
stack hides them from it.

Checked 2026-12-09 (`claude -p` with a custom `ANTHROPIC_BASE_URL`, isolated HOME,
`DISABLE_AUTOUPDATER=1`, a logging mock that answers 400): a fixture
`~/.claude/skills/zebra-fixture/SKILL.md` appears in the first request's skill list
("The following skills are available for use with the Skill tool").

What Projects adds is only the composer side (above). If a project's own skills
(the project data directory) must reach Claude Code as well, mirror them into
the thread's worktree or pass `--add-dir`; not built.

A project's other directories (its repositories besides the thread's own) are
passed to a worker thread with `--add-dir` as well as listed in the settings'
`permissions.additionalDirectories` (user decision, 2026-12-18). Claude Code
2.1.337 loads `.claude/skills` from the working directory and each `--add-dir`,
but not from directories only listed in `additionalDirectories`, and never from
`.agents/skills`. The directories are read at launch, so a changed list
restarts the resident process (the launch signature includes them).
`TINGLY_REAL_CLAUDE=1 go test -run TestRealClaudeLoadsSkillsOfAddDirsOnly
./agentboot/claude/` checks this against the installed `claude`, offline; rerun it on
Claude Code upgrades.

Not decided and not built: an `activate_skill` tool for LLM-agent threads and the
coordinator, modelled on `afk/skill.ActivateSkillTool` (the description carries
each skill's name and description, sorted so the tool list stays byte-stable for
the prompt cache, and built from the same `commandSet`). MCP-delivered skills are
known to be ignored by Claude Code in `claude -p` and with a custom base URL (see
`.research/mcp-2026-12-tingly-box.md`); file-based skills are not affected.
