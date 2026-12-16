# Amp as a Client

Status: implemented — local `amp.url` backend proxy (`amp` scenario + Auto
Config). Model calls stay on this machine; Amp's account/thread API is
forwarded to ampcode.com.
Date: 2026-12-16

Amp is Sourcegraph's coding agent (`amp` CLI, https://ampcode.com). This note
covers the local integration and the protocol it implements; the reference
implementation is [ampcode-connector](https://github.com/nghyane/ampcode-connector)
(third-party Amp proxy) and the protocol it documents.

**This protocol is community reverse-engineered, not an Amp API.** Amp's docs
list `amp.url` only as a restricted settings key; the `/api/provider/...`
paths, the passthrough list and the model ids below come from third-party
proxies (ampcode-connector, CLIProxyAPI) and can change with any Amp release
(CLIProxyAPI #1688: renamed model ids silently bypassed its mappings). Keep
the wildcard rule as the safety net and re-check against those projects when
Amp traffic stops matching.

## How it works

Amp has a client-side backend override, `amp.url`. With it:

- model requests go to `<amp.url>/api/provider/<provider>/...`
  (the path is built at runtime, so it is not a literal in the binary);
- account, thread, auth and telemetry calls go to `<amp.url>/api/...`;
- the credential is the user's **Amp API key** (`sgamp_...`), stored as
  `apiKey@<amp.url>` in Amp's secrets file — not a Tingly Box model token.

Tingly Box writes `amp.url` and copies the machine's existing Amp API key
(from `amp login`, `apiKey@https://ampcode.com/`) into `apiKey@<gateway>`.
The CLI then talks to Tingly Box locally; Tingly Box serves the model paths
under the `amp` scenario and reverse proxies the rest to `https://ampcode.com`
with that same key.

The official alternative — Model Routing → Custom URL — is not used here:
Amp's own servers make those calls, so it needs a public HTTPS gateway.

## Files

```jsonc
// ~/.config/amp/settings.json
{"amp.url": "http://127.0.0.1:12580"}

// ~/.local/share/amp/secrets.json
{"apiKey@http://127.0.0.1:12580": "sgamp_..."}
```

- Apply merges, backs up (`backup/<name>.bak-<timestamp>`), keeps the secrets
  file and its backup `0600`, and skips byte-identical rewrites, so it is
  idempotent. A settings.jsonc-only install is refused rather than silently
  ignored.
- It refuses to write when no Amp API key exists on the machine; the dialog
  says to run `amp login` first. The key is never echoed by the preview and
  never logged.
- `AMP_URL` / `AMP_API_KEY` env vars still override the files for a process.

## Gateway surface

Registered in `internal/protocolserver` on the gateway root, bound to the
`amp` scenario:

| Amp path | Handling |
|---|---|
| `POST /api/provider/anthropic/v1/messages` | `HandleAnthropicMessages` |
| `POST /api/provider/anthropic/v1/messages/count_tokens` | `AnthropicCountTokens` |
| `POST /api/provider/openai/v1/chat/completions` | `HandleOpenAIChatCompletions` |
| `POST /api/provider/openai/v1/responses` | `HandleResponsesCreate` |
| `GET /api/provider/{anthropic,openai}/v1/models` | the `amp` scenario's rule list |
| `POST /api/provider/google/v1beta/models/*` | proxied to ampcode.com |
| other provider paths | proxied to ampcode.com |

Account/thread/meta paths are reverse proxied to `https://ampcode.com`
(`/api/internal`, `/api/user`, `/api/auth`, `/api/meta`, `/api/ads`,
`/api/telemetry`, `/api/threads`, `/api/otel`, `/api/tab`,
`/api/durable-thread-workers`) with the key the CLI sent. They do not inject
the machine's canonical key, so an unauthenticated request cannot borrow it,
and — except `/api/auth`, which `amp login` needs before a key exists — they
require the same local key as the model routes, so a LAN-exposed gateway is
not an open proxy. Model routes require the key stored for this gateway
(constant-time comparison against `apiKey@<amp.url>`, accepting both the
listen address and the address the request reached); the upstream still
validates management credentials. Streaming responses use an immediate-flush
reverse proxy and the passthrough group clears the server's I/O timeouts.

Model lists skip the `*` rule: it routes every model id but is not itself a
model. Amp traffic is recorded under the `amp` scenario (the tracking
scenario is set explicitly, since the paths contain `/anthropic/` and
`/openai/`).

Not implemented (documented gaps): rewriting response `model` fields back to
the Amp model id, the connector's thinking+tool_use suppression, and browser
redirects for `/auth` `/threads` `/settings` (Tingly Box serves its own UI
there). Google model traffic is routed through Amp (Amp credits), not through
Tingly Box rules.

## Model routing

Amp sends **bare provider ids** in the request body (e.g. `claude-opus-4-6`,
`gpt-5.3-codex`); the provider is already in the path. Some ids carry an
alias suffix `-api-preview` that the provider API does not know
(ampcode-connector strips it). `provider/model` (e.g.
`anthropic/claude-opus-4-6`) is the syntax of Amp's server-side Custom URL
model mapping, not what the CLI sends — but users copy it, so rules accept
both spellings.

Rules under `amp` are matched by the request's `model` in this order:

1. exact `request_model`;
2. normalized: both sides reduced by `config.NormalizeAmpModelID` (drop a
   leading `provider/`, drop a trailing `-api-preview`), so
   `claude-opus-4-6`, `anthropic/claude-opus-4-6` and
   `claude-opus-4-6-api-preview` all hit the same rule;
3. the `*` rule.

The wildcard is a built-in rule
(`builtin:amp:*`: seeded by `DefaultRules` for new configs and at startup for
existing ones, starting like the other scenario defaults without services);
`agent apply amp` or the rules page attaches the provider/model. Exact-id
rules can be added alongside it, and they also populate
`/api/provider/{anthropic,openai}/v1/models` with the upstream model's token
limits (listed as written, so prefer the bare id there). Subagents run the thread's model; titles and compaction use it too
(Amp docs), so one wildcard rule covers a whole thread.

## Surfaces

- Scenario: `internal/typ` (`ScenarioAmp`), OpenAI + Anthropic transports,
  rule bindable, direct path `/tingly/amp`.
- Agent registry: `ai/agent` `AgentTypeAmp` (`agent apply amp`, restore).
- Config apply: `internal/config/apply_config_amp.go`.
- HTTP: `GET /api/v1/config/amp`, `GET /api/v1/config/amp/status`,
  `POST /api/v1/config/apply/amp`, `POST /api/v1/config/preview/amp`,
  `POST /api/v1/config/restore/amp`.
- UI: `/agent/amp` (`UseAmpPage`, `AmpConfigModal`) with the same
  not-configured / applied / outdated states as the other Auto Config agents.

## Tests

- `internal/config/rule_amp_test.go`: bare, `provider/`-prefixed and
  `-api-preview` ids on either side; exact beats normalized beats `*`.
- `internal/config/apply_config_amp_test.go`: key discovery/copy, merge,
  idempotency, JSONC refusal, secret mode, status comparison.
- `internal/server/module/configapply/handler_amp_test.go`: apply/status/
  preview against a temporary HOME; the key is not echoed.
- `internal/protocolserver/amp_backend_test.go`: provider route registration,
  local key auth, account proxy (path/query/Bearer/Host), Google passthrough.
- `internal/server/configapply_harness_test.go`: Web and CLI apply write the
  same files and the status reads applied.
