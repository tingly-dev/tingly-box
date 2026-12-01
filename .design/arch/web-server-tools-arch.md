---
date: 2026-10-26
---
# Web Server Tools architecture

**Cache Level:** Sub-module
**Branch:** bugfix/fetch-search
**Baseline Hash:** 137c58e97

## Existing architecture

- `internal/mcp/builtin_server` owns Serper search / Jina Reader fetch, served by `mcp-builtin` over stdio; hosted DeepSeek Search/Fetch run in-process via `internal/webtools/deepseek`.
- `internal/mcp/runtime/builtin_registry.go` registers `webtools` (MCP) and `advisor` (virtual Server Tool).
- Runtime policy, catalog and routing determine discovery and availability; source changes reconcile runtime caches.
- `internal/protocolserver/protocol_transform.go` assembles injection and native web-tool stripping. Supported server-loop routes must remain unchanged.
- `frontend/src/pages/mcp` shares cards, settings drawers and test dialogs across MCP Tools and Server Tools.

## Code layout (why DeepSeek web tooling touches runtime)

Layering is by responsibility, not provider:

- `internal/webtools/deepseek` owns the backend: the HTTP client (`Call`), the `DEEPSEEK_API_KEY` / `DEEPSEEK_BASE_URL` env contract (`FromEnv`), and the model-facing rendering (`Tool`). Nothing here knows about MCP, rules or the tool loop.
- `internal/mcp/tools` owns the provider-neutral bits: source/tool IDs, readiness checkers and per-operation backend selection (`WebBackend`).
- `internal/mcp/runtime/web_tools.go` is the runtime adapter over that selection (`isWebtoolSource`, `webBackend`): it expands env refs and derives DeepSeek availability on each call.
- `internal/mcp/runtime/deepseek_webtools.go` holds only the DeepSeek **in-process execution hook**: `callDeepSeekWebtool` is the branch in the per-request tool-call loop that executes DeepSeek directly instead of spawning the stdio server, and `DeepSeekServerService` resolves the direct token for the gateway passthrough. It is genuinely runtime-coupled — it needs the runtime config, the source/tool authorization (global Server Tools policy or the governing rule's `web_tool` opt-in), and the shutdown guard.

The provider client and rendering therefore do **not** live in runtime; only the hook that lets runtime execute DeepSeek in-process does.

## Restoration boundary

The user confirmed separate Server Tool and MCP versions are acceptable, and the provided Server Tool version must be explicitly configured like Advisor. The implementation adds an independent `server-webtools` source, reusing the existing executable and handlers. It preserves the existing MCP source and configuration. Both web Server Tool policies start off; saving a search key does not enable them. DeepSeek is the default backend for both Search and Fetch. Its token is pasted directly in Web tool settings and stored as `DEEPSEEK_API_KEY` (one token shared by Search and Fetch, like `SERPER_API_KEY`); the old provider-credential selection is gone. A missing DeepSeek token is not a readiness gate — the call fails with an actionable "enter a DeepSeek token" error on use. Serper Search and Jina Fetch remain available as explicit choices.

Server Tool semantics must not be inferred from transport: stdio web tools can be gateway-owned without being virtual. Native definitions may be stripped only after the replacement was actually injected on a supported execution path. No protocol support expansion is part of this change.

## UX review

- One settings surface with actionable missing-key feedback, not a transport editor.
- Per-tool switches are independent; settings saves do not enable siblings.
- Show the backend names (DeepSeek, Serper, Jina Reader) rather than the internal binary command.
- Explain external query/URL disclosure before enabling.
- Keep the MCP version's settings and profile behavior independent.
