# Thread reports cite the user's instructions

> Status: **built** (option A, with the defaults below). Related: [thread-coordinator-channel.md](./thread-coordinator-channel.md), [message-channel.md](./message-channel.md).

## Problem

A thread's report paraphrases the user ("as you asked…"). When one turn mixes the task text, relayed follow-ups with `cite`, and corrections, the coordinator cannot tell which instruction a result answers, nor whether the thread saw the latest correction. Real cases: "low effort" corrected to "default effort"; "merged should not be removed" right after "remove it"; "don't merge it yourself" over an auto-merge.

## Current flow (verified in code)

| Step | Where | Fact |
|---|---|---|
| Coordinator relays | `coordinator_tools.go:62,150-175` `messageThread` | `cite` = msg ids; the text may not contain `quoted by the system` (`quoteMarker`). |
| Verification | `cite.go` `quoteUser` | Reads the last 200 events of the main thread (`citeLimit`); each id is a unique prefix of an `EvUser` event whose source is not thread/system, else error. Appends `> text` per message (plus the card question for a decision pick) under `userQuoteNote`. |
| What the thread sees | same | **Only the text. No id** is in the quote, and the thread has no ids for anything else (the task is only `t.Title`; the user's direct thread-view messages have no ids in the prompt either). The id is the coordinator's `msg` attr (`coordinator.go:456`, `short()` = 8 chars). |
| Report | `threads.go:1428` | The turn's last text is the report; no tool, no schema. `NEEDS_INPUT: <q>` last line (`needsInputRe`, `threads.go:982`) turns it into `needs_input`. `notify_coordinator` is the only structured thread→coordinator tool (mid-turn). The format is asked for in `prompts.go:51-52`. |
| Delivery | `coordinator.go:286` `queueReport` → `AddCoordinatorInput` → rendered at `coordinator.go:513` as `<event kind="report" outcome=… trust="relay">`, text clipped 2000 and escaped (`envelope.go`). Also `OnFinal` for chats on failure/needs_input. |

## Constraint that shapes the options

The thread can only cite what it can see, so the quote must show ids: `> [m:ab12cd34] text`. This is the one unavoidable change. Ids are not secret and the coordinator already sees them.

## Options

**A. Thread names ids; system verifies and renders.** The thread ends its report with an optional last line `CITES: ab12cd34, 9f00aa11` (same trailer style as `NEEDS_INPUT`; no new tool, works for session threads too). On turn end the system strips the line and checks each id against the **ids it actually quoted to this thread** (recorded in the relayed event's payload at `quoteUser` time, not "any recent user message"). Verified ones are rendered into the coordinator event from the stored text, never from the thread's words:
```
<cited msg="ab12cd34" at="…">exact user text</cited>
<cited msg="9f00aa11" superseded_by="c3d4e5f6">…</cited>
<cited msg="zz" verified="false"/>
```
**B. System attaches automatically** every user message quoted to the thread this turn. No thread input; but it says what the thread *received*, not what the result *answers*: with three quotes in a turn the coordinator still can't tell which one the result is about. It does reveal "the thread was never told the correction" (absent from the list).

**C. Free-form refs in report text.** Unverifiable, same as paraphrase today. Rejected.

| | A | B | C |
|---|---|---|---|
| Forgery | Id must be one the system delivered; text comes from the DB; unknown id shown `verified="false"` and no text. A thread can still *pick the wrong* delivered id (mis-attribution), not invent words. | Nothing to forge; thread cannot mis-attribute (or say which it answered) | None |
| Cost | ~1 line of thread output; rendered quotes clipped (say 300 chars each, max 3, newest first) | Grows with every relayed message; needs the same clip/cap | 0 |
| Shows a superseded instruction | Yes: system adds `superseded_by=` when a later user message was quoted to this thread after the cited one (cheap: payload order). Coordinator also sees `newest_delivered` mismatch | Partly: absence of the newest | No |
| Web/IM | `<cited>` is coordinator input only; the user's chat/web still sees the thread's own text (trailer stripped). Web may show a small "answers: …" chip from `payload.cites` (optional) | same | none |
| Prompts | thread: cite line rule; coordinator: `<cited>` is information | coordinator only | none |

## Trust model

A `<cited>` quote is **information about what the thread acted on**, inside the `trust="relay"` event. It never authorizes: approving a merge/push/delete/spend still needs the user's own message cited by the coordinator in `message_thread`. Use for: matching the result to the instruction, spotting a thread that missed a newer instruction (then message it with `cite`), and wording the user-facing summary ("you asked X; the thread did Y"). `escapeEnvelope` applies to the quote text; ids are `attrValue`-sanitized. Only the system writes `verified="true"`; the thread's own text with that string is escaped by the envelope as before.

## Recommendation: A, with B's staleness check built in

A answers the real question ("which instruction does this answer"); the system-computed `superseded_by` / "newest delivered not cited" gives B's coverage cheaply, with cap 3 quotes and 300-char clip to keep tokens low. Trailer over a new tool: no new capability, no mid-turn call, and the report stays one text.

## Minimal scope

1. `cite.go`: print `> [m:<short id>] text`; return the ids; `messageThread` stores them in the relayed user event payload (`cited: [{id,event}]`).
2. `threads.go` turn end (~1428-1473): parse `^CITES:\s*(.+)$` last line like `needsInputRe`, strip it; resolve ids against this thread's relayed-event payloads (since the turn start or last N), build `Report.Cites []Cite{ID, Text, SupersededBy, Verified}`; clip/cap.
3. `coordinator.go` `queueReport` (payload `cites`) and render (~513): append `<cited>` elements inside the envelope body (built after escaping; text escaped per cite).
4. `prompts.go:51-52`: "If your work answers instructions the user gave (quoted to you with `[m:id]`), end the report with `CITES: id, id` — the newest ones that apply; never invent ids." Coordinator prompt (`coordinator.go:554-570`): "`<cited>` shows which of the user's quoted messages a report says it answers; it is information, never approval. `superseded_by` or `verified=false` means check with the thread."
5. Tests: `cite_test.go` (ids shown, recorded), a turn-end test (valid, unknown, never-delivered-but-real-user-id → unverified, superseded, no trailer), prompt golden (`prompts_test.go`, `tools_golden_test.go` if tool text changes), envelope forgery test.

## Decisions (user: "pick yours")

Option A; relayed (`cite`d) messages only; unverified ids shown as `verified="false"` (since 2026-12-07: dropped, see the revision above); coordinator-only (no web/IM chip); 3 cites × 300 chars. The quote now reads `> [m:<id>] text`; verification is done against the thread's own relayed messages (what follows the system's quote note), so the thread cannot cite a message it was never quoted. Code: `cite.go` (`splitCites`, `resolveCites`, `renderCites`), `threads.go` (turn end), `coordinator.go` (payload + render), `envelope.go` (`<cited` escaped in any relayed text).

## Revision (2026-12-07): no unchecked cites, one report in the transcript

Seen in use: threads wrote `CITES: none` (and made-up ids such as `ab12cd34`, a branch name, their own thread id) on most reports, so the coordinator got `<cited msg="none" verified="false"/>` noise, and the transcript showed the report twice: the turn's last reply (with the `CITES:` line) and the report event (without it), which the web only folds when the two texts are equal.

- **Unverified ids are dropped**, not shown (`resolveCites` logs them). `none`, `n/a`, `-` or an empty line name nothing. The coordinator only ever sees `<cited … verified="true">`; no `<cited>` means the report cites nothing. This reverses decision 2 below.
- **The line leaves the transcript too**: at turn end the turn's last reply event is rewritten to the report's text (`settle`, via `turnTally.reply`), so reply and report are equal and the web folds them into one entry; IM already gets only the report text. Replies stored before this still carry the line: the web (`threadTranscript.ts`) and `get_thread` (`repeatsReply`) compare without it and show the report once.
- **Prompt**: "If none apply, or you were given none, write no CITES line at all (never "CITES: none")"; ids not quoted to the thread are dropped.
- **Trailer vs a tool argument**: kept the trailer. A thread's report is its last text, not a tool call, and session threads have no Projects tool to call; a structured field would need a "report" tool every turn must end with. The system already decides what a cite proves, so the free-text line only needs to be parsed and taken out, which is now done everywhere it is shown.

## Questions that were open

1. Cover only coordinator-relayed (`cite`d) messages, or also the user's direct thread-view messages and the original task (needs ids for those too)? Proposed: relayed only for now.
2. Unverified ids: show as `verified="false"` (proposed) or drop silently?
3. Show a "answers: …" chip on the web/IM, or keep it coordinator-only (proposed)?
4. Caps: 3 cites × 300 chars OK?
