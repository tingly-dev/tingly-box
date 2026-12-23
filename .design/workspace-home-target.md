---
date: 2026-12-16
---

# Workspace home: Projects first, and a visible mode

> Status: **implemented** (open questions resolved as proposed; recency = project of the newest open thread, from `useRecentThreads`). Frontend only (`frontend/packages/projects`); no backend or API change.
> Builds on [workspace-home.md](./workspace-home.md) (the start box and its target picker) and
> [workspace-onboarding.md](./workspace-onboarding.md). Wireframes: [workspace-home-target.pencil.md](./workspace-home-target.pencil.md).

## Problem

Projects is the product's point (a coordinator and parallel threads), but the Workspace home opens as a single-session
box:

- With no remembered target, `NewSessionView` picks `attachmentFolder ?? picked ?? initialFolder ?? folders[0]`, so a
  new user lands on a **workdir** (`NewSessionView.tsx:48`; `WorkspaceHomePage.tsx` passes `initialTarget` only when
  `workspace.lastTarget` is still valid).
- The Projects group is in the picker (first in the menu) but the picker is a small chip; nothing on the page says there
  are two ways to start. The heading "What should Claude work on?" and the placeholder "Describe a task…" describe a
  single Claude session.
- First impression: Tingly Box's Workspace looks like Claude Code in a folder.

## Decision

Two parts, shipped together (A + B from the discussion).

### A. Default target: a project when there is one

When `workspace.lastTarget` is missing or no longer exists, the start box's target is chosen in this order:

1. the first **starred**, active project (list order, as the Starred row);
2. else the most recently active active project;
3. else (no active project) the first workdir, as today.

A remembered target always wins, whichever kind. Active = not paused and has a main thread (the existing `targets`).
The choice is made in `WorkspaceHomePage` (it already owns `targets`, `fs` and the remembered value) and passed down as
`initialFolder`; `NewSessionView`'s own `folders[0]` fallback stays for the Workdirs page, where a project is not offered.

### B. A visible mode switch above the box

A two-option segmented control sits where the picker strip is now:

| Option | Meaning | Box |
| --- | --- | --- |
| **Project** | the goal goes to a coordinator, which runs threads in parallel | heading "What is the goal?", placeholder names the coordinator, model/effort/permission pickers hidden, `+` disabled (already so for projects) |
| **Workdir** | one Claude session right in a folder | heading and placeholder as today, all pickers |

- The control only shows a mode; the **picker next to it lists that kind only** (projects, or workdirs + New Workdir).
  The mixed two-group menu goes away on the home. `FolderPicker` keeps accepting both for other callers.
- The mode is derived from the target (`targetProjectId(value)`), not stored separately. Switching mode picks that kind's
  last used target, else the default of A for Project / the first workdir for Workdir.
- Each option carries a one-line hint (tooltip on desktop, text under the control at small widths): "Coordinator + parallel
  threads" / "One session in a folder".
- No active project: the Project option is still shown; choosing it opens the New project dialog
  (`/projects?new=1`), and the "New project →" line under the box goes (the control is now the entry).
- Reduced layouts: on phones the options shorten to "Project | Workdir"; the picker wraps below.

## Not changing

- Enter/send behavior, `workspace.lastTarget` storage, Starred row, Recent/Learn tabs, tab memory.
- The Workdirs page's start box (workdir only).
- Learn step 1 still says "folder + first task"; its order versus step 3 ("make a project") is revisited separately
  (see open questions).

## UX check (`ux-principles.md`)

- Smart default over a toggle: A gives the product's lead mode without a setting; B makes the alternative one click
  and visible, rather than hidden in a menu.
- No new persistent setting: mode follows the remembered target.
- A user who always uses workdirs pays once (one click), then the remembered target keeps them there.

## Open questions

1. **Recency source for A.2.** Starred is cheap. "Most recently active" needs a per-project activity time; confirm
   `ProjectSummary` carries one, otherwise use the newest thread from `useRecentThreads` or fall to list order.
2. **Zero projects.** This spec keeps Workdir as the effective default (nothing to send to) and makes Project a
   one-click path into New project. The stronger variant (default the home to "create your first project", onboarding
   option C) changes `workspace-onboarding.md` and is out of scope here.
3. **Heading copy.** "What is the goal?" vs "What should the project work on?"; zh and ru strings follow.

## Implementation notes

- `WorkspaceHomePage.tsx`: compute `initialTarget` per A; pass `mode`-aware props.
- `NewSessionView.tsx`: render the segmented control; mode-aware heading/placeholder; the picker gets `kind`.
- `FolderPicker.tsx`: optional `kind: 'project' | 'folder'` filtering its groups.
- i18n (`session.ts`, `workspace.ts`; en, zh, ru): mode labels, hints, headings.
- Tests: default target order (starred, recent, none); remembered target wins; mode follows target; switching mode
  swaps heading/placeholder and hides the pickers; no-project Project click opens New project.
