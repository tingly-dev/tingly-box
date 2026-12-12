# Thread reports cite the user's instructions

> Status: **superseded on 2026-12-07** by the system attaching each turn's quotes (option B, scoped to the turn; see the 2026-12-07 revision). Option A below was built first and is kept for the history. Related: [thread-coordinator-channel.md](./thread-coordinator-channel.md), [message-channel.md](./message-channel.md).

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

## Revision (2026-12-07): the system attaches the turn's quotes; threads name nothing

What we saw with option A: most threads never get an id. `start_thread` has no `cite`, so a thread's task carries no quote, and the user's messages in the thread view have no ids. The only id most threads ever saw was the example `[m:ab12cd34]` in their rules, so they wrote `CITES: none`, copied `ab12cd34`, or made up branch names and their own thread id. The coordinator got `<cited … verified="false"/>` noise. In the transcript the report showed twice: the last reply (with the `CITES:` line) and the report event (without it). The web only folds the two when their texts are equal. The user: "why cite by id? the thread can't see them; quote the words instead" and picked option (c) below.

Options weighed:

| | (a) system attaches what it quoted | (b) thread quotes an excerpt, system matches | (c) = (a), scoped to the turn (**built**) |
|---|---|---|---|
| Fake an approval | No: only quotes the system delivered | No: an excerpt must match a delivered quote | No |
| Coordinator sees | every quote since the last report | the quotes the thread says it answers | the turn's quotes, `superseded_by` for earlier ones |
| Thread must | nothing | copy exact words (models paraphrase, so the match fails) | nothing |

**Built (c).** The turn's tally (`turnTally.quoted`) collects the ids the system quoted in each relayed message that reached the turn. That means the turn's starting message (`begin`) and any message inserted mid-turn (`inject`, `InsertQueued`), one list per message, in order. At turn end, `turnCites` builds the cites from the user's own messages in the project's conversation (unknown or non-user ids are left out). It puts the newest last and caps them at 3 × 300 chars. A quote from a message earlier than the turn's last quoting message gets `superseded_by` = the latest message's first id. A message quoted twice counts once, at its last position. No quote in the turn means no `<cited>`. A quote does not carry over to the next turn. It is rendered as `<cited msg at superseded_by>text</cited>`; there is no `verified` attribute, since every cite is the system's. Old payloads with `verified:false` are skipped.

- The thread rule about `CITES` is gone. Any `CITES:` line a thread still writes is stripped from the report, from the last reply (rewritten at turn end so reply and report match and the web shows one entry) and, for replies stored before that, in the web transcript and `get_thread` (`repeatsReply`).
- The coordinator prompt now says that `<cited>` is what the thread was told that turn, not proof it did it, and never an approval. `superseded_by` means "check that the result follows the later one".
- A new thread's task can carry quotes too (next section). It is sent from the main thread (`SourceThread`), so `quotesOf` counts it like a relayed message, and the first report carries them. A thread the user starts themselves (`Origin: "user"`) does not.

## A new thread's task cites too (2026-12-07)

Before this, only `message_thread` could carry the user's words; a thread's first task was always the coordinator's paraphrase, so the thread could not tell what the user decided from what the coordinator added, and its first report had no quoted mark to cite.

- `start_thread` and `propose_threads` (each proposed thread) take `cite`, same ids and same check as `message_thread` (`Coordinator.citeQuote` → `quoteUser`). The quote follows the task in the same `> [m:id]` form under `userQuoteNote`, and a task containing `quoted by the system` is refused.
- The quote is part of `Thread.Task`, so the first user event, a retry of the first turn and `get_thread` all carry it. The first message is sent from the main thread (`SourceThread`), so its quotes attach to the first report like any relayed message's (`quotesOf`; the CITES line this first relied on is gone, see the revision above).
- A proposal is quoted **when it is proposed** (the cited message must still be within `citeLimit` then; it may not be by the time the user clicks) and stored in `Suggestion.Quote`, apart from `Task`, so the card shows the task alone; `StartSuggestions` joins the two. The user's click starts the thread; the quote is what they asked for.
- Coordinator prompt: cite on `start_thread` / `propose_threads` the messages that ask for, approve, or decide part of the work; the task stays self-contained.

## What the user told the thread (2026-12-09)

Seen in use: the user writes to a thread directly (its own page, or a chat), and the thread acts on it: merges a PR, changes a design. The coordinator never saw those words, read the report as the thread acting on its own, contradicted it, redid the work, or asked the user to approve what they had already approved. `<cited>` cannot help: it only shows what the *coordinator* quoted to the thread.

- **What counts** (`user_words.go`, `directUserWord`): a user event in the thread's own conversation with source web or im, and the user's answer to one of the thread's permission or question cards (state allowed, denied or answered). Not what the coordinator sent (source thread), the system, a schedule, a member of a chat group who is not the owner (the same rule `coordinator_mcp.go` uses), a card answered by its own suggestion (`auto`), or a card still pending. The system reads it off the stored event, so a thread cannot claim it: its own text is escaped (`escapeEnvelope` knows `<user_said`).
- **Reports**: at turn end the report carries what the user told the thread since it last reported (or failed): up to 5, 300 characters each, as `<user_said msg at via [answering]>text</user_said>` after `<cited>`, inside the report's envelope (`Threads.userWordsSinceReport`, payload `user_words`). What was said before the previous report is not attached again.
- **`get_thread`**: after the thread's own envelope, a separate `<event kind="user-words" trust="system">` with the latest 5, read from the thread's user, approval and ask events (`RecentThreadEventsOfKinds`, so a long run of tool events does not push them out). It is its own envelope so it is not read as the thread's transcript; `trust="system"` and not `principal`, because the words are the user's to the *thread*, not an instruction to the coordinator.
- **Coordinator prompt** (`coordinatorRules`): before contradicting a report, redoing the work or asking the user to approve what it did, read `get_thread` for the user's direct words; if they told the thread directly, accept it as the user's instruction to that thread and do not relay it or ask again. It covers only what it says.
- **Not done**: the web transcript is unchanged (it already shows these messages in the thread view); `message_thread`'s `cite` still takes only messages of the project conversation, so a thread-view message cannot be re-cited.

## Showing what was cited (2026-12-12)

The user saw only `"cite": ["cd94625e"]` on the coordinator's calls: the backend quoted the message to the thread, but nothing showed the people reading the call what it said.

- **Refusals say why** (`quoteUser`, `citeMiss`): an id that matches nothing, one that is a thread's report / the coordinator's reply / the system's message, one older than the `citeLimit` window (looked up by id to tell it from a typo), and an ambiguous prefix each get their own error. None is dropped silently: the call fails and nothing reaches the thread. Ids are read as written: a prefix, the whole id, or `m:<id>` / `[m:<id>]` as a quote shows them.
- **Read endpoint** `GET /threads/{id}/cited?ids=…` (`CitedMessages`): the user's own messages of the project conversation, in the order cited, through any thread of the project; anything else is left out. It reads by id with no window: a message was in reach when it was quoted, and showing it later is not a new quote.
- **Thread → coordinator** (checked the same day): a report carries the turn's quotes (`<cited>`, newest last, at most 3, each message once where it was quoted last, an earlier message's quotes `superseded_by` the last quoting message's first id) and the user's direct words since the last report (`<user_said>`, at most 5). Two gaps were fixed: **a follow-up turn that replaces a held report** (background tasks, `background.go`) dropped the held turn's quotes and user words, so the coordinator read the follow-up as given none of the user's words; `settle` now joins the held report's quote lists (`Report.quoted`) and user words (`mergeUserWords`) with its own. Kept as is: a **stopped** turn reports nothing; its relayed quote is not carried to the next report (that work was stopped), while what the user told the thread in it is (nothing marks it heard, so the next report's `user_said` has it). A **compaction** turn reports nothing and is given no quotes. A `notify_coordinator` note carries neither: it is mid-turn, and the turn's report carries both; attaching them twice would read as two instructions.
- **Web, thread → coordinator**: a thread's report row in the coordinator conversation (`ThreadUpdateRow`) shows the payload's `cites` (with "Superseded by m:…") and `user_words` (Web / Chat, "Answering: …" for a card) as the same quotes, under the report, in its hover preview and opened. A cite stored unverified is left out, as the coordinator's copy leaves it out.
- **Web**: a citing call (`message_thread`, `start_thread`, `propose_threads` per thread, `stop_thread`) shows each cited message as a compact quote (id, time, Web / Schedule / the IM badge, text folded to 3 lines with the whole on hover and click) in its hover preview and opened row. A message to a thread shows the system's quote the same way under the coordinator's text instead of the raw `> [m:…]` lines; it falls back to what the message itself quotes when the read fails. The task heading over the progress list leaves the quote out. The quote reuses the blockquote's left rule and secondary text, no new colour.

## Questions that were open

1. Cover only coordinator-relayed (`cite`d) messages, or also the user's direct thread-view messages and the original task (needs ids for those too)? Proposed: relayed only for now.
2. Unverified ids: show as `verified="false"` (proposed) or drop silently?
3. Show a "answers: …" chip on the web/IM, or keep it coordinator-only (proposed)?
4. Caps: 3 cites × 300 chars OK?
