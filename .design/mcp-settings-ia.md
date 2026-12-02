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
  tool switches, exposure readout). Server Tools: `Enabled · Global` + the Web
  Tool on-demand readout. Connected MCP: `Enabled — global` + "Exposed by MCP
  profiles: N".
- **Connection drawer** (`MCPSourceWorkspace`) — configuration only (settings,
  status, remove); no switches. For `server-webtools` it renders the shared Web
  Tool rows (`WebToolSettingsForm`; the rule Plugins catalog uses the same rows,
  see `rule-flag-servertool.md`).
- **MCP profile page** — per-profile narrowing (profile on, in-profile switches,
  membership); unchanged in kind.
- **Claude Code profile** — `mcp_profile` is a *selection* (which MCP profile a
  launch uses), not a switch.

i18n keys: `mcp.workspace.{configurationZone, enabledZoneServer,
enabledZoneConnected, connectionOn, exposedByProfiles, webToolOnDemand,
legendConfigVsEnabled, legendServerTools, …}`.

## 4. Web Tool availability: rule > scenario > global (override, not OR)

Builtin web tools (`mcp_web_search`, `mcp_web_fetch`; source `server-webtools`)
are a proxy / on-demand capability ("config as effect": selecting enables,
clearing falls back). Authoritative runtime: **`rule-flags.md` §4.1** (+ §4.1.1).
They do **not** read the `mcp` experimental flag.

| Priority | Scope | Stored as | Effect |
| --- | --- | --- | --- |
| 1 (wins) | Rule `web_tool` (multi-enum) | `RuleFlags.WebTool` | That rule's requests get exactly the selected, ready tools; may narrow what global enables; `none` opts the rule out entirely |
| 2 | Scenario "Web Tool" toggle | `ScenarioFlags.WebTool` | All rules of that scenario use all builtin web tools on demand; applies only when the rule's own `web_tool` is empty |
| 3 (default) | Global Server Tools switch | `server-webtools` `enabled` + `tool_policies` | Default behaviour, lowest |

- **Override, not OR**: a rule/scenario can turn on tools that are off globally,
  and a rule can narrow tools that are on globally. Empty = inherit.
- **Readiness always applies** (Search needs a key / DeepSeek provider; Fetch
  none); not-ready tools are neither injected nor run.
- **UI placement:** the scenario toggle lives only in the Agent Plugins strip; the
  rule subset only in the rule editor; the Server Tools card shows the global
  default plus a `webToolOnDemand` readout ("Agents can also use Web Tool on
  demand; an agent's or rule's own selection overrides this.") — never a
  duplicate toggle.

## 5. Proposed, not implemented: connected-MCP scope controls

Give the connected-MCP gate an explicit scope: `Enabled · Global` plus `Enabled ·
Claude Code`. The backend today is `MCPEnabled = _global.mcp OR claude_code.mcp`
(`protocol_handler.go:190`, `local/transport.go:39`), an OR: global on ⇒ every
scenario; global off + Claude Code on ⇒ Claude Code only; a scenario cannot turn
off what global turned on. Not built.

## 6. Open

- Web Tool scenario scope beyond `claude_code`: needs a backend change; today
  `MCPEnabled` reads only `_global` and `claude_code`.
- Whether the connected-MCP scope controls (§5) are wanted.
