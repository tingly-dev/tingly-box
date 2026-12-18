# Codex: use the system proxy (`features.respect_system_proxy`)

> Status: **proposed, awaiting decision.** Nothing implemented yet.
> Related: `codex-config.md` (Quick Config form, merge rules), `codex-auth.md`
> (the three auth modes). Research: `.research/codex-respect-system-proxy.md`.

## Context

Users who reach OpenAI only through a proxy (Clash, Surge, a corporate PAC)
find that Codex can't connect after tb applies its config, and fix it by hand:

```toml
[features]
respect_system_proxy = true
```

Codex's WebSocket transport to OpenAI (used for ChatGPT-login traffic) does not
follow the macOS / Windows system proxy, and does not follow `HTTPS_PROXY`
either, unless this experimental feature flag is on (default off). With it on,
Codex resolves each destination through system settings and PAC/WPAD, then the
proxy env vars, then a direct connection.

Today tb never writes `[features]`. Its Codex modal offers no network setting,
and in "Direct to OpenAI" mode (where the WebSocket matters most) the modal
hides every option except the account picker
(`frontend/src/pages/scenario/components/CodexConfigModal.tsx`, the
`authMode !== 'chatgpt'` guards). The merge in `mergeCodexConfig` already keeps a
hand-written `[features]` table, so the workaround survives tb's applies; the
issue is that users have to know it exists.

## Decision (proposed)

**A "Network" block with one switch, "Use system proxy", directly under the
Authentication / account blocks, visible in all three auth modes and outside
"Advanced".** (Option B below.)

- **Row:** the existing Quick Config row pattern: label, info icon, key badge
  `[features] respect_system_proxy`, switch. No caption under it. The info-icon
  tooltip carries the explanation, following the guidance rule of one popover
  where the concept appears.
- **State:** read back from `~/.codex/config.toml` on open, including a config
  tb did not write, so a hand-set `true` shows as on. A fresh machine reads off
  (Codex's default).
- **Write:** on writes `[features].respect_system_proxy = true`; off deletes
  that one key. Other `[features]` keys are never touched. In "Direct to OpenAI"
  mode the apply writes just this key, on top of clearing the gateway keys as it
  does today.
- **Wire:** `respectSystemProxy *bool` on the apply and preview requests.
  `nil` leaves the file as it is, so the page's one-click Apply, the CLI and the
  IM agent-apply bridge keep a user's setting. `GET` of the Codex config returns
  the current value.
- **Manual tab:** the rendered `config.toml` includes the `[features]` lines
  when the switch is on, so copy-paste users get the same result.
- **States:** loading uses the modal's existing config load (the switch is part
  of the form). If reading fails, the switch shows off and apply sends `nil`, so
  the file isn't changed. Apply errors use the modal's existing notification.

Why this option: the setting is about Codex's own connections, not about
models, so it belongs next to "how Codex connects" (auth mode). It has to be
reachable in Direct mode, which is the mode that needs it most. One switch
doesn't justify a new component or a detection subsystem.

## Options considered

- **A. Row under Advanced → "Network", next to "Files".** Smallest change.
  Rejected: Advanced is collapsed and hidden in Direct mode, so the users the
  issue is about would never see it.
- **B. Network block under Authentication, all modes.** Chosen.
- **C. B plus detection.** The server checks for a system proxy (env vars,
  `scutil --proxy`, WinINET) and shows a notice with "Turn on" when one is found
  and the flag is off. Deferred: it needs per-OS probing on the server. The
  server may not be the machine that runs Codex (remote hosts, Docker). And it
  adds a notice to a modal that is already long. Revisit if users still miss the
  switch.

## Open questions

1. **Loopback in gateway mode.** With the flag on, Codex also resolves
   `http://localhost:<port>/tingly/codex` through system settings. If a user's
   PAC or bypass list doesn't exclude loopback, gateway traffic could go to the
   proxy. This needs a check on macOS with Clash. If it happens, either show the
   row only in hybrid and Direct modes, or note it in the tooltip.
2. **Gateway-only mode value.** In plain gateway mode Codex talks HTTP to tb.
   The flag then only affects Codex's other OpenAI traffic. Should the row show
   in that mode at all? Showing it in all modes is the proposal, for one
   consistent place.
3. The flag is **experimental** in Codex. If Codex makes it built-in, remove the
   row and stop writing the key. `CodexPrefsFromConfig` should then ignore it.

## Samples

Screenshots (prototype DOM edits on the mock build) are in the design thread's
report. They will be moved to the `pr-assets` branch with the implementation PR.
