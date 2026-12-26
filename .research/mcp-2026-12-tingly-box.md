# MCP 2026-07-28 and Skills over MCP: impact on Tingly Box

This is the second half of [mcp-2026-12.md](./mcp-2026-12.md), which covers the spec, libraries and ecosystem. It was written against origin/main at `068113c50` on 2026-12-06 and re-checked on 2026-12-12 against `088bb1267` (see [Refresh](#refresh-2026-12-12)). It is analysis and a plan only; no code was changed.

> **Read [Refresh 2026-12-22](#refresh-2026-12-22-go-libraries-and-skills) first.** The Projects server is now stateless, the pins have moved, and mcp-go gained client-side Skills support. Sections 1–4 below describe the state of 2026-12-12.

## Summary

- **The library upgrade is already done.**
  - PR #2912 moved us to **mcp-go v1.7.0** and **go-sdk v1.9.0**. Both are the latest releases and both speak 2026-07-28.
  - Our gateway server (mcp-go, stateless) already negotiates 2026-07-28. `internal/mcp/local/server_test.go` asserts this.
  - Our MCP client runtime (go-sdk) already tries 2026-07-28 first and falls back to the older handshake.
- **One real gap: the Projects tool server still negotiates 2025-11-25.**
  - This is the server every Claude Code thread connects to.
  - It uses go-sdk's *stateful* streamable handler (`NewStreamableHTTPHandler(..., nil)`), which turns down 2026-07-28 requests.
  - I checked this with a probe that reproduces exactly our wiring (go-sdk v1.9.0, details below):
    - `nil` options: a default client ends up on **2025-11-25**, with `Mcp-Session-Id`.
    - `Stateless: true`: the client gets **2026-07-28**, and clients that ask for 2025-11-25 or 2025-06-18 still connect.
  - The server relies on no session state and sends no requests to the client, so the fix is about one line plus tests.
- **Nothing we use has to move to Multi Round-Trip Requests.** No server of ours asks the client for sampling, elicitation, roots or logging, and our client handles none of them. The deprecations touch us only through the **legacy SSE client transport**, which we keep for older upstream servers.
- **Skills over MCP is possible on our side, but Claude Code would not load the skills in our threads today.**
  - Claude Code's docs list `claude -p` / Agent SDK sessions and a custom `ANTHROPIC_BASE_URL` / `ANTHROPIC_AUTH_TOKEN` as **unsupported** for MCP skills ([docs](https://code.claude.com/docs/en/mcp#where-mcp-skills-are-supported)).
  - Projects threads run `claude --print` with stream-json, through the Tingly Box gateway. Both conditions apply.
  - Serving project skills over MCP would therefore help other hosts (VS Code/Copilot, interactive Claude Code signed in to Anthropic directly), but **not our own threads** until Claude Code lifts those limits.
  - Go has no released library support yet either. go-sdk's `extensions/skills` was merged on 2026-11-27, after v1.9.0, and mcp-go has none.
- **Recommendation.**
  1. Small PR: make the Projects tool server stateless, so it speaks 2026-07-28, with a negotiation test.
  2. Give threads project skills through Claude Code's *local* skill loading, which works in `-p` mode, rather than over MCP.
  3. Add Skills over MCP once go-sdk v1.10 ships, starting with the gateway for third-party hosts. Revisit threads when Claude Code supports skills in headless and gateway sessions.

## 1. Inventory

| # | Component | Role | Library | Transport | Protocol it negotiates today | Who connects |
|---|---|---|---|---|---|---|
| A | **Projects tool server** (`projects/internal/project/session_tools_mcp.go`, `tool_server.go`) | Server | go-sdk v1.9.0 (`projects/go.mod`) | Streamable HTTP on a loopback listener. Each thread gets a private capability URL (`/<random-hex>`), written into a `--mcp-config` file as `type: http` | **2025-11-25** for a client offering 2026-07-28, because the handler is stateful; older clients get their own version. Probe below | The Claude Code process of each thread or coordinator |
| B | **MCP gateway** (`internal/mcp/local/server.go`, `transport.go`), at `/api/v1/mcp/:client_name` (POST and GET) | Server (aggregator) | mcp-go v1.7.0 (root `go.mod`) | Streamable HTTP, `WithStateLess(true)`, MCP-token bearer auth | **2026-07-28**; the test `TestMCPServer_NegotiatesStatelessCore` asserts it | Claude Code launches with a profile (`internal/agent/cc_mcp.go` writes the `--mcp-config` with `Authorization: Bearer <MCP token>`), and any external client |
| C | **Built-in web tools** (`internal/mcp/builtin_server`, `tingly-box mcp-builtin`) | Server | mcp-go v1.7.0 | stdio | Whatever the client offers. Our runtime client (D) offers 2026-07-28, and mcp-go v1.7.0 implements `server/discover` | Our own runtime (D), which spawns it as a stdio child |
| D | **MCP runtime** (`internal/mcp/runtime/session.go`, `source_*.go`) | Client | go-sdk v1.9.0 | `CommandTransport` (stdio), `StreamableClientTransport` (http, `DisableStandaloneSSE`), `SSEClientTransport` (legacy SSE) | Tries 2026-07-28 with `server/discover`, then falls back to an `initialize` at 2025-11-25 (go-sdk default, `client.go:309-376`) | Upstream MCP sources the user configures, plus C |
| E | **Route probe** (`internal/server/module/mcp/probe.go`) | Client | go-sdk v1.9.0 | Streamable HTTP against B | 2026-07-28 | The UI's "check" button |

Things that are not MCP:
- `remote/`, `imbot/`, `agentboot/` and `agentskills/` speak no MCP. `agentboot` only passes `--mcp-config` paths to the CLI.
- The frontend has no MCP SDK; no `package.json` names `@modelcontextprotocol/*`.
- `libs/` holds only the OpenAI, Anthropic and Gemini SDKs, with no vendored or forked MCP code.

What we use from MCP:
- **Server side.** Tools only.
  - Projects offers about 25 tools; 2 have an `OutputSchema` (`send_file`, `start_thread`), and none have annotations.
  - The gateway passes through upstream `outputSchema` and `annotations`.
  - Neither server uses resources, prompts, sampling, elicitation, roots, logging, progress, tasks or `list_changed`.
- **Client side.** Tools only: `tools/list` and `tools/call`. The SSE health check calls `ListTools`, not `ping`. No handlers for sampling, elicitation or roots.

### Probe: what the Projects server's wiring negotiates

The probe is a throwaway program using go-sdk v1.9.0 in a scratch directory, not in the repo. The server is built like Projects': `mcp.NewServer` plus `NewStreamableHTTPHandler(..., opts)`. The client is the go-sdk client.

| Handler options | Client asks for | Negotiated | `Mcp-Session-Id` seen |
|---|---|---|---|
| `nil` (today) | default (2026-07-28) | **2025-11-25** | yes |
| `nil` | 2025-11-25 / 2025-06-18 | same as asked | yes |
| `Stateless: true` | default (2026-07-28) | **2026-07-28** | no |
| `Stateless: true` | 2025-11-25 / 2025-06-18 | same as asked | no |

The go-sdk source explains why: a stateful handler rejects new-protocol requests with "this server is stateful; set StreamableHTTPOptions.Stateless = true to accept it" (`mcp/streamable.go:1685-1711` in v1.9.0).

Claude Code's v2 runtime handles this rejection by falling back, so threads work today, but on the older revision.

## 2. Upgrading to 2026-07-28: changes per component

| Component | Library | Stateless / sessions | Requests from server to client | Transport | Old clients | Work | Risk |
|---|---|---|---|---|---|---|---|
| **A. Projects tool server** | No bump needed | **Set `StreamableHTTPOptions{Stateless: true}`** (see note 1) | None used | Already streamable HTTP | `Stateless: true` still serves 2025-11-25 and 2025-06-18 (probe) | XS | Low to medium (see note 2) |
| **B. Gateway** | No bump needed | Already stateless | None | Streamable HTTP. A GET on the endpoint is kept "for compatibility" (see note 3) | mcp-go keeps the older revisions | none | Low |
| **C. Built-in stdio** | No bump | n/a (stdio) | None | stdio | n/a | none | Low |
| **D. Runtime client** | No bump | The client already handles both protocols | No handlers registered | SSE client transport kept (see note 4) | Fallback is automatic | S (see note 5) | Medium (see note 5) |
| **E. Probe** | No bump | n/a | n/a | n/a | n/a | none | n/a |

1. **Why A can go stateless.**
   - Thread identity is the capability URL path, not the MCP session.
   - Coordinator state (`coordinatorToolTurn`) lives outside the SDK session.
   - Handlers never touch `req.Session`.
   - In stateless mode a 2026-07-28 request comes with its capabilities in `_meta`, and the SDK builds a fresh session for each request.
2. **Risk for A.** Claude Code's behaviour changes on the new revision:
   - It advertises the tasks extension.
   - It caches list results for `ttlMs`.
   - It can no longer receive server-initiated messages.

   We send none of those today. Verify with a real CLI run, using the scripted-model recipe in project memory, and with a negotiation test in `projects/internal/project`.
3. **The gateway's GET endpoint.** In 2026-07-28 the GET stream is replaced by `subscriptions/listen`. Keeping GET is harmless.
4. **Legacy SSE in D.** HTTP+SSE is deprecated, and removal is possible from the first revision on or after 2027-07-28. We still need it for older upstream servers. Mark it as legacy in the source UI, and default new sources to streamable HTTP.
5. **Work and risk for D: three things to check on the go-sdk client.**
   - The `ListTools` health check (`source_sse.go`, `source_http.go`). On 2026-07-28 the client may answer `ListTools` from its **TTL cache** (SEP-2549 says results "may be served from a client-side TTL cache"), so a dead upstream could look healthy until the TTL runs out. Probe with a call that bypasses the cache, or accept the TTL.
   - `structuredContent` numbers decode as `json.Number` since v1.9.0 (`content_conv.go`). The `MCPGODEBUG` opt-out is removed in v1.11.
   - The HTTP client no longer follows cross-origin redirects.

**Library bumps after this.**
- go-sdk v1.10 removes two older `MCPGODEBUG` flags (`plaintextstatefulrejection`, `blockingcancelnotify`), and v1.11 removes the v1.9 ones. We set none of these flags. Read each release's notes and run the cross-SDK fixture tests in `internal/mcp/runtime` and `internal/protocoltest`.
- Two Go MCP stacks (mcp-go for B and C, go-sdk for A, D and E) means two release trains. A later step could move B and C to go-sdk, which is Tier 1 and the only one with a Skills extension, to get down to one stack. That is medium work and not urgent; the cross-SDK tests already guard interop.

**Staged order.**
1. A goes stateless, with a negotiation test. Then a real Claude Code run against a thread.
2. In D, check the health check against TTL caching, and label SSE sources as legacy.
3. Optional and independent: Projects tool annotations (`readOnlyHint` on `get_thread`, `list_threads`, `read_conversation`, `schedule_list`) and more `OutputSchema`s.
4. Later: consolidate B and C onto go-sdk, if we want gateway skills (section 3) or a single library.

## 3. Skills over MCP for Tingly Box

### What we have today

- **Project skills.** These are `SKILL.md` files under the project data dir, `<project>/.agents/skills/<name>/SKILL.md`. They are parsed by `agentskills`, edited in the composer and stored by `Layout.SaveProjectSkills`. `.claude/skills` and `.claude/commands` are also read for compatibility.
  - They work as **composer commands**: Projects expands `/name args` into prompt text (`expandCustomCommand`) before Claude Code sees it.
  - So the *model* cannot discover or invoke a project skill on its own, and supporting files are not delivered.
- **User skills.** The thread sandbox mounts the user's `~/.claude/{CLAUDE.md,skills,agents,commands}` read-only (`sandbox.go:243-246`), so Claude Code's own skill loading sees them.
- **Skill library in Tingly Box.** `/api/v2/skill-locations` and `afk/skill` scan skills from several agents' directories.

### What the extension would give us

The extension is `io.modelcontextprotocol/skills`; see the [spec](https://modelcontextprotocol.io/extensions/skills/overview).
- The server advertises the extension and answers `skills/list`, which returns frontmatter plus a manifest of files with SHA-256 digests and sizes, and `skills/get`.
- Files are served as resources such as `skill://<name>/SKILL.md`.
- The host loads a skill lazily, verifies digests and asks for approval.
- In Claude Code, server skills show up as `/<server>:<skill>`. With the `tingly-projects` server name that would be `/tingly-projects:<skill>`.
- Approval is per version: "Allow this version" holds until the files change. Rules such as `Skill(mcp__tingly-projects__*)` can deny, ask or allow.
- The `allow` rule does not apply to `.mcp.json` servers. Whether it applies to `--mcp-config` servers is UNVERIFIED.

### The blocker: Claude Code does not load MCP skills in our launch modes

From [Where MCP skills are supported](https://code.claude.com/docs/en/mcp#where-mcp-skills-are-supported):
- MCP skills need Claude Code v2.1.331 or later.
- They need a direct connection to Anthropic with feature-flag fetching on.
- They are **not supported** in `claude -p` or Agent SDK sessions, or with a custom `ANTHROPIC_BASE_URL`, `apiKeyHelper` or `ANTHROPIC_AUTH_TOKEN`.

Our launches hit both conditions:
- Projects threads run `claude --print` with stream-json (`agentboot/claude/driver.go:289-295`).
- They get `ANTHROPIC_BASE_URL` pointing at the Tingly Box gateway (`projects/internal/server/module/settings/settings.go:163`).
- Tingly Box's own Claude Code profiles also set `ANTHROPIC_BASE_URL` and `ANTHROPIC_AUTH_TOKEN` (`internal/agent/cc_settings.go:154`).

So **serving project skills from our MCP server would not reach our own threads today**. This is a Claude Code restriction, not ours, and it is documented as current behaviour; it may change.

### Implementation options, once it is worth doing

| Option | How | Work | Risk |
|---|---|---|---|
| a. Pin go-sdk `main` | Use `extensions/skills` (`skills.Add` / `AddHandlers`, merged 2026-11-27 in [go-sdk#1238](https://github.com/modelcontextprotocol/go-sdk/pull/1238)). It depends on `mcp.AddReceivingCustomRequestHandler`, which is not in v1.9.0 | S | An untagged pseudo-version in two `go.mod`s; the API may still change before v1.10 |
| b. **Wait for go-sdk v1.10** | Same code against a tagged release. v1.7, v1.8 and v1.9 came 6–10 weeks apart, so roughly Jan–Feb 2027 (a guess) | S once it is out | Low |
| c. Write it ourselves on v1.9.0 | v1.9.0 rejects unknown methods in `checkRequest` before any middleware runs, so `skills/list` and `skills/get` would have to be caught at the HTTP layer in `serveHTTP`, only for stateless 2026-07-28 POSTs. The extension is advertised with `ServerOptions.Capabilities.AddExtension(...)`, and skill files are registered with `srv.AddResource` | M | A shim around the SDK's wire handling. Throwaway once (b) lands |
| d. Gateway (B) on mcp-go | mcp-go v1.7.0 has no Skills support. It needs a custom-method hook or a move to go-sdk | M–L | Two stacks diverge further |

### How it would fit with today's skill handling

- **It complements composer commands; it does not replace them.**
  - Composer `/name` expansion keeps working for every launch mode.
  - Skills over MCP adds discovery by the model, supporting files and versioned approval, for hosts that support it.
- **For our own threads**, the path that works today is Claude Code's *local* skill loading, which does work with `-p` and the gateway: make the project's `.agents/skills` visible to the thread's Claude Code as skills.
  - The exact mechanism needs checking: a read-only mount into a skills directory Claude Code scans, or a generated plugin directory.
  - This would also let the model invoke project skills by itself, with no protocol change.
- **For third-party hosts** (VS Code/Copilot, interactive Claude Code signed in to Anthropic, other agents), serving skills from the gateway (B) is where Skills over MCP adds value. It could expose the Tingly Box skill library and the project skills to any client that holds the MCP token. Approval and security scanning are the host's job.

## 4. Recommendation

1. **Minimal first PR, about 1 day.**
   - In `session_tools_mcp.go`, change `NewStreamableHTTPHandler(..., nil)` to `&mcp.StreamableHTTPOptions{Stateless: true}`.
   - Add a test in `projects/internal/project` asserting that a go-sdk client negotiates 2026-07-28, that a 2025-11-25 client still connects, and that tools list and call on both.
   - Verify with one real Claude Code thread, using the scripted-model recipe.
2. **Next, small.**
   - Runtime client: check whether the `ListTools` health check is defeated by the 2026-07-28 TTL cache, and fix it if so.
   - Label SSE sources as legacy (deprecated) in the source form.
   - Optional: `readOnlyHint` and other annotations, and more `OutputSchema`s on Projects tools.
3. **Project skills for threads, medium.** Expose `.agents/skills` to the thread's Claude Code through local skill loading, so the model can use them. This is independent of MCP and works now. It needs its own design note (`.design/custom-composer-commands.md` v4).
4. **Skills over MCP, after go-sdk v1.10.**
   - First on the gateway (B). That means moving B to go-sdk or adding the methods there, serving the skill library to external hosts.
   - Then on the Projects server (A) if Claude Code starts supporting MCP skills in `-p` and custom-base-URL sessions.
   - Don't pin go-sdk `main` or hand-roll the methods just for this; today no client of ours could use them.

## Verification

- **Reading the code.**
  - Every MCP import: `grep` for `mark3labs/mcp-go` and `modelcontextprotocol/go-sdk` across all modules, plus `--mcp-config` and `mcpServers` writers.
  - The wiring in `session_tools_mcp.go`, `tool_server.go`, `internal/mcp/local/server.go`, `transport.go`, `runtime/session.go`, `cc_mcp.go`, `agentboot/claude/driver.go` and `sandbox.go`.
  - The go-sdk v1.9.0 sources from the module cache: `client.go` `Connect`, `streamable.go`'s stateful rejection, `server.go`'s method gating, and `Ping` being refused on the new protocol.
- **Tests run.**
  - `GOWORK=off go test ./internal/project/ -run 'SessionTools|MCP'` in `projects/` passes.
  - The negotiation probe in the table above, built against go-sdk v1.9.0 in a scratch directory.
- **Not run.**
  - `internal/mcp/local`, because the root module needs the `libs/` submodules. I relied on the existing assertion in `server_test.go`.
  - A real Claude Code run against a stateless Projects server.
- **Web sources.**
  - The Claude Code limits come from [code.claude.com/docs/en/mcp](https://code.claude.com/docs/en/mcp), fetched 2026-12-06.
  - go-sdk skills timing comes from the GitHub commits API for `extensions/skills` (#1238, 2026-11-27) and the v1.9.0 module contents.

## Refresh (2026-12-12)

Re-checked against origin/main `088bb1267` (109 commits ahead of this branch) and the official sources.

| Item | Result |
|---|---|
| Projects tool server | **Unchanged and still stateful.** `session_tools_mcp.go` on origin/main still calls `NewStreamableHTTPHandler(..., nil)`, so the one-line `Stateless: true` PR is still the first step |
| Pins on origin/main | Still mcp-go v1.7.0 and go-sdk v1.9.0 in the root and `projects` modules. The only `go.mod` change on main is an unrelated `weixin` bump |
| New MCP code on main | PR #3143 added an **in-process MCP source** (`internal/mcp/runtime/source_inprocess.go`, transport `inprocess`) with a built-in Images source (`image_generate`, `image_edit`). It is a Go-handler tool source behind the same runtime and gateway profiles, so it needs no protocol work and adds no new library use |
| Library releases since 2026-12-06 | go-sdk **v1.9.1** (2026-12-07) and mcp-go **v1.8.0 / v1.9.0**. See the refresh log in the first doc |
| Does go-sdk v1.9.1 matter to us? | It fixes typed `mcp.AddTool` handlers that got `3.0` or `1e2` for an integer argument. Projects registers tools with the low-level `Server.AddTool` and a raw handler (no generic `AddTool` anywhere in non-test code), so I believe we were not affected. Bumping to v1.9.1 is still cheap and can ride with the stateless PR. This is a reading of the code, not a test |
| mcp-go v1.7.0 to v1.9.0 | Server and transport fixes, so worth taking for the gateway and the stdio server, with the cross-SDK tests. I did not build against it |
| Skills over MCP | **The blocker stands.** Claude Code's docs still list `claude -p`, the Agent SDK, a custom `ANTHROPIC_BASE_URL` and `ANTHROPIC_AUTH_TOKEN` as unsupported. go-sdk has no v1.10 tag yet, so skills are still only on `main` |
| Plan | Unchanged. First PR: stateless handler plus a negotiation test, optionally with the go-sdk v1.9.1 bump |

## Refresh (2026-12-22): Go libraries and Skills

Checked against origin/main `4e157bac3`. Main pins go-sdk **v1.9.1** and mcp-go **v1.9.0**, and the Projects tool server is stateless (PR #3152), so step 1 of section 4 is done.

### Answer: does Go support Skills over MCP now?

| Library | Latest release | Skills in a release? | Server side | Client side |
|---|---|---|---|---|
| go-sdk | [v1.9.1](https://github.com/modelcontextprotocol/go-sdk/releases/tag/v1.9.1), 2026-12-07 | **No.** `extensions/skills` is still only on `main` ([#1238](https://github.com/modelcontextprotocol/go-sdk/pull/1238), 2026-11-27). No v1.10 tag, pre-release or milestone | on `main` | on `main` |
| mcp-go | [v1.10.0](https://github.com/mark3labs/mcp-go/releases/tag/v1.10.0), 2026-12-16 | **Client only** ([#1434](https://github.com/mark3labs/mcp-go/pull/1434)) | **none** | yes |

**go-sdk `main`** (read at `508fb6849e4c`, 2026-12-18). The package comment says it implements the **Beta** specification.

- Server: `skills.Add(server, []*skills.Skill, opts)` for a static catalog, or `skills.AddHandlers(server, &skills.Handlers{List, Get, ReadDirectory}, opts)` for a per-request one. The caller declares the capability (`caps.AddExtension(skills.ExtensionID, nil)`) and registers file content with `Server.AddResource` / `AddResourceTemplate`.
- Client: `skills.AddMethods(client)` before connecting, then `ListPage`, `List`, `Get`, `ReadDirectory`, and `VerifySkillMD` / `VerifyResource` for digests.
- Bug [#1617](https://github.com/modelcontextprotocol/go-sdk/issues/1617) (`VerifySkillMD` dropped the final newline of a YAML block scalar) was fixed on `main` in #1620 (2026-12-22), still unreleased.

**mcp-go v1.10.0** ([PR #1434](https://github.com/mark3labs/mcp-go/pull/1434) says "client support only; server-side skill hosting is not included").

- Client: `ListSkills`, `ListSkillsByPage`, `IterSkills`, `GetSkill`, `ReadSkillResource`, plus types and entry validation in `mcp/skills.go`. It does not verify digests.
- Server: `server.WithExtensions` can advertise the capability, but I found no `skills/list` / `skills/get` handling and no API to register a custom method.

### Status of the extension

- `io.modelcontextprotocol/skills` is an **official extension at the Beta stage**, "destination not yet stated" ([extensions overview](https://modelcontextprotocol.io/extensions/overview)). It is neither experimental nor stable: Beta may still make breaking changes, which are expected to be rare.
- [SEP-2640](https://modelcontextprotocol.io/seps/2640-skills-extension) is Final. The spec is in [ext-skills](https://github.com/modelcontextprotocol/ext-skills), release v0.1.0 (2026-11-20).
- It is not part of the core spec. The current revision is still 2026-07-28, and the [draft changelog](https://modelcontextprotocol.io/specification/draft/changelog) does not mention skills.

### Claude Code

- "Skills from MCP servers are now generally available" since **v2.1.353** (2026-12-18, [changelog](https://code.claude.com/docs/en/changelog)).
- The [support list](https://code.claude.com/docs/en/mcp#where-mcp-skills-are-supported) still names these as **not supported**: `claude -p`, GitHub Actions and the Agent SDK; a custom `ANTHROPIC_BASE_URL`, `apiKeyHelper` or `ANTHROPIC_AUTH_TOKEN`. It also lists `claude.ai` project threads and some `remote-control` and cloud cases.
- It also needs a Fable model, or Opus 4.8, Sonnet 5, Haiku 5.5 or later.

**Probe.** A go-sdk `main` server (stateless, one static skill, one tool) on loopback, with `claude -p hi --mcp-config … --strict-mcp-config`, isolated `HOME`, `DISABLE_AUTOUPDATER=1`.

| Claude Code | Setup | Requests received |
|---|---|---|
| 2.1.337 and 2.1.355 | custom `ANTHROPIC_BASE_URL` + `ANTHROPIC_AUTH_TOKEN` (dead endpoint) | `server/discover`, `resources/list`, `tools/list`. **No `skills/list`** |
| 2.1.337 and 2.1.355 | default endpoint, not logged in | same, **no `skills/list`** |

- A mcp-go v1.10.0 client against the same server negotiated 2026-07-28, listed the skill and read its `SKILL.md`, so the server does serve skills.
- The probe cannot separate the causes, since every run used `-p`. An interactive session with a custom base URL, and a supported positive case (interactive, signed in to Anthropic), were **not run**; those rest on the docs.
- `ReadMcpResourceTool` is present in `-p`, so a model can read a `skill://` file as a plain resource if told to. That is not skill loading: no listing in the skills menu and no skill approval. I did not test a model doing it.

### What it means for Tingly Box

None of our servers serves skills today, and none of our own sessions would load them.

| Server | Library | Can serve skills now? | What it would take |
|---|---|---|---|
| Projects tool server | go-sdk v1.9.1 | No | go-sdk with `extensions/skills`. Threads still would not load them (`-p` and gateway) |
| Gateway `/api/v1/mcp/:client_name` | mcp-go v1.9.0, tools only | No. Bumping to v1.10.0 does not help (no server side) | Move this server to go-sdk, or wait for mcp-go server support |
| `mcp-builtin` | mcp-go v1.9.0, stdio | No | Nothing: its only consumer is our own runtime |

The one case that would work once a server serves skills: a user who connects an **interactive** Claude Code (signed in to Anthropic, no custom base URL), or another supporting host, to our gateway. Tingly Box's own Claude Code profiles set a base URL, so they are excluded.

**Actions.**

1. **No dependency upgrade for skills now.** mcp-go v1.10.0 is an optional routine bump, not needed for this.
2. **Threads:** keep using local skill loading (step 3 of section 4).
3. **Gateway skills:** wait for a tagged go-sdk release that contains `extensions/skills`, and do it only if serving external hosts is wanted. I have no release date; section 3's Jan–Feb 2027 estimate is a guess from past cadence.
4. **Re-check** when go-sdk v1.10 ships, or when Claude Code's support list drops `-p` and custom base URLs.

### Re-check (2026-12-26)

Nothing material changed since 2026-12-22. go-sdk latest is still v1.9.1 (skills only on `main`; one more fix, #1620), mcp-go still v1.10.0 (client only), main still pins go-sdk v1.9.1 / mcp-go v1.9.0. Claude Code is at 2.1.358 and the "Where MCP skills are supported" section is unchanged: `-p`, the Agent SDK and a custom `ANTHROPIC_BASE_URL` / `ANTHROPIC_AUTH_TOKEN` are still unsupported. The extension is still Beta, "destination not yet stated".

### How to ship guidance without Skills over MCP

Before the extension, and still today for any host that does not load MCP skills, a server gives the model guidance through these. Claude Code facts are from [its MCP docs](https://code.claude.com/docs/en/mcp), fetched 2026-12-22.

| Mechanism | Who triggers it | Fit |
|---|---|---|
| Server `instructions` (returned at connect) | Automatic, in context from the start | Short overview: when to use the server, call order. Claude Code cuts it at 4,096 characters by default |
| Tool `description` | Model, when it sees the tool | Per-tool usage; same 4,096 limit for tools that load upfront |
| MCP prompts (`prompts/list`, `prompts/get`) | The user: `/server:prompt` or `/mcp__server__prompt` | A set of ready-made, parameterised guide prompts |
| MCP resources | The user, or the model through `ReadMcpResourceTool` | Long reference text |
| `list_guides` / `read_guide` tools | The model, on demand | Model-discovered guidance with no skills support (what FastMCP's Skill Drop does as a fallback). No digests or approval |
| Client-side files (`CLAUDE.md`, local skills, plugins) | Host | Not delivered over MCP |

**Probe (2026-12-22, Claude Code 2.1.337, `-p`, custom base URL, go-sdk `main` server, request captured by a stub endpoint).** The server's `instructions` text appeared in the request to the model. The server's prompt was listed as `/mcp__probe__review`, and running it put its text into the request. So in our launch mode prompts and instructions work and skills do not.

**Ours today.** Thread guidance is injected with `--append-system-prompt` (`projects/internal/project/threads.go:1229`). I found no MCP `instructions` or prompts set on our servers in `projects/internal/project` or `internal/mcp`, so an external client connected to the gateway gets none. A small, independent option: set `instructions` on the gateway and Projects servers, and serve a few guide prompts. It works in every mode, including ours.
