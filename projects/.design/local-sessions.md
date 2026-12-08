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
- **In place, never copied.** The thread has the session's own id, `Cwd` the
  directory and `Turns: 1`, so its first message runs `claude --resume <id>` in
  the directory the session was started in, and the same session file goes on.
  A project thread is made like a started one (`ParentID` the main thread,
  `RepoPath`, `pinThreadDefaults`, settings written).
- **Shared directories only.** A worktree directory gives each thread its own
  checkout on a new branch; the terminal session worked in the repository root
  (its uncommitted changes, its absolute paths), so it cannot go on in place
  there. It is refused (`ErrWorktreeDirectory`, 400) with what to do: switch the
  directory to shared, or open it as a working folder. The dialog shows such a
  directory disabled with the same hint. Copying the session into a new
  worktree was rejected (user decision, 2026-12-08).
- **One session, one thread.** A session id already used by a Claude Code
  thread in this project returns that thread; in another project it is refused
  (`ErrSessionTaken`, 409), even with `force`. The list marks both.
- **Not while it is open in a terminal.** Two processes writing one session
  file corrupt it. Refused with 409 (`ErrSessionLive`) unless `force` ("Import
  anyway" in the dialog), when either:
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
