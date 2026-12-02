# DeepSeek

Provider-specific findings for DeepSeek's OpenAI-compatible Chat Completions
endpoint (`api.deepseek.com/v1/chat/completions`). Request/response
transforms live in `internal/protocol/ops/request_openai_deepseek.go` and
`response_openai_extensions.go`.

## Tool-call message validation (verified live, 2026-09-17)

DeepSeek validates the tool-call shape of the message list strictly. The
gateway hit this when Codex (Responses API) is routed to DeepSeek and the
history contains an interrupted or injected tool call; the general fix is
`RepairResponsesToolCalls`, see `.design/protocol-responses.md`.

Probe: hand-written message lists, `max_tokens: 16`, one `shell` function
tool declared. `a`/`b` are two parallel tool calls in one assistant message.

| # | Model | Message shape | HTTP | Error / note |
|---|---|---|---|---|
| T1 | deepseek-chat | `tool` message with `tool_call_id: ""`, then user (pre-repair shape of a Codex automation orphan) | 400 | `Messages with role 'tool' must be a response to a preceding message with 'tool_calls'` |
| T2 | deepseek-chat | user, assistant(a,b), tool a, user (pre-repair shape of an interrupted parallel call) | 400 | `An assistant message with 'tool_calls' must be followed by tool messages responding to each 'tool_call_id'. (insufficient tool messages following tool_calls message)` |
| T3 | deepseek-chat | user, assistant(a,b), tool a, tool b = placeholder, user (repaired) | 200 | model answers the new user turn |
| T4 | deepseek-chat | `tool` message with a `tool_call_id` but no preceding `tool_calls`, then user | 400 | same text as T1 |
| T5 | deepseek-chat | orphan output rewritten as user text `[tool output: automation_update]\n…`, then user (repaired) | 200 | model reads the quoted output |
| T6 | deepseek-reasoner | T3 shape, assistant `tool_calls` **without** `reasoning_content` | 200 | |
| T7 | deepseek-reasoner | T3 shape, assistant `tool_calls` with `reasoning_content: ""` (what `convertThinkingToReasoningContent` emits) | 200 | |
| T8 | deepseek-chat + `thinking: {type: enabled}` | T7 shape | 200 | |

End-to-end: the same three Codex histories (automation orphan, interrupted
parallel call, orphan with a stale `call_id`) were run through the real
server path (`PreprocessInputData` → SDK unmarshal →
`ConvertOpenAIResponsesToChat`) and the resulting bodies posted as-is. All
three returned 200.

Takeaways:

- Both directions are enforced: every `tool_calls` id needs a `tool`
  message right after, and every `tool` message needs a preceding
  `tool_calls`. Consecutive `user` messages are accepted.
- The parenthesised suffix distinguishes the cases: "insufficient tool
  messages" means some but not all calls were answered (parallel call
  interrupted midway); the "must be a response to a preceding message"
  text means a dangling `tool` message.
- DeepSeek's docs say `reasoning_content` must be passed back in thinking
  mode during tool-call loops, but as of this probe both an empty string and
  an absent field are accepted. The existing transform that fills `""` is
  sufficient; keep the probe in mind if DeepSeek tightens this.

## Related

- `.design/protocol-responses.md`: the repair step and the
  protocol difference behind it.
- Same class of failure in other gateways: LiteLLM #32992, cc-switch
  #7074 / #7400, opencodex #4870, gptme #3846.

## Built-in Search and Fetch with third-party backends (#2484)

The first-party built-in tools `mcp_web_search` and `mcp_web_fetch` can use
third-party backends — DeepSeek's `POST /v1/tools/search` and
`POST /v1/tools/fetch` APIs, alongside Serper/Jina. "First-party" describes
the tool layer (shipped inside tingly-box, no external MCP server); the
search/fetch services themselves are third-party. Whether a request gets
them is the rule's `web_tool` flag (`rule-flags.md` §4.1); backend selection
does not select a tool or change `native_websearch_strip` semantics.

### Credentials and default selection

The DeepSeek token is entered directly in Web tool settings and stored in the
connection's `Env` as `DEEPSEEK_API_KEY` — the same place and pattern as
`SERPER_API_KEY`. The field is a masked paste input; the token is never
resolved from a provider credential. The key is write-only: the Web Tool
settings API (`/server-tools/web/setup`) returns only a hint, and MCP config
responses mask it as `__set__` (see `rule-flag-servertool.md`). Search and Fetch are the same DeepSeek
account, so they share the one token. An optional `DEEPSEEK_BASE_URL` overrides
the base (default `https://api.deepseek.com`).

- Choose Search (`deepseek|serper`) and Fetch (`deepseek|jina`) independently in
  Web tool settings, backed by `WEB_SEARCH_BACKEND` and `WEB_FETCH_BACKEND`.
- The old per-tool credential selection (`WEB_SEARCH_PROVIDER_UUID` /
  `WEB_FETCH_PROVIDER_UUID`) is removed; saving clears any leftover values.
  There is no credential fallback and no migration — the feature was unreleased.
- DeepSeek is the default backend: unset and obsolete `auto` values resolve to
  DeepSeek for both Search and Fetch, whether or not a token is configured. An
  explicit `serper` / `jina` still selects the Serper Search / Jina Fetch path.
  When DeepSeek is selected but no token is configured, the default backend
  stays injectable and the call fails with an actionable “no DeepSeek token
  configured; enter one in the web tool settings” error (an explicit `deepseek`
  errors at resolution) rather than quietly switching backends. Jina Reader
  requires no configuration.
- Direct `/v1/tools/*` passthrough uses the Server Tool’s `DEEPSEEK_API_KEY`,
  not an unrelated provider account.
- Standalone `mcp-builtin` reads the same `DEEPSEEK_API_KEY` / optional
  `DEEPSEEK_BASE_URL` from the environment; hosted calls run in-process. Neither
  path writes web-tool accounting into model usage.

Search accepts `query`, `count` (1–50; upstream default 10), `need_content`,
`ori_question`, and the existing domain allow/block lists. By default results
render `summary`, falling back to `snippet`, rather than full content. Full
content is opt-in with `need_content=true`. Scores, authority and dates are
annotated without filtering low-scoring results. `ori_question` is forwarded
**only if explicitly provided**; conversation messages are never automatically
sent to search. Fetch accepts `url`; the legacy `prompt` is optional and is
not sent to DeepSeek. A result notice explicitly says extraction was not applied.
Model-facing output is capped at 32 KiB with a UTF-8-safe truncation notice;
direct JSON passthrough is not truncated.

### Gateway API

The owner/global model credential can call `/v1/tools/search` and `/v1/tools/fetch`
directly, or append `/tools/search` and `/tools/fetch` to their existing
`/tingly/:scenario[/v1]` base. Bodies and upstream error envelopes are passed
through without chat/protocol conversion. Only the resolved provider's Bearer
key is sent upstream. Team-scoped sharing keys cannot use these direct APIs
to bypass their assigned model/provider routing; delegated enterprise contexts
are also refused. The tool's source must be DeepSeek with a token configured
(there is no enable switch, TEP #2889). Root and all scenario aliases share a 30/minute, burst-5
limiter across both operations (a rate limit, not a monetary budget).

HTTP 408, 429 and 5xx responses are retried at most twice with cancellable
500 ms / 1 s backoff. Other 4xx responses are not retried. MCP callers receive
a clear top-up message on 402; direct callers retain the upstream 402 error
envelope. No cross-vendor fallback is applied.

### Billing is outside this PR (scope revision 2026-11-29)

Search/Fetch are tools, not model-token usage. This PR does not calculate or
persist tool costs, emit tool usage rows, add currency-specific database fields,
change usage aggregation/migrations/APIs, or add a Dashboard cost table. The
experimental CNY ledger from earlier revisions is removed. A future accounting
feature needs its own generic billing units/currencies and storage boundary.

This does not make upstream API calls free: provider pricing still applies.
The official pricing notes below were checked on 2026-11-28 and are documentation,
not hard-coded billing logic. No automatic cleanup of data from experimental PR
builds is performed; existing user databases are not deliberately edited here.

### Jina extraction

`internal/mcp/builtin_server/jina.go` owns the existing Jina Reader endpoint and
fetch implementation. `webFetchImpl` remains a small backend dispatcher. URL
validation, anonymous GET access, optional prompt encoding, timeout, formatting,
and upstream errors remain unchanged. Local HTTP regression tests cover those
behaviors; no Jina Search or new configuration is introduced.

Do not confuse Tingly Box's **Server Tools** with **DeepSeek-native server
tools**. Since **2026-11-18 12:00 Beijing time (UTC+8)**, search and fetch
triggered inside DeepSeek model calls no longer incur a separate tool fee.
Their results still enter the model context and are charged as model tokens.
This applies to DeepSeek's native web tools, Anthropic-compatible `web_search`,
and Responses `web_search`, not the standalone endpoints used here.

Consequently, a direct tool test can incur an upstream request charge without
model tokens; Tingly Box does not estimate or record that charge in this PR. When a model subsequently consumes those
results, model tokens are billed separately. Replacing a DeepSeek-native web
tool with our standalone-backed tool can add a per-request charge; do not
describe that substitution as billing-equivalent or mark these calls free.

API reference: <https://api-docs.deepseek.com/zh-cn/guides/search/>.
Pricing: <https://api-docs.deepseek.com/zh-cn/quick_start/pricing/>.
Native web tools: <https://api-docs.deepseek.com/zh-cn/guides/web_tools/>.

### Review hardening (2026-11-28)

- The proposed tool-usage ledger and related stats isolation are withdrawn in
  the 2026-11-29 scope revision; model usage remains unchanged from the base.
- Direct tool endpoints require the global model credential, an enabled Server
  Tool explicitly selecting DeepSeek, and that tool's chosen provider. A shared
  per-handler limiter (30 requests/minute, burst 5) covers both operations and
  every route alias; team/delegated callers cannot use this balance-spending
  shortcut. This is rate control, not a monetary budget or upstream reconciliation.
- The same source/tool policy gates discovery, injection and execution. An empty
  allow list means all tools, as elsewhere in MCP; explicit exclusions still win.
- Close idle connections only on a per-call owned proxy transport, never the
  shared default transport. Cap model-facing text at 32 KiB with a UTF-8-safe
  truncation notice, leaving direct JSON passthrough intact. Explain ignored
  DeepSeek Fetch `prompt` arguments rather than silently applying no extraction.
- Unknown discovery is not a missing Serper key. Distinguish request-body size
  failures (413) from other read failures (400).
- Keep backend-setting decisions in this canonical `.design/` document rather
  than duplicating them in a second design note. Screenshots must remain visible
  in the PR while their hosting is handled separately from runtime changes.
