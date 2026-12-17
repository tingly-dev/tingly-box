# Advisor MCP: a second-model review as a built-in MCP tool

> Status: **built** (2026-12-17). Replaces the gateway-injected Advisor
> (Server Tool) described in older revisions of `server-tool.md`, `tools.md` §4
> and `rule-flags.md`. Fixes #3262. Builds on `mcp.md` (sources, profiles, the
> MCP endpoint) and follows the shape of `image-mcp.md`.

## 1. Why it changed

The Advisor used to be a Server Tool: a `coretool.VirtualTool` the gateway
injected into model requests when a rule's internal `advisor` flag named a
consultation model. It read the whole conversation (only the gateway sees it),
asked a second model, and returned the advice into the tool loop. That design
left a long tail of special cases: an `advisor` transport, a source record with
an `advisor` settings block and no transport, a one-time migration to delete
it, a loopback header and recursion depth, a per-request quota context, a
session store, a system-prompt append, native-advisor detection, and an
`advisor` rule flag that no UI ever wrote.

Old configs could keep that source record after the migration had run (for
example when an older binary rewrote it). Validation then read it as a stdio
source without a command, and every MCP write — including switching any
built-in tool on or off — failed with `source advisor requires a command`
(#3262). The fix is to stop treating the Advisor as special.

## 2. Shape

**D1. One built-in MCP source, `advisor`, with one tool, `advisor`.** It is an
ordinary MCP source like `images`: listed on MCP Tools as "Runs inside Tingly
Box", off by default (every call is a paid upstream request), reached only
through an MCP profile. Client name in Claude Code: `mcp__tb__advisor__advisor`.

**D2. In process.** Transport `inprocess`, `Origin: builtin`, registered with
`RegisterInProcessSource` (`internal/server/advisor_mcp.go`). The tool lives in
`internal/mcp/advisortools`.

**D3. The agent sends the context.** An MCP tool only sees its arguments, so the
tool takes `question` (required), `context` (optional: the task, what was tried
and seen, the current plan or result) and `model` (optional). The description
tells the agent the reviewer sees only what it sends. This loses the old
"whole conversation is forwarded automatically" behaviour; it gains the
agent's own permission system and transcript, and works for any MCP client.

**D4. Through the gateway's own chat route.** A call is dispatched in process to
`POST /tingly/openai/v1/chat/completions` with the model token, so rule
routing, load balancing, vendor adapters and usage tracking are the HTTP
route's. `model` must be the request model of an active `openai`-scenario rule;
with a wildcard rule (`*`, the only pattern the gateway matches) any name is
accepted. Omitted, the first non-wildcard model is used. An
unknown or missing model returns an error that lists the models, so the agent
can retry. No rule at all returns an error telling the user to add one.
Answers are capped at 4096 tokens; a call times out after 180 s.

## 3. Configuration

Only the wiring is managed. `RegisterBuiltinTools` → `registerBuiltinAdvisor`
rewrites the `advisor` record on every boot: `Origin: builtin`,
`Transport: inprocess`, `Visibility: client`, no command/args/endpoint. A record
that was not already this source (the retired gateway Advisor's) starts fresh:
off, with no tool policies, because its old switch meant something else. The
user's switch, name and tool policies on a current record are kept.

Validation accepts `inprocess` for `images` and `advisor` only. There is no
`advisor` transport and no `advisor` rule flag any more; a stored rule flag of
that name is ignored.

## 4. What was removed

- Gateway side: the advisor virtual tool and its servertool provider and hook,
  `RuleFlags.AdvisorService`, `typ.AdvisorConfig`, the advisor system-prompt
  append, loopback header (`X-Tingly-Advisor-Depth`) and transform flags,
  native-advisor detection, the per-request quota/depth context, the session
  store, and the `advisor` → `builtin` name remapping.
- Runtime special cases for the `advisor` transport (factory, lifecycle,
  routing, catalog, descriptors, env-ref checks, tool classification).
- Frontend: `AdvisorSettings`, the Advisor branches of the MCP Tools card and
  drawer, and the Server Tools page (it listed only the Advisor);
  `/mcp/server-tools` and `/tools/servertool` redirect to `/mcp/tools`.

The servertool pipeline itself stays for other server-visible virtual tools
(`WithServertoolProviders`, e.g. the harness's echo provider).
