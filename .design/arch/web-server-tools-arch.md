---
date: 2026-10-26
---
# Web Server Tools architecture

**Cache Level:** Sub-module
**Branch:** bugfix/fetch-search
**Baseline Hash:** 137c58e97

## Existing architecture

- `internal/webtools` owns the web-tool backends (DeepSeek, Serper, Keenable, DuckDuckGo, Jina): request building, result rendering, per-operation backend selection, readiness and the tool schemas. `mcp-builtin` (`internal/mcp/builtin_server`) is a thin stdio adapter over it; every backend executes through the same subprocess — DeepSeek is not special-cased.
- `internal/mcp/runtime/builtin_registry.go` registers the `webtools` MCP source.
- Runtime policy, catalog and routing determine discovery and availability; source changes reconcile runtime caches.
- `internal/protocolserver/protocol_transform.go` assembles injection and native web-tool stripping. Supported server-loop routes must remain unchanged.
- `frontend/src/pages/mcp` shares cards, settings drawers and test dialogs across MCP Tools and Server Tools.

## Code layout

Layering is by responsibility, not provider — web tools are a self-contained package, mirroring `internal/vision/visionproxy`:

- `internal/webtools` is the single backend package: the `Backend` interface (`Search`/`Fetch`), selection (`BackendName`), readiness (`Ready`), execution (`Resolve`/`Call`), the `EnvFromOS` env contract, and the static tool schemas (`Definitions`). It imports only `internal/client`, `internal/typ` and its own subpackages — never `internal/mcp`.
- `internal/webtools/deepseek`, `.../serper`, `.../keenable`, `.../duckduckgo`, `.../jina` are the individual backends. Serper, Keenable and DuckDuckGo serve Search only, Jina Fetch only, DeepSeek both. Keenable and DuckDuckGo are opt-in: only `WEB_SEARCH_BACKEND=keenable` / `duckduckgo` selects them; Keenable's key is `KEENABLE_API_KEY`, DuckDuckGo needs none (it parses html.duckduckgo.com, see `webtool.md` §4.5). Jina's `JINA_API_KEY` is optional (anonymous without it, §4.4).
- `internal/constant` holds the canonical tool names (`mcp_web_search` / `mcp_web_fetch`); `internal/mcp/tools` re-exports them plus the MCP-source IDs.
- `internal/mcp/builtin_server` only registers the two MCP tools and forwards each call to `webtools.Call` with `webtools.EnvFromOS()`. It holds no backend logic.
- `internal/mcp/runtime/web_tools.go` is the thin runtime adapter: env-ref expansion plus `webtools.BackendName` for the catalog/readiness display.
- `internal/mcp/runtime/deepseek_webtools.go` holds only `DeepSeekServerService`, which resolves the direct token for the `/v1/tools/{search,fetch}` HTTP passthrough — a raw JSON proxy, not a tool call, so it must run in-process.

## Why DeepSeek is no longer special-cased

Tool-call execution is uniform: `runtime.CallTool` forwards every web tool (DeepSeek, Serper, Jina) to the `mcp-builtin` subprocess, which selects the backend from its env and calls the matching `internal/webtools` backend. The old in-process DeepSeek hook (`callDeepSeekWebtool`) is gone. Token rotation therefore rides the normal source lifecycle: a settings save triggers `configChanged -> Reconcile`, which sees the changed env (`connectionKey`), tears down the stale subprocess and reconnects with the new token on the next call. Discovery and readiness stay static (`webtools.Definitions` / `webtools.Ready`) and never spawn a process.

## Restoration boundary

The user confirmed separate Server Tool and MCP versions are acceptable, and the provided Server Tool version must be explicitly configured like Advisor (which has since become an unconfigured, flag-selected ordinary server tool — `server-tool.md`). The implementation adds an independent `server-webtools` source, reusing the existing executable and handlers. It preserves the existing MCP source and configuration. Whether a request gets them is decided only by the rule's `web_tool` flag (TEP #2889): the source's `enabled` and tool policies are no longer read for them, and the Server Tools page does not list them; source and key are edited in the rule's Web Tool rows (`.design/webtool.md`). Saving a key does not select a tool. DeepSeek is the default backend for both Search and Fetch. Its token is pasted directly in the Web Tool rows and stored as `DEEPSEEK_API_KEY` (one token shared by Search and Fetch, like `SERPER_API_KEY`); the old provider-credential selection is gone. A missing DeepSeek token is not a readiness gate — the call fails with an actionable "enter a DeepSeek token" error on use. Serper Search and Jina Fetch remain available as explicit choices.

Server Tool semantics must not be inferred from transport: stdio web tools can be gateway-owned without being virtual. Native definitions may be stripped only after the replacement was actually injected on a supported execution path. No protocol support expansion is part of this change.

## UX review

- One settings surface with actionable missing-key feedback, not a transport editor.
- Per-tool switches are independent; settings saves do not enable siblings.
- Show the backend names (DeepSeek, Serper, Jina Reader) rather than the internal binary command.
- Explain external query/URL disclosure before enabling.
- Keep the MCP version's settings and profile behavior independent.
