# Projects message detail

The conversation's display preference has two values, **Detailed / Concise**
(**详细 / 简洁**). Detailed is the default and uses the existing rendering,
including its normal folded tools/reports. Tool expansion is still a separate
inspection action, not a third detail level.

- Project worker threads and folder threads: Concise hides ordinary tool-call
  rows and results, not structured cards. Agent cards keep their header, prompt,
  report, focus action, expansion and lazy paging. User/assistant messages,
  thoughts, errors, checklists and working status remain. Approval/question cards
  stay actionable; settled decisions stay as request rows when their normal tool
  row is hidden. In Concise, Agent cards start open while a request is pending,
  so nested interactions remain discoverable without replacing their card.
- Project main thread (the manager/coordinator conversation): Concise keeps all
  human input (Web and IM), the manager model's own replies and **all cards and
  controls**. Conversational text with `source=thread` is filtered, whether
  its event kind is `user` or `assistant`: role is not provenance. Redundant
  `thread_update` notifications with payload `kind=finished` are also hidden;
  these are not the thread cards. Thread lifecycle cards (including ready,
  resolved and failed threads), needs-input/failed report rows, suggestions and
  error alerts remain, with their original expansion and actions.
  The composer, model/switch controls, Overview and waiting signals are unchanged.
  This main-thread renderer does not have approval/ask response controls; worker
  controls remain in the shared transcript.

Concise is not text truncation or generated summarization. Structured cards are
never treated as conversational text, even when they contain text or originate
from a thread. Unknown structured event kinds are not filtered preemptively.

Both use `MessageDetailControl` next to the composer. A tooltip explains the
surface-specific meaning and that this is display only (UX P3/P8/P9). The two
surfaces are remembered separately, avoiding surprising cross-surface changes
(P12), with the existing guarded browser storage:

- `tingly-project.conversation.messageDetail`
- `tingly-project.thread.messageDetail`

Values are `detailed` / `concise`. Missing or invalid settings default to
Detailed. With no new conversation setting, legacy
`tingly-project.conversation.threadReports = 0` maps to Concise; all other old
values map to Detailed. The new setting takes precedence. `thread.expandTools`
is preserved and is not interpreted as visibility. Mounted panes and browser
tabs synchronize the corresponding preference; navigation/reload reads it back.

Filtering happens after event conversion and call/result/request pairing, not
in the event cache, transport, or execution path. Block indexes remain stable
for trajectory anchors. Explicit “show in chat” for a hidden call switches to
Detailed before revealing it. Trajectory remains a full inspection view, with
its existing independent inspection filters; the detail picker controls the
conversation, not the trajectory. Request draft/submission storage is unchanged,
so switching detail levels cannot repeat an accepted decision.

No API/schema or backend setting is needed for this per-browser convenience.

## Live status line

Concise hides calls, not the fact that work is going on. The same `WorkingLine`
(spinner, verb, elapsed) ends the transcript in both levels, and "running"
covers more than the turn: while a request waits, concise keeps a one-line
"Waiting for your reply" under the card (detailed has the card and call rows),
and background subagents/tasks keep a "N background tasks running" line after
the turn ends, in both levels. The line goes away when none of these remain.

## Hover preview of folded rows

In Detailed, a folded row can be read without opening it: resting the pointer
on it (400 ms) or giving it keyboard focus shows its content in a card below
the row (`transcript/HoverPreview.tsx`). Click still opens the row in place and
dismisses the card; an opened row has nothing to preview.

- What each preview shows: a tool call its input and output; a Thought its
  text; a folded run one line per call (tool + what it acted on), not their
  outputs, at most 20 lines; a subagent card what it was asked and its report,
  not its steps (those are read lazily when the card opens); a compaction its
  summary.
- Thread info folded the same way previews the same way: in the coordinator's
  conversation a thread's report row its report, and a `start_thread` /
  `propose_threads` / `message_thread` call the thread's title over its task
  (or who the message goes to over the message) as text, not escaped JSON,
  followed by the call's output. In a thread, the task heading over its
  progress list previews the whole task when its one line hides some of it.
  Other coordinator tools (`get_thread`, `list_threads`, …) keep the tool
  preview: their output is already text.
- A call that cites the user's messages (`cite`) shows them under the text it
  goes with, as quotes with their time and source, in the preview and in the
  opened row (`transcript/CitedQuotes.tsx`; `projects/.design/report-citations.md`
  § Showing what was cited). A thread's report row shows the user's words its
  report carries (quoted to the thread that turn, and told to it directly) the
  same way, in its preview and opened.
- Shortened, not refused: a text past 60 lines or 3000 characters shows its
  start and a hint pinned to the card's bottom ("Shortened — click to see it
  all"). A call whose output the server clipped says the same. Large outputs
  are the common case for tools, so the preview never decides to show nothing.
- The card is portaled (no layout shift), capped at min(640 px, viewport) by
  min(360 px, 50vh), scrolls inside, and stays while the pointer is on it
  (150 ms grace to cross the gap), so its text can be scrolled and selected.
  Escape or blur closes it. Neutral paper and text colours only.
- Touch screens (`(hover: none)` or a touch pointer) keep tap-to-open; the
  phone's run/error rows open sheets and have no preview. A click's focus is
  not a keyboard focus, so it never re-opens the card under the pointer.
- Not previewed: the pending approval's "Details" (the card is live and already
  shows its subject), a proposal card (live too, its rows are buttons; a task
  its three-line clamp cut reads whole in the `propose_threads` call's preview), the pinned checklist's progress list (outside the
  transcript; only its task heading previews), a thread's live line (a click
  opens the thread, it hides nothing folded) and the thread rail's folded cards
  (outside the conversation; their header already carries the gist).

## Transcript text size

`TranscriptFontControl` (**A− · 100% · A+**) sits on the same row, just left of
the detail toggle; when the row also holds the coordinator's thread-defaults
button, the order is thread defaults, text size, detail. It changes how large a
session's transcript reads, not the app.

- **Steps:** the browser's zoom steps from 50% to 200% (50, 67, 75, 80, 90,
  100, 110, 125, 150, 175, 200). A− / A+ are disabled at their end; the
  middle button shows the size and resets to 100% (disabled at 100%). Neutral
  outlined buttons like the toggle, no colour; a labelled group, each button
  has an aria label and a tooltip.
- **How it scales:** CSS `zoom` on the transcript column, with its max width
  divided by the same factor so the column stays as wide as the composer.
  Theme sizes are `rem`, so a font-size variable on the container would miss
  most text; `zoom` scales text, code, tool rows, cards, icons and spacing
  together and the layout reflows. Rejected: rewriting transcript sizes in
  `em` (large, and every new component would have to remember it); scaling the
  root font size (changes the whole app).
- **Not scaled:** the composer and the controls above it (they are app chrome
  and keep their size so the row lines up), and portaled overlays (hover
  previews, menus, dialogs). On a phone the control is hidden and the thread
  keeps 100%; the phone's browser zoom covers it.
- **Persistence:** one browser-wide value for the coordinator chat and every
  thread in every project, `tingly-project.transcript.fontScale`; it is a
  reading preference of the person at this screen, not of a project. Invalid
  or missing values mean 100%. Open panes and tabs follow a change.
