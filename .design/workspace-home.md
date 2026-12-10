# Workspace home

> Status: implemented. Frontend only (`frontend/packages/projects` + Tingly Box routing); no backend or API change.
> Context: [projects.md](./projects.md), [projects-placement.md](./projects-placement.md).

## What

Entering Workspace (the rail item, the Power-ups menu) opens `/workspace`, a page titled **Workspace**, instead of the
Projects list. Top to bottom it is: the **notifications control** (in the page header), **Needs you** (what waits on the
user, across everything), then Projects, Workdirs and one line of IM bindings. Projects and Workdirs split the entry in
two and teach each side:

- **Projects**: one line on what it is for, the primary action (New project), and either
  - a three-step guide when the user has no projects, or
  - their three most recently active project cards (the same `ProjectCard` as the list) and an "All" button (outlined, neutral: it goes somewhere, it does not create; the section says all of what, its aria-label says it too).
- **Workdirs**: the same shape: one line, "New Workdir", then a three-step guide when there are no working
  folders, or the three most recently active folders (`WorkdirCard`) and "All".
- **IM binding** (host with IM, TEP #2143): a third part. Until the first binding exists it is a section of the same
  shape — one line, "Bind a chat" (opens the IM settings view) and the three-step guide (connect → message & grant
  access → bind). Once there are bindings it collapses to **one line** (a bordered row, like the other cards): the count
  and the newest chats with where each is bound ("Alice (ops) → Payments API latency · …"), and a "Manage ›" that opens
  the IM settings view. The per-chat cards are gone from the home (the IM page has them); the full list was the part
  that repeated another page. Without a host IM capability the part is absent, like the sidebar's IM row.
- **Needs you** (`components/workspace/NeedsYou.tsx`, `hooks/useNeedsYou.ts`). The first block under the header, shown
  only while something waits: threads whose status is `waiting` or `failed` in any project or folder (the same set
  the sidebar's waiting signal counts), waiting first, then most recently updated. Each thread is a nested card: a
  header row (state mark, title, "· project", the line that says what is asked, **Open ›**) that folds open into the
  thread's own approval or question card (`RequestCards`, the same `PendingRequestCard` a thread's card opens in a
  popover, #2544) answered in place — allow, deny, pick an answer. Folding is the shared `DisclosureRow`; until the user
  touches a row the first one that has something to answer is open and the rest are one line each. Threads that need
  the user but have no answerable request (a failed turn, a report that wants a reply) are a plain row; Open takes the
  user to the thread, to the same place a notification would (`threadLocation`, shared with the notification engine).
  Three rows show; "Show N more" reveals the rest.
- **First-visit hint.** The hint is tied to the enablement of the Workspace power-up, not to page visits: enabling it
  (the gate's "Enable Workspace" dialog, or the Projects toggle in the experimental settings) calls
  `armWorkspaceImHint()` (`@tingly/projects/workspace-im-hint`), and the first render of the Workspace home after that
  shows the shared `CoachMark` (`@tingly/ui`, the rail's own tip style) beside the layout's IM entry — the IM
  block at the top of the sidebar (`IM_SIDEBAR_ANCHOR_ID` in `ProjectsSidebar`; the sidebar mounts lazily, so the page
  waits briefly for it). A layout without that entry falls back to the page's own IM section, scrolled into view.
  Showing it spends the arm, so it pops once per enablement. Any close of its "Got it" button is kept in localStorage
  (`workspace.imHintDone`): never again, not even when the feature is enabled again — enforced both when arming and on
  the page. While a hint is up but not dismissed, the rest of the browser visit stays quiet (`sessionStorage` flag),
  so a refresh does not nag. Only shown when the host has IM.

The two sections are independent: a user with projects but no folders sees cards on one side and the guide on the other.

## Decisions

- **Always lands here.** No "remember last used" and no setting (ux-principles: smart defaults over toggles). The rail's
  `defaultPath` is `/workspace`; so is the Power-ups entry.
- **Existing pages unchanged.** `/projects`, `/projects/folder`, `/projects/:id`, `/projects/im` and the sidebar are as
  before. The home links to them: New project is `/projects?new=1`, New Workdir is `/projects/folder?add=1`,
  "All" is the list / Workdir page. The rail stays lit on the home and on every page under Workspace.
- **Guide open while empty, one click after.** Education sits where the user would act (ux-principles #8). While a
  side is empty its guide stands in for the cards; once it has items the guide folds away behind a quiet **How it
  works** button in the section header (on the IM line, next to Manage) that unfolds it in place above the cards
  (#10: done is not locked). It is not a tour or a dismissable banner. Empty is judged per side from the shared project
  list (`useProjectList`), the one the sidebar already reads, so the page adds no request or stream of its own. The
  same guide covers the other Workspace pages; see [Guides](#guides).
- **Recent = last activity.** Sorted by `updated_at`, newest first, three of each (`RECENT`). Not starred-first like
  the sidebar: the home answers "where was I", the list answers "what do I have".
- **No new route in the standalone Projects app.** `WorkspaceHomePage` is exported for hosts (`embed.ts`); only Tingly Box
  routes it (`/workspace`, behind the same Workspace power-up gate as the other Workspace routes).
- **Reuse.** `ProjectCard` moved out of `ProjectsPage` into `components/project/` so both pages share it. Strings are in
  the `projects` namespace (`workspace.*`, en, zh and ru; other languages fall back to English).

### Guides

Every Workspace page carries its own "how it works" in three steps, with one shared shape (`StepGuide`,
`GuideButton`, `useStepGuide` in `@tingly/ui`):

| page | open for a newcomer when | steps | ticked off |
|---|---|---|---|
| Workspace home | per section: no project / no folder / no bound chat | `workspace.{projects,workdir,im}Step1-3` | past empty: step 1 (IM line: all) |
| Projects (`/projects`) | no active project | `workspace.projectsStep1-3`, above the list | step 1 once there is a project |
| Workdirs (`/projects/folder`) | no working folder | `workspace.workdirStep1-3`, above the new-session prompt | step 1 once there is a folder |
| Bind (`/projects/im`, standalone Projects; Tingly Box shows chats on the bot page) | no chat bound | `workspace.imStep1-3`; step 1 carries the host's "Connect or manage bots" link | bot connected · a chat let in · a chat bound |
| IM Bots (`/bots`, Tingly Box) | no bot (the "All" tab; a platform tab keeps its own setup guide) | `bots.overview.guide.step1-3` | step 1 once there is a bot |

- **Newcomer = nothing there yet**, not "first visit": the data says it, so a reinstall or a second browser behaves
  the same and nothing is stored. Unknown (loading) shows neither guide nor button.
- **Everyone else**: a **How it works** button (help icon, text, quiet) next to the page's primary action toggles the
  same guide in place; **Hide guide** folds it. Not remembered: the page opens folded.
- **Progress, not just prose.** A step that the data shows is done turns its number into a green check and fades its
  text; its action stays (the user may come back to it). This matters most for IM, a three-stage setup where the page
  is no longer empty after step 1. The Bind page's old "Get started with IM" card (always shown) is this guide now.

### Where the data comes from

No new API. The shared project list (`useProjectList`, one all-projects stream) says which projects have threads waiting
or failed (its counts); only those projects' threads are read (`GET /projects/{id}/threads`) and then follow the stream's
`thread` frames (a frame upserts or removes the row). The all-projects stream does not carry transcript entries, so a
waiting thread's requests are read (`GET /threads/{id}/requests`) when it starts waiting and again on each of its
frames, and everything is re-read when the stream reconnects. `useThreadRequestsStore` (the store the project page
uses) holds them; it gained `reread(threadId)` for this.

## Notifications control

The browser-notification switch used to be a settings card at the bottom of the home page. It is now one quiet control
in the page header's actions (`notifications/NotificationControl.tsx`), the first thing on the page; the standalone
app keeps its Settings card (`NotificationSettingsCard`) on the same state (`notifications/useNotifications.ts`).

**On by default.** The app-level preference is on unless the user turned it off (`notificationsPreferred()`: stored
value is not `'0'`). The browser's permission is separate and cannot be granted without a click, so the control offers
it; nothing calls `requestPermission` on load. The engine runs when preference and permission are both there
(`notificationsEnabled()`); `syncNotifications()` starts or stops it, and the control follows the browser's own
permission change (`navigator.permissions` `change`), so allowing the site in the browser's settings turns it on without
a reload.

The control is "Notifications" plus the one next step, by status:

| status | when | shows |
|---|---|---|
| `on` | preferred and granted | bell, switch on; the tooltip on the label says what pings and when (hidden tab only) |
| `off` | the user turned it off | muted bell, switch off (turning it on asks the browser first if needed) |
| `ask` | preferred, permission not asked yet | **Enable** — the click opens the browser's dialog; if it is dismissed the control stays here |
| `blocked` | the browser refuses | "Blocked by browser" and **How to fix**, a popover saying to allow Notifications in the site settings |
| `insecure` | the page is not a secure context (plain http on a LAN address) | "Needs HTTPS" and **How to fix**: browsers only allow notifications on https and localhost |
| `unsupported` | no Notification API | the word "Not supported here", no action |

**Send test** sits next to the switch in `on` / `off` / `ask` (and on the Settings card). It runs inside the click:
asks the browser first when it never was, shows one notification at once (tag `tb-test`, whatever the tab is doing),
and a toast says how it went — sent (with a nudge to check the OS's Do Not Disturb / Focus mode when nothing showed),
denied, dismissed, refused by the browser. A grant that arrives through the test also starts the engine
(`syncNotifications()`). Check order of the status: `insecure` before `unsupported`, because Firefox drops the API
altogether on an insecure origin.

**The engine only speaks when the user is not looking** (`pageIsWatched()`): the tab is hidden *or its window has lost
focus* (a visible tab behind another app is not being watched). One ping per thread or card (a newer replaces an
older by tag), and the click deep link (`?review=`) are unchanged. The gate stays page-wide rather than per thread:
while the user is in the tab, the page (Needs you, the rail) is the notification, and an OS ping on top was noise.

**Meaningful or silent** (`notifications/engine.ts`). A bare "Turn finished" told the user nothing and was the most
frequent ping, so it is gone. What notifies, and what it says:

| Trigger | Title | Body |
|---|---|---|
| thread → `waiting` (question, approval, `NEEDS_INPUT`) | project · `#N title` | its `wait_reason`; "Waits on your input" only without one |
| thread → `failed` | project · `#N title` | its `wait_reason` ("Failed: …") |
| worker or session turn ends with a **new** `last_report` | project · `#N title` | the report's first three lines as plain text |
| coordinator turn ends with a reply | project | the reply's first lines (one read of the conversation, only when a ping would show) |
| a pending decision card | project · `#N title` of the thread it is about | its question |

A turn that ends with the same report as before (or none), and a coordinator turn whose last conversational entry is
an input rather than its own reply, are silent. A coordinator reply is told once (by event id). A decision answered
in the user's own words (`custom`) or closed counts as answered, like a picked one. Bodies are clipped with an ellipsis.

**Armed at import.** `engine.stop` is `null` while not watching; it once held a placeholder function that the guard
in `startEngine()` never recognised, so the import-time arming silently did nothing and a reloaded page with the
permission granted stayed mute until the switch was toggled (`engine.boot.test.ts` loads a fresh module to pin it).

## Mock mode

The mock's **New user** profile (`?mockData=newcomer`, or the dev switch under Quota) has no project, folder, binding or bot, so every guide is open; **General user** shows them folded behind How it works.

## Tests

`WorkspaceHomePage.test.tsx` (empty / populated / mixed / loading, recent cap, navigation targets, the one-line IM
summary, the notifications control above every section), `NeedsYou.test.tsx` (which threads, read only for projects with
something waiting, answering in place, open/fold, navigation, the cap), `NotificationControl.test.tsx` (each status, the
click-only permission request, the test notification), `notifications/engine.test.ts` (default on, permission arriving later, focus gate, `threadLocation`, what notifies and its text), `notifications/engine.boot.test.ts` (armed at page load),
`useActivityItems.workspace.test.tsx` (the rail opens `/workspace` and stays lit on every Workspace path),
`routes.contract.test.tsx` (`/workspace` resolves to its own page).
