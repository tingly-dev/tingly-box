---
date: 2026-12-16
---

# Workspace home: Projects first — wireframes

Companion to [workspace-home-target.md](./workspace-home-target.md), which holds the decisions.

## 1. Before (today)

```
┌──────────────────────────────────────────────────────────────┐
│                   What should Claude work on?                │
│  ┌──────────────────────────────────────────────────────┐    │
│  │ ▣ my-repo ▾                      (gray strip)        │    │  default = first workdir
│  └──────────────────────────────────────────────────────┘    │  (Projects only inside the menu)
│  ┌──────────────────────────────────────────────────────┐    │
│  │ Describe a task…                                     │    │
│  │ [model][effort][permission]                  [Send ▸]│    │
│  └──────────────────────────────────────────────────────┘    │
│       A bigger goal that needs several threads? New project →│
└──────────────────────────────────────────────────────────────┘
```

## 2. After: Project mode (default when a project exists)

```
┌──────────────────────────────────────────────────────────────┐
│                      What is the goal?                       │
│   ┌──────────────────┬──────────────────┐                    │
│   │ ● Project        │   Workdir        │   ← segmented      │
│   └──────────────────┴──────────────────┘     (mode)         │
│   Coordinator + parallel threads                             │
│   ┌──────────────────────────────────────────────────────┐   │
│   │ ★ Billing rewrite ▾            (projects only)       │   │
│   └──────────────────────────────────────────────────────┘   │
│   ┌──────────────────────────────────────────────────────┐   │
│   │ For Billing rewrite's coordinator: describe the work…│   │
│   │ [+ disabled]                                [Send ▸] │   │  no model/effort/permission
│   └──────────────────────────────────────────────────────┘   │
│  ★ Starred projects  [card][card][card] →                    │
│  [Recent]  [Learn]                          ● 2 waiting  🔔  │
└──────────────────────────────────────────────────────────────┘
```

## 3. After: Workdir mode

```
┌──────────────────────────────────────────────────────────────┐
│                What should Claude work on?                   │
│   ┌──────────────────┬──────────────────┐                    │
│   │   Project        │ ● Workdir        │                    │
│   └──────────────────┴──────────────────┘                    │
│   One session in a folder                                    │
│   ┌──────────────────────────────────────────────────────┐   │
│   │ ▣ my-repo ▾    (workdirs + New Workdir…)             │   │
│   └──────────────────────────────────────────────────────┘   │
│   ┌──────────────────────────────────────────────────────┐   │
│   │ Describe a task…                                     │   │
│   │ [+] [model][effort][permission]             [Send ▸] │   │
│   └──────────────────────────────────────────────────────┘   │
└──────────────────────────────────────────────────────────────┘
```

## 4. Default target and mode switching

```
open home
  │
  ├─ lastTarget valid? ──yes──▶ that target (its kind decides the mode)
  │
  no
  ├─ starred active project ──▶ Project mode, that project
  ├─ else recent active project ─▶ Project mode, that project
  └─ else ───────────────────▶ Workdir mode, first workdir

click the other option
  ├─ Workdir ──▶ last used workdir, else first workdir (no workdir: New Workdir dialog)
  └─ Project ──▶ last used project, else default above
                 └ no active project ──▶ New project dialog (/projects?new=1)
```

## 5. Phone width

```
┌────────────────────────┐
│  What is the goal?     │
│ ┌─────────┬──────────┐ │
│ │●Project │ Workdir  │ │
│ └─────────┴──────────┘ │
│ ★ Billing rewrite ▾    │
│ ┌────────────────────┐ │
│ │ describe the work… │ │
│ │              [▸]   │ │
│ └────────────────────┘ │
└────────────────────────┘
```
