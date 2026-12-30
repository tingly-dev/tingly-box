# Thread fork

Issue: #3124 (TEP). Status: v1 decided and built.

## Context

People want a second line of work from a thread's conversation without touching the original and without losing its context: another approach, or a resolved thread picked up again. Projects can already fork a whole *project* (`fork.go`: settings, library and memory, no threads) and import a terminal Claude Code session as a thread (`local-sessions.md`). Neither copies one thread.

## Decisions (v1)

1. **The session is forked by Claude Code itself, never copied by hand.** Forking records the source session id and its last message id on the new thread (`ForkFrom`, `ForkAt`). The fork's first launch runs `--resume <ForkFrom> --resume-session-at <ForkAt> --fork-session --session-id <new id>`.
   - The source file is only read.
   - The fork's id is ours, so Projects knows it in advance.
   - The cut at `ForkAt` keeps turns the source takes after the fork out of the fork.
   - Once that turn has run (or the session file exists), the fields are cleared and the fork resumes its own session.
   - Checked with CC 2.1.337: history is sent, the source sha256 is unchanged, later source turns are left out, and resuming from another directory works.
   - *Rejected:* copying the JSONL and rewriting `sessionId`. It binds us to CC's file format and misses the side files (`<id>/subagents`, `tool-results`).
2. **Fork is a Session operation in agentboot, not a Control.** It is the neutral launch option `ExecutionOptions.ForkFrom` / `ForkAt`, which the Claude adapter renders as the flags above. Codex would map it to `thread/fork` (`.design/agentboot-primitives.md`). Control is for requests to a running process; a fork starts a new one. The option lives in agentboot, below this feature, so a terminal-session import can use it too.
3. **Every thread can be forked.** That includes project threads, folder sessions and resolved threads. Not allowed: the main thread, archived threads or projects, a paused project, and a thread with no turn yet (including a fork before its first message).
4. **The workspace follows the directory's configured mode, not the source's own** (user, 2026-12-11):
   - **worktree:** a new branch and worktree started from the source's branch, or from its base if it had none. Commits come along; uncommitted changes don't, and the fork's transcript says so.
   - **shared:** the same configured directory as the source. Only the session is forked.
   - A working folder, or a thread without a repository, shares the source's directory.
5. **A busy source is refused.** While a turn or background task runs, the session file is still being written. The menu item shows "Fork (after the current turn)" and is disabled.
6. **The fork's row:**
   - Title `<title> (fork)`; a fork of a fork keeps one suffix. `Origin: user`, with the same parent and project.
   - Copied: model, effort, permission mode, profile, auto-answer and the context gauge.
   - Starting empty: turns, tokens, links and grants.
7. **Before its first message** a fork has no session of its own. /btw, compact and handoff to a terminal are refused with a hint to send a message first.
8. **The transcript the page shows** is the source's conversation entries (user, assistant, tool calls and results, tasks, files), followed by a "Forked from #N …" note. Requests, questions, held messages, usage and lifecycle notes stay with the source.
9. **Surface:** the thread page's ⋯ menu, which opens the fork, and `POST /api/v1/threads/{id}/fork`. There is no MCP tool in v1: forking is the user's call, like session import.

## Out of scope / open

- Uncommitted changes, scratch files, library, memory, decision cards, links, grants and usage.
- Forking at an earlier message ("fork here"). `ForkAt` already takes any message id.
- A coordinator tool to fork.
- Two threads in one shared directory can edit the same files. That is the shared mode's nature and is not guarded here.
