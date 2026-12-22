# Codex: use the system proxy (`features.respect_system_proxy`)

> Status: **decided and implemented.**
> Related: `codex-config.md` (Quick Config form, merge rules), `codex-auth.md`
> (the three auth modes). Research: `.research/codex-respect-system-proxy.md`.

## Context

Users who reach OpenAI only through a proxy (Clash, Surge, a corporate PAC)
found that Codex couldn't connect after tb applied its config. They fixed it by
hand:

```toml
[features]
respect_system_proxy = true
```

Codex's WebSocket transport to OpenAI (used for ChatGPT-login traffic) does not
follow the macOS / Windows system proxy, and does not follow `HTTPS_PROXY`
either, unless this experimental feature flag is on (default off). With it on,
Codex resolves each destination through system settings and PAC/WPAD, then the
proxy env vars, then a direct connection.

## Decision

**A "Network" block with one switch, "Use system proxy", directly under the
Authentication / account blocks. It is visible in all three auth modes, on both
the Quick and Manual tabs, and outside "Advanced".**

- **Row.** It reuses the Quick Config switch row (`CodexSwitchRow`, which the
  "Write model catalog" row also uses): label, info icon, key badge
  `[features] respect_system_proxy`, switch. There is no caption; the info-icon
  tooltip carries the explanation (one popover where the concept appears).
- **Not a Quick pref.** The switch is about how Codex connects, not about
  models. The Reset button doesn't touch it, it isn't counted in "N customised",
  and it is never stamped into `[profiles.*]`.
- **Read.** On open, the value is read from `~/.codex/config.toml` whoever wrote
  the file (`ReadCodexRespectSystemProxy`), so a hand-set `true` shows as on. A
  missing or unparseable file reads as off, which is Codex's default.
- **Write.** On sets `[features].respect_system_proxy = true`. Off deletes that
  key, and deletes `[features]` too if that leaves the table empty. Other
  `[features]` keys are never touched. A file that already matches is not
  rewritten. Off with no file creates nothing.
- **Every auth mode.** `ApplyCodex` applies the flag after the mode's own step.
  In Direct mode that step is clearing the gateway keys. The flag edit makes a
  backup only when the mode step did not write the file, so one apply makes at
  most one backup and `agent restore codex` still returns to the user's own
  file.
- **Wire.** Apply and preview requests take `respectSystemProxy *bool`. `nil`
  leaves the file as it is, so the page's one-click Apply, `agent apply codex`
  and the IM apply bridge keep the user's setting. `GET /config/codex` returns
  `respectSystemProxy`.
- **Manual tab.** The rendered `config.toml` includes the `[features]` lines
  when the switch is on.
- **States.** The block is hidden while the applied config loads (the Quick tab
  shows the existing spinner, now in every mode). If the read fails, the switch
  shows off and apply sends `nil` until the user flips it, so a failed read
  never changes the file. Apply errors use the modal's existing notification.

Why: the setting is about Codex's own connections, so it belongs next to "how
Codex connects". It has to be reachable in Direct mode, which needs it most. One
switch does not justify a new component or a detection subsystem.

## Rejected

- **A row under Advanced → "Network".** Advanced is collapsed and hidden in
  Direct mode, so the users who need the switch would never see it.
- **Detecting a system proxy on the server and suggesting the switch.** It needs
  per-OS probing, the server may not be the machine that runs Codex (remote
  hosts, Docker), and it adds a notice to a long modal. Revisit only if users
  still miss the switch.

## Open questions

1. **Loopback in gateway mode.** With the flag on, Codex also resolves
   `http://localhost:<port>/tingly/codex` through system settings. A PAC or
   bypass list that doesn't exclude loopback could send gateway traffic to the
   proxy. This still needs a check on macOS with Clash. If it happens, mention
   it in the tooltip or show the row only in the modes that keep the ChatGPT
   login.
2. The flag is **experimental** in Codex. If Codex makes it built-in, remove the
   row and stop writing the key.
