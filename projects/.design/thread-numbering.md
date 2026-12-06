# Thread numbers: `#N`, GitHub's `#N`, and what to change

> Status: **decided** (2026-12-06): keep `#N`; the two bugs are fixed in PR #3003; the IM commands that target a thread by number are to be removed in favour of asking the coordinator (see [Decision](#decision)). The `T13` proposal below was **not adopted** and is kept as the record of what was weighed. Related: [message-channel.md](./message-channel.md) (`#N` addressing in IM), [decision-card-source.md](./decision-card-source.md) (`thread_id` + `number` on cards), [github-tools.md](./github-tools.md), `../../.design/ux-principles.md` §3 (split name collisions). References are by function name, not `file:line`.

## Decision

The user's call on the T13 card: don't change the numbering; fix the bugs; drop the special IM commands that name a thread by number, because the user can tell the coordinator in plain words which numbered thread to act on ("stop #3", "tell #2 to add tests"), and the coordinator already has the tools (`stop_thread`, `message_thread`, `get_thread`, …, all taking `#N` through `findThread`).

- **Numbering:** stays `#N`, per project, as it is. No `T13`, no project keys.
- **Bugs:** both fixed in PR #3003 (supersedes #2921): a per-project watermark (`projects.thread_seq_watermark`) so a deleted number is never handed out again, and `findThread` reads `#N` and bare digits as the number first, with id prefixes needing 4+ characters and a unique match.
- **IM:** the number-targeting routes below go. A message that used to be caught by them reaches the chat's bound thread as ordinary text; in a project chat that is the coordinator, which acts with its tools.

### IM routes that target a thread by number

| Route | Code today | After |
|---|---|---|
| `#N text` at the start of a message sends `text` to thread N once | `parseMention` → `threadBySeq` in `PostFromChannel` (runs before `answerWaiting` and before the binding); `MayAnswerChannelText` skips such messages | Removed. The whole message goes to the bound thread; the coordinator reads "#3 add tests" and calls `message_thread`. A pasted PR ref ("#2939 looks good") is no longer dropped or misrouted. |
| `/session N`, `/session #N`, `/session <title>` moves the chat to that thread (`#0`/`0` = project conversation) | `ChannelCommand` → `focus` → `threadByRef` (project chats and, via `folderCommand`, folder chats) | Removed for project chats: ask the coordinator about a thread; `/project` returns a chat to a project's coordinator. **Folder chats: open, see below.** |
| `/stop #N` stops thread N's turn | `ChannelCommand` `ChatStop` with an arg → `threadByRef` | Removed: `/stop` stops the chat's own thread; "stop #3" to the coordinator calls `stop_thread`. |
| Hints that teach these | `threadList` footer ("/session N … switches to one; #N <message> talks to it once"), msgcat `#N <message>: say one thing to session #N`, `KeyCmdSessionHelp` ("or switch to #N"), `KeyCmdSessionUsage` (`/session [N\|title]`), `KeyCmdStopUsage` (`/stop [#N]`), relay `KeyRelayFoldNeedsYouReply` / `KeyRelayFoldGitHubReply` ("Reply with #N …") | Reworded: say it in the chat; the coordinator relays it with `message_thread`. |

Kept as they are: `/session` with no argument (lists the sessions, read-only), `answerWaiting` (the chat's next message answers a pending approval, question or card, which never named a number), `/stop` / `/clear` / `/compact` / `/btw` / `/status` / `/verbose` / `/yolo` / `/new` on the chat's own thread, and the coordinator's `thread_id` that accepts `#N`.

Separate concerns, not thread numbers, and unchanged: `/dir [N|path]` (N is the index in the folder list the last `/dir` printed), `/cd <path>`, `/project [N|name]` (N is the index in the project list), `/mute`, `/pair` / `/join` / `/help`, and the Telegram directory browser's buttons.

### Open before removal

- **Folder chats have no coordinator** (`threadByRef`: "a folder has no project conversation"). There, `/session N` is the only way to go back to an earlier session after `/new`, and `#N text` the only way to reach one without switching. Removing them strands earlier folder sessions in IM; nothing would read "#3 …" as an instruction. Proposal: remove the routes in project chats only and keep `/session N` (and `#N text`) in folder chats, or keep `/session N` everywhere as navigation and drop only `#N text` and `/stop #N`. Needs the user's decision.
- **The coordinator can be busy or paused.** Today "#3 yes" answers thread #3's question even while the coordinator runs a long turn or the project is paused; after removal the answer waits for, or depends on, the coordinator. The "Needs you … Reply with #N" line is sent precisely when a thread waits on the user, and a `NEEDS_INPUT` report is not a pending request that `answerWaiting` can match, so after removal the only IM path to that thread is through the coordinator. Note: quote-reply routing to a thread (TEP #2412, `.design/projects-im.md`) was never built, so it can't replace `#N` today.

## Summary (the analysis, before the decision)

- A per-project counter is the right idea. A short number is easy to say, type in IM and copy, and the code allocates it safely. Keep it.
- The problem is that threads use the `#` sigil, which GitHub uses too. In one chat, `#13` (thread) and `#2939` (PR) look the same to people, to the coordinator model, to the linkifier and to the IM mention parser. GitHub's own text (commit titles like `… (#2994)`, PR bodies, notifications pasted into chat) always writes PRs as a bare `#N`. That source can't be retrained, so the "always qualify PRs" option doesn't work in practice.
- **Recommendation:** keep the integer and give threads their own prefix, **`T13`**. Display it everywhere and accept it everywhere. Keep accepting `#13` as input for threads where we accept it today, so old messages, IM habits and tool calls keep working. Free text treats a bare `#N` as GitHub's only when it is qualified (`PR #N`, `issue #N`, `owner/repo#N`, a URL). Otherwise it stays plain text, so nothing links to the wrong place. Project keys (`PERF-13`) cost much more and fix a problem we barely have (see [Option B](#b-project-key-prefix-perf-13)).
- Before anything else, fix the two bugs: a deleted newest thread's number is **reused**, and a bare digit passed as `thread_id` **resolves to a random thread by id prefix**.

## 1. How numbers are allocated

| Question | Answer (code) |
|---|---|
| Column | `threads.seq` (`db.Thread.Seq`, "numbers the project's threads from 1, never reused (0: a main thread)"). |
| Scope | Per project. `CreateThread` computes `COALESCE(MAX(seq),0)+1 WHERE project_id = ?` for every non-`llm` thread whose `Seq` is 0. The main thread (coordinator) keeps 0. Folder projects number their threads the same way. |
| Constraint | `CREATE UNIQUE INDEX idx_threads_project_seq ON threads(project_id, seq) WHERE seq > 0` (in `migrate`, inside the `!done` block, which also runs on a fresh database, so every database has it). |
| Concurrency | Safe. The store opens SQLite with `_txlock=immediate` and `SetMaxOpenConns(1)`, and the read-max and insert share one transaction. `TestCreateThreadSeqIsUniqueUnderConcurrency` (20 racing creates → 1..20, no duplicates) covers it. Even under a different pool setting, the unique index would turn a race into an insert error, not a duplicate. |
| Archive | Keeps its number. Archived threads stay in `ListThreads` and still resolve by `#N` (in IM, through `threadBySeq`) and with `/session N`. |
| Resolve / reopen | Keeps its number. |
| Delete (archived only, `Threads.Delete` → `DeleteThreadCascade`) | Hard-deletes the row. **The number of the highest thread is then reused** (bug 1). A lower number leaves a permanent gap, which is fine. |
| Fork (`Service.Fork`) | The fork starts with no threads, so it restarts at #1. Library and **memory** are copied, so a memory note that says "#3 does X" now names a different (or no) thread in the fork. That's minor and goes away once references carry a title check (see stage 1). |
| Legacy data | The unification migration numbered old threads per project in creation order (step 5 of `migrateData`). |

So numbers never collide within a project at the same time. They can be **reused across time** (bug 1) and are **repeated across projects** by design.

## 2. Where `#N` is parsed or matched

| Place | Function | Accepts | Notes |
|---|---|---|---|
| Coordinator tools (`get_thread`, `message_thread`, `stop_thread`, `resolve_thread`, `rename_thread`, `request_decision.thread_id`, …) | `Coordinator.findThread` | `#3`, `#3 a1b2c3d4`, `#3 <anything>` (only the first field is read), the full id, **any id prefix** | Only the first field counts, so `#3 Fix login` resolves #3 even when #3 is now titled something else. A bare `3` falls through to id-prefix matching (bug 2). A short prefix returns the first match with no ambiguity check. |
| IM one-off mention | `parseMention` + `threadBySeq` in `PostFromChannel` | `#N` + whitespace + text at the **start** of a message | Checked before `answerWaiting` and before the binding. An unknown number returns `ErrNoSuchThread` and **the message goes nowhere** (by design, see message-channel.md). |
| IM commands | `threadByRef` (`/session N`, `/stop #N`) | `N`, `#N`, `0` (project conversation), else a title match | Scoped to the bound project. |
| IM answer gate | `MayAnswerChannelText` | treats any leading `#N` as a mention, never as an answer | |
| `/dir N` (remote) | remote chat commands | N is the **picker index** of a folder | A third numbering, but it only appears right after `/dir` lists the folders. |
| Outbound IM | `threadTag` → `[#3 Fix login]`; `foldThreadUpdate` → "Needs you: … Reply with #3 …" / "PR #2939 has conflicts. Reply with #3 to tell the thread what to do." | | One line can hold both a PR number and a thread number. Server-generated PR text is already qualified (`prChange.sentence` writes `PR #N`). |
| Coordinator prompt | `threadName` (`#3 a1b2c3d4`), the instructions ("Pass "#3" as thread_id") | | Nothing tells the coordinator to write `PR #N` for PRs, so its free text can say "#2939" bare. |
| Web UI | `ThreadNumber` (`#3` before titles), `threadRef` / `useCopyThreadRef` ("#3 Title", "to mention it in the coordinator chat, IM **or a PR**"), decision cards (`thread_seq`) | | Pasting the copied "#3 Fix login" into a GitHub PR makes GitHub autolink it to **issue/PR #3 of the repo**. That is a wrong link on GitHub, created by our own copy button. |
| Transcript linkify | `transcript/autolink.ts` | URLs only, today | The parallel links thread is adding PR and thread links. This doc decides what `#N` means for it. |
| Docs / history | e.g. decision-card-source.md: "协调者为 #2728 和 #2682 的冲突…" (these are PRs) | | Our own design docs already mix both meanings. |

### What misroutes today when numbers overlap

1. **IM, PR number pasted at the start of a message.** Example: "#2939 looks good, merge it". With no thread #2939, the user gets "no such thread in this project: #2939" and **the message is dropped**, even though the bound coordinator was the obvious recipient. If thread #2939 doesn't exist but the number is small (say "#13 is merged, rebase onto it" and thread #13 exists), the message goes **silently to thread #13** instead of the coordinator. The user only finds out when a reply comes back tagged `[#13 …]`. `TestMentionSendsOneMessageToThatThread` already pins both behaviours (`#9 hello` sends nothing; `#1 …` goes to #1). Today they are by design, but they rest on the assumption that a leading `#N` is always a thread.
2. **Coordinator tool args.** `thread_id: "#13"` when the model meant PR 13 resolves thread #13. A card's `number` field exists for PRs, so this needs the model to mix the two up. It becomes more likely as the coordinator's context fills with bare `#N` from GitHub.
3. **Links (upcoming).** A linkifier that turns every `#N` into a thread link would send "(#2994)" in a commit title to thread #2994 or to nothing. One that sends `#N` to GitHub would turn `[#3 Fix login]` into a link to issue 3.
4. **Stale references after delete** (bug 1). Old IM lines ("Reply with #7"), coordinator history, decision cards (`thread_seq`) and memory notes name #7. After #7 is deleted and a new thread takes #7, all of them point at the new thread.

## 3. Cross-project and IM

- **Resolution is always scoped:** `findThread(projectID, …)` uses the coordinator's own project, and `PostFromChannel` / `threadByRef` use the project of the chat's bound thread (`boundThread`). No code path resolves `#3` against another project at the moment the message arrives.
- **But text outlives the binding.** A chat moved to project B (with `/cd`, `/dir`, or rebound on the web) still shows A's "Needs you: … Reply with #3" in its history. Replying "#3 yes" goes to **B's #3** if it exists. The same happens when a user copies "#3 Fix login" from A into B's coordinator, or a fork's copied memory says "#3". Each case is quiet, because only the number is checked and the title is ignored.
- Relays only go to chats bound to the thread's lineage or project (`ListChannelBindingsOf`, `requestProjectID`), so one chat doesn't receive two projects' `#3` live. The overlap only happens over time.

A cheap fix covers all of these: **when a reference carries a title, check it.** For `#3 Fix login`, if #3's title doesn't match, return an error that names the actual #3, and don't act. A project key would also fix it, but at a much higher cost (see below).

## 4. UX: are short numbers worth it, and what others do

Short numbers are worth keeping. The IM flow is built on them (`#2 add the edge case`, `/session 2`, "Reply with #2"). The thread list shows them, people say "thread 3" aloud, and a UUID prefix is unusable on a phone. The cost is the sigil, not the number.

| Tool | Form | Lesson |
|---|---|---|
| GitHub | `#123` scoped to a repo; `owner/repo#123` across repos; `GH-123` also autolinks | `#` belongs to GitHub in any text that ends up near a repo, and it scopes by qualifying, not by a different sigil. |
| GitLab | `#12` issues, `!34` merge requests, `%` milestones, `&` epics | One sigil per kind, so issues and MRs never look alike. This is the closest precedent for our problem. |
| Linear | `ENG-123` (team key + number); renaming the team key keeps old ids redirecting | The key makes ids unique everywhere (search, Slack, git branches), but it needs a key per team and a redirect table. |
| Jira | `PROJ-123`; a changed key keeps old keys resolvable | Same as Linear. Keys are short uppercase ASCII, chosen by an admin. |
| Slack | No short ids; threads are permalinks | A chat product can do without numbers when there is a tappable UI, but IM bots here are plain text, so we can't. |

## 5. Options

Legend for migration cost: **S** = render + parser change, no schema change; **M** = schema or stored data; **L** = new concept users must manage.

### A. Own prefix for threads: `T13` (recommended)

- **Display:** `T13` everywhere `#13` shows a thread: `ThreadNumber`, `threadRef` / copy ("T13 Fix login"), coordinator `threadName` ("T13 a1b2c3d4"), the thread table, IM tags `[T13 Fix login]`, relay hints ("Reply with T13 …"), `/session` lists, msgcat keys (en/zh/ru).
- **Input:** accept `T13`, `t13`, `#13` and (in `/session`, `/stop`) `13`. Coordinator tools add a bare number as `#13`; that is also the fix for bug 2. The IM mention takes `T13 text` and keeps `#13 text` (legacy). The answer gate and message-channel.md are updated to match.
- **Links:** `\bT\d+\b` → thread, but only if that thread exists in the project being viewed; otherwise plain text. `PR #N` / `issue #N` / `owner/repo#N` / GitHub URLs → GitHub. A bare `#N` in free text → plain text (or a GitHub link only when it equals a link already recorded on the project's threads, which is the one case where we know).
- **Back-compat:** stored text keeps `#13` and renders as plain text instead of a wrong link. Old IM habits and old coordinator transcripts still resolve, because `#13` input keeps working. `seq` stays as it is, so the API, `focus_seq` / `target_seq` and `thread_seq` don't change. GitHub won't autolink `T13` in a PR body.
- **Cost:** S. Mostly msgcat strings, about 6 frontend spots, `threadName`, the prompt text, and three parsers with their tests and goldens (`tools_golden_test`).
- **Risk:** `T1` can appear in ordinary text ("T1 tier", "T2 diabetes"). That's acceptable: links need the thread to exist and use a muted style; IM mention needs `T13` at the very start followed by text; and `#13` remains a fallback. The letter doesn't need translating; `T` works in Chinese text too ("T13 线程").
- **Variants considered:** `!13` is GitLab's MR sigil, which is confusing for anyone who knows GitLab. `@13` was dropped earlier because `@` triggers platform mentions in groups. `~13` is hard to type on a phone. `T-13` is longer and splits awkwardly across lines. `T13` is the shortest option that can't be mistaken for GitHub.

### B. Project key prefix (`PERF-13`)

- **Gains:** unique across projects, so a stale or cross-project reference resolves to the right project or fails. It reads well in IM and in branch names.
- **Costs:** a new `projects.key` column (unique), derived from the name. Many project names are CJK or long, so the derivation needs a fallback and the user needs a way to edit the key. Renames need either a key history table (Linear/Jira keep old keys resolving) or broken old references. Every parser needs a key lookup. IM typing becomes `PERF-13 text` instead of `T13 text`. **M/L.**
- **Doesn't buy much here:** resolution is already project-scoped, and the cross-project cases in §3 are covered by the title check. Revisit if a cross-project surface appears (a global search, one chat watching several projects, a workspace inbox that takes thread refs as input).

### C. Keep `#N` for threads; always write PRs as `PR #N`

- **Our side:** the prompt and msgcat change (server text already writes `PR #N`). **S.**
- **Doesn't fix the collision:** GitHub text, pasted commit titles, other tools and users write bare `#N`, and the coordinator echoes them. The linkifier still has to guess, the copy button still makes wrong GitHub links, and the IM leading-`#N` rule still drops or misroutes pasted PR refs. It's worth doing as part of A (stage 1), not as the fix.

### D. Context-only disambiguation (no format change)

Resolve a bare `#N` by context: a thread if the project has thread N and no recorded PR N, GitHub if it matches a recorded link, ambiguous otherwise (render both on hover). **S** for links, but the meaning is invisible to people, it changes as threads and PRs are added, and it doesn't help IM input or the copy button. Use it only as the rule for legacy `#N` in old text (that is what A does).

## 6. Recommendation and staged plan (superseded)

> Not adopted: see [Decision](#decision). Stage 0 shipped as PR #3003; stages 1–3 are not planned. Kept for the reasoning.

**Do A, in three small PRs, after fixing the bugs.**

0. **Bugs (now, independent).**
   - Bug 1: allocate from a per-project high-water mark instead of `MAX(seq)`. Add a `projects.last_thread_seq` column, backfilled to `MAX(seq)` in `migrate`. In `CreateThread`'s transaction, bump it and use the new value. (The column-over-table rule applies; a `sqlite_sequence`-style side table isn't needed.)
   - Bug 2: in `findThread`, an all-digit ref is a number (`3` = `#3`). An id-prefix match needs at least 4 characters and must be unique, otherwise return an error that lists the candidates. Add the same guard to any other prefix lookup in the coordinator tools.
1. **Hardening, no format change (S).** Check the title when a reference carries one, in both `findThread` and IM mention/`/session` (`#3 Fix login` against a different #3 → error naming the actual #3). IM: when a leading `#N` names no thread, deliver the message to the bound thread as plain text **and** say so ("no thread #2939 here; sent to the coordinator as is"). This needs an update to message-channel.md's "什么都不发" rule; it's a decision for the user, and the safer variant keeps the error but quotes the message back. Prompt: "write PRs and issues as `PR #N` / `issue #N`". Give the links thread the rule for bare `#N` (plain text unless it equals a recorded link).
2. **Display `T13` (S).** Change every outbound and display spot to `T13`, accept `T13` / `t13` on all inputs, and keep `#13` as input. Update msgcat (en/zh/ru), the copy button, the coordinator thread table and prompt, goldens, and message-channel.md / projects.md.
3. **Later, only if needed.** Retire `#13` as the *advertised* form in `/help` (keep parsing it). Consider B only if a cross-project input surface appears.

## Bugs found (fixed in PR #3003)

### Bug 1: a deleted thread's number is reused

`CreateThread` takes `MAX(seq)+1`. After `Threads.Delete` (archive, then delete) removes the highest-numbered thread, the next thread gets the same number. This contradicts the `Seq` comment ("never reused") and the `CreateThread` doc. Old references (IM "Reply with #3", coordinator history, decision cards' `thread_seq`, memory) then name the new thread.

Repro (run as a scratch test in `internal/db`, then removed): create threads #1..#3, `DeleteThreadCascade(#3)`, create a new thread → it gets **#3**.

```go
func TestThreadNumberIsNotReusedAfterDelete(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "threads.db"))
	p := &Project{Name: "P"}
	require.NoError(t, s.CreateProjectWithMain(p, &Thread{}, ""))
	var last *Thread
	for i := 0; i < 3; i++ {
		last = &Thread{ProjectID: p.ID, Agent: AgentClaudeCode, Title: "T", Status: ThreadIdle}
		require.NoError(t, s.CreateThread(last))
	}
	require.NoError(t, s.DeleteThreadCascade(last.ID))
	nt := &Thread{ProjectID: p.ID, Agent: AgentClaudeCode, Title: "New", Status: ThreadIdle}
	require.NoError(t, s.CreateThread(nt))
	require.Equal(t, 4, nt.Seq) // today: 3
}
```

### Bug 2: a bare number as `thread_id` matches an id prefix

`findThread` reads a ref as a number only when it starts with `#`. Everything else is an id prefix, and the first thread whose UUID starts with it wins. If the model passes `thread_id: "6"` (meaning #6, an easy slip since the tools return `seq` as a number in structured content), it gets whichever thread's id starts with `6`; among several, the most recently updated one wins (`ListThreads` orders by `updated_at DESC`), so the result changes over time. A one- or two-character prefix is ambiguous and is never reported as such.

Repro (run as a scratch test in `internal/project`, then removed): create threads until one's id starts with a digit d whose seq isn't d, then call `findThread(p.ID, "d")`. Observed: `thread_id "6" (meant #6) resolved to #1 6efaae7d`. A test to keep: `findThread(p, strconv.Itoa(th.Seq))` must return the thread with that seq, and a one-character prefix shared by two threads must return an error.

## Not bugs, but worth knowing

- The `#N` mention runs before `answerWaiting`, so a reply to a pending card that happens to start with "#2939 …" is taken as a mention and errors.
- `/dir N` uses N as a picker index, a third number in the same chat. It's acceptable because it only follows a fresh `/dir` list.
