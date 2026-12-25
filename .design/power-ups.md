# Power-ups: one registry for the gear menu and System → Experimental

Status: implemented (#3245; [gear](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3245/after-gear-en.png), [page](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3245/after-experimental-en.png)).
Scope: the `_global` on/off feature flags
the web UI shows as switches.

## Problem

Two places switch the same flags: the gear (bottom-left of the layout) →
**Power-ups** submenu (`frontend/src/layout/PowerUpsMenu.tsx`) and **System →
Experimental** (`frontend/src/features/system/GlobalExperimentalFeatures.tsx`).
Each kept its own hand-written list and its own state:

- Remote (`remote_hosts`) shipped with a row on the page only; the gear never
  listed it.
- The page read Remote through `useRemoteHostsFlag` (its own GET plus a window
  event), the other flags through `FeatureFlagsContext`; the gear read only the
  context. A switch in one place reached the other through a re-read, or not
  at all.
- Names and icons had drifted (page "Projects" with a brain icon for Skills vs
  gear "Workspace" with a bolt; the feature is now called Projects everywhere, #3243).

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
  server rejects. Both UIs and `useRemoteHostsFlag` (the Projects sidebar's
  Remote section) read this one state, so a switch shows everywhere at once
  with no reload and no window events.
- **One presentation, the popover is canonical** (user, 2026-12-17: the small
  card is the primary surface and replaces the settings card).
  `features/powerUps/PowerUpsList.tsx` renders the rows (VModel, a
  hidden-scenario toggle, plus every registry row) with their switches in two
  variants: `popover`, the gear → Power-ups submenu (`PowerUpsMenu`, with a
  footer "Open in Settings" link), and `inline`, the whole card on System →
  Experimental (titled Power-ups, with a line saying the same switches are in
  the gear). There is no other toggle UI.
- **Inline, not a row that opens the popover**: the settings page is where
  `ExperimentalFeatureGate` sends a user (`?feature=&returnTo=`); inline, it
  marks the asked-for row and goes back once it is on. A single row would hide
  the asked-for switch behind another click, and a popover opened from the
  middle of a page has no stable anchor.
- Variant differences are presentation only: the popover is 380 px with
  caption descriptions and shows `warning` notices below the list; inline is
  full width and shows every notice (as info) under its row. The Projects
  row carries the bot count in both.
- Order (both places): VModel, Projects, Remote · Projects, Remote · Team,
  Tingly-Design, Guardrails, Skills — the two Remote rows right after Projects
  ([team-remote-hosts.md](./team-remote-hosts.md) G9).

**Not the rail's Tools section.** The gear's Power-ups (zh 「扩展」) holds
switches only. The pages of the switchable tools (Guardrails, Skills) and
Bench live in the rail under Gateway → **Tools / 工具**, below MCP
(`ui-redesign.md`, 智能网关导航). The rail no longer has a Power-ups entry,
so "Power-ups" / 「扩展」 names one thing: this list of switches.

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
- `features/system/GlobalExperimentalFeatures.test.tsx` — every registry row is a
  switch in the gear; toggling in either place updates the other and the nav;
  the popover links to the page; the page is the inline list with the gear
  note and no other toggles, and keeps the requested-row landing.

Not covered by the registry: flags that are not on/off power-ups (scenario
flags, rule flags in `internal/typ/flag_registry.go`, `vision_proxy_service`).
Other writers of these flags (`ExperimentalFeatureGate`, `EnableDesign`,
`BotOverviewPage`) still write through `api` and then `refresh()`; they could
move to `setFlag` later.
