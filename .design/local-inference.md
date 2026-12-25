# Local inference: tingly-infer as a native provider

> Status: **P1 chat implemented on a local branch** (TEP-3393, issue
> [#3393](https://github.com/tingly-dev/tingly-box/issues/3393); branch
> `tp/file-tep-issue-for-infer-integra-dfc37d`, no PR, tingly-infer linked
> through a local symlink). This document is the ADR for the TEP; the issue
> carries the short version. See §14 for what the P1 branch does and does not
> cover. The full product plan (extension, install/setup flow, frontend
> package, phases) is [infer-extension.md](./infer-extension.md).
> Counterpart: `github.com/tingly-dev/tingly-infer` (private repository, root
> package `infer`; referenced at main `7bce72d`, 2026-12-25). Its design notes
> are `NATIVE.md` and `.design/{packages,gateway-usage,prefix,lifecycle,setup}.md`.
> Related here: [dual-provider.md](./dual-provider.md),
> [protocol-stage-pipeline.md](./protocol-stage-pipeline.md),
> [vmodel.md](./vmodel.md) (another in-process provider),
> [build/nocgo.md](../build/nocgo.md), [security.md](./security.md).
> The earlier prototype lives on `origin/experiment/tingly-infer` (pre-split
> TB snapshot); treat it as reference, not as the target shape.

## 1. Goal and non-goals

**Goal.** tingly-box now builds no-CGO by default (puresqlite, `aefaed7a8`),
so a local model runtime no longer forces a C toolchain. Integrate
**tingly-infer** as a local provider: TB calls it as a Go package in-process
and keeps the gateway, auth, identity, routing, protocol conversion, usage
and API surface it already owns.

**Non-goals.**

- No HTTP hop between TB and infer for native calls; TB does not use infer's
  `Runtime.Handler()`, standalone `/v1/*` server or worker port.
- No new HTTP API in infer for TB; TB calls Go methods only.
- No public backend/engine contract package; infer owns engines, scheduling,
  cache and workers, TB owns the gateway and clients.
- No inference code in TB, and no CGO requirement added to TB.
- No promise of vLLM/datacenter serving (`scope-local-first`).

## 2. Integration point: a local provider inside TB

Requests keep flowing through TB's existing path: middleware (auth, identity,
limits) → `internal/protocolserver` → protocol dispatch / Protocol Stage
transform → `upstream` endpoint → `ClientPool` → `internal/client`. Only the
last step changes: a provider whose kind is **local** gets a client that calls
`*infer.Manager` / `*infer.Runtime` directly instead of an SDK HTTP client.

```
client (OpenAI Chat / Anthropic Messages / Responses)
  → TB auth, routing, scenario flags, guardrails, recording
  → TB protocol chain (unchanged; target = client's own style for local)
  → local client (AnthropicClientInterface / OpenAIClientInterface)
  → infer.Manager.Chat / Embed / GenerateImage / Transcribe
  → GoInfer / llama.cpp / MLX / sd.cpp / whisper / Apple (purego)
```

- **Provider kind.** Follow the vmodel precedent (`AuthTypeVirtual`,
  `IsVirtual()`): add a local auth/provider kind (`ai.AuthType*` +
  `IsLocal()`), with a non-network base (e.g. `infer://local`). `ClientPool`
  dispatches it before every HTTP constructor; proxy, TLS, tokens, extra
  headers and the SDK transport chain do not apply. `ai.Provider.Models` (the
  model list) comes from `Manager.IDs()` / `Status()`.
- **Native on both protocols.** The local provider resolves both the OpenAI
  and Anthropic client styles to itself (`ResolveEndpoint` / `ResolveStyle`,
  like a dual provider), so incoming Anthropic Messages stays Anthropic and
  incoming OpenAI Chat stays OpenAI — no protocol conversion just to reach
  infer. The local client implements with an injectable seam:
  - `AnthropicClientInterface`: `BetaMessagesNew` / `BetaMessagesNewStreaming`
    (plus `MessagesNew*` if the V1 wire is kept; `CountTokens` can be
    answered unsupported or estimated).
  - `OpenAIClientInterface`: `ChatCompletionsNew` / `ChatCompletionsNewStreaming`;
    later `EmbeddingsNew`, `ImagesGenerate`, `ImagesEdit`.
  - Unsupported endpoints fail locally and never dial a network.
- **Shared runtime.** One `infer.Manager` (or one `infer.Runtime` for a single
  model) per TB process, owned by the server and shared by all requests and
  scenarios (KV prefix pool, admission, device budget). Created at server
  start (after config load), closed on shutdown/reload.
- **Crash isolation.** `infer.MaybeRunWorker()` must be the first statement in
  `cli/tingly-box/main.go` if `Isolation` is used (each llama.cpp instance in
  a supervised subprocess; default on is an open question below).

## 3. Protocol mapping

TB keeps its own wire types and protocol conversion (`ai/`, `internal/protocol`,
`internal/protocolserver`): it owns scenario flags, vendor transforms,
guardrail/recording stages, multi-provider routing and the existing golden
tests. Infer's `protocol/` package is a transport-agnostic OpenAI-Chat
parser/encoder (no `net/http`, no internal imports; Anthropic parsing is
future work there). **Do not adopt `protocol/` in TB's request path for v1**;
it would duplicate TB's parser and bypass its stages. It remains available for
standalone tools/tests.

The local client maps TB's already-canonical typed request straight to infer's
native types; infer's native shape follows Anthropic Messages, so that path is
nearly 1:1:

| TB canonical request | infer native call |
|---|---|
| Anthropic `system` string / text blocks | `ChatOptions.System` / `SystemBlocks` (keep block boundaries for `cache_control`) |
| `content` blocks: text, thinking, tool_use, tool_result, image, audio | `Message.Role` + `Message.Blocks`; tool results first, then text |
| `max_tokens` | `ChatOptions.MaxTokens` (required, positive). OpenAI requests without a limit use `FitContext` + `Policy.DefaultMaxTokens` / `MaxOutputTokens` |
| `tools`, `tool_choice`, `disable_parallel_tool_use` | `Tools`, `ToolChoice`, `ParallelToolCalls` |
| `thinking.type` / `budget_tokens` | `EnableThinking`, `ThinkingBudget` |
| `temperature`, `top_p`, `top_k`, `stop_sequences` | `Temperature`, `TopP`, `TopK`, `Stop` (native ≤16) |
| OpenAI `response_format`, `seed`, logprobs, penalties, logit_bias | `ResponseFormat`, `Seed`, `Logprobs`/`TopLogprobs`, `PresencePenalty`/`FrequencyPenalty`, `LogitBias` (OpenAI-native client entry) |
| `cache_control` on system/tools/blocks | `CacheControl` on `SystemBlocks`/`Tool`/`Block`; top-level auto `cache_control` is placed by TB on the last cacheable block |
| `stream` | `OnBlock` (Anthropic stream) or `emit` + `OnToolCall` (OpenAI) |
| trusted auth identity | `ChatOptions.Prefix` and `ChatOptions.Identity` (see §5) |

Response mapping mirrors it: `Result.Blocks` → Anthropic `content[]` (thinking
`signature` empty, `tool_use.id` opaque), `StopReason`/`StopSequence` →
`stop_reason`/`stop_sequence`; OpenAI keeps `Text`, `ToolCalls`,
`FinishReason` and usage fields. Known lossy/unsupported items from infer's
Anthropic audit: `tool_result.is_error` renders as an `Error: ` text prefix,
`redacted_thinking` is dropped, document blocks and trailing assistant
prefill are rejected, server tools (`web_search`, MCP) are TB's job, and
media blocks cannot combine with `cache_control`/tools/thinking.

## 4. Model lifecycle and configuration

- **Operator config.** A new `local_inference` section in TB's config
  (`config.json`, next to `remote_hosts`): trusted paths and per-model
  settings. TB maps it to `[]infer.ModelConfig` (`ID`, `Path`, `Options:
  infer.CPUOptions`, `Image`/`Speech`, `KeepAlive`, `Preload`, `PinnedOnly`,
  `Replicas`, `AutoDevices`, `Persistent`) and calls `infer.NewManager`. Model
  and runtime library paths come only from operator config/environment — never
  from a request, header or rule.
- **Provider + rules.** One local provider ("Local (tingly-infer)") exposes
  all configured model IDs. Scenario rules bind a client-facing alias (e.g.
  `local-chat`) to `{provider, modelID}`, exactly like any other provider, so
  chat/agent scenarios, routing, failover (local + remote) and usage work
  unchanged. The model ID is infer's ID: a catalog short name or the
  digest-derived `gguf-…` ID.
- **What `CPUOptions` carries:** `Backend` (`llama` or GoInfer CPU), `Library`,
  `Context`, `Parallel`, `Queue`/`QueueTimeout`, `PrefixSlots`,
  `MinPrefixTokens`, `Sessions`/`SessionTTL`, `GPULayers`/`GPUDevice`/
  `GPUSplit`/`AutoMetal`, `MMProj`, `Adapters`, `Offload*`, `Isolation`,
  `Policy` (`MaxOutputTokens`, `DefaultMaxTokens`, `DisableTools`,
  `DisableThinking`, `ContextOverflow`), `SetDigestCache`. Budget constraint:
  `(Parallel + Sessions + PrefixSlots) × Context ≤ 8192`; Context 128–8192.
- **Lifecycle.** Manager does on-demand cold start, idle unload (`KeepAlive`),
  device-aware LRU, OS memory-pressure relief, `Unload`, `Reload` and
  `Status`; TB exposes status through its existing provider/health surfaces if
  needed and closes it at shutdown.
- **Model acquisition.** Infer's public `catalog` (pinned short names →
  repository commit/path/size/SHA-256, license, hardware class, RAM guidance)
  and `hfcache` (Hugging Face cache layout, mirrors, offline, resumable) are
  importable. Infer's `tingly-infer setup` / `doctor` CLI already installs
  runtimes, pulls catalog models and writes `service.yaml`.
  - v1: operator supplies an existing GGUF and runtime library directory
    (as the prototype did through `TINGLY_INFER_MODEL` / `TINGLY_INFER_LIB`).
  - Later: TB exposes `tb infer setup` / `doctor` (CLI and provider UI) using
    `catalog` + `hfcache`, and the pinned runtime installer once infer exports
    it (§13).
- **Service YAML.** Infer's `InferenceService` YAML parser lives in
  `cmd/tingly-infer` and is not importable. TB uses its own config schema and
  builds `infer.ModelConfig` directly; the service YAML stays the standalone
  server's format.

## 5. Session, cache identity and usage accounting

Infer never infers a cache boundary; TB must supply it from authenticated
state only.

- **Scope (`PrefixKey.Scope`)** — derived in middleware from the authenticated
  principal, mirroring the prototype's `nativecache.Bind`: sharing key →
  `(teamID, userID, tokenID)`; global model token → the local credential;
  enterprise context JWT → credential + verified enterprise user ID. Missing
  or incomplete identity means no prefix reuse — never a shared fallback.
- **Identity (`ChatOptions.Identity`)** — `Tenant` = team/enterprise ID,
  `User` = verified user ID, `Session` = TB-resolved conversation ID when
  per-conversation KV is wanted (empty lets one user reuse prefixes across
  conversations). Values come only from `constant.CtxKey*` context keys set by
  auth, never from the request body, `metadata.user_id` or headers. With
  `Identity` set, explicit session handles are also owner-bound
  (`ErrStale` for other users); TB calls `ForgetIdentity` / `ForgetCache` /
  `FlushCache` on revoke or admin cleanup.
- **SessionID hint** — only a tie-breaker on equal-length prefix matches, from
  TB's resolved session (`X-Tingly-Session-ID` or Anthropic `metadata.user_id`;
  never the IP fallback). It is not a security boundary.
- **KV reuse** — `PrefixSlots` (0 disables; 1–8), `MinPrefixTokens` (default
  16), optional `Sessions`/`ChatSession` handles. Same model/scope/identity
  only; full history is sent every request; template/tools/thinking are part
  of the token prefix.
- **Anthropic `cache_control`** — passed through unchanged (block, system,
  tools); 5m/1h TTL, at most 4 breakpoints, requires `PrefixSlots` and a
  scope/identity. Short or dropped breakpoints never error; they count in
  status metrics. Which credentials may pin 1h entries is a TB policy decision.
- **Usage mapping.** `Result.Usage()` returns `InputTokens`,
  `CacheReadInputTokens`, `CacheCreationInputTokens`, `OutputTokens` and the
  5m/1h split. TB maps them as infer documents:

| Meaning | infer `Usage` | OpenAI Chat | Anthropic Messages |
|---|---|---|---|
| input total | Input+Read+Write (`PromptTokens`) | `prompt_tokens` | — |
| fresh input | `InputTokens` | — | `input_tokens` |
| read | `CacheReadInputTokens` (`CachedTokens`) | `prompt_tokens_details.cached_tokens` | `cache_read_input_tokens` |
| write | `CacheCreationInputTokens` (`CacheWriteTokens`) | `prompt_tokens_details.cache_write_tokens` (TB extension) | `cache_creation_input_tokens` |
| TTL split | `CacheCreation` | — | `cache_creation.ephemeral_5m/1h_input_tokens` |
| output | `OutputTokens` (includes thinking) | `completion_tokens` | `output_tokens` |

These numbers count local KV work, not vendor billing; local usage should be
recorded for observability/token quotas without remote cost calculation.
Streaming reports final usage only; Anthropic sends it in `message_delta`,
OpenAI needs `stream_options.include_usage` (or TB's existing stream logic).

## 6. Streaming and tool calls

- **Anthropic stream** — TB sends `message_start` before the call, maps
  `ChatOptions.OnBlock` events (`start`/`delta`/`stop`, non-interleaved block
  indexes) to `content_block_start`/`content_block_delta` (text, thinking,
  `input_json_delta` with `input: {}` on start)/`content_block_stop`, then
  `message_delta` (`stop_reason`, `stop_sequence`, usage) and `message_stop`
  from `Result`. On error, emit `error` and no stop frame.
- **OpenAI stream** — map text deltas, validated tool calls (name then
  arguments chunks by index) and the final chunk with finish reason and usage,
  as the existing OpenAI converters expect.
- **Tools** — infer parses and validates calls (template format, schema);
  it never executes them. TB keeps tool execution/approval, `tool_choice`,
  parallel calls, and two-turn replay with full history and matching IDs.
  Arguments are emitted only after validation, as one delta per call, not
  per token. OpenAI-side server tools/MCP remain TB's gateway features; local
  models advertise no server tools.
- **Cancellation/backpressure** — request context cancellation stops decoding
  between prefill chunks and decode steps; streaming callbacks are
  synchronous, so a slow consumer slows generation (as with any TB upstream).
  A failed callback cancels the request.

## 7. Errors and limits

Map `errors.Is` from infer onto TB's OpenAI/Anthropic error envelopes:

| infer error | HTTP / semantics |
|---|---|
| `ErrBusy` (admission/queue full or wait timeout), `ErrWorker` (wraps `ErrBusy`) | 429, retryable, `Retry-After`; TB failover may try another service |
| `ErrClosed` | 503 |
| `ErrPolicy`, `ErrUnsupported` | 400/422 with `param`, e.g. unsupported model feature, tools/thinking disabled |
| `ErrContextOverflow` (`ContextOverflowError`: prompt/context/output budget) | 400 `invalid_request_error` under `error`; with `OverflowTruncate` old turns are dropped and reported instead |
| `ErrStale` | session handle expired (stateless TB normally uses the prefix pool, not handles) |
| `ErrIdentity` | internal misuse of identity fields; never client-visible |

Limits and defaults: `MaxTextBytes` 32 KiB per prompt text; at most 4 images /
4 audio clips per request, 8 MiB each; embeddings ≤ 2048 inputs; image request
64 KiB JSON, edit inputs 16 MiB each; speech upload 25 MiB. TB enforces its
own HTTP limits and media policy too. `MaxTokens` must be positive on native
calls (use `FitContext` for omitted OpenAI limits); native stop ≤ 16 sequences
× 256 bytes, OpenAI ≤ 4; temperature `[0,2]` (Anthropic accepts `[0,1]`);
`top_k` supported; unsupported combinations (thinking + forced tool choice,
media + cache/tools/thinking, trailing assistant prefill) return 400 before
decoding. Request deadline comes from TB's provider/rule timeout (the
prototype used 3 minutes); infer's admission queue and in-flight request
observe the context deadline. Default context 2048 (Inkling 512), output
capped by `Policy.MaxOutputTokens`.

## 8. Capability phasing

| Phase | Capability | TB surface | infer API | Notes |
|---|---|---|---|---|
| C1 | Chat (Anthropic Messages + OpenAI Chat/Responses→Chat), streaming, tools, thinking, cache_control | existing chat scenarios, `Provider` kind local | `Manager.Chat` / `Runtime.Chat` (`OnBlock`/`emit`/`OnToolCall`) | first milestone; see §11 |
| C2 | Embeddings | `embed` scenario, `POST /v1/embeddings` | `Manager.Embed` / `Runtime.Embed` | embedding-only models allowed; caller builds any instruction prefix |
| C3 | Image generation + edit | `imagegen` scenario, `/v1/images/generations`, `/v1/images/edits` | `Manager.GenerateImage` / `Runtime.GenerateImage` | sd.cpp runtime; img2img/mask/strength; image usage has no token fields |
| C4 | Speech | transcription endpoint (TB has none today), TTS | `Manager.Transcribe` / `Runtime.Transcribe`; Apple `NewNativeSpeech` or llama.cpp TTS | whisper.cpp worker; formats json/text/srt/vtt; upload size limits |
| C5 | OCR | a TB vision/OCR surface (channel to be decided) | Apple `NewNativeOCR` (macOS Vision, no weights) or a VLM OCR model | native capability is not a Managed model; TB owns the API |

Rerank, legacy `/v1/completions`, batch endpoints and Apple Vision/OCR beyond
a decided surface stay out of scope until asked. Text chat with image/audio
input works in C1 when the model loads an `MMProj` (no prefix reuse for media
requests).

## 9. Build, distribution and the symlink spike

**First wiring (until the infer repository is public).** tingly-infer is not
public, so there is no module version or proxy entry. The branch commits the
relative `go.mod` entry (`require github.com/tingly-dev/tingly-infer
v0.0.0-00010101000000-000000000000` + `replace ... => ./infer`) and ignores
`/infer`; the symlink itself stays local and machine-specific:

```sh
# in the tingly-box checkout (/infer is git-ignored)
ln -s /path/to/tingly-infer ./infer
```

Because the committed replace points at `./infer`, a fresh checkout of this
branch must create that symlink before `go build` / `go test`; `go.work.sum`
for the transitive dependencies is git-ignored and regenerated. Once the repo
is public, pin a module version and remove the symlink requirement.

**Spike results** (2026-12-25, TB `5cf7e8e16`, infer main `7bce72d`, Linux
amd64, Go 1.27.3, scratch copy with the symlink and a stub import in
`internal/client`):

- `CGO_ENABLED=0 go build ./...` passes with infer imported (it exercises the
  same `infer.Open`/`Chat`/`Embed` calls a provider would). Workspace mode
  honors the root `go.mod` replace; `go.work` needed no change; `go.mod` gained
  only the `require` and `replace`; `go.work.sum` gained 12 dependency lines.
- `./cli/tingly-box` with `-ldflags="-s -w"` grew from 137,904,391 to
  148,889,863 bytes: **+10.5 MiB (+8.0%)**.
- **Go version:** infer requires `go 1.27.0`; TB root, workspace and
  submodules declare `go 1.26.0`, and all GitHub workflows pin `go-version:
  '1.26'`. It built here only because the local toolchain is 1.27.3. The
  integration PR must bump TB's `go` directive and CI to 1.27 (or rely on
  `GOTOOLCHAIN=auto` downloading 1.27, which is not acceptable for offline CI).
- **Shared dependencies:** no conflict; MVS picks TB's newer `x/sys` 0.51.0
  (infer 0.47.0), `x/text` 0.45.0 (0.40.0), `x/exp`; `yaml/v3` is the same
  3.0.6; `logrus` 1.10.2. `purego` moves 0.9.1 → 0.11.3 (infer requires it;
  `gui/wails3` already required 0.11.3). New transitive modules: `goinfer
  v0.27.0`, `aikit v2.2.1`, `gonja v2.10.0`, `go-mp3 v0.3.4`, `go-humanize`,
  `gocudrv`, `go-logr`, `x/net`. `yzma` is **not** in the graph: infer now
  self-owns the llama.cpp binding in its public `llama`/`ggml` packages.
- Native libraries stay out of the binary: llama.cpp/sd.cpp/whisper are loaded
  at runtime through purego from an operator-trusted directory; MLX uses its
  runtime library; Apple OCR/TTS use system frameworks. An upgrade of a native
  library needs a restart (process-level function table). Because a native
  library crash takes down TB in-process, process isolation (`Isolation`,
  re-exec of the TB binary via `MaybeRunWorker`) should be the default for
  local models; it costs ~3–4% per-token and needs `MaybeRunWorker` first in
  `main`.

## 10. Testing

- **Unit (no model):** extract a small local-backend interface on the TB side
  (`Chat`, `Embed`, `GenerateImage`, `Transcribe`, IDs/status, close) backed by
  `*infer.Manager` in production and a fake in tests; cover Anthropic request
  → `infer.Message`/`ChatOptions` and `Result`/`OnBlock` → SSE mappings,
  OpenAI mappings, tool_choice/tool replay, cache_control placement, usage
  conversion, error→HTTP mapping, identity/scope derivation (including missing
  identity), and rejection of unsupported combinations.
- **Integration:** TB server with a local provider: OpenAI Chat and Anthropic
  Messages, streaming and non-streaming, two-turn tool round trip, usage on
  repeat prompts (cache read/write), two auth identities not sharing KV,
  context overflow, busy/queue, and worker-crash recovery when isolation is on.
  Reuse the `internal/servertest` / `internal/protocoltest` harnesses. The
  prototype's `origin/experiment/tingly-infer` tests (`internal/servertest/infer_test.go`,
  `internal/client/native_test.go`, `internal/nativecache/scope_test.go`) are
  the seed.
- **Real model:** GoInfer CPU with the shared Qwen2.5-0.5B Q8_0 fixture,
  gated by the weight/library env (skips without them); llama.cpp CPU with the
  pinned runtime to match infer's own `TestBoxToolBridge` / `TestBoxCacheUsage`
  checks. No throughput assertions on the noisy host.
- **Build:** `CGO_ENABLED=0 go build ./...`, `./build/nocgo-smoke.sh`,
  `script/ci/run changed`; the integration PR updates the Go version pins.

## 11. Phased rollout

1. **P0 (this TEP):** this document + the local symlink spike. No code, no PR.
2. **P1 Chat:** local provider kind + `ClientPool` dispatch, `local_inference`
   config, Manager lifecycle, Anthropic and OpenAI native chat clients,
   streaming/tools/thinking, scope/identity + prefix reuse, usage mapping,
   error mapping, unit + fake-backend tests. Config-only (no UI, no model
   download).
3. **P2 UX/lifecycle:** `tb infer` CLI (setup/doctor/status/connect), provider
   UI card, model pull through `catalog` + `hfcache` once infer exports the
   runtime installer, isolation on by default.
4. **P3 Embeddings.** 5. **P4 Images/edit.** 6. **P5 Speech/OCR/TTS** and
   Apple native capabilities.
5. After tingly-infer is public: replace the symlink/replace with a pinned
   module version, drop the experiment branch dependency, keep the contract
   tests.

Each phase is additive and can ship behind the local provider being absent by
default; no existing provider or scenario changes behavior.

## 12. Open questions for the user

1. **Provider shape and config location:** new provider kind/local auth type
   with one provider holding many models (recommended), or one provider per
   model? `local_inference` in `config.json` vs the DB (providers/rules are in
   SQLite; paths are operator config)?
2. **Model and runtime supply:** should TB itself pull models and install
   llama.cpp/sd.cpp/whisper runtimes (needs infer to export its installer), or
   delegate to the `tingly-infer` CLI and have TB only reference paths? Which
   starter models appear in a first-run flow?
3. **Cache defaults:** `PrefixSlots` default (off or e.g. 2), `Sessions` on or
   off, cross-conversation reuse per user (`Identity.Session` empty) vs strict
   per-conversation isolation, and which credentials may use 1h `cache_control`
   pins.
4. **Process isolation default:** on (safe from native crashes, ~3–4% slower,
   requires `MaybeRunWorker` in `main`) or off (in-process, faster)?
5. **Unsupported feature policy:** for OpenAI-only fields TB cannot express
   through infer (`response_format` is supported — what about logprobs,
   penalties, `reasoning_effort`, Responses-only features), and for TB's
   server tools/MCP on a local model: reject with a clear 400, or emulate in TB?
6. **Repository and licensing:** when does tingly-infer become public; is MPL
   2.0 (+ commercial) compatible with shipping it inside TB's binary and
   desktop builds? Should local inference be compiled into every TB build or
   behind a build tag/feature flag until stable?
7. **Go toolchain:** accept bumping TB's modules and CI from Go 1.26 to 1.27 in
   the first integration PR?

## 13. Infer-side follow-ups (do not change infer from this TEP)

- **Public runtime installer/verifier.** `internal/llamapack`,
  `sdcpppack`, `whisperpack`, `mlxpack` and `bundle` are internal; only
  `catalog` and `hfcache` are importable. TB cannot install or verify pinned
  native runtimes through the library yet. Either export a setup package or
  document a stable `tingly-infer setup/doctor --json` contract for TB to call.
- **Anthropic wire parsing** in `protocol/` is future work; TB does not need it
  while it keeps its own protocol layer.
- **Lossy mappings** already recorded by infer: `tool_result.is_error` has no
  template flag (rendered as `Error: ` prefix), `redacted_thinking` is
  dropped, trailing assistant prefill and document blocks are rejected.
- **Test seam for embedders:** TB tests need a fake backend on the TB side; an
  exported scripted backend from infer is optional.
- **Standalone config parser** (`cmd/tingly-infer`) is not importable; TB
  uses `infer.ModelConfig` directly rather than the service YAML.
- **Module publication:** no public module version exists yet; the symlink +
  `go.mod replace` setup is the temporary link.

## 14. P1 implementation on the local branch (2026-12-25)

> Names below are the P1 ones. The user renamed the feature to **infer**
> (`internal/infer`, `/api/v1/infer/...`, `_global.infer`, config `infer`,
> `@tingly/infer`); the mapping is in
> [infer-extension.md §6](./infer-extension.md#6-mapping-the-p1-code).

What the first local-only implementation covers (verified end to end on this
machine with Qwen2.5-0.5B Instruct Q8_0 on GoInfer CPU):

- **Wiring:** `go.mod` requires `github.com/tingly-dev/tingly-infer` and
  replaces it with the relative path `./infer`; `/infer` is gitignored. The
  symlink is local setup (`ln -s /path/to/tingly-infer ./infer`), and the
  committed relative `replace` means any checkout of this branch needs that
  symlink until the module is published. `go mod tidy` bumped the root
  module to `go 1.27.0` (infer's minimum) and `go.work` was raised to match;
  the GitHub workflows still pin Go 1.26 and must follow in the integration
  PR. `go.sum` gained infer's transitive modules; `go.work.sum` stays
  gitignored.
- **Config:** `local_inference` in `config.json` (`models[]` with `id`, `path`
  and infer's CPUOptions subset + `keep_alive`, `preload`, `pinned_only`,
  `isolation`, policy fields; `max_loaded`). `internal/localinfer.New` builds
  `infer.NewManager`. The manager opens at server construction and closes in
  `Server.Stop`; `infer.MaybeRunWorker()` is the first call in
  `cli/tingly-box/main.go`.
- **Local provider:** `ai.Provider.IsLocal()` matches an `infer://` APIBase
  (`typ.NativeInferBase = "infer://local"`); it is registered through the
  existing `tb provider add` + `tb rule add` flow with `api_style anthropic`
  (a dedicated auth type is deferred). `ClientPool` dispatches local providers
  to `localAnthropicClient`, which implements the Anthropic client contract
  (V1 and Beta, streaming and non-streaming) and maps requests to
  `infer.Message.Blocks` + `infer.ChatOptions` (system blocks with
  `cache_control`, text/thinking/tool_use/tool_result/image blocks, tools,
  tool_choice including `disable_parallel_tool_use`, thinking budget,
  temperature/top_p/top_k restored as sampling extras, stop sequences). OpenAI
  Chat/Responses reach the same client through TB's existing conversion to
  Anthropic Beta, so OpenAI tool calls, streaming and usage come back through
  the normal converters. `localOpenAIClient` answers `ListModels` and reports
  other OpenAI-interface calls unsupported without dialing a URL.
- **Errors:** infer's `ErrBusy`/`ErrWorker` → 429, `ErrClosed` → 503,
  `ErrContextOverflow`/`ErrPolicy`/`ErrUnsupported`/`ErrIdentity` → 400 via
  `protocol.HTTPStatusError`, which `ClassifyUpstreamFailure` now recognizes.
- **Tests:** `internal/client/local_anthropic_test.go` covers request/response
  mapping, stream block events, usage split and error mapping with a fake
  engine (no model needed). `internal/servertest/local_inference_test.go`
  (`TestLocalInferenceLive`, gated on `TINGLY_INFER_MODEL`, optional
  `TINGLY_INFER_MODEL_ID`, `TINGLY_INFER_LIB`, `TINGLY_INFER_BACKEND`) drives
  the real gateway over HTTP: auth rejection, Anthropic and OpenAI non-stream
  and stream chat, and forced tool calls on both protocols.

Reproduce the live check:

```sh
ln -sfn /path/to/tingly-infer ./infer   # already present in this worktree
# config.json: {"local_inference":{"models":[{"id":"qwen2.5-0.5b","path":"/abs/qwen2.5-0.5b-instruct-q8_0.gguf","context":2048,"queue":4}]}}
tb --config-dir "$CFG" provider add "Local" "infer://local" "local" anthropic
tb --config-dir "$CFG" rule add --scenario openai   --request-model local-chat --provider Local --model qwen2.5-0.5b
tb --config-dir "$CFG" rule add --scenario anthropic --request-model local-chat --provider Local --model qwen2.5-0.5b
tb --config-dir "$CFG" start --no-daemon --browser=false --host 127.0.0.1 --port 18477
# then POST /tingly/anthropic/v1/messages (x-api-key) and /tingly/openai/v1/chat/completions (Bearer)
TINGLY_INFER_MODEL=/abs/qwen2.5-0.5b-instruct-q8_0.gguf \
  CGO_ENABLED=0 go test -count=1 -run '^TestLocalInferenceLive$' ./internal/servertest
```

Not in P1: prefix/identity cache wiring (`prefix_slots` is parsed but the
client does not yet set `ChatOptions.Prefix`/`Identity`), native OpenAI client
fields (`response_format`, logprobs, penalties, seed), `count_tokens`,
embeddings/images/speech/OCR, catalog/`hfcache`/setup UI or CLI, provider UI
metadata/model list integration, hot reload of `local_inference`, and a live
test of `Isolation` (the worker hook is in place; not exercised end to end).
The OpenAI stream still includes usage in the final chunk via TB's normal
stream usage path; the Anthropic `message_start` usage is zero because infer
reports usage after generation and `message_delta` carries the full counts.
