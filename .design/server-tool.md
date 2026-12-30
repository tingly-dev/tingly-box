# Server Tool: server-provided built-in tools

> Canonical definition of the **Server Tool** concept. It is independent of
> rule flags and of MCP. The implementation map is `mcp.md` §1/§3, the Tools IA
> is `tools.md`, and the Web Tool details are in `webtool.md` and
> `arch/web-server-tools-arch.md`.

## Definition

A **Server Tool** is a built-in capability that Tingly Box (the server) provides
and executes on the gateway request path: it is injected into the model request,
the gateway runs the call, and the tool definition and its call/result blocks are
stripped from the client stream. The client does not connect it, configure a
source for it, or approve each call.

Being a Server Tool is independent of:

- **Rule flags.** How a request selects a Server Tool is a flag concern (for
  example `web_tool`). A Server Tool does not
  have to be flag-driven, and something is not a Server Tool because a flag
  names it.
- **MCP.** A connected MCP exposes ordinary tools through a profile endpoint; a
  Server Tool is never a connection, a source (`usage.gateway` only), or a
  profile entry. The two can share a binary or backend, but the concepts stay
  separate.

The old **Server Tools page and its source-based configuration** are retired;
the concept itself is not. In code, a Server Tool is a virtual tool with
`Visibility: ToolVisibilityServer`, executed by `internal/protocolserver/servertool`.

## Taxonomy

### Advisor (no longer a Server Tool)

The Advisor was a Server Tool until 2026-12-17. It is now the built-in
in-process `advisor` MCP source, reached through an MCP profile like Images;
the agent sends the context it wants reviewed (`advisor-mcp.md`). The `advisor`
rule flag and the gateway path are gone.

### Web Tool

- `mcp_web_search` / `mcp_web_fetch`, implemented by the `server-webtools`
  source over the `internal/webtools` backends (DeepSeek / Serper / Keenable /
  DuckDuckGo / Jina).
- Selection: the rule's `web_tool` flag (else the agent's Web Tool toggle,
  else off); there is no global switch.
- Details live in `webtool.md` (rule-flag semantics, per-tool rows, keys) and
  `arch/web-server-tools-arch.md` (backend layout, `mcp-builtin` adapter). They
  are not duplicated here.

## Boundaries

- **Connected MCP tools** are ordinary MCP, reached through an access profile;
  they are not Server Tools and never make the gateway request path active.
- The **`webtools` MCP source** is ordinary MCP too (profiles, own switches).
  Only the `server-webtools` implementation is the Web Tool Server Tool.
- A **profile endpoint** exposes ordinary client tools to an agent; Server
  Tools never appear there.
