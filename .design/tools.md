# Tools IA: Connections, Access profiles, built-in rule flags

> Status: **backend staged** (2026-12). The Advisor is a built-in MCP source
> (`advisor-mcp.md`, 2026-12-17), no longer a server tool or a rule flag. The
> Connections/Access naming and the Server Tools/Default UI removal are parked
> on a separate frontend branch until this backend lands. `.design/mcp.md` is
> the SSOT for how the pieces fit together; the Server Tool concept itself is
> `server-tool.md`. Related: `webtool.md` (Web Tool
> rows), `rule-flags.md` §4 (flags), `claude-profile-mcp.md` (client wiring).

## 1. Glossary

| Entity | Definition |
|---|---|
| **Connection** | A user-connected MCP (stdio / HTTP / SSE, GitHub preset). Its tools are ordinary MCP tools, reached only through an access profile. |
| **Access profile** | A custom endpoint (`/api/v1/mcp/<id>`) exposing a chosen tool subset, with per-tool switches, GitHub repo scope and the global MCP token. "All tools" is implicit; it is not an object. |
| **Built-in tool** (Server Tool, `server-tool.md`) | A capability injected into model requests rather than exposed on an endpoint: **Web Tool** (rule flag). Not connections, not in profiles. |
| **Rule flag** | A built-in's per-rule selection: `web_tool`. |
| **Agent default** | The scenario-level default for a built-in (`ScenarioConfig.Extensions["web_tool"]`), edited in the Agent Plugins panel. Resolution is rule > agent > off. |
| **Account** | A sharing-key account with typed, default-deny permissions (currently `quota.read`). Future non-owner grant layer. |

The **Server Tools page and its source-based configuration** are retired; the
Server Tool concept is not (`server-tool.md`). Internally the web tools still
use the `server-webtools` source; that is implementation, not a user object.

## 2. Information architecture (target; frontend parked)

```
Tools
├ Connections   (/mcp/tools)     — connected MCP only, global per-tool switches
└ Access        (/mcp/profile/*) — custom access profiles only; "All tools" implicit
```

- **No Server Tools page or sidebar row.** `/mcp/server-tools` and
  `/tools/servertool` redirect to `/mcp/tools`.
- **No Default profile row/page.** The endpoint keeps the ID `default` and is
  offered as **"All tools"** wherever a profile is chosen (Claude Code profile,
  copy command). Its effective set is exactly the globally available tools
  (source on + tool on).
- **Built-ins have no page.** They are selected and configured in place:
  rule editor → Plugins → the tool's row; Agent Plugins strip → the same row as
  the scenario default.
- **Claude Code profile → Plugins** keeps the MCP row: `None` / `All tools` /
  a custom access profile.

Until the parked frontend lands, the existing MCP Tools / Profile pages remain.
The backend keeps synthesizing the Default profile in `/mcp/profiles` and the
routing snapshot so those pages keep working; it is no longer a stored object
(§5).

## 3. Enablement

| Capability | Turns on when | Configured |
|---|---|---|
| Connected MCP | source on **and** tool on **and** access profile on + contains + in-profile switch on (+ GitHub repo scope) | Connections; Access profile; Claude Code profile selects the profile |
| Web Tool | rule `web_tool` (else agent default, else off); backend ready | rule Plugins rows; Agent row; shared source/key |
| Advisor | built-in `advisor` MCP source on **and** in an access profile (like any connection) | MCP Tools card; model chosen per call from `openai` rules (`advisor-mcp.md`) |
| Account access | typed permission on the sharing-key account | Team key → permission chips |

One word per scope: `On` (availability), `In this access profile`,
`On demand / default for this agent` (rule/scenario), `Permission` (account).
There is no MCP feature flag; there is no global Web Tool switch.

## 4. Advisor: a built-in MCP source

Superseded on 2026-12-17: the Advisor is no longer a server tool selected by an
internal `advisor` rule flag. It is the built-in in-process `advisor` MCP
source, like Images; see `advisor-mcp.md`. The rule flag, the gateway path and
the Server Tools page are gone. The old migration
(`20261203-remove-advisor-config`) still deletes a pre-2026-12 source once;
`RegisterBuiltinTools` then seeds the new source and rewrites any leftover
record on every boot (#3262).

## 5. Default profile retirement

- Migration (`20261203-retire-default-mcp-profile`): the Default profile's
  endpoint switch is preserved in `MCPRuntimeConfig.DefaultEndpointEnabled`; its
  off-exceptions fold into the global tool policies; the stored profile entry is
  removed.
- **Caveat:** if a custom profile explicitly enables a tool that Default had
  switched off, folding it off globally would silently remove it there. Those
  tools stay globally available and are listed in
  `MCPRuntimeConfig.DefaultRetirementConflicts`; the parked frontend shows a
  one-time notice with a dismiss action
  (`POST /api/v1/mcp/default-retirement/ack`).
- Compatibility: `Profiles()` and the routing snapshot synthesize the Default
  route from the global policies, so the current UI and the `/api/v1/mcp/default`
  endpoint keep working. Custom profiles, IDs, endpoint URLs and tokens are
  unchanged.

## 6. Staged delivery

| Stage | Change | State |
|---|---|---|
| 0 | MCP always on; Web Tool rule-only; Server Tools hidden; SSOT docs (upstream #2885 #2894 #2898). | done upstream |
| 1 | Remove the Advisor configuration; keep it an ordinary server tool selected by the internal `advisor` rule flag (no UI writes it). | done; superseded by `advisor-mcp.md` |
| 2 | Retire the stored Default profile; fold exceptions; preserve the endpoint switch; ack endpoint. | this backend PR |
| 3 | Frontend: Connections + Access naming, remove Server Tools page/row, "All tools", conflict notice, redirects. | parked frontend PR |
| 4 | Later: account-permission scope beyond `quota.read`; duplicate `webtools` connection. | future |
