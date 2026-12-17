# Power-ups: one registry for the gear menu and System → Experimental

Status: implemented (#3245; [gear](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3245/after-gear-en.png), [page](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3245/after-experimental-en.png)).
Scope: the `_global` on/off feature flags
the web UI shows as switches.

## Problem

Two places switch the same flags: the gear (bottom-left of the layout) →
**Power-ups** submenu (`frontend/src/layout/PowerUpsMenu.tsx`) and **System →
Experimental** (`frontend/src/pages/system/GlobalExperimentalFeatures.tsx`).
Each kept its own hand-written list and its own state:

- Remote (`remote_hosts`) shipped with a row on the page only; the gear never
  listed it.
- The page read Remote through `useRemoteHostsFlag` (its own GET plus a window
  event), the other flags through `FeatureFlagsContext`; the gear read only the
  context. A switch in one place reached the other through a re-read, or not
  at all.
- Names and icons had drifted (page "Projects" with a brain icon for Skills vs
  gear "Workspace" with a bolt).

## Decision

**(a) One registry drives both UIs** — not (b) "the page keeps its list and the
gear renders a subset". Both lists exist to show the same switches; a subset
needs a second "show in gear?" decision per flag, which is the step that was
forgotten for Remote. With one list there is nothing to forget.

- `frontend/src/features/powerUps/flags.ts` — `POWER_UP_FLAGS`, the keys only
  (no UI imports, so `FeatureFlagsContext` reads them cheaply).
- `frontend/src/features/powerUps/registry.tsx` — `POWER_UPS`, one row per key:
  icon, name, description, landing path, stage tag (`exp`/`beta`), notice
  while on, `leavesPageWhenOff`, `onEnabled` side effect. Page-free, so the
  layout may import it.
- `FeatureFlagsContext` holds every registry flag in one `flags` map, filled
  from the boot answer (`AuthBootFlags`) or one GET per flag, and exposes
  `setFlag(key, value)`: optimistic update for every reader, rolled back if the
  server rejects. Both UIs and `useRemoteHostsFlag` (the Workspace sidebar's
  Remote section) read this one state, so a switch shows everywhere at once
  with no reload and no window events.
- Per-surface differences stay with the surface, not the registry's list: the
  gear also has the VModel row (a hidden-scenario toggle, not a flag) and the
  Workspace bot count; the gear shows only `warning` notices, the page shows
  every notice as info; the page keeps the `?feature=&returnTo=` landing from
  `ExperimentalFeatureGate`.
- Order (both places): Workspace, Remote, Tingly-Design, Guardrails, Skills —
  Remote right after Workspace, whose sidebar it lives in.

`remote_hosts` joined `AuthBootFlags`, so the boot answer carries every
power-up flag and the page load makes no extra flag read.

## Adding a power-up flag

1. Backend: the `ExtensionXxx` constant and its `KnownExtensionBoolFlags`
   entry (`internal/constant/flag.go`), and a field in `AuthBootFlags` +
   `bootFlags()` (`internal/server/server_webui_api.go`); then `task codegen`.
2. Frontend: the key in `POWER_UP_FLAGS` and its row in `POWER_UPS`, plus
   en/zh/ru strings for its name and description.

Tests fail until each step is done:

- `TestAuthBootFlagsCoverEveryExtensionFlag` (Go) — every known extension flag
  is a boot field.
- `features/powerUps/registry.test.ts` — the registry equals the Go
  `KnownExtensionBoolFlags` set (read from `flag.go`), is in flag order, and
  every label exists in en/zh/ru.
- `pages/system/GlobalExperimentalFeatures.test.tsx` — every registry row is a
  switch in the gear; toggling in either place updates the other and the nav.

Not covered by the registry: flags that are not on/off power-ups (scenario
flags, rule flags in `internal/typ/flag_registry.go`, `vision_proxy_service`).
Other writers of these flags (`ExperimentalFeatureGate`, `EnableDesign`,
`BotOverviewPage`) still write through `api` and then `refresh()`; they could
move to `setFlag` later.
