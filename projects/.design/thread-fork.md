# Thread fork

Issue: #3124 (TEP). Status: v1 decided and built.

## Context

People want a second line of work from a thread's conversation (another approach, or a resolved thread picked up again) without touching the original and without losing its context. Projects can already fork a whole *project* (`fork.go`: settings, library and memory, no threads), and can import a terminal Claude Code session as a thread (`local-sessions.md`). Neither copies one thread.

## Decisions (v1)

1. **Only the Claude Code session is copied.** `session.ForkFile` (agentboot) writes `<config>/projects/<dir of the fork's cwd>/<new id>.jsonl` with each entry's `sessionId` rewritten, which is what `--fork-session` does. The source file is only read, and the copy is never written over an existing file. A last line without a newline is left out, so the copy ends on a whole entry. The fork keeps the source's `Turns`, so its first message runs `--resume <new id>`.
   *Why a file copy and not `claude --resume --fork-session`:* we need the new id before any process runs, and the copy keeps no process or turn involved.
2. **Where the session is found:** under `CLAUDE_CONFIG_DIR` of the thread's launch environment (a folder thread's profile, otherwise the host's thread environment), then this process's, then `~/.claude`. It looks first in the cwd's directory, then in any other project directory (older CC directory names).
3. **Workspace follows the source:**
   - Worktree thread: a new branch `tp/<title>-<id>` and worktree started **from the source's branch**, with the same base branch, so the source's commits come along. Uncommitted changes do not, and the fork's transcript says so.
   - Shared-directory project thread, or folder thread: the same directory.
   - Project thread without a repository: a fresh scratch directory. The source's files stay with it.
   *Rejected:* a fresh branch from the base (the copied conversation would talk about work the fork doesn't have).
4. **Busy source: refuse, don't snapshot.** Fork is refused (409) while a turn or background task runs, because the session file is still being written. The menu item shows "Fork (after the current turn)" disabled. *Rejected:* forking from the last completed turn, which needs turn boundaries in the JSONL that we don't track.
5. **What a fork may start from:** any non-main thread with at least one turn, including a resolved one (picking a finished conversation back up is a main use). Archived threads, paused projects and archived projects are refused, as for sending.
6. **The fork's row:** title `<title> (fork)` (a fork of a fork keeps one suffix), `Origin: user`, the same parent and project, model, effort, permission mode, profile, auto-answer and context gauge. Token totals, links and grants start empty.
7. **The transcript the page shows** is the source's conversation entries (user, assistant, tool calls and results, tasks, files), copied with their times, then a system note "Forked from #N …". Requests, questions, held messages, usage and lifecycle notes stay with the source.
8. **Surface:** the thread page's ⋯ menu (project threads and folder sessions) opens the fork when it is made, and `POST /api/v1/threads/{id}/fork` returns it. There is no MCP tool in v1: forking is the user's call, like session import.

## Out of scope / open

- Uncommitted changes, scratch files, library, memory, decision cards, links, grants, usage.
- Forking at an earlier turn ("fork here" on a message).
- A coordinator tool to fork.
- The session's side files (`<id>/subagents`, `<id>/tool-results`) are not copied. Resume works without them, and paths in the transcript still point at the source's files.
