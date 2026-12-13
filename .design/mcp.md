# MCP, Server Tools and Web Tool: one map

This is the single source of truth for how the MCP area fits together: which
concepts exist, where each one is enabled, and which path a request or an
agent's tool call takes. It replaces `mcp-profiles.md`, `mcp-settings-ia.md`
and `mcp-tool-groups.md` (merged here; §9 keeps their reversed decisions).
Sub-documents own the details:

| Topic | Document |
|---|---|
| Server Tool concept: definition, taxonomy, boundaries | `server-tool.md` |
| Web Tool: rule flag semantics (resolution, matrix) | `rule-flags.md` §4.1 |
| Web Tool: per-tool rows, key storage, setup API, redaction | `webtool.md` |
| Web backends layout (DeepSeek / Serper / Jina, `internal/webtools`) | `arch/web-server-tools-arch.md`, `deepseek.md` |
| Claude Code profile → MCP profile (`--mcp-config`), MCP token, Projects launches | `claude-profile-mcp.md` |
| GitHub preset (fixed tool subset, repo scope) | `github-mcp.md` |
| Built-in Images source (`image_generate` / `image_edit`, in process, over the image routes) | `image-mcp.md` |
| Paste a command or config into the connection form | `mcp-paste-import.md` |

## 1. Concepts

| Concept | What it is | Reaches an agent / model through |
|---|---|---|
| **MCP source** (connection) | An MCP the user connected (stdio / HTTP / SSE, or the GitHub preset). Its tools are **ordinary MCP tools**. The built-in `webtools` source (Search/Fetch over the `mcp-builtin` binary) is one of these, off by default. So is the built-in `images` source (image generation/editing, in process, `image-mcp.md`), also off by default. | A **profile endpoint** only. Never injected into model requests. |
| **MCP profile** (`typ.MCPProfile`) | One entry point: `/api/v1/mcp/<id>`, with its own tool list and per-tool switches. | The agent is configured with that endpoint and calls the tools itself; the agent's own permissions decide. |
| **Built-in tool** (Server Tool, `server-tool.md`) | A capability injected into model requests instead of being exposed on an endpoint: **Web Tool** and **Advisor**. Not connectable, not in profiles, not on any endpoint. | **Gateway injection** into Chat / Anthropic requests; the gateway executes the calls and strips them from the stream. |
| **Advisor** | The built-in that consults another model. It reads the whole conversation, which only the gateway sees, so it exists only as injection. An **ordinary server tool**: the rule's internal `advisor` flag names the consultation model. It has no source or settings; no UI writes the flag yet (`tools.md` §4). | Injected when the resolved flags name a provider+model. |
| **Web Tool** | `mcp_web_search` / `mcp_web_fetch` (source `server-webtools`). Implemented as a built-in, enabled **only by the rule's `web_tool` flag**; no global switch. | Injected for a request whose rule selects them and whose backend is ready; also the direct `/v1/tools/search|fetch` passthrough (DeepSeek, token configured). |
| **Claude Code profile** | A launch config (`typ.ProfileMeta`); its `mcp_profile` *selects* an MCP profile (a choice, not a switch). | `--mcp-config` file generated at launch (`claude-profile-mcp.md`). |

Two different "profiles" live in the same sidebar; copy always says "MCP
profile" for this one. Identity of the code: a tool is a *built-in* when it is
gateway-injected rather than exposed on an endpoint (Web Tool's
`server-webtools` source, or the advisor virtual tool); everything else is
ordinary MCP. **Server Tool is a concept independent of flags and MCP**
(`server-tool.md`); only the old Server Tools page and its source configuration
are retired.

The Web Tool and the `webtools` source are two different things sharing one
binary: `server-webtools` (Server Tool, gateway-only, controlled by the rule
flag) and `webtools` (ordinary MCP, reached through profiles, own switches and
credentials).

## 2. Where each thing is enabled

```
Ordinary MCP tool, reached through profile P:
    source.enabled != false                 ┐
AND tool_policies[name].enabled != false    │ GLOBAL gate (EffectiveToolPolicy;
AND the source allow list admits the tool   ┘  GitHub: also the fixed subset)
AND P is on AND P contains the tool         ─ PROFILE narrows (ProfileAllows)
AND P's tool switch is on
AND (GitHub) the repo scope of P admits the call

Advisor:   injected = the rule's internal `advisor` flag names a provider+model
                      (wired; no UI/API writes it yet)             (no profile)
Web Tool:  injected = the rule's web_tool selects it AND backend ready
                      (rule value, else the agent's Web Tool toggle, else off;
                       `none` opts a rule out)               (no profile, no source switch)
```

- **Global is a gate, a profile only narrows.** A tool off globally is greyed
  in every profile. Switch and scope are one word, `Enabled`, with the scope as
  a label.
- **MCP is always on.** There is no `mcp` feature flag, Experimental switch or
  "Enable MCP" notice. The endpoint and the pages are always available.
- The `server-webtools` source's own `enabled` and tool policies are **not
  read** for web tools (`serverWebtoolEligible`); the rule decides.

## 3. The request path

**Gateway (model requests).** `ProtocolHandler.serverToolsActive(flags)`
(`internal/protocolserver/protocol_handler.go`) is the one door: true when the
runtime has a Server Tool to offer — the request's resolved rule flags select
the Advisor (`flags.SelectsAdvisor()`) or a web tool
(`flags.SelectsAnyWebTool()`; `none` does not count), or an unconditional
server-visible virtual tool is registered (`Runtime.HasServerToolsForFlags`,
e.g. the harness's echo provider). Only then does the request run injection
(`servertransform.MCPToolInjectionTransform` → `Runtime.ListServerToolsForInjectionForFlags`), native
web-search stripping, the strip guard and the Anthropic tool round
(`toolround`, up to 3 rounds; owned calls run on the server and their
`tool_use` blocks are stripped, so the client never sees or approves them).
Connected MCP tools are not injected and never make this path active.

- Supported injection paths are the existing Chat and Anthropic ones; no
  Responses or other protocol support.
- Native Search/Fetch definitions are removed only when the corresponding
  server replacement was actually injected into that request. Explicit native
  named choices, Advisor loopback requests, missing keys, unselected tools and
  unsupported paths keep the native tools.
- Advisor is offered only when a rule's internal `advisor` flag names a
  consultation model; nothing writes that flag yet, so it ships unexposed.
- Injected tools follow the client's tools; Advisor also edits the system
  prompt. Changing what is injected changes the request prefix (prompt cache).

**Profile endpoint (agents).** `POST|GET|DELETE /api/v1/mcp/<profileId>` and
`/stream` (`internal/server/module/mcp/routes.go`). Authenticated by the **MCP
token** (`tb-mcp-…`, `MCPAuthMiddleware`: opens only these endpoints; the user
token is accepted too). The endpoint lists only ordinary tools with
`Usage.Client` that `ProfileAllows`, named `<source>__<tool>`
(`coretool.ClientToolName`; the catalog keeps `tingly_box_mcp__<source>__<tool>`),
so Claude Code shows `mcp__tb__<source>__<tool>` within the 64-character limit.
How a Claude Code launch gets this endpoint: `claude-profile-mcp.md`.

**Direct web passthrough.** `/v1/tools/search|fetch` belong to no rule: usable
when the chosen backend is DeepSeek and its token is configured (owner key only,
shared rate limit).

## 4. Profiles

- **Default is retired** as an object (design: `tools.md` §5). The endpoint
  keeps the ID `default` and is offered as **"All tools"**: its effective set is
  exactly the globally available tools (source on + tool on). Its old
  off-exceptions fold into the global tool policies; a tool that a custom profile
  still enables is kept global and reported once
  (`DefaultRetirementConflicts`). The old endpoint switch survives as
  `DefaultEndpointEnabled`. Until the parked frontend lands, `Profiles()` and the
  routing snapshot still synthesize the Default route from the global policies,
  so the current Profile page and endpoint keep working.
- **Custom** profiles start empty and hold only the tools added; new tools are
  never added automatically, so a narrow profile never widens silently.
  Removing a tool from a profile and switching it off are different (off keeps
  it listed).
- Profile and source IDs are addressing, never derived from names: random with a
  kind prefix (`prof-9b41d07a`, `src-3f2a9c1e`). A sequence was rejected because
  deleting and re-creating would reuse an ID and silently re-point saved
  commands. The suffix is 8 hex characters (not a UUID) because the ID is part of
  the normalized tool name, which models cap at 64 characters; the prefix also
  keeps IDs from colliding with management routes under `/mcp/`.
- Each profile is registered on a user's machine under its own name (`tb` for
  the implicit All tools endpoint, `tb-<slug>` otherwise) so installs do not
  overwrite each other (`agent.MCPServerName`).
- Custom profiles may carry `github_repos` (`github-mcp.md`).
- Legacy endpoints (`tb`, `all`, one per connection), clients and per-client
  grants are gone; there is no migration.

## 5. Pages

Desktop sidebar and phone switcher ([AI Gateway](./ui-redesign.md#智能网关导航) → MCP, not Power-ups): **MCP Tools**, then one row
per MCP profile (Default shows as "Default server" in this group, caption "Default MCP profile"; custom ones show their name, caption "MCP profile"), then "New
profile". **Server Tools is not in the sidebar**; its route
`/mcp/server-tools` still exists (`MCPServerToolsPage`) until the parked
frontend lands, but the Advisor source is retired, so it has nothing to list.
Web Tool is not a Server Tools page setting (§6).

> **Staged frontend** ([target IA](./tools.md) §6, not current navigation): rename this to **Connections** +
> **Access profiles**, drop the Default row in favor of "All tools", show the
> Default-retirement notice, and redirect Server Tools to Connections. Parked on
> a separate frontend branch until this backend lands.

- **MCP Tools** (`/mcp/tools`): connect any MCP, see its tools, global switch,
  test a tool. Server Tool sources are filtered out. Each card shows what it is
  configured with and flags what is missing with a chip opening the drawer
  (`?source=<id>`). The form starts with the paste box (`mcp-paste-import.md`).
- **Profile** (`/mcp/profile/:id`, `/mcp/profile/new`): header with name,
  rename/delete (custom), status, profile switch, refresh, Verify, Add tools;
  the connection card (`AgentAccessSection`: endpoint URL and the registration
  command for Claude Code / Codex / OpenCode with the MCP token written in);
  then the tool list grouped by connection with a group switch. Globally off
  tools are greyed with the reason.
- **Connection drawer** (`MCPSourceWorkspace`): configuration only (settings,
  status, remove); no tool switches. Cards on MCP Tools are two zones:
  `CONFIGURATION` and `ENABLED`.
- Redirects (current): `/mcp`, `/mcp/profiles`, `/mcp/clients`, `/mcp/routes`,
  `/mcp/local-mode` → Default; `/mcp/sources` → MCP Tools; `/tools/servertool`
  → Server Tools. The parked frontend redirects all of these to Connections.

Tool-call arguments are not configuration: read-only on the tool card, filled in
the Test dialog. Test never runs on save.

### One list language

MCP Tools, Server Tools, the drawer and the profile page show tools the same
way: one bordered group card per connection (`MCPToolGroup`) and one 40px row
per tool (`MCPToolRow`); callers decide only what the switch means (global vs
in-profile) and pass Remove or a caption.

- Row: monospace name, one-line description, switch; click expands the plain
  JSON schemas (fixed height, scroll inside, copy button). Test / Remove on
  hover, always on touch. Off or restricted tools are greyed as a whole row.
- Group header: fold chevron, name, status, "N of M tools on", and a
  tri-state group switch (`TriStateSwitch`; a mixed group turns all on). It
  writes one save and no new field: the tools' `tool_policies.enabled`
  (`toolsPolicyPatch`; allow-list-restricted tools skipped) on MCP Tools, the
  drawer and Server Tools; each row's in-profile switch (`setProfileToolsOn`) on
  a profile. It is **not** the connection switch (starts/stops the connection,
  in the drawer): one knob, one thing. A group of one tool has no group switch;
  fold state is remembered per group on this machine.
- More than 8 tools show a filter bar ("Matching" switches only filtered rows);
  more than 5 show the first 5 until "Show all".
- Status is a dot and a word: Connected / Off / Checking neutral, amber "needs
  you", red failed. A built-in connection says "Runs inside Tingly Box".
- The Add tools dialog keeps its grouped tri-state checkboxes (it selects, it
  does not switch).

## 6. Web Tool

Web Tool is configured and enabled at the rule, not under Server Tools
(TEP #2889, PR #2885). Resolution is rule `web_tool` > the agent's Web Tool
toggle (scenario string flag) > off (`rule-flags.md` §4.1). Source and key
(`DEEPSEEK_API_KEY` / `SERPER_API_KEY`; one global copy in the `server-webtools`
env) are edited in place in the rule's Plugins rows and in the agent's Web Tool
row; setup API `/api/v1/webtool/{setup,test}`; keys are write-only and
redacted in MCP config responses (`webtool.md`). Searching needs Serper's key
when Serper is chosen; DeepSeek without a token does not block injection (the
call returns a readable error); Jina Fetch needs none.

Startup refreshes only the built-in executable wiring of the sources, not the
user's switches, allow list, env or policies. Disabled web tools keep static
schemas from the same definitions the stdio binary uses, so their configuration
and test stay discoverable without launching a process; catalog `enabled` is
policy state, not key readiness.

## 7. Auth and access

- **MCP token**: one global token beside the model and user tokens; shown and
  reset on Access Control (`GET /api/v1/auth/mcp-token`, `POST …/reset`); the
  copy command and generated configs use it (`claude-profile-mcp.md` §4.1).
- **Agent decides authorization.** Tingly Box writes no allow rules for its MCP
  server. Server Tools are read-only model capabilities and run without the
  client's approval; actions on external systems go through MCP and the agent's
  permissions.

## 8. Open

- Claude Code's main (Default, no profile) scenario has no `mcp_profile`
  (`claude-profile-mcp.md` §5).
- Whether Advisor should also move into a rule flag (`webtool.md` §6).
  **Done in the backend:** the internal `advisor` flag is wired, its source and
  settings are gone. **Todo:** expose the flag in the UI (`tools.md` §4).
- Per-MCP-profile tokens; Codex/OpenCode equivalents of the `--mcp-config` wiring.
- A compact tree mode for very large profiles (option B, §9).

## 9. History: decisions that were reversed

Earlier UI validation records: [relationships](../docs/mcp-usage-relationships-validation.md), [responsibility split](../docs/mcp-responsibility-split-validation.md) and [display cleanup](../docs/mcp-ui-dedup-validation.md). Their page names and counts describe those revisions only.

- **Advisor as a source-backed Server Tool, and the Default profile as an
  object (changed 2026-12)**: the Advisor source, its settings and its global
  switch/readiness are gone. It is an ordinary server tool selected by the
  rule's internal `advisor` flag, which no UI writes yet. The Default profile is
  retired as a stored object; its off-exceptions fold into global policies, with
  a one-time conflict notice, and the Default route is synthesized for
  compatibility until the parked frontend lands. See `tools.md`.

Kept short so the reasoning is not lost; the current behaviour is above.

- **Tool / MCP / Server Tool pages, clients, per-client grants, `usage.client`
  (before 2026-11)**: replaced by one gateway-tool model with a global switch
  and profiles; clients are not a concept any more.
- **Connected MCP injected into model requests (`usage.gateway`,
  `visibility: server`) (reversed 2026-11-20)**: MCP actions on the user's
  systems belong in the agent's own permission system and transcript, and
  injection could not be scoped to a profile or client. Stored `usage.gateway`,
  tool usage and `visibility: server` on a connected source are now ignored; a
  `webtools` source saved as `visibility: server` is no longer injected (turn
  the web tools on via a rule's `web_tool`). A "Proposed" connected-MCP scope gate
  (`_global.mcp OR claude_code.mcp`) never shipped.
- **`mcp` feature flag / Experimental switch (removed, PR #2894)**: the flag
  gated both the endpoint (403 without it) and request-path injection; replaced
  by `serverToolsActive`. The code still names some helpers `mcp*`; that is only
  naming.
- **Server Search/Fetch behind a global switch (removed, PR #2885 / TEP #2889)**:
  three places decided whether Web Tool was on (global switch, agent toggle,
  rule flag), and keys were only fillable on another page. Now the flag decides.
  An earlier rule > scenario > global precedence for Web Tool is superseded.
  Server Tools page now shows only Advisor and was removed from the sidebar
  (#2894). Its source and settings were later removed; only the internal rule
  flag remains (`tools.md` §4).
- **"MCP Integration" as the Default profile name**: the full name became
  "Default MCP Server" with a "Default profile" caption.
- **Tool lists: three shapes, bulk control as an All ▾ menu (2026-11-22)**:
  a flat `source / tool` profile list, spaced cards in the drawer and a card list
  with a bulk menu were unified into grouped cards with a group switch.
  Rejected: a single tree table (no room for target / missing-value chips /
  errors in a parent row; diverges from the card language) and master–detail
  (one connection visible at a time; biggest refactor; only pays off with many
  connections).
- **One admin token for MCP endpoints**: the copy command wrote the model token
  and 401'd; the admin token must not be handed to an agent. Replaced by the MCP
  token.

## 10. MCP SDK role split

The two libraries are assigned by role, and the split is deliberate:

- **Serve — `mark3labs/mcp-go`.** The local gateway (`internal/mcp/local`) and
  the builtin stdio server (`internal/mcp/builtin_server`, `tingly-box
  mcp-builtin`).
- **Consume — `modelcontextprotocol/go-sdk`.** The client runtime
  (`internal/mcp/runtime`), the profile probe (`internal/server/module/mcp`), and
  the protocol harness (`internal/protocoltest`).
- **Named exception — Projects.** `projects/internal/project` serves its
  per-thread and coordinator MCP tools on go-sdk: a separate module that cannot
  import the root and is already on go-sdk.

Revisit consolidating on one SDK when the official go-sdk has closed its
dual-era/gateway issues — #1188 (version-aware schema projection for legacy
clients), #1092 (host-invokable `server/discover`), #1513/#1516 (version-era
request handling) — and ships a server-stable release.
