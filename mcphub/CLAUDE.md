# mcphub

The shared bottom layer for MCP and GitHub plumbing: its own Go module
(`github.com/tingly-dev/tingly-box/mcphub`), imported by Tingly Box (the root
module) and Projects. Design: `../.design/github-mcp.md` ("Module boundary").

- `gh`: runs the host's `gh api`; `Redact`, `ErrUnavailable`, `EscapePath`.
- `tool`: `Definition` / `Register`, schema validation, result helpers.
- `loopback`: per-key capability-URL MCP servers on 127.0.0.1.
- `github`: the built-in GitHub toolset (official tool names) and `Serve`.

# Boundary

mcphub imports no other Tingly module (`task mcphub:boundary`, also in CI as
`script/ci/checks/boundary-mcphub.sh`). When it needs host data, take an
interface or a handler from the host; never import Projects or the root module.

Host concerns (who is calling, permissions, links, credentials beyond `gh`) stay
with the host. A host that gates a tool wraps its handler before it builds the
`tool.Definition`.

Anything that may carry a credential goes through `gh.Redact` before it becomes
an error, a log line or a tool result. Repository paths that reach the API are
escaped per segment (`gh.EscapePath`) and owner/repo are validated first.
