# Projects: several projects at once (split view)

> Status: implemented for the project page (`ProjectPage` → `SplitWorkspace`).
> Code: `components/panes/SplitWorkspace.tsx`, `components/panes/paneScope.ts`, `components/project/projectDrag.ts`, `utils/splitView.ts`.

## The problem

The project page shows one project. Watching others (their coordinators, a thread
they run) meant switching back and forth, losing each one's place every time.

## Decision

Drag a project from the sidebar onto the project page. The page dims and the pane under
the pointer shows where the project would land, with a label saying so:

| Pointer | Lands | When |
|---|---|---|
| Near a pane's left / right edge | beside it, in the same row | the row has one pane and the page is at least 2 × 420 px wide |
| Near a pane's top / bottom edge | a new full-width row above / below | there is one row |
| Anywhere else on a pane | in its place | always |
| On a project already shown | refused ("already open") | — |

- **At most four panes, 2 × 2**: two rows of up to two. With four, a drop replaces the pane
  under the pointer.
- **Each pane is a whole project page**: conversation, Overview, open thread, settings,
  floating windows.
- **Close**: each pane's header has a close button while two or more show. The others close
  up: a row's lone pane sits left, a lone row moves to the top. A pane that cannot load (a
  deleted project) still offers Close. A URL that names a folder for a pane closes that pane
  instead of leaving for the folder page.
- **Dividers**: one between the rows, one inside each two-pane row. Drag to resize, double-click
  to halve, or use the arrow keys when focused. Rows keep at least 200 px and columns 420 px.
  The ratios are remembered per browser (`splitRatio`, `splitColumns.top`, `splitColumns.bottom`).
- **Narrow panes**: a pane narrower than 1000 px lays out as on a narrow screen (its Overview
  becomes a drawer, threads open in the main area). Its conversation keeps room instead of
  being squeezed beside a side pane.
- **Cancel**: Escape or releasing outside the page changes nothing.
- **Narrow screens** (below `lg`, where the side pane is a drawer, and phones): no drop
  preview; a URL with a grid shows the top-left pane alone.
- The sidebar marks every shown project as open.

## URL

The path's project is the top-left pane. `tr`, `bl` and `br` name the others; each of their own
parameters carries its slot as a prefix:

```
/project/A?thread=t1&tr=B&bl=C&bl.thread=t2&br=D
```

A refresh, Back and a copied link bring the same panes back. Links without these keys (deep
links, a project card, the sidebar) open one project, as before. Each pane reads and writes
only its own keys (`usePaneRoute`), so opening a thread in one never touches another.
One-shot keys (`settings`) do not move with a pane. The two-pane form (`split=<id>`,
`split.*`) reads as the bottom-left pane and is rewritten in place.

## Memory

The URL holds the grid, but clicking another project in the sidebar leaves it, and the user
lost the grid by switching away. The browser now remembers the last grid of two or more panes
(`splitGrid`: each pane's project and its own parameters, the open thread included):

- Opening a project of that grid on its own (the sidebar, a project card, a notification, a
  link) brings the whole grid back, with the link's own parameters (a thread to open) in that
  project's pane. The return replaces the history entry, so Back goes where it went before.
- Opening a project outside the grid shows it alone; the grid stays remembered.
- Closing panes down to one forgets the grid; a drop that makes a new grid replaces it.
- Deleted and archived projects, and folders (a folder's pane only closes again), are left out
  when the grid comes back; with one pane left, nothing is restored.
- Narrow screens neither restore nor forget it.

## Isolation

Each pane is its own page instance: its own project read, event stream, transcript, composer,
open thread, decisions and dialogs. What was page-global:

- **Tab title**: the top-left pane's project names the tab (the others have a lower priority).
- **Floating windows**: each other pane's remembered window places are kept apart (its slot
  prefix), and its Overview window's title names its project.
- **Notifications**: while the grid shows, a notification for any pane's project opens the
  thread in that pane and keeps the others; a thread already open in any pane counts as being
  viewed (no toast). On a narrow screen nothing routes into the hidden panes.
- Layout choices (More → Layout) stay per browser. A change applies to the pane it is made in
  at once; the others pick it up when they next load (not live, so popping out a thread
  in one pane does not float another pane's thread).
- Dragging or moving a divider re-renders the frame only, never the panes.

## Session width

The transcript and the composer (the coordinator conversation and a thread alike) were fixed
at 800 px, so a wide screen left most of the room empty. The column now follows the room
(`readingColumn`): 800 px while the room is under ~1070 px, then three quarters of it, up to
1120 px. Typical laptop layouts (side pane open) are unchanged. A wide screen, or the Overview
in a window or the top bar, gets wider lines for code, tables and diffs, without prose
running across the whole screen. A split pane narrower than 800 px gets what room it has.

## Why not

- **Free layouts (any number of panes, any arrangement)**: below ~420 px a pane's conversation
  is no longer usable, and 2 × 2 already fills a large screen. Fixed slots keep the URL and the
  drop rules simple enough to predict.
- **Restoring the grid on every project page**: a project outside the remembered grid opens
  alone, so a plain link still means one project; only the grid's own projects bring it back.
- **Dragging from the home page's cards**: the home page has no project to split; the sidebar
  is on every page.
- **A full-width session column**: prose across 1600 px is hard to read; the cap keeps a
  readable line while code and tables get room.
