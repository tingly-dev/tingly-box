# Projects: info rail (coordinator, threads, sessions) and sidebar status

Modelled on the side column of Claude's session page: a fixed column of small
cards, each answering one question, with the numbers shown instead of hidden
behind a popover.

## Thread info rail (`ThreadInfoRail`)

- Sits beside the conversation inside `ThreadPanel` when the panel is at least
  `RAIL_MIN_PANEL` (880px) wide. The header toggles the rail (`thread.rail`,
  per browser). In a narrower desktop panel, Details temporarily replaces
  the conversation. Project threads use the same info circle in both modes;
  it stays a plain icon (no open-state tint), `aria-expanded` carries the state. On phones it opens a dialog instead; working-folder
  sessions still open that dialog from More.
- Cards: Status (state, context fill, turns, last turn, last active; see
  "Status fields"), Environment (folder, base → branch, profile · model,
  permission mode, session id; read-only: the pickers stay at the message box),
  Usage (tokens in/out, cache read/write and hit rate), Changes (commits, files,
  uncommitted, Review; later replaced by the PR cards, see below), Background tasks (folder sessions: running rows with
  elapsed time and a stop button, finished ones behind a count). A card's fold
  state is remembered (`thread.rail.<id>`).
- **Folding and length (one rule for every card, 2026-12-09):**
  - Status, Environment and Usage start folded. Each header says the gist,
    with no hover: Status shows "Working · 43% · 200k" (state · context share ·
    window), Environment shows the branch (else the model, else the folder's
    name), Usage shows the tokens spent. The thread's own header line says
    the same after its state ("Working · 43% · 200k"); both read one helper
    (`contextGlance`), so they cannot drift apart.
  - List cards (Pull requests, Issues, Files, Subagents) start open, show
    their latest 5 rows and then "Show all N" (`useRailList` / `RailShowAll`).
    This keeps a long history from rendering, or for Files fetching
    thumbnails, all at once.
  - Every open card's body has a 360px cap (`RAIL_CARD_MAX`) and scrolls
    inside past it, even after "Show all", so no card pushes the rest of the
    rail away. Subagents used to have a 320px scroll box of their own; it now
    goes by the shared rule.
- On a folder page with a session open (viewport above the `lg` breakpoint), the
  Sessions list is the rail's first card (`railTop`, rail on from 640px wide and
  not hideable) and the separate side pane and its header toggle are gone: one
  right column. Narrow screens keep the drawer. Project thread panes are
  unchanged.
- Data is the `Thread` record (see "Status fields"); the rail makes no request of its own.
- **Pull requests and Issues cards** (`ThreadPrsCard`, `ThreadIssuesCard`, after the host's cards): the PRs and the issues the thread opened or commented on through its tools, from `Thread.links`, one card per kind: `#12 title` as a link to GitHub, under it open / draft / merged / closed, for an open PR its checks and mergeability, and how old the reading is ("could not refresh" when the last refresh failed). Each card is absent when the thread has none of its kind. An open PR's row has a **Files changed** button that opens that PR's own diff (head against base: `projects/.design/github-tools.md`, "A PR's diff"), with **Merge…** for the PR of the thread's own branch. Before the thread has any PR, a branch with commits says so in the Pull requests card ("No PR yet · ahead of main · N commits · M files"), as a fact with no button. The rail's own **Merge…** was removed (2026-12-09): merging belongs on the PR (on GitHub, or the open PR's Files changed dialog) or to the thread itself, and a "Merge" next to PRs that are already merged reads as ambiguous. The row is also gone once the thread has any PR, because after a squash merge the branch still counts its commits as ahead (it showed "71 commits" beside four merged PRs). The Changes card is gone, and so is the Review button in the thread header and on the conversation's thread line; the diff belongs to a PR, so it is reached from the PR. The project's own **Issues & PRs** tab (below) lists every thread's links, each with its thread's title. The records and their refresh rules are in `projects/.design/github-tools.md`.
- **Project overview → Threads**: list and board share a name search, including
  during selection. A trimmed, case-insensitive substring narrows the current
  groups without searching subtitles, issues or PRs. Pins are a separate group.
  Each group checkbox selects or clears its matching non-archived threads only;
  a partial group shows a mixed check. Toolbar All covers all such groups.
  Folding is presentation, not a filter: collapsed groups keep their count and
  checkbox. Filtering a pick out drops it from the count and the batch, even
  after clearing search. The Issues & PRs view uses the original project data.
- **Issues & PRs tab** (`ProjectLinks`, beside Threads and Library in the
  project's overview pane): every link of the project's threads, newest
  first. It is drawn like the Threads tab, not like the rail: the same
  toolbar row (Open · N | Closed · N, the refresh-all button at its end),
  then quiet folding groups (Pull requests, Issues; the fold is remembered
  per project, as the Threads tab's) of `ListRow`s — kind/state icon in
  the mark, `#12 title` (link to GitHub) as the title, the state parts
  (checks, mergeability) then the thread's title (opens the thread) as the
  subtitle, the short reading age as the meta, refresh and details at the
  end. Only the list scrolls, inside the tab; the toolbar stays put. The
  scroll box is a plain block: the rail's cards in a flex column shrank to
  the pane (a clipping flex item has no min-content floor) and cut their own
  rows, so a long list could not be scrolled. Switching Open/Closed starts
  the other list at its top; a refresh or a thread event keeps the place.
- **Issues & PRs strip** (`ComposerStrip`, right above the message box): the
  same links as one line each (kind, `#12 title`, where it stands, Files
  changed / refresh / details), open PRs first, then open issues, then what
  finished. Every link is listed. The title row is a `DisclosureRow` (same chevron
  and header style as the thread-list groups) that folds the whole strip to
  that one row, which then shows the count, the open-PR count and a red dot
  when an open PR has failing checks or conflicts. The fold is remembered
  globally in the browser (`useGroupFolds('composer-strip')`, not per
  thread: it is a "this strip is in my way" preference, and a per-thread
  choice would reset on every thread switch); the default is open. Open, the
  list scrolls inside a cap of 5.5 rows, so many links never push the
  conversation out. The strip is there only when the thread has a link, so
  it is the short list worth seeing while typing. It no longer carries the folder and branch (the Environment card
  has them) nor the "answers itself at …" line (the question card says it).
  **Chips where they fit** (user, 2026-12-17: "宽度够的时候，用 chip 展开 issue pr"):
  the row above the message box already holds the message-detail switch
  with empty space at its left. When every link as a chip (the thread rows'
  `LinkPill`: kind and state in the icon, `#214`, a red dot for failing
  checks or conflicts, the full title and state in its label, opening it on
  GitHub) plus an 8 px gap plus that switch fit the measured width of the
  composer column, the links move into that row as chips and the strip's
  line is gone. A leading list chip (list icon, count, chevron) comes first
  and opens the strip's full list under the row, with each line's Files
  changed, refresh and details; it folds by default (user: "最前面多一个气泡，
  可以展开原来的那种 list"). The rule is the content's measured width (an
  inert copy of all the chips is measured, so the choice never flips on its
  own), not a screen breakpoint; otherwise the full-width strip stays.
- **Issues & PRs under list rows** (`ThreadLinkRows`, in `ThreadsView`'s
  list: a project's Overview and a folder's sessions): the list is where a
  thread's whole picture is read, so its links unfold under the subtitle as
  a vertical trail, one line each, in the strip's order (open PR, open issue,
  then what finished): kind/state icon, `#214 title` as a link to GitHub,
  and where it stands (open or draft, checks, mergeability), behind a thin
  guide line. Past three, and only when that hides two or more, the rest wait
  behind "Show N more", which opens in place. Clicks there never open the
  thread. Data is `Thread.links` of the thread list and its live events: no
  request of its own (refresh stays on the strip, the rail and the Issues &
  PRs tab).
- **Issues & PRs on cards** (`ThreadLinkPills`, `ThreadBadges links`, only on
  `ThreadCard`: the Overview's boards and the band's columns): a card is the
  compact mode, so its links fold into one pill for the first link in the
  same order (kind/state icon in its colour, `#214`, a red dot when an open
  item has failing checks or a conflict; the pill opens it on GitHub), the
  rest behind `+N`. Hovering the pill opens the item's details card, the same
  card every row's hover and details button opens (`LinkDetails`). Hovering
  `+N` shows every item as a `card` row (`LinkCardTip`, see "One link
  component" below). A click on `+N` or inside that card pins it until a
  click outside, so a line's details card and the diff dialog can be used;
  the card sits just under the modal layer so those open above it. The `aria-label` carries `repo#N title · state ·
  checks`; clicks never open the thread. Same data, no request.
- **No commits pill anywhere outside the rail**: list rows, board and band
  cards, the status popovers, the conversation's thread lines and the open
  thread's header show the links, Merged, the running-tasks count and the
  time, not how many commits a branch has: a count of commits says nothing
  about what to do next ([thread-page.md](./thread-page.md) §2.1 for the
  header). Only the rail's Pull requests card keeps "No PR yet · ahead of main · N
  commits · M files". Merged stays everywhere (a merge done from the Merge
  dialog has no PR to say so), except on a card whose leading pill is the
  merged PR of the thread's own branch, which already says it.
- **Auto-answer** (`AutoAnswerSelect`) is a picker in the message box's row
  of pickers, after the permission mode: both say how far the thread goes
  without the user, and that row is where the thread's behaviour is changed
  (the rail only reads it). Its label reads on its own ("Auto-answer in
  5 min"); the menu explains each choice. It sits outside the "applies next
  turn" hint of the model pickers: a waiting question is re-timed at once.
  Hidden once the thread is resolved. The setting itself:
  `projects/.design/projects.md` ("自动回答问题").
- With the rail on, the header's "N running" chip and the menu's Background
  tasks entry drop out so nothing is shown twice.
- Clicking a task row scrolls the conversation to the call that started it.
  Output and subagent detail still live in `BackgroundTasksPanel`.

## One link component (`LinkItem`, `LINK_SURFACES`)

Every surface that shows one of a thread's issues or PRs draws the same
component, `LinkItem` in `components/project/links/LinkItem.tsx`, with the
surface's entry from `LINK_SURFACES`. The user asked for one source of truth
instead of a fix per surface (2026-12-17), after the PR pill's hover card
turned out to be missing the strip's buttons. Adding an action or a surface
means changing one entry; a surface that differs says how in its
configuration and does not fork the row.

The shared parts are the icon (kind and state), `#n title` as a link to GitHub, the
status words, and the actions. Files changed opens the PR's diff (an open PR
with head and base, and the thread known). Refresh goes through the thread
that recorded the item. Details is a hover preview, or a popover when
pressed. When GitHub supplies a PR head, the card shows its full branch name
(wrapping as needed) with Copy branch name beside it, separate from Copy link.
**The details card offers the row's actions too**: Files changed
(where the row has it), Resolve conflicts, refresh, Open on GitHub, Copy
link. They sit on one line whichever of them show: Files changed and
Resolve conflicts as labelled buttons on the left, refresh, Open on GitHub
and Copy link as the rows' quiet icon buttons with tooltips on the right
(they drop to their own line, still on the right, where the card is too
narrow). Resolve conflicts is a shortcut to the thread card's Conflicts mark
(`useResolveConflicts`, shared). It shows for the PRs that mark shows for
(the thread's own open PR that GitHub says conflicts, of a thread that is not
resolved, and only where the thread is known). It opens the same
confirmation, and Resolve there asks the thread; nothing is merged or pushed
from the card. Every hover (a
row, a pill) ends on this card, so the user can open the diff in Tingly Box
from it, not only on GitHub (user, 2026-12-17). Files changed is always visible. Refresh and details appear when the
row is hovered or focused (`reveal: hover`); they stay in the tab order and are
always visible where there is no hover.

| Surface (`surface`) | Where | Layout | Kind column | Status words | Reading age | Actions |
|---|---|---|---|---|---|---|
| `strip` | The list the composer strip (and its list chip) opens | `line`, details open upward | yes | `key` (no plain "Open") | none | files, refresh, details |
| `card` | The `+N` pill's hover card | `line` | yes | `key` | none | files, refresh, details |
| `rail` | The rail's Pull requests and Issues cards | `stacked` (title over status line) | no | `all` | inline, or "could not refresh" | files, refresh, details |
| `projectList` | The Issues & PRs list (Threads tab) | `list` (`ListRow`, its threads as `trail`) | no | `row` (problems last, no "Open") | short, at the end | files, refresh, details |
| `threadList` | Under a thread's row in the thread list | `sub` (indented line) | no | `all` | none | none |

The pills themselves (`LinkPill`: icon, `#n`, red dot; a click opens GitHub,
hover opens the details card) and the `+N` card (`LinkCardTip`) live in the
same module. Where pills
appear: thread cards (the first item, then `+N`) and the composer chips.

The transcript's "PR #12" reference card (`useProjectReferences`) is still
text-only: it shows in a non-interactive tooltip that the whole transcript
shares, so buttons there are a separate change.

## Coordinator status (the Overview's Status tab)

The project conversation had no status at all: only the Overview pane (threads,
library) sat beside it, and nothing told the user whether the coordinator was
working, how full its context was or what it had spent. The coordinator is a
Claude Code session like a thread or a folder session, so it gets the same
cards, not a column of its own.

- **Where:** a third tab, "Status", in the Overview next to Threads | Library
  (`OverviewPane`, `status` prop; no prop, no tab). The Overview already lives in
  the side pane, in a floating window, or as a band, and the tab comes with it:
  side pane and window show all three tabs; with the band, a "Status" button
  next to "Library" opens a floating window on that tab (`bandWindow`). There is
  no header toggle, no popover and no column beside the conversation. An earlier
  version had a rail beside the conversation; it was dropped because it took
  room from the conversation and duplicated the pane's place.
- **Cards:** the thread rail's Status and Usage cards (`StatusCard`,
  `UsageCard` in `infoRail.tsx`: one implementation for coordinator, project
  threads and folder sessions, including their fold state), plus Threads
  (working, waiting on you incl. failed, ready for review, resolved) and Model
  (configured, last reported, effort, session id), which only the coordinator
  has. The coordinator's queued-input count is an extra row of its Status card.
- **One data path:** `GET /projects/{id}` returns the main thread as
  `coordinator`, with the status of a thread. The row does not track it; the
  handler (`coordinatorView`) gives it `working` while the coordinator's queue
  runs a turn, `waiting` (with a reason) while an interrupted input needs a
  recovery decision, otherwise `idle`. The page therefore reads state, tokens and
  context from a `Thread` exactly as it does for any thread, with no
  coordinator-only rendering. `coordinator_queued` (inputs in state `pending`)
  is the one coordinator-only number. The page already re-reads the detail
  whenever the coordinator stops being busy, so the numbers refresh each turn.
- **Usage on the row:** like every thread, the coordinator's usage lives on its
  main `Thread` row (`Thread.AddUsage`), through the same `turnTally` the worker
  threads use; no new table.

## Status fields

One set of fields for the coordinator, project threads and folder sessions;
all live on `db.Thread`, set by `Thread.AddUsage` when a turn ends.

| Field | Meaning | Source |
| --- | --- | --- |
| `status` / `queued` | idle, working, waiting, ready, failed, resolved; waiting for a slot | thread store (threads, sessions); coordinator: derived from its queue and recovery state by the project detail handler |
| `turns` | completed turns | existing |
| `input_tokens`, `output_tokens` | summed over the turn's API calls; input includes cache reads and writes | `engine.TurnUsage` ("usage" entry), from the stream's `result.usage` (per turn, final) |
| `cache_read_tokens`, `cache_write_tokens` | how much of the input the cache served / stored; hit rate = read / input | same |
| `context_tokens` | prompt size of the turn's last main-thread call (latest turn, not summed) | `TurnUsage.ContextTokens`, from the last main-thread `assistant` event's usage (input + cache read + cache write; those fields are final at message start) |
| `context_window` | the model's window, 0 when Claude did not report it (then the meter shows tokens without a percentage) | `TurnUsage.ContextWindow` (from `modelUsage`) |
| `last_turn_ms`, `last_turn_at` | duration and end of the last turn | `TurnUsage.DurationMS`, turn end time |
| `reported_model`, `model` | model that answered / configured launch model | existing |
| `session_id` | Claude Code session (first 8 chars; full id in the tooltip) | existing |
| `permission_mode`, effort | read-only facts | existing |

- Counting rules: a failed or stopped coordinator turn still adds its tokens
  (they were spent); subagent calls count toward tokens but not toward the
  context fill. A turn that never reached the model leaves the context
  figures as they were.
- Context fill colours: primary below 70%, warning from 70%, error from 90%.
- Not available: cost. Claude Code prices every call at Anthropic list prices,
  which is wrong for routed profiles, so `engine.TurnUsage` leaves it out; a
  cost line needs the gateway's own pricing. Also not shown: running background
  tasks for the coordinator (it has none; its tools are Projects MCP only).
- Folder sessions in Tingly Box still have the host's status line under the
  message box (`sessionUsage`, read from "usage" events); the rail now carries
  the same numbers from the thread row, so they also work for project threads,
  whose "usage" events are not stored.
- Source of the numbers, and a trap: the usage entry is built from the stream's
  `result` line, but the agentboot pumps (`persistent_session.go`,
  `runner_execute.go`) used to treat it only as the turn boundary and never
  hand it on, so in real use no turn recorded usage while every test passed
  (`enginetest` sends a typed result straight to the sink). Both pumps now
  pass it on; `engine/usage_live_test.go` replays a real Claude Code 2.1.259
  capture through a fake resident process to keep that wired.
- What the converter relies on in a real stream: `assistant` usage is the
  `message_start` snapshot (output not final), `result.usage` is the turn's
  total, `result.modelUsage` / `total_cost_usd` are process-lifetime totals
  (only `contextWindow` and the model name are taken from them), and the
  per-call tally resets at each result so a resident process counts turns
  from zero.
- A failed result is always one transcript error entry (the converter's); a
  turn Claude starts by itself adds its own line only when it ended without a
  result (the process died).
- Existing rows: the new columns default to 0 (migration is additive), so a
  thread shows context and cache only from its next turn on; its token totals
  are unchanged.

## Quota card: a Tingly Box extension

What Claude Code's status line shows beside the model: how much quota is left.
Quota is a Tingly Box concept (`ai/quota`), so Projects stays out of it and
only offers a place for a host's own cards.

- **Extension point:** `SessionSlots.railCards({ thread, launch })` returns
  extra cards for a thread's rail and the coordinator's Status tab, after
  Usage. The pages call it and pass the result down as `railExtra` / `extra`;
  `launch` is `{ profile, model }`, how the thread's next turn launches (a
  session's own, a project thread's override or default, the coordinator's).
  `RailCard` and `Fact` are exported so the card folds and looks like the rest.
  The slot runs during render: return an element, keep requests inside it.
- **The card** is `frontend/src/features/projects/session/QuotaCard.tsx`
  (strings: `claudeSession.quota*`). It reads the route a folder session's
  status line already reads (`GET /projects/profiles/route`, Projects' profile API,
  which Tingly Box answers from `/scenario/claude_code/route`'s service,
  remote-hosts.md D15; concurrent
  identical requests share one fetch): the routed provider and its windows
  ("60% left", a bar that shrinks as it is spent, reset time in the tooltip,
  `$12.40` for a balance), reusing the status line's colour and reset helpers.
  Refetched after each turn, kept with the thread it was asked for, and absent
  when there is no route or no quota. A folder session's own status line is
  unchanged; the card adds the same quota to project threads and the
  coordinator.
- **Left out on purpose:** Claude Code's `rate_limit_event` (5h / weekly on a
  Claude.ai login). Threads run through the gateway and nothing relays those
  headers, an OAuth provider's 5h / 7d already arrive through the route (they
  would show twice), and the event was never seen from a real subscription.
  Revisit for a standalone Projects on a direct login
  (`rate_limit_info.unifiedWindows.{five_hour,seven_day}`: `utilization` 0-1,
  `resetsAt` epoch seconds).
- **Not imported:** `ai/quota` would pull the whole `ai` module (openai-go,
  x/net, jwt) into the standalone `tingly-project` binary.

## Sidebar status (`ProjectsSidebar`)

- Project and folder rows say what runs and what waits ("2 running · 1 waiting")
  and carry a dot: amber when something waits, blue when work only runs.
- The open folder lists its latest live sessions under it (waiting, running,
  then recent; archived hidden; at most 3). One request, for the open folder
  only, read again when its thread counts change, so the sidebar adds no
  per-folder polling.
- Not done: a failed state. The list's `ThreadCounts` has none; a failed turn
  surfaces as `waiting` with a reason.

## Thread numbers

A thread is mentioned by its number in the project, `Thread.seq` (from 1,
stored, never reused; 0 for the coordinator, which shows none). IM already
used it (`[#3 Title]` tags, `@3 text`, `/session 3`); now the web and the
coordinator do too. Chosen over the 8-character id prefix: short, the same
name in every channel, and no new stored field.

- **Shown** as a muted `#3` before the title (`NumberedTitle`): list rows
  (project threads and folder sessions), board and band cards, the status
  popovers, the conversation's thread lines, the open thread's header.
- **Copied**: in the header the number is a button, and the thread menu has
  "Copy reference"; both copy `#3 Title` (`threadRef`, the IM tag) and say so.
- **Understood by the coordinator**: its thread table, `list_threads`,
  `get_thread` and `start_thread` results name a thread `#3 a1b2c3d4`; the
  thread tools take `#3` (also `#3 a1b2c3d4` or `#3 Title`, as copied) beside
  the id prefix (`findThread`: ids never start with `#`). The prompt tells it
  the user may name threads that way.
- A PR's `#214` and a thread's `#3` do not meet on screen: a PR number always
  sits behind its kind/state icon.
