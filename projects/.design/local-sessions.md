# Importing a Claude Code session

A Claude Code session started in a plain terminal can go on in Projects as a
thread. Code: `internal/project/local_sessions.go`, the dialog
`frontend/packages/projects/src/components/workdir/LocalSessionsDialog.tsx`,
the live check `agentboot/claude/session/running.go`.

## Decisions

- **People only.** The import is a web dialog (a working folder's menu, the
  project header's terminal button) over `GET/POST
  /api/v1/projects/{id}/local-sessions`. There is no MCP tool: a coordinator or
  thread cannot pull a person's terminal session into a project.
- **Only from the project's own directories.** A working folder imports its own
  sessions; a project imports from one of its directories (`dir`, default the
  primary). Any other path is refused (`ErrNotProjectDirectory`).
- **A copy, never the session itself** (user decision, 2026-12-09). The import
  copies `<id>.jsonl` (and its `<id>/` directory of subagent transcripts) to a
  new id next to it, the way `claude --fork-session` does: each line's
  `"sessionId"` becomes the new id, nothing else changes, and a last line still
  being written is left out (`session.CopyLocalSession`). The thread has the
  copy's id, `ImportedFrom` the original, `Cwd` the directory and `Turns: 1`,
  so its first message runs `claude --resume <copy>` where the session worked.
  The terminal's session is never written to; the two go their own ways. A
  project thread is made like a started one (`ParentID` the main thread,
  `RepoPath`, `pinThreadDefaults`, settings written).
- **Sessions of older Claude Code versions** are found too, best effort: the
  history is also read from the directory names older versions used (only the
  path separators replaced; the whole name before long names were cut at 200
  characters), and `"sessionId"` / `"session_id"` are rewritten however they are
  spaced. The copy always goes into today's directory, where the current
  `claude --resume` looks.
- **Checked against the real CLI** (2.1.337, isolated HOME, a mock model): a
  session made by `claude -p` was imported through the server, the original
  stayed byte-identical, and `claude -p --resume <copy>` kept the copy's id and
  sent the model the copied conversation; the same for a session moved into an
  older version's directory name.
- **Shared directories only.** A worktree directory gives each thread its own
  checkout on a new branch; the terminal session worked in the repository root
  (its uncommitted changes, its absolute paths), so even a copy would not go on
  where it worked. It is refused (`ErrWorktreeDirectory`, 400) with what to do: switch the
  directory to shared, or open it as a working folder. The dialog shows such a
  directory disabled with the same hint. Copying the session into a new
  worktree was rejected (user decision, 2026-12-08).
- **Once per project.** Importing a session this project already imported
  (`ImportedFrom`, or a thread from before copies that has the session's own
  id) opens that thread. Another project imports a copy of its own. The list
  marks both ("Imported", "Imported in another project") and hides the
  imports' copies, which sit next to the original but are threads, not
  terminal sessions.
- **Asked first while it is open in a terminal.** The copy would hold only
  what the terminal has written so far (a turn may be half written). Refused
  with 409 (`ErrSessionLive`) unless `force` ("Import anyway" in the dialog),
  when either:
  - Claude Code's registry has it: an interactive Claude Code (2.1+, checked on
    2.1.259) writes `<config>/sessions/<pid>.json` with `sessionId`, `cwd` and
    `procStart` (field 22 of `/proc/<pid>/stat`) and removes it on exit. A file
    whose process is gone (killed hard) or whose pid now belongs to another
    process (start time differs) does not count.
  - or the session file was written in the last minute: the fallback for
    Claude Code before the registry and for `-p` runs, which do not register.
  An idle session in an old Claude Code with nothing written for a minute is
  not detected; the dialog's hint says to exit it first.
- **The transcript is copied once, cleaned.** The session's lines become thread
  events at import: the caveat and other meta lines are dropped, a slash
  command shows as the user typed it (`/model opus`) and its output as a note,
  `!cmd` lines likewise, an interruption as a note, a compaction as the
  compaction card with its summary (figures only when both are recorded),
  tool results as text with their error flag, images as `[image]`, subagent
  lines skipped. The title is the first thing the user wrote. Lines the
  terminal adds after the import are not copied in; Claude Code resumes from
  its own file either way.
- `CLAUDE_CONFIG_DIR` is honoured for both the transcripts and the registry
  (`session.ConfigDir`).
