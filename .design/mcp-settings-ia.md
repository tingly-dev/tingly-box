# MCP / Server Tools settings: configuration vs enablement

> Status: **built** — the two-zone cards, the config-only drawer, the Web Tool
> scope readout and the simplified form shipped on
> `tp/design-server-tool-config-vs-swi-4b8da2` (#2874). This doc records the IA
> decisions that are not obvious from the code. Related: `mcp-profiles.md`
> (profile model), `rule-flags.md` §4.1 (Web Tool runtime),
> `claude-profile-mcp.md` (`mcp_profile`), `ux-principles.md` §1/§3/§4.

## 1. Why this exists

Configuration (what a server is, how it connects) and enablement (whether its
tools run, and at which scope) used to share the same cards and the same config
drawer, and the precedence was never stated. The IA below separates them.

## 2. Enablement model

Connected MCP has two orthogonal scopes; Server Tools have one. The composition
is an AND-gate — a profile narrows, never widens.

```
exposed(tool, mcpProfile) =
     master_execution_on                        (global `mcp` flag)       ┐ GLOBAL
 AND source.enabled != false                                              │ GATE
 AND tool_policies[name].enabled != false                                 ┘
 AND mcpProfile contains / not an off-exception
 AND mcpProfile.tools[name].enabled != false                             ─ PROFILE NARROWS
 AND (GitHub) repo scope allows the call

Server Tools: injected = tool_policies[name].enabled AND ready  (no profile, no mcp flag)
Web Tool:     injected = selected by the rule's web_tool flag AND ready  (§4)
```

- **Global is a gate; a profile narrows.** Off globally is un-enableable in a
  profile (greyed there).
- **One word, one scope.** The switch is always `Enabled`; the scope is a label
  (`Global` / `Claude Code` / `MCP profile: <name>`), never a different verb.
- **Two different "profiles".** An **MCP profile** (an endpoint that selects
  tools) vs a **Claude Code profile** (a launch config whose `mcp_profile` picks
  one). Copy always says "MCP profile".

## 3. As built (where things live)

- **Server Tools / MCP Tools cards** — two zones: `CONFIGURATION` (target,
  details/missing chips) and `ENABLED` (connection gate, a ready chip per tool,
  tool switches, exposure readout). Server Tools: `Enabled · Global` (Web
  Tool is not listed, §4). Connected MCP: `Enabled — global` + "Exposed by MCP
  profiles: N".
- **Connection drawer** (`MCPSourceWorkspace`) — configuration only (settings,
  status, remove); no switches.
- **MCP profile page** — per-profile narrowing (profile on, in-profile switches,
  membership); unchanged in kind.
- **Claude Code profile** — `mcp_profile` is a *selection* (which MCP profile a
  launch uses), not a switch.

i18n keys: `mcp.workspace.{configurationZone, enabledZoneServer,
enabledZoneConnected, connectionOn, exposedByProfiles,
legendConfigVsEnabled, legendServerTools, …}`.

## 4. Web Tool is not a Server Tools setting (TEP #2889)

Builtin web tools (`mcp_web_search`, `mcp_web_fetch`; source `server-webtools`)
are still implemented as Server Tools, but they are enabled only through the
`web_tool` rule flag: the rule's own selection, else the agent's Web Tool
toggle (the flag's scenario default), else off; `none` opts a rule out. There is
no global switch, and the Server Tools page does not list them. Source and key
are edited in place in the rule's Plugins (and from the agent's Web Tool row).
Authoritative runtime: **`rule-flags.md` §4.1**; UI:
`rule-flag-servertool.md`. They do **not** read the `mcp` experimental flag.

## 5. Proposed, not implemented: connected-MCP scope controls

Give the connected-MCP gate an explicit scope: `Enabled · Global` plus `Enabled ·
Claude Code`. The backend today is `MCPEnabled = _global.mcp OR claude_code.mcp`
(`protocol_handler.go:190`, `local/transport.go:39`), an OR: global on ⇒ every
scenario; global off + Claude Code on ⇒ Claude Code only; a scenario cannot turn
off what global turned on. Not built.

## 6. Open

- Whether the connected-MCP scope controls (§5) are wanted.
