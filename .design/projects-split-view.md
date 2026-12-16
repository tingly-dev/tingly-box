# Projects: two projects at once (split view)

> Status: implemented for the project page (`ProjectPage` → `SplitWorkspace`).
> Code: `components/workspace/SplitWorkspace.tsx`, `paneScope.ts`, `projectDrag.ts`, `utils/splitView.ts`.

## The problem

The project page shows one project. Watching a second one (its coordinator, a thread
it runs) meant switching back and forth, losing the first one's place each time.

## Decision

Drag a project from the sidebar onto the project page: drop zones cover the page, one
above the other, each naming what the drop does. Dropping opens the project in that
half. Both panes are whole project pages: conversation, Overview, open thread,
settings, floating windows.

| Drop | Without a split | With a split |
|---|---|---|
| Lower zone | dragged project opens below | dragged project replaces the bottom pane |
| Upper zone | dragged project opens above; the current one moves below with its open thread | dragged project replaces the top pane |
| A project already shown | zones say so and refuse the drop | same |

- **At most two panes.** A third project replaces the pane it is dropped on.
- **Close**: each pane's header has a close button while two show; the other pane stays
  as it was (its open thread included).
- **Divider**: drag to resize (each pane keeps at least 200px), double-click to halve,
  arrow keys when focused. The ratio is remembered per browser (`splitRatio`).
- **Cancel**: Escape or releasing outside the zones changes nothing.
- **Narrow screens** (below `lg`, where the side pane is a drawer, and phones): no drop
  zones; a URL with a split shows the top pane alone.
- The sidebar marks both projects as open.

## URL

The path's project is the top pane; `split=<id>` names the bottom pane, and the bottom
pane's own parameters carry the `split.` prefix:

```
/project/A?thread=t1&split=B&split.thread=t2
```

A refresh, Back and a copied link bring both panes back. Links without `split` (deep
links, a project card, the sidebar) open one project, as before. Each pane reads and
writes only its own keys (`usePaneRoute`), so opening a thread in one never touches the
other. One-shot keys (`settings`) do not move with a pane.

## Isolation

Each pane is its own page instance: its own project read, event stream, transcript,
composer, open thread, decisions and dialogs. What was page-global:

- **Tab title**: the top pane's project names the tab (the bottom pane's title has a
  lower priority).
- **Floating windows**: the bottom pane's remembered window places are kept apart
  (`split.` prefix), and its Overview window's title names its project.
- **Notifications**: while the split shows, a notification for either pane's project
  opens the thread in that pane and keeps the other; a thread already open in either
  pane counts as being viewed (no toast). On a narrow screen nothing routes into the
  hidden pane.
- Layout choices (More → Layout) stay per browser. A change applies to the pane it is made in
  at once; the other pane picks it up when it next loads (not live, so popping out a thread
  in one pane does not float the other pane's thread).
- A pane that cannot load (a deleted project) still offers Close; a `split` that names a
  folder closes that pane instead of leaving for the folder page.

## Why not

- **Side by side (columns)**: each project page already has a side pane; two columns
  of conversation + Overview do not fit a laptop screen.
- **More than two panes**: below ~400px a pane's conversation is no longer usable; two
  covers "watch one while working in another". The URL model extends if needed.
- **Persisting the split outside the URL**: it would surprise a link opened from a
  notification or a teammate; the URL already survives a refresh.
- **Dragging from the home page's cards**: the home page has no project to split; the
  sidebar is on every page.
