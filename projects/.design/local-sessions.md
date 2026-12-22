# Importing a Claude Code session

A Claude Code session started in a plain terminal can go on in Projects as a
thread. Code: `internal/project/local_sessions.go`, the dialog
`frontend/packages/projects/src/components/workdir/LocalSessionsDialog.tsx`;
reading Claude Code's files is agentboot's (`agentboot/claude/session`:
`conversation.go`, `running.go`, `local.go`).

## Decisions

- **People only.** The import is a web dialog (a workdir's menu, the project
  header's terminal button) over `GET/POST /api/v1/projects/{id}/local-sessions`.
  There is no MCP tool: a coordinator or thread cannot pull a person's terminal
  session into a project.
- **Only from the project's own directories.** A workdir imports its own
  sessions; a project imports from one of its directories (`dir`, default the
  primary). Any other path is refused (`ErrNotProjectDirectory`), and a session
  id is looked up only in that directory's history.
- **The thread forks the session; nothing is copied by hand** (user, 2026-12-09:
  a copy, never the session itself; 2026-12-21: built on the session fork).
  The thread gets a session id of its own and `ForkFrom` = the terminal
  session, `ForkAt` = the last message it shows, the same fields a thread fork
  uses (`thread-fork.md`). Its first message launches
  `claude --resume <session> --resume-session-at <ForkAt> --fork-session
  --session-id <its id>` in the session's directory, so Claude Code makes the
  copy, side files included. The terminal's session is only read, and the two
  go their own ways. Before that first message the thread is a pending fork:
  /btw, compaction and handoff wait for it.
  - *Rejected:* copying the JSONL and rewriting its `sessionId` (an earlier
    version of this feature). It binds us to Claude Code's file format and
    misses side files such as `tool-results`.
- **The branch Claude Code would resume.** A session file is a tree: a rewind,
  or a message edited and sent again, starts a new branch from an earlier line,
  and the file keeps both. The thread shows the branch ending at the newest
  message, followed back through compactions (`logicalParentUuid`), and forks
  at that message. A file without line ids (a very old Claude Code) is read
  whole.
- **The transcript is shown once, cleaned.** `session.ReadConversation` turns
  the branch into neutral transcript entries:
  - The caveat and other meta lines are dropped.
  - A slash command shows as the user typed it (`/model opus`), its output as
    a note. `!cmd` lines likewise.
  - An interruption is a note.
  - A compaction is the compaction card with its summary (figures only when
    both are recorded).
  - Tool results are text with their error flag; images are `[image]`;
    subagent lines are skipped.
  - The title is the first thing the user wrote.

  Projects only maps the entries to its events. Lines the terminal adds later
  are not shown, and the fork is cut before them too.
- **Sessions of older Claude Code versions** are listed too, best effort, from
  the directory names older versions used: only path separators replaced, or
  the whole name before long names were cut at 200 characters. `--resume` finds
  a session by id in any project directory, and the fork lands in today's.
- **Checked against the real CLI** (2.1.337, isolated HOME, a mock model):
  - The real server imported a branched session (a resume at an earlier
    message) and showed only the resumed branch.
  - The launch above kept the thread's id and sent the model exactly that
    branch. The source stayed byte-identical, and the fork's file was hidden
    from the list.
  - A session moved into an older version's directory name forked the same way.
- **Shared directories only.** A worktree directory gives each thread its own
  checkout on a new branch. The terminal session worked in the repository root
  (its uncommitted changes, its absolute paths), so the fork would not go on
  where it worked. It is refused (`ErrWorktreeDirectory`, 400) with what to do:
  switch the directory to shared, or open it as a workdir. The dialog shows
  such a directory disabled with the same hint (user, 2026-12-08). A thread
  fork does give a worktree directory a new branch; the difference is that a
  thread's own commits come along, a terminal's uncommitted work would not.
- **Once per project.** Importing a session this project already imported
  (`ImportedFrom`, or a thread from before forks that has the session's own id)
  opens that thread. Another project imports a fork of its own. The list marks
  both ("Imported", "Imported in another project") and hides the imports' own
  sessions, which sit next to the original but are threads, not terminal
  sessions.
- **Workdir groups.** A workdir with several groups (several folder projects on
  one path) imports into the group whose page the dialog was opened on: the API
  is by project id, never a path lookup. Each group imports a session once and
  shows a session another group imported as "Imported in another project".
- **Asked first while it is open in a terminal.** The thread would go on from
  what the terminal has written so far (a turn may be half written). Refused
  with 409 (`ErrSessionLive`) unless `force` ("Import anyway" in the dialog),
  when either:
  - Claude Code's registry has it: an interactive Claude Code (2.1+, checked on
    2.1.259) writes `<config>/sessions/<pid>.json` with `sessionId`, `cwd` and
    `procStart` (field 22 of `/proc/<pid>/stat`) and removes it on exit. A file
    whose process is gone (killed hard), or whose pid now belongs to another
    process (start time differs), does not count.
  - Or the session file was written in the last minute. This is the fallback
    for Claude Code before the registry and for `-p` runs, which do not
    register.

  An idle session in an old Claude Code with nothing written for a minute is
  not detected; the dialog's hint says to exit it first.
- The config directory is the one a new thread of the project launches with
  (its `CLAUDE_CONFIG_DIR`, else `~/.claude`): the import reads the history and
  the registry there, where the fork's first launch looks.
