# Thread messages: size, truncation, and getting the whole

> Status: **built**. Related: [thread-coordinator-channel.md](./thread-coordinator-channel.md) (`notify_coordinator`), [message-channel.md](./message-channel.md) (the message tiers), [thread-events.md](./thread-events.md) (the event store).

## The problem

A thread's report reached the coordinator cut: a "Final 7" table arrived with six rows, a ledger's totals were short. The tail was written, persisted and shown on the web page, but the coordinator's model only ever saw the first part, and the tools it had to "read the whole" were capped too, so the rest was unreachable.

## Where it is cut (measured)

A 20k and a 100k character report (a table of `id-…` rows plus a unique tail marker) was pushed through each layer. Sizes are runes of the report text; the envelope adds ~200 characters.

| Layer | What happens | Threshold | Tail reachable? |
|---|---|---|---|
| Thread turn → `Report.Text` (`threads.go:1385`) | full | — | yes |
| `Thread.LastReport` (`threads.go:1442`) and the `EvReport` event (`threads.go:1466`) | full, stored as `TEXT` | — | yes |
| Project conversation `EvThreadUpdate.Content` (`coordinator.go:242`) | full, stored as `TEXT` | — | yes |
| **Coordinator's history window** (`renderHistory`, `coordinator.go:460/463`) | **cut** | **2000** | now points at `read_conversation id=…` |
| `get_thread` last report line (`coordinator_tools.go:292`) | **cut** | **2000** | now points at `get_thread entry=…` |
| `get_thread` transcript entry (preview / full) | cut | 300 / 4000 | now points at `get_thread entry=…` |
| `read_conversation` preview / full entry | cut | 600 / 4000 | points at `read_conversation id=…` |
| `read_conversation id=` / `get_thread entry=` (the "whole" read) | was cut at **4000 with no way on**; now **paged** | `wholeChunk` = 16000 per call, then `offset` | **yes, to the end** |
| `notify_coordinator` (`coordinator_notify.go:40`) | refused, not cut | 2000 | n/a (error tells the thread) |
| `list_threads` / thread table / system-prompt last report | cut (summary line) | 200 / 300 | summary only; the whole is above |
| Web/API thread events (`GET /threads/{id}/events`), IM folded line | full in the API; the chat folds to one line | — | yes (page / read the thread) |

Two bugs made the tail unreachable:

1. The history window cut reports at 2000 with a bare `…` and no reference.
2. The only "read one whole" path (`read_conversation id=`) still went through `fit`, so it cut at `fullItem` (4000) and — because the single-entry read passed no `whole` callback — printed `[cut, N more characters]` with no next step. The same was true of `get_thread full`.

## The rule

**Every cut is a pointer, and the pointer leads to the whole.** A cut message says how to read the rest (`read_conversation id=…` or `get_thread entry=…`), and those reads page with `offset` until an `end of …` line, so any length is reachable. The one slicer is `wholeEntry` (`history.go`), used by both tools.

- History window report/notify: `clipNote` appends `… [cut at 2000 characters; the whole: read_conversation id=<8>]` (`coordinator.go`).
- `get_thread` last report: `… [cut at 2000 characters; the whole: get_thread entry=<8>]`; the report entry id comes from `Store.LastThreadEventOfKind(thread, EvReport)` (`db/projects.go`).
- `read_conversation id=<id> offset=<n>` and `get_thread entry=<n> offset=<n>`: return up to `wholeChunk` (16000) characters with `characters A–B of N; … offset=B for the rest`, or `end of message`/`end of entry` on the last page.
- `fit` (the preview/full list) now names the whole read from **both** modes, including `full` (which still caps at 4000).

Why 16000 per page: it is a few thousand tokens, comfortably under the model's tool-output budget, so a page never trips a transport cut; a 100k report is 7 calls. The window stays at 2000 because the coordinator gets up to 40 entries per turn and pays for them on every request; the paged read is on demand.

### Not changing

- The storage fields (`LastReport`, event `Content`) are `TEXT` and were never cut; no migration.
- `notify_coordinator` stays refused above 2000: a pushed mid-turn note is not the place for bulk data, and an error is clearer than a silent cut.
- `list_threads` and the thread table keep their short summary line: they are indexes, and the whole is one `get_thread`/`read_conversation` away.

## Writing convention (threads)

Long data should not ride on one message. `prompts.go` tells a thread to lead with the outcome and, when a result is a long table or list, write the full list to a file and put a short summary plus that path in the report. A long report is delivered whole and readable by paging, but a summary and a path are cheaper for the coordinator and survive any future size limit.

## Options considered

| Option | Reliability | Context cost | Cost | Effect on tools/prompts |
|---|---|---|---|---|
| **Pointer + paged whole read (chosen)** | High: the tail is always reachable; no new transport | Low: the window stays 2000; full only on demand | Small: one slicer, `offset` on two tools | `read_conversation` gains `offset`; `get_thread` gains `entry`/`offset`; prompts say "cut means read the whole" |
| Full content to disk + reference only | High | Low | Medium: a new store file/route, threads must write files | New convention everywhere; breaks short reports |
| Raise/remove the 2000 cap | Removes the cut but bloats the window: 40 × N per turn | High (unbounded) | Tiny | Context blow-up; rows still cut at 4000 in reads |
| Sharded protocol (sequence, reassemble) | High but overbuilt | Same as full | High: sender, receiver, loss/reorder handling | New framing for a local in-process relay |
| Structured summary + attachment | Good UX | Low | Medium: attachment plumbing | New file and link vocabulary |

The chosen option is the smallest change that guarantees "any cut is recoverable" without moving the API or the storage.

## Tests

`internal/project/message_integrity_test.go`:

- `TestLongReportIsReadWholeByPaging` (20k, 100k): the window cuts and points at the whole; following `offset` reassembles the report byte for byte, tail included.
- `TestGetThreadReadsLongReportWhole`: `get_thread` cuts the last report and points at the transcript entry; the entry read pages to the end.
- `TestWholeEntryPagesToTheEnd`: every rune exactly once at 100k.
- `TestShortReportIsUnchanged`: a short report is shown and read whole, no cut line, no paging note.
- `TestLongThreadReportIsStoredWhole`: a real scripted thread turn that reports 20k characters — the report the coordinator is handed, `LastReport`, and the `EvReport` event are all the whole text.

`history_test.go` (`TestReadConversationIsCappedLikeGrep`) and `notify_test.go` still hold: previews cut with a pointer, `full` sums, notify refused over 2000.

## Verified

`go test ./internal/project ./internal/db ./internal/server/module/...` — the message and history tests pass. Five directory-inspection tests (`TestInspectDirectoryWithLocalizedGitError`, `TestResolveReposAcceptsNonGitDirectory`, `TestDirectoryModesAndPrimaryThread`, `TestDirectoryInspectionAliasesAndInvalidGit`, `TestThreadRefusesDirectoryThatIsGone`) and four in `internal/server` fail identically on `main` in this environment (a temp-path/home-resolution issue unrelated to messages); see the PR notes.
