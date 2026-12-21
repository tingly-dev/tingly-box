# Workspace home

> Status: implemented. Frontend only (`frontend/packages/projects` + Tingly Box routing); no backend or API change.
> Naming: the UI now calls this the **Projects home**; "Workspace" below is the pre-2026-12-17 name ([projects.md §4.1](./projects.md)). Route and identifiers keep `workspace`.
> Context: [projects.md](./projects.md), [projects-placement.md](./projects-placement.md).
> Why it looks like this (audit, principles, the options the user chose between): [workspace-onboarding.md](./workspace-onboarding.md).

## What

Entering Workspace (the rail item, the Power-ups menu) opens `/workspace`. From top to bottom
(why: [workspace-onboarding.md](./workspace-onboarding.md)):

- **The start box** (`NewSessionView`, the same prompt as the Workdirs page; spec:
  [workspace-home-target.md](./workspace-home-target.md)): a **Project | Workdir** switch under the heading names the
  mode, with a one-line hint; the target picker below it (`FolderPicker`, opening downward, `kind` set) lists that kind
  only — active projects, or workdirs plus **New Workdir** (the same dialog as the sidebar and the Workdirs page; the
  folder it adds becomes the target). The text is focused on open. **Workdir** (heading "What should Claude work on?"):
  Enter starts a session in the folder and opens it. **Project** (heading "What is the goal?"): the placeholder names
  its coordinator, the model / effort / permission pickers go (the coordinator runs on the project's own settings),
  files are not taken (the composer's `+` is disabled and its tooltip says so), and Enter sends the text to the
  project's main thread (`POST /threads/{main}/messages`) and opens the project. The mode follows the target; switching
  goes to that side's last target, else its default. Default target: the one used last (`workspace.lastTarget`) while
  it still exists, else a project (first starred, else the one with the newest open thread, else the list's first),
  else the first workdir. With no active project the Project side opens the New project dialog (`/projects?new=1`).
- **Starred projects** between the start box and tabs, only when present. Filter the sidebar's `useProjectList`
  projects by `starred`, preserving its order (including paused stars last). Render one `ProjectCard` per project,
  in a single horizontally scrolling row on desktop and phones, so more stars never push Recent further down.
  The card opens the same project and toggles the same shared star
  as in Projects. Recent still lists individual threads and pending decisions, not another set of project cards.
- **Two tabs**, **Recent** and **Learn**:
  - **Recent** (`components/workspace/RecentThreads.tsx`, `hooks/useRecentThreads.ts`): every open thread across every
    project and folder (statuses `waiting`, `failed`, `working`, `ready`; main threads, archived, resolved and idle
    left out), one line each — state mark, title, a badge naming its project or folder (icon by kind), for a thread
    that waits the line it asks, and when it last moved. A project whose coordinator has decision cards waiting is one
    line of its own: "Coordinator · [project] · N decisions wait on you — the newest question", opening the project.
    Waiting (threads, failed turns, coordinators) first, then newest. Six rows, "Show N more" for the rest. A row opens the
    thread where a notification would (`threadLocation`). The sidebar stops at projects and folders, so this is the one
    place that lists threads across them.
  - **"N waiting on you"**: a small toggle at the right of the tab row, only on Recent and only while something waits
    (a waiting coordinator counts once);
    it filters the list to those threads. This replaces the old **Needs you** block (approvals answered in place on
    the home): the user had hardly used it, and it filled the first screen.
  - **Learn** (`components/workspace/LearnPanel.tsx`): **Get started**, four steps ticked off by the data — open a
    folder and give Claude a first task (done once a folder has a thread) · come back for the result (a thread ready or
    resolved) · make a project (one exists) · bind a chat (host with IM; a binding exists). The first open step is
    expanded with one line on why and the one solid button; the others are a title and a quiet text button (done is
    not locked). Step 1's button is "Add a folder" (the add dialog) while there is no folder, then "Write a task"
    (focuses the start box). Under the steps, three **suggestions** ("Explain how this repository is laid out", …) that
    fill the start box and focus it, never send.
  - **The notifications bell** ends the tab row, on both tabs (below).
- **Which tab.** Recent, unless the user last picked Learn (`workspace.homeTab` in localStorage) or there is nothing
  recent, in which case Learn — so a new user lands on Learn with no mode of its own. A tab clicked during the visit
  stays, Recent included while empty ("No open threads. Start one above and it shows up here.").
- **First-visit hint.** The hint is tied to the enablement of the Workspace power-up, not to page visits: enabling it
  (the gate's "Enable Workspace" dialog, or the Projects toggle in the experimental settings) calls
  `armWorkspaceImHint()` (`@tingly/projects/workspace-im-hint`), and the first render of the Workspace home after that
  shows the shared `CoachMark` (`@tingly/ui`, the rail's own tip style) beside the layout's IM entry — the IM
  block at the top of the sidebar (`IM_SIDEBAR_ANCHOR_ID` in `ProjectsSidebar`; the sidebar mounts lazily, so the page
  waits briefly for it). A layout without that entry falls back to the Learn tab.
  Showing it spends the arm, so it pops once per enablement. Any close of its "Got it" button is kept in localStorage
  (`workspace.imHintDone`): never again, not even when the feature is enabled again — enforced both when arming and on
  the page. While a hint is up but not dismissed, the rest of the browser visit stays quiet (`sessionStorage` flag),
  so a refresh does not nag. Only shown when the host has IM.

The home sits on the paper surface (`background.paper`), like the conversation pages ([conversation-surface.md](./conversation-surface.md)), not the grey page background. Cards keep their `divider` border; neutral fills (`action.hover`) are for chips and the picker strip inside it.

The home has no page header, card sections, IM line or per-section guides: the sidebar, the IM Bots page and Learn cover them.

## Decisions

- **Always lands here.** No "remember last used" page and no setting (ux-principles: smart defaults over toggles). The
  rail's `defaultPath` is `/workspace`; so is the Power-ups entry. Only the tab is remembered.
- **Start first, recent under it** (not the other way round): the home is where a new task starts, most "getting back"
  goes through notifications and the sidebar, the focused box and the eye land in the same place, and a growing list
  never moves the box. The reasoning is in [workspace-onboarding.md](./workspace-onboarding.md) §5.
- **Existing pages unchanged.** `/projects`, `/projects/folder`, `/projects/:id`, `/projects/im` and the sidebar are as
  before. The rail stays lit on the home and on every page under Workspace.
- **No new route in the standalone Projects app.** `WorkspaceHomePage` is exported for hosts (`embed.ts`); only Tingly Box
  routes it (`/workspace`, behind the same Workspace power-up gate as the other Workspace routes).
- Strings are in the `projects` namespace (`workspaceHome.*`, en, zh and ru; other languages fall back to English).

### Guides

The other Workspace pages each carry their own "how it works" in three steps, with one shared shape (`StepGuide`,
`GuideButton`, `useStepGuide` in `@tingly/ui`); the home's is the Learn tab above.

| page | open for a newcomer when | steps | ticked off |
|---|---|---|---|
| Projects (`/projects`) | no active project | `workspace.projectsStep1-3`, above the list | step 1 once there is a project |
| Workdirs (`/projects/folder`) | no working folder | `workspace.workdirStep1-3`, above the new-session prompt | step 1 once there is a folder |
| Bind (`/projects/im`, standalone Projects; Tingly Box shows chats on the bot page) | no chat bound | `workspace.imStep1-3`; step 1 carries the host's "Connect or manage bots" link | bot connected · a chat let in · a chat bound |
| IM Bots (`/bots`, Tingly Box) | no bot (the "All" tab; a platform tab keeps its own setup guide) | `bots.overview.guide.step1-3` | step 1 once there is a bot |

- **Newcomer = nothing there yet**, not "first visit": the data says it, so a reinstall or a second browser behaves
  the same and nothing is stored. Unknown (loading) shows neither guide nor button.
- **Everyone else**: a **How it works** button (help icon, text, quiet) next to the page's primary action toggles the
  same guide in place; **Hide guide** folds it. Not remembered: the page opens folded.
- **Progress, not just prose.** A step that the data shows is done turns its number into a green check and fades its
  text; its action stays (the user may come back to it).

### Where the data comes from

No new API. Recent is one read of `GET /api/v1/threads?status=waiting,failed,working,ready` (every project and folder,
most recently updated first), then the shared all-projects stream's `thread` frames (`useProjectList`'s `onEvent`)
upsert a row or drop it once it leaves those statuses; a reconnect reads again. Resolved threads are left out on
purpose: they are history, and there can be many. A coordinator's waiting cards come with the project list: each
`ProjectSummary` carries `decisions` (`open`, the newest `question` and `at`; `db.Store.OpenDecisions`, one query over
the main threads' decision rows that are neither answered nor closed). The list reads itself again when the stream
reports a decision card (a `thread_event` of kind `decision`: asked, answered or closed). Learn reads only what the page
already has (the shared project list's counts, the bindings list).

## Notifications control

The browser-notification switch is **one bell** at the far right of the home's tab row, after the waiting filter, on
both tabs (`notifications/NotificationControl.tsx`).
The standalone app keeps its Settings card (`NotificationSettingsCard`) on the same state (`notifications/useNotifications.ts`).

- **The bell says the state**: on — a bell in the primary colour; off — a muted bell-off; not asked yet — a muted bell;
  blocked by the browser or not a secure context — a bell-off with a warning dot; unsupported — a muted bell-off. Its
  tooltip and accessible name say the same in words ("Notifications on", "Notifications blocked by the browser", …).
- **A click opens a small popover** (Esc closes it and focus returns to the bell): the purpose in one line ("Get told
  when a thread needs you") with the switch beside it, then the one next step by status (table below) — Enable, or the
  blocked/insecure explanation and how to fix it, or "Not supported here" — and, wherever it can work, the longer scope
  line and **Send test**.

**On by default, asked on entry.** The app-level preference is on unless the user turned it off (`notificationsPreferred()`: stored
value is not `'0'`). The browser's permission is separate: the bell asks the browser the first time it is shown in a visit, while the preference is on and the browser has not
answered (`ask`); once per visit (`sessionStorage` `notifications.askedOnEntry`), so a dismissal is not repeated on every
page. Browsers that only show the dialog from a user gesture (Firefox, Safari) leave the first ask unanswered; then the
first click anywhere on the page asks once more. Denied or turned off: no ask. The engine runs when preference and permission are both there
(`notificationsEnabled()`); `syncNotifications()` starts or stops it, and the control follows the browser's own
permission change (`navigator.permissions` `change`), so allowing the site in the browser's settings turns it on without
a reload.

The popover's next step, by status:

| status | when | shows |
|---|---|---|
| `on` | preferred and granted | switch on; the scope line says what pings and when (hidden tab only) |
| `off` | the user turned it off | switch off (turning it on asks the browser first if needed) |
| `ask` | preferred, permission not asked yet | **Enable** — the click opens the browser's dialog; if it is dismissed the control stays here |
| `blocked` | the browser refuses | "Blocked by browser" and **How to fix**: allow Notifications in the site settings |
| `insecure` | the page is not a secure context (plain http on a LAN address) | "Needs HTTPS" and **How to fix**: browsers only allow notifications on https and localhost |
| `unsupported` | no Notification API | the word "Not supported here", no action |

**Send test** sits at the bottom of the popover in `on` / `off` / `ask` (and on the Settings card). It runs inside the click:
asks the browser first when it never was, shows one notification at once (tag `tb-test`, whatever the tab is doing),
and a toast says how it went — sent (with a nudge to check the OS's Do Not Disturb / Focus mode when nothing showed),
denied, dismissed, refused by the browser. A grant that arrives through the test also starts the engine
(`syncNotifications()`). Check order of the status: `insecure` before `unsupported`, because Firefox drops the API
altogether on an insecure origin.

**The engine only speaks when the user is not looking** (`pageIsWatched()`): the tab is hidden *or its window has lost
focus* (a visible tab behind another app is not being watched). One ping per thread or card (a newer replaces an
older by tag), and the click deep link (`?review=`) are unchanged. The gate stays page-wide rather than per thread:
while the user is in the tab, the page (Recent, the rail) is the notification, and an OS ping on top was noise.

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

The mock's **New user** profile (`?mockData=newcomer`, or the dev switch under Quota) has no project, folder, binding, bot or thread, so the home opens on Learn and every page guide is open; **General user** opens on Recent (the mock serves `GET /api/v1/threads?status=…`) and shows the page guides folded behind How it works.

## Tests

`WorkspaceHomePage.test.tsx` (the focused start box above the tabs, which statuses are read, Learn for a user with
nothing recent and Recent otherwise, waiting first, the waiting filter, the cap, following the stream and leaving main
threads out, the remembered tab and its fallback, the Learn steps ticked by data and their actions, suggestions that
fill without sending, the notifications control on Learn, the IM hint), `NotificationControl.test.tsx` (each status, the
click-only permission request, the test notification), `notifications/engine.test.ts` (default on, permission arriving later, focus gate, `threadLocation`, what notifies and its text), `notifications/engine.boot.test.ts` (armed at page load),
`useActivityItems.workspace.test.tsx` (the rail opens `/workspace` and stays lit on every Workspace path),
`routes.contract.test.tsx` (`/workspace` resolves to its own page).
