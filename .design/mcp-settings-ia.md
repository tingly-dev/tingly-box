# MCP / Server Tools settings IA: configuration vs enablement

> Status: **implemented** (2026-12-02, stages 1–5; see §9 for what shipped
> and the two optional items deferred). Fork chosen by the coordinator: per-card
> **Configuration** vs **Enabled** zones (the earlier "Option B"). Server Tools
> stay **global-only**; connected MCP keeps **profile narrowing**. Related:
> `mcp-profiles.md` (the model), `mcp-tool-groups.md` (the group layout),
> `claude-profile-mcp.md` (`mcp_profile`), `arch/web-server-tools-arch.md`
> (Server Tool semantics), `ux-principles.md` §1/§3/§4.

## 1. Problem

The setting surface conflates three orthogonal things on the same cards and in
the same drawer:

1. **Configuration** — what a server is and how it connects (endpoint, command,
   args, cwd, env, headers, proxy; the Serper key / Jina for web tools; the
   Advisor model).
2. **Enablement** — whether it runs, at several scopes.
3. **Precedence** — how the scopes combine, which is shown nowhere.

Today (`frontend/src/pages/mcp/`):

- The **config drawer** (`MCPSourceDrawer` → `MCPSourceWorkspace`) is the place
  you edit a server, yet it also holds the connection on/off switch
  (`MCPSourceWorkspace.tsx:94-104`) and a full copy of the tool switches
  (`:176-197`).
- The **Server Tools card** subtitle says "Configure each service and enable its
  tools" (`MCPServerToolsPage.tsx:30-33`), and the card shows the configured
  service (key / model) and the tool switches together. Enabling a built-in tool
  also silently flips `source.enabled` on (`toolPresentation.ts:36-40,50-54`).
- The **MCP Tools card** shows config summary (target, missing key) and the
  global group/tool switches together (`MCPToolsPanel.tsx:82-209`).
- **No surface states the rule** that a profile can only narrow what is globally
  on.

This is a `ux-principles.md` **§4** (orthogonal axes must be split) and **§3**
(one word, one meaning) violation, and it does not answer the user's question
**§1** ("what is it" vs "is it on, and where").

## 2. The enablement model (the thing the UI must show)

There are two orthogonal scopes for **connected MCP**, and one for **Server
Tools**. The composition is an AND-gate; a profile never widens. The `mcp`
experimental flag's **Global vs Claude Code** scope is detailed in §10 (model A,
proposed, connected MCP only); Server Tools / Web Tool use an override-based
scope model in §11.

```
Connected MCP — tool effective in an MCP profile and for a Claude Code profile:

  exposed(tool, mcpProfile) =
       master_execution_on                  (global experimental gate, `_global` mcp flag)
   AND source.enabled != false              (connection on)              ┐ GLOBAL GATE
   AND tool_policies[name].enabled != false (tool on)                    ┘ (blocks all profiles)
   AND mcpProfile contains it (custom) / not an off-exception (default)  ┐ PROFILE NARROWS
   AND mcpProfile.tools[name].enabled != false (in-profile switch)       ┘ (never widens)
   AND (GitHub) repo scope allows the call

  A Claude Code profile only receives whichever MCP profile its
  `ProfileMeta.MCPProfile` (mcp_profile) selects — or none.

Server Tools — Advisor / Search / Fetch (gateway-injected, NO MCP profile, NO master gate):

  injected(tool) = tool_policies[name].enabled != false AND ready(config: Serper key / model)
```

Consequences to encode in copy:

- **Global is a gate; a profile narrows.** A tool switched off globally is
  *un-enableable* in every profile (shown greyed with a reason, already partly
  done via `globallyOff` in `MCPProfilesPage.tsx:313-329`).
- **Server Tools have no profile.** Their only switch is global; the experimental
  MCP gate does not govern them (`MCPWorkspaceAlerts` already hides the
  "Enable MCP" banner on the Server Tools page).
- **Two different "profiles"** must never share a word: an **MCP profile** (an
  endpoint that selects tools) vs a **Claude Code profile** (a launch config whose
  `mcp_profile` picks an MCP profile). Copy always says "MCP profile".

Verified against code: `profileCandidates` filters `tool.usage.client`
(`profileState.ts:16-21`), and Server Tools have `usage.client=false`
(`claude-profile-mcp.md` §1), so Server Tools never appear in a profile; the
master gate is `ws.enabled` from `getMCPRouting().enabled`
(`useMCPWorkspace.ts:98-121`).

## 3. Surface-by-surface layout (fork B)

Every surface below keeps the existing page/route. Only the **card body** and
the **drawer contents** change; the profile page and Claude Code profile page
keep their jobs. Wireframes are ASCII; tokens follow `projects-visual.md`.

### 3.1 Server Tools page (`/mcp/server-tools`, `MCPServerToolsPage`)

```
Server Tools                                         [Refresh]
Provided and run by Tingly Box. Configure a service, then switch its tools on.
Server Tools run inside model requests, not through an MCP profile.

┌─ Advisor ───────────────────────────────── ● Ready ────────────────┐
│ CONFIGURATION                                        [Configure]    │   ← config block (no switches)
│   Consultation model   claude-sonnet                               │
│ ENABLED — global (every model request)                1 of 1 on    │   ← enabled block
│   ● advisor   Consults a second model and returns its advice  [●]  │
└────────────────────────────────────────────────────────────────────┘

┌─ Web tools (Search & Fetch) ─────────────── ● Needs key ───────────┐
│ CONFIGURATION                                        [Configure]    │
│   Serper key: not set (Search needs it) · Jina: built-in           │
│   Search queries → Serper · fetched URLs → Jina Reader            │
│ ENABLED — global (every model request)                0 of 2 on    │
│   ○ search   Web search via Serper                           [○]  │
│   ○ fetch    Fetch and read a URL via Jina                   [○]  │
└────────────────────────────────────────────────────────────────────┘
```

- **Configuration block** = `connectionSummary` output only (target, missing
  chips that open the drawer, details counts, privacy / "runs inside" context)
  plus one `[Configure]` action. No switches.
- **Enabled block** = a subheading ("Enabled — global (every model request)"),
  the group switch + "N of M on", and the tool rows with their switches. No
  connection switch (Server Tools have no connection concept in the UI).
- The invisible built-in auto-enable is kept as-is (see §7) but is not surfaced.

### 3.2 MCP Tools page (`/mcp/tools`, `MCPToolsPage` → `MCPToolsPanel`)

```
MCP Tools                                            [Refresh] [Connect tools]
Connect an MCP and configure it; then choose whether its tools run, and in which
MCP profile. A profile can narrow this list but can never turn on a tool that is
off here.                                              ← precedence legend
(Enable MCP)                                           ← existing gate banner

┌─ GitHub ──────────────────────────── Connected · preset: GitHub ──┐
│ CONFIGURATION                                        [Configure]    │
│   https://api.githubcopilot.com/mcp/    Auth headers · 1           │
│ ENABLED — global (applies before any MCP profile)                  │
│   Connection on [●]   Off turns every tool of this server off in   │
│                       every MCP profile                            │
│   Exposed by MCP profiles: 3 →   (MCP Integration, review-bot, …)  │
│   ● get_me                                                [●]      │
│   ○ issue_write                                           [○]      │
│   …                                                                 │
└────────────────────────────────────────────────────────────────────┘
```

- **Configuration block**: target, details chips, missing chips (`[Configure]`).
- **Enabled block**:
  - `Connection on` switch (moved out of the drawer) with its one-line
    consequence caption. Shown only for connected servers.
  - `Exposed by MCP profiles: N →` (connected only) — computed as the profiles
    that expose at least one tool of this source; clicking opens the profile
    page(s) (see §8 open question on direct link vs menu).
  - The existing group switch + "N of M on" and the tool rows' global switches.
- When the master gate is off, the Enabled block shows a caption
  "MCP execution is off. These switches take effect after you enable it."; the
  existing banner still offers **Enable MCP**.

### 3.3 Connection drawer (`MCPSourceDrawer` → `MCPSourceWorkspace`)

The drawer becomes **configuration only**.

| Current in the drawer | After |
|---|---|
| Connection on/off switch (`MCPSourceWorkspace.tsx:94-104`) | **moved** to the card's Enabled block (connected only) |
| Connection status / retry alert (`:105-123`) | **kept** |
| Config accordion: connection settings / web tool settings / consultation model (`:124-171`) | **kept** |
| Discovery spinner / "no tools" line (`:172-175`) | **dropped** (the card already shows this) |
| Tools group with switches + test (`:176-210`) | **removed** (tools and their switches live on the card) |
| Remove connection + confirm (`:211-236`) | **kept** |
| — | **new**: one-line hint "This panel edits configuration only. Tool switches are on the server's card." |

The `enabled` prop and `MCPToolTestDialog` wiring leave `MCPSourceWorkspace`;
`MCPSourceDrawer` stops passing `enabled`.

### 3.4 MCP profile page (`/mcp/profile/:id`, `MCPProfilesPage`) — largely unchanged

This is already the **per-profile narrowing** surface; keep it.

- Keep profile on/off, per-tool in-profile switches, group switches, add/remove.
- Keep the "globally off" greying; update its caption to reference the new
  Enabled zone ("Off globally on the MCP Tools page; a profile cannot turn it on.").
- Add: accept `?source=<id>` to highlight and scroll to that connection's group
  when arriving from the card's "Exposed by MCP profiles" link (optional, stage 3).

### 3.5 Claude Code profile (`ClaudeCodeMCPRow`) — keep the select, add a readout

- `mcp_profile` stays a Select (a *selection*, not a switch).
- Optional (stage 4): show "Effective tools: N" under the chosen profile, computed
  from `routing`, so the user sees what this Claude Code profile actually gets.

## 4. Exact precedence legend wording

Add these `mcp.workspace.*` keys (en shown; zh drafted; ru may mirror en until
translated). Keys are placeholders until implementation.

| Key | EN | ZH |
|---|---|---|
| `legendConfigVsEnabled` | "Configuration is what a server is and how it connects. Switches decide whether its tools run. A tool is used only when it is on globally here and on in the MCP profile your client picked; a profile can narrow this list but can never turn on a tool that is off here." | "「配置」说明服务器是什么、如何连接；「开关」决定其工具是否运行。工具只有在「此处全局开启」且「客户端所选 MCP Profile 内开启」时才可用；Profile 只能收窄，无法开启此处已关闭的工具。" |
| `legendServerTools` | "Server Tools run inside model requests, not through an MCP profile. Configure the service first, then switch each tool on here; these switches are global." | "服务端工具在模型请求中执行，不通过 MCP Profile 提供。先配置服务，再在此开启各工具；这些开关是全局的。" |
| `enabledZoneConnected` | "Enabled — global (applies before any MCP profile)" | "已启用 — 全局（先于任何 MCP Profile 生效）" |
| `enabledZoneServer` | "Enabled — global (every model request)" | "已启用 — 全局（每次模型请求生效）" |
| `connectionOn` | "Connection on" | "连接已开启" |
| `connectionOnHint` | "Off turns every tool of this server off in every MCP profile." | "关闭后，该服务器的所有工具在所有 MCP Profile 中都不可用。" |
| `exposedByProfiles` | "Exposed by MCP profiles: {{count}}" | "被 MCP Profile 使用：{{count}}" |
| `exposedByProfilesNone` | "Not exposed by any MCP profile yet" | "尚未被任何 MCP Profile 使用" |
| `drawerConfigOnly` | "This panel edits configuration only. Tool switches are on the server's card." | "此面板仅编辑配置；工具开关位于服务器卡片上。" |
| `globallyOff` (update) | "Off globally on the MCP Tools page; a profile cannot turn it on." | "在「MCP Tools」页已全局关闭，Profile 内无法开启。" |
| `masterGateOff` | "MCP execution is off. These switches take effect after you enable it." | "MCP 执行尚未开启；启用后这些开关才会生效。" |

## 5. Component / file impact

Frontend production (no backend change):

| File | Change |
|---|---|
| `frontend/src/pages/mcp/MCPToolsPanel.tsx` | Main restructure: Configuration block (summary only) + Enabled block; move the connection switch into the Enabled block (connected only); add the precedence legend prop and master-gate caption; add the "Exposed by MCP profiles" link; keep group/tool switches under Enabled. |
| `frontend/src/pages/mcp/MCPSourceWorkspace.tsx` | Remove the connection switch (`:94-104`), the tools group + test dialog (`:176-210`), and the `enabled` prop; add the config-only hint; keep status/retry, settings accordion, remove. |
| `frontend/src/pages/mcp/MCPSourceDrawer.tsx` | Stop passing `enabled`; drawer is config-only. |
| `frontend/src/pages/mcp/MCPServerToolsPage.tsx` | New subtitle + `legendServerTools`; Server Tools cards render global-only Enabled zone (via shared panel). |
| `frontend/src/pages/mcp/MCPToolsPage.tsx` | `legendConfigVsEnabled`; wire the "Exposed by MCP profiles" navigation; master-gate caption. |
| `frontend/src/pages/mcp/toolPresentation.ts` | Reuse `connectionSummary`; add `profilesExposingSource(config, routing, sourceId)`; annotate the built-in auto-enable coupling (kept). |
| `frontend/src/pages/mcp/MCPToolGroup.tsx` | Optional `zoneLabel` prop so the Enabled subheading reuses the group header (or the panel wraps it — decide in stage 2). |
| `frontend/src/pages/mcp/MCPToolCard.tsx` | Minor copy for "connection off / excluded" notes under the Enabled zone. |
| `frontend/src/pages/mcp/MCPProfilesPage.tsx` | Update `globallyOff` copy; optional `?source=` highlight (stage 3). |
| `frontend/src/pages/scenario/components/ClaudeCodeMCPRow.tsx` | Optional "Effective tools: N" readout (stage 4). |
| `frontend/src/i18n/locales/{en,zh,ru}/agent.ts` | Add/update the `mcp.workspace.*` keys in §4 (ru may mirror en). |

Tests to update: `frontend/src/pages/mcp/MCPToolsPanel.test.tsx`,
`MCPSourceWorkspace.test.tsx`, `ToolsPages.test.tsx` (the last asserts
"Connection on" / Server Tools copy).

Backend: **none.** Every scope already exists — `source.enabled`,
`tool_policies`, `MCPProfile.enabled`, `MCPProfileTool.enabled`,
`ProfileMeta.MCPProfile`, the `_global` `mcp` flag.

Design docs (implementation PR): link this doc from `mcp-profiles.md`; in
`mcp-tool-groups.md` resolve the "connection switch stays in the drawer" open
item (it moves to the card's Enabled zone); in `claude-profile-mcp.md` §4.4 note
`mcp_profile` selects a connected-MCP profile.

## 6. Staged implementation plan

Each stage is independently reviewable; they can land as one PR since the
feature is not shipped.

1. **Stage 1 — Drawer is configuration-only.** Remove the connection switch and
   the tools group + test from `MCPSourceWorkspace`; add the config-only hint;
   drop `enabled`. Switch use moves to the card (Stage 2 makes the card the
   only home, so land 1 and 2 together for connected servers, or in one PR).
2. **Stage 2 — Card zones.** In `MCPToolsPanel`, split every card into a
   Configuration block and an Enabled block; move `Connection on` into Enabled
   (connected only); render the tool group under "Enabled — global"; add the
   legend prop and the master-gate caption; Server Tools get the global-only
   variant.
3. **Stage 3 — Profile exposure.** Add `profilesExposingSource` and the
   "Exposed by MCP profiles: N →" link; optional `?source=` highlight on the
   profile page.
4. **Stage 4 — Copy, i18n, readouts.** Finalize en/zh/ru keys; optional
   "Effective tools: N" on the Claude Code profile row.
5. **Stage 5 — Docs + screenshots.** Update `mcp-profiles.md` /
   `mcp-tool-groups.md` / `claude-profile-mcp.md`; capture screenshots of the
   Server Tools, MCP Tools and drawer surfaces (per the UI-screenshot rule).

## 7. Migration / compatibility

- **No stored-config, API or route change.** All enablement scopes already
  exist; the design is IA + copy. The feature has not shipped
  (`mcp-profiles.md`: "no migration"), so no data migration.
- **Only behavior shift**: the connection switch and tool switches leave the
  config drawer and live on the card. Same PATCH endpoints, same values; the
  card already listed the tools, so nothing is newly hidden.
- **Keep the built-in auto-enable write** (`toolPolicyPatch` sets
  `source.enabled=true` when a built-in tool turns on). It is invisible and
  harmless for the IA; removing it is a separate backend check (does built-in
  injection require `source.enabled`?). No source change here beyond a comment.
- **Navigation is unchanged** (no new route); only the README index gains a row
  for this document.

## 8. Open questions

1. **"Exposed by profiles" click target**: direct link when exactly one profile,
   a small menu when several, or always open the MCP Integration page filtered by
   `?source=`? (Recommend: menu when >1.)
2. **Config drawer tools list**: confirm the drawer drops the tool list entirely
   (the card owns it), rather than keeping a read-only copy.
3. **Naming**: keep "MCP Tools" / "Server Tools", or rename the config list to
   "Servers" (the user's earlier phrasing). Keep for now.
4. **Master-gate caption placement**: inside the legend, or per-card in the
   Enabled block. (Recommend: per-card, since it changes whether the switches do
   anything.)
5. **Built-in auto-enable**: remove the `source.enabled` coupling once the
   backend confirms Server Tools do not require it; otherwise keep and document.

## 9. Implementation notes (2026-12-02)

Shipped on `tp/design-server-tool-config-vs-swi-4b8da2`:

- **Drawer** (`MCPSourceWorkspace` → `MCPSourceDrawer`) is configuration-only:
  the connection switch and the tool list + test left it; it shows a hint that
  switches are on the card. `enabled` left both components.
- **Card** (`MCPToolsPanel`) has a `CONFIGURATION` zone (target, details, missing
  chips, context) and an `ENABLED` zone (connection switch, "Exposed by MCP
  profiles: N" / "Not exposed…", master-gate caption, then the group switch and
  tool rows). Server Tools render the global-only variant (no connection switch,
  no exposure).
- **Legends** on both pages, plus updated subtitles and `globallyOff`.
- **i18n** keys added in en/zh/ru (parity + coverage tests pass).
- **Mock**: added a `/api/v1/mcp/routing` handler in `src/mocks/handlers.ts`
  so the pages populate in mock mode (also used for the before/after shots). The
  config + routing fixtures now model a configured `server-webtools` (DeepSeek)
  and `advisor` (model) so the Server Tools page is real in mock mode.
- Tests: `MCPToolsPanel.test` (zones, connection gate, exposure, Server Tools
  scope label + Web Tool readout) and a rewritten `MCPSourceWorkspace.test`
  (config-only); `toolPresentation.test` covers `profilesExposingSource`.
- **Web Tool readout (§11 UI)**: the Server Tools `server-webtools` card now
  shows the `Enabled · Global` scope label and one `webToolOnDemand` line
  ("Agents can also use Web Tool on demand; an agent's or rule's own selection
  overrides this."). No scenario toggle is added to the card — it stays in the
  Agent Plugins strip, and the rule subset stays in the rule editor.
  `webToolOnDemandCount` / `webToolReadiness` remain spec-only for now (no count
  source; readiness already surfaces as the missing-value chip).

Deferred (both were optional in §6/§4):

- Stage 3 `?source=<id>` highlight on the MCP profile page — the exposure link
  opens the profile page without a highlight.
- Stage 4 "Effective tools: N" readout on the Claude Code profile row.

## 10. Enablement scope: connected MCP — Global vs Claude Code (model A — proposed, not implemented)

> Status: proposal, 2026-12-02. **Connected MCP only** — this describes the
> `mcp` experimental flag (`_global OR claude_code`). Server Tools / Web Tool use
> a different, override-based model: see §11. **No backend semantics change**
> (the `mcp` flag stays an OR) and **not implemented** — the scope controls below
> are the next step, pending approval. This section is the agreed target for
> naming and layout.

### The scope is one field, not a verb

"Enabled" is the same word at every scope; the scope is a **label**, not a
different name. Retire the per-scope verbs (`Connection on`, `MCP execution`,
`Profile on`, `global gate`).

| Today | Converged |
| --- | --- |
| `Connection on` / `MCP execution` / `Profile on` / `Enabled — global` | **Enabled** + scope label |
| "global (applies before any MCP profile)" | scope: **Global** |
| — (the `claude_code` flag is not shown) | scope: **Claude Code** |
| the profile switch | scope: **MCP profile: `<name>`** |

The field stays `enabled` (source / `tool_policies`) and the `mcp` flag; no new
field, no alias.

### What the scopes mean (reads the existing flags; OR, unchanged)

Backend today: `MCPEnabled = _global.mcp OR claude_code.mcp`
(`protocol_handler.go:190-196`, `local/transport.go:39-45`). It is an OR:

- **Global on** ⇒ every scenario; the Claude Code flag is redundant.
- **Global off, Claude Code on** ⇒ Claude Code only.
- **Claude Code cannot turn OFF what Global turned on.** This is Model A's known
  limitation, kept deliberately so there is no backend change. Server Tools are
  not gated by this flag at all (`serverToolsEnabled = mcpEnabled() OR
  HasBuiltinServerTools()`; `protocol_handler.go:158-160`) — their switch is
  **Global only**.

### Effective state and greying

The card's Enabled zone keeps one primary `Enabled` switch (the Global flag) and
adds a `Claude Code` scope row. The right side shows the effective reason:

- `On (global)` — Global on; the Claude Code row is greyed: "On globally".
- `On (Claude Code only)` — Global off; the Claude Code switch can turn it on for
  that scenario.
- `Off` — both off.

```
ENABLED                                              On (global)
  [on ] Enabled   scope: Global
  [off] Enabled   scope: Claude Code   ⤷ on globally (disabled)

ENABLED                                              Off
  [off] Enabled   scope: Global
  [off] Enabled   scope: Claude Code   ⤷ turn on for Claude Code only
```

Per-profile switches on the MCP profile page carry the scope label
`MCP profile: <name>` so they never read as another global on/off.

### Exact wording (`mcp.workspace.*`; EN + ZH draft)

| Key | EN | ZH |
| --- | --- | --- |
| `scopeGlobal` | "Global" | "全局" |
| `scopeClaudeCode` | "Claude Code" | "Claude Code" |
| `scopeProfile` | "MCP profile: {{name}}" | "MCP Profile：{{name}}" |
| `enabledEffectiveGlobal` | "On (global)" | "已开启（全局）" |
| `enabledEffectiveClaudeCode` | "On (Claude Code only)" | "已开启（仅 Claude Code）" |
| `enabledEffectiveOff` | "Off" | "关闭" |
| `enabledByGlobalHint` | "On for every scenario because it is enabled globally." | "因全局已开启，对所有场景生效。" |
| `claudeCodeOnlyHint` | "Turn on here to use it for Claude Code only while it stays off globally." | "在全局关闭时，于此开启表示仅 Claude Code 可用。" |
| `legendEnablementScope` | "Enabled is one switch at every scope. Global applies to every scenario; Claude Code applies to Claude Code only, and only matters when Global is off. A scenario cannot turn off what Global turned on." | "「启用」在各作用域是同一个开关。全局对所有场景生效；Claude Code 仅对 Claude Code 生效，且只在全局关闭时有意义。场景无法关闭全局已开启的项。" |

### Naming convergence scope

This also changes the labels already shipped in §9: the card's `Connection on`
becomes `Enabled · Global`, and the "Enabled — global (…)" zone heading becomes
`Enabled · scope: Global`. Those label edits are part of the scope-control work,
not this doc-only step.

### Open (to confirm before implementing)

- The `claude_code` flag is the only scenario read today (`MCPEnabled` is written
  as `_global || claude_code`). More scenarios (codex, cursor…) need a backend
  change; out of scope for model A.
- Server Tools / Web Tool are **not** covered by this OR model: their scenario
  and rule scopes are the override model in §11.
- Whether the Claude Code row is hidden entirely when Global is on, or shown
  greyed with "On globally" (recommended: greyed, so the scope is visible).

## 11. Web Tool availability: rule > scenario > global (override, not OR)

> Status: proposal, 2026-12-02, doc-only. Authoritative runtime design is
> `.design/rule-flags.md` §4.1 (and §4.1.1 for the scenario toggle). Builtin web
> tools / Server Tools do **not** read the `mcp` experimental flag; §10 is
> connected MCP only.

Builtin web tools (`mcp_web_search`, `mcp_web_fetch`; source `server-webtools`)
are a **proxy / on-demand** capability — "config as effect": selecting enables,
clearing falls back — not a plain on/off. Availability is three scopes with
**override inheritance**, resolved per request:

| Priority | Scope | Stored as | Effect |
| --- | --- | --- | --- |
| 1 (wins) | **Rule** `web_tool` (multi-enum subset) | `RuleFlags.WebTool` | That rule's requests get exactly the selected, ready tools; can narrow what global enables |
| 2 | **Scenario** "Web Tool" quick toggle | `ScenarioFlags.WebTool` (string flag) | All rules of that scenario use all builtin web tools on demand; applies only when the rule's own `web_tool` is empty |
| 3 (default) | **Global** Server Tools switch | `server-webtools` `enabled` + `tool_policies` | Default behaviour, lowest |

- It is **override, not OR**: a rule/scenario can turn on tools that are off
  globally, and a rule can narrow tools that are on globally. Empty = inherit.
- It **ignores the `mcp` flag**: works with the experimental MCP flag off.
- All scopes are still constrained by **backend readiness** (Search needs a key /
  DeepSeek provider; Fetch none); not-ready tools are neither injected nor run.
- Execution uses a request-scoped connection (`getOrCreateSourceAllow`) for a
  globally-disabled source; persistent config is unchanged.

### UI placement (decided)

- **Global default** on the Server Tools card (`Enabled · Global`): the two tool
  switches. It is the default, not a master.
- **Scenario toggle only in the Agent top-bar Plugins strip** (already there;
  label `Web Tool`, scope `Scenario`). It is **not** duplicated on the Server
  Tools card.
- **Rule subset** stays in the rule's own Plugins / `web_tool` editor (scope
  `Rule`).

### Server Tools card readout (copy/spec)

Under the global switches the card adds one line so a global "On" is not read as
"on everywhere", mirroring "Exposed by MCP profiles":

| Key | EN | ZH |
| --- | --- | --- |
| `webToolOnDemand` | "Agents can also use Web Tool on demand; an agent's or rule's own selection overrides this." | "Agent 也可按需使用 Web Tool；Agent 或规则自身的设置会覆盖此项。" |
| `webToolOnDemandCount` | "On demand for {{count}} agent(s) or rule(s)." | "按需用于 {{count}} 个 Agent 或规则。" |
| `webToolReadiness` | "Search needs a key or DeepSeek provider; Fetch needs none." | "Search 需要密钥或 DeepSeek provider；Fetch 无需。" |

The exact count source (agents vs rules) and whether to show the count at all are
part of the UI step, not this doc.

### Naming

The same word `Enabled` at every scope; the scope is a label: `Global` /
`Scenario` / `Rule`. `Web Tool` / `web_tool` stays a literal product term (not
translated), as in `PluginFeatures.tsx`.

