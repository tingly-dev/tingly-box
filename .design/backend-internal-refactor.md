# Backend `internal/` review and phased refactor plan

**Progress.** P1a and the four P3 changes landed. P4c is implemented in
[#3387](https://github.com/tingly-dev/tingly-box/pull/3387) and awaits merge. See [agent configuration](agent-config.md)
for the current file writers, callers and compatibility decisions. Some P1b candidates
remain in the tree. The [phase table](#6-phased-plan) tracks the remaining work.

**Audit baseline.** The 2026-11-19 review measured `main` at `f5235a0f5` and was rebased onto `25e8e5f99`. Counts, line numbers and graph measurements refer to that snapshot. Later status updates cite the relevant changes.
The review follows steps 1–6 of the [October audit](backend-organization.md). Section 5 revisits its backlog.

## 1. Method

Recheck measurements against the working tree before acting on a finding. A zero reference count alone does not establish that an API, optional feature or file format can be removed.

- **Import graph** — `go list -f '{{.ImportPath}}|{{.Imports}}|{{.TestImports}}|{{.XTestImports}}' ./...`, then grouped by top-level package. Production and test imports are kept apart.
- **Unreferenced symbols** — a small `go/packages` + `go/types` pass (`Tests: true`) that records every package-level func/type/var/const and method defined in a non-test file under `internal/`, then counts uses from non-test files vs `_test.go` files. "Prod-unused" = zero uses outside the definition in the scanned production packages. Repeat the analysis after each removal to account for references between candidates. `golang.org/x/tools/cmd/deadcode` panics on Go 1.26 here (`rta` nil deref), so it was not used. The result was identical for `GOOS=linux`, `windows` and `darwin` (the `!windows` / `windows` files add no differences), and nothing is behind a build tag except `e2e` tests.
- **Function length** — `go/ast` line count per `FuncDecl`.
- **Documentation cross-check** — Check design notes, package READMEs, fixtures and consumers outside the module before retiring a symbol. Track deliberate extension points separately from unused implementation details.

Limits of the method: methods are not interface-aware (704 prod-unused methods are mostly interface implementations, so they are only counted, not listed); reflection / `go:linkname` use would not show (none found); only the root module's `internal/`, `pkg/`, `vmodel/`, `cli/` and `gui/wails3` were loaded. `gui/wails3` does not build on this box (no gtk4/webkit), but its import of `internal/` was type-checked for the symbol pass.

## 2. Architecture snapshot

`internal/` is ~152k non-test Go lines in 42 top-level directories. Biggest: `protocol` 26.0k, `server` 26.3k (incl. 30 `module/*` directories), `protocoltest` 13.9k (dev tooling), `protocolserver` 11.1k, `client` 9.4k, `config` 9.2k, `command` 8.7k, `db` 7.0k, `mcp` 6.6k, `guardrails` 4.6k, `routing` 4.2k.

Intended layering (from `backend-organization.md` §2 and the per-package design docs) and what it actually is:

```
cli/tingly-box ─▶ command ─▶ app ─▶ server ─▶ server/module/* , protocolserver
                                  │              │
 gateway core:   protocolserver ──┼─▶ routing ─▶ limits, loadbalance, obs
                   │ ▲            │      │
                   ▼ │            ▼      ▼
                 toolengine    recording  typ ◀──▶ (see §4.1)
                   │
                   ▼
   protocol ─▶ catalog ─▶ db      client ─▶ protocol, vision, vmodel/client
   config ─▶ db, client, guardrails/*, routing/smartrouting
```

What is clean and should be protected:

- **`limits`** (698 LOC) imports only `ai` and `clock`; `routing/{limits,limits_actor,stage_limits}.go` adapt it into the selector pipeline; `server/limits.go` is the wiring and `server/module/limits` the HTTP surface (`routing-limits.md`). The only smell is `server/limits.go:49-157` (policy warm-start from the usage DB, ~110 lines of logic sitting in the server root) — §3.4.
- **`loadbalance`** (1.3k) and **`clock`** are leaves (`ai`, `clock` only).
- **`usecase`** obeys its contract in `usecase-layer.md` (imports only `agent`, `config`, `typ`, `loadbalance`, `protocol`).
- **`server/module/*`**: the 30 directories under it are HTTP modules (`module.Module`, wired only in `server_modules.go`) plus three helper packages (`apierr`, `bind`, `paginate`). Apart from the helpers, `module/provider → providerquota` and `module/{projects,scenario} → statusline`, each is imported by `internal/server` only.
- **`worker/*`** has exactly one importer (`server`).
- **Boundary rules for the sibling modules hold**: `projects` is imported only by `server/server.go`, `server/server_control.go` and `server/module/projects/*` (its facade); `remote`/`imbot`/`agentboot` are only imported (`db → remote`, `command → remote`, `server → remote`).

Package-level Go import cycles do not exist (the compiler forbids them). The cycles that exist are **between top-level groups**, via different sub-packages (§4.1). They are what makes splitting or moving packages hard, so they come before any move in the plan.

## 3. Findings

Each item: evidence → problem → risk → phase (P1…P5, §6). Risk is the risk of the *change*, not of the finding.

### 3.1 Dead code

| # | Evidence | Problem | Risk | Phase |
|---|---|---|---|---|
| A1 | The task queue had no external importers. | Removed the subsystem and corrected the references to it. | — | P1a complete [#2646](https://github.com/tingly-dev/tingly-box/pull/2646) |
| A2 | The audit flagged about 80 symbols. The virtual registry adapter was removed in `4af9b2147`. [EstimateAnthropicTokens](../internal/protocol/token/anthropic.go) and [ConvertAnthropicToolsToOpenAIWithTransformedSchema](../internal/protocol/request/anthropic_v1_to_openai.go) still exist. | Recheck each candidate and its contract before deciding whether to remove it. | varies | P1b partial |
| A3 | **Unwired features** — zero references, but a design doc or a comment says they are meant to exist: `middleware/ratelimit.go` (failed-attempt IP limiter; `middleware/doc.go:78-84` says "not wired into the default route stack today"), `middleware/cors.go:28` `CORSWithConfig`, `obs/resolver.go:21,122` (`ResolveRecord`, `WalkSession`, reader side of the recording CAS), `guardrails/core/credential_alias.go:86,121` (`AliasContent`/`RestoreContent`), `protocol/ops/request_openai_codex.go:27` (`ApplyCodexResponsesTransform`; named in `protocol-client-boundary.md:56`, `protocol-transform.md:89`, `responses-namespace-tools.md:196`), `protocol/request/responses_to_chatgpt.go` (321 LOC, `ConvertResponseInputToChatGPTFormat` …), `protocol/stream/any_to_google.go:24,214` (OpenAI/Anthropic → Google *stream* converters, 367 LOC; `ttft.md:55,71` documents `sendGoogleStreamChunk` there; the non-stream twin `protocol/nonstream/any_to_google.go` is test-only). | Review intended use and coverage before changing these features. See C4 for the decision to retain Claude hooks. | low if deleted with docs, but a product call | decision → **P2** |
| A4 | Packages with no production importer: `protocol/assembler/streamemit` (≈530 LOC + README, `doc.go` `doc.go:21` names a consumer `internal/server/scenario_recording.go` that no longer exists), `protocol/stage/openaibridge` and `protocol/stage/responsesbridge` (≈1.07k LOC; only `protocoltest` imports them; `protocol-stage.md:12-13` lists them as the Chat/Responses bridges while `protocolserver` uses only `anthropicbridge`), `protocol/test` (3 test files only), `pkg/notify/examples` and the webhook/discord/email/slack providers (old open question #1). | Either not-yet-wired design or abandoned. | low | decision → P2 |
| A5 | Test-only production symbols: 86 funcs, 5 vars, 3 types, 11 consts, 318 methods are referenced only from `_test.go` (e.g. `config/config.go:179,186,194` `WithDisableMigration`/`WithDisableBuiltIn`/`NewDefaultConfig`, `db/*_store.go` `NewProviderStore`/`NewUsageStore`/…, `protocolserver/servertransform/transform_clean_header.go`, `vision/visionproxy/stub.go:38,47`). See C2 and C3 for the test helper moves. | Check whether each helper supports a test contract or an obsolete path. | varies | P2 |
| A6 | Left out of P1b on purpose: 13 unused `With*` options (`server/server_options.go:83,146,164,173,181`, `worker/tokenrefresh/refresher.go:94,101,108`, `protocol/transform/chain.go:81,91`, …), 57 consts (iota-like enums such as `typ/skill.go` `IDESource*`, `typ/type.go:149-153` `ThinkingMode*`), 8 DTO types in `server/module/{notify,oauth,usage}`, 2 funcs in `server/module/{oauth,guardrails}/handler.go` (`generateRandomSuffix`:1367, `validateInlineGuardrailsEditing`:1770), 28 funcs in `protocoltest`. | Enum sets and option APIs are API shape, not dead logic; the module DTOs are swagger-adjacent. Review the handler functions with their modules. | none–low | P2 |
| A7 | The audit flagged references in the database, Codex, multimodal, quota and organization docs. | The task references were addressed in P1a. See [Codex configuration](codex-config.md) and [agent configuration](agent-config.md) for current writers. Recheck remaining references with their owners. | low | ongoing |

### 3.2 Duplicate implementations

Re-checked against the 2026-10-01 audit; several of its items are already gone.

| # | Evidence | Problem | Risk | Phase |
|---|---|---|---|---|
| B1 | [Request transforms](../internal/protocol/transform) and [gateway transforms](../internal/protocolserver/servertransform) now have distinct package names. | The gateway package handles transforms needing server or MCP context. | — | P3b complete [#2680](https://github.com/tingly-dev/tingly-box/pull/2680) |
| B2 | [internal/agent](../internal/agent) owns rendering, file writes, previews, comparisons, backups and restore for five tools. [model.go](../internal/agent/model.go) holds generated file types. | HTTP handlers validate requests and resolve credentials. The CLI and TUI share [AgentUseCase](../internal/usecase/agent.go). Box persistence, migrations and routing rules stay in `internal/config`. | medium | P4c implemented in [#3387](https://github.com/tingly-dev/tingly-box/pull/3387) |
| B3 | `max_tokens` / thinking budget rewrites: the old audit listed 2–3 copies. Now `protocolserver/servertransform/transform_max_tokens.go` `fitThinkingBudget` delegates to `protocol/ops/request_thinking.go:122` `FitAnthropicThinkingBudget`, and `protocol/transform/openai_max_tokens_rewrite.go` only handles the OpenAI field-name rewrite. | **Already consolidated.** Nothing to do. | — | closed |
| B4 | Claude-Code impersonation: `protocol/ops/request_anthropic_claude_code_compat.go`, `protocol/transform/claude_code_compat.go` + `claude_code_version.go`, `client/claude_{round_tripper,betas,cch,version,tool_names}.go` (≈2.0k LOC together). The rule in `protocol-client-boundary.md` ("ops owns *what*, round tripper owns *when*") is followed; the split is by design. | Not a duplicate. Keep; only dead leftovers in `client/claude_round_tripper.go` were removed (A2). | — | closed |
| B5 | Round-tripper header stampers: `client/kimi_round_tripper.go:44-55`, `xai_round_tripper.go:26-31`, `opencode_round_tripper.go` have the same `struct{http.RoundTripper}` + `Header.Set` shape. | ~100 lines, three call sites. A `headerRoundTripper(inner, func(*http.Request))` would shave ~60 lines but costs readability of vendor-specific files. | low, low payoff | P5 (optional) |
| B6 | Protocol conversion matrix: per pair a `request/`, `stream/` and `nonstream/` file (e.g. `openai_to_anthropic` ×3: 356 + 477 + 251 LOC; Google: request 325+440, stream 967, nonstream 464). `anthropic_view.go` (925 LOC) already unifies v1/beta on the request side; `stream` and `nonstream` have no equivalent. The unreferenced Google-outbound stream converters (A3) are 367 of the 967 Google stream lines. | Large, but real behaviour — each is covered by golden tests. Folding `stream` into `stage` is the open question in `backend-organization.md` §5. | high | **not planned** until the Google direction is decided (A3) |
| B7 | [servertool.Executor](../internal/protocolserver/servertool/executor.go) still defines the MCP execution contract alongside `DefaultExecutor`. | Compare its callers and responsibilities with `internal/toolengine` before deciding whether any duplication remains. | unassessed | review pending |
| B8 | Session persistence in four stores, OAuth CLI (`command/oauth.go`) vs `module/oauth` (1.4k LOC `handler.go`), `command` vs `usecase` vs `module/*` for rule/provider/agent ops. | Taken from the old audit and **not re-verified** (needs a field-level diff). `usecase-layer.md` already covers the third. | n/a | unverified |

### 3.3 Dev/test code in the production tree

| # | Evidence | Problem | Risk | Phase |
|---|---|---|---|---|
| C1 | `internal/protocoltest` (13.9k non-test LOC, 43 test files): imported by `cli/harness` only (prod) — but it imports `server`, `protocolserver`, `config`, `mcp`, `appconfig`, `server/module/debug`. `protocoltest/duo_spec.go:14` → `internal/server`. | A second application built on the real server, living under `internal/`, counted in every "which packages depend on `server`" query. | medium (move + path rewrite) | P4 |
| C2 | Moved recording fixtures to [protocolserver/recordingtest](../internal/protocolserver/recordingtest) in [#2678](https://github.com/tingly-dev/tingly-box/pull/2678). | Removed the reverse dependency from recording into protocolserver. Other test packages keep their locations. | — | P3a complete |
| C3 | Routing fixtures now live in [test files](../internal/routing/test_helpers_test.go) and [routingtest](../internal/routing/routingtest) after [#2679](https://github.com/tingly-dev/tingly-box/pull/2679). | `client/transport_test_helper.go` and `protocol/ids.SetGeneratorForTest` remain separate review items. | low | P3a routing complete |
| C4 | [Claude installers](../internal/agent/apply_config_claude.go) read the embedded status line, notification and IM scripts. | Keep all three. Notification and IM approval are opt-in. [Tests](../internal/agent/apply_config_claude_test.go) cover repeated installation and preserving user hooks. | — | resolved in P4c |

### 3.4 Code in the wrong place

| # | Evidence | Problem | Risk | Phase |
|---|---|---|---|---|
| D1 | `server/limits.go:49-156` (`warmStartLimits`, `warmStartPolicy`, `seedWindow`; reads `db.UsageStore` minutes and seeds `limits` windows) and `server/limits.go:178-218` (`limitsDirectory`, a team/key directory adapter). | Policy logic in the server root; the `limits` package cannot import `db`, so the adapter belongs next to the module that consumes it. | low | P4 |
| D2 | Root handlers that are modules in all but name: `server/load_balance_handler.go` (398) + `load_balance_simulator.go` (346), `log_handler.go` (393), `model_request_handler.go` (381), `token_handler.go`, `trace_handler.go`, `status_handler.go`; `WebHandler` (`webui_handler.go`) wraps four of them. Load balancing is split between this and `protocolserver/load_balance.go`. | Not on the `Module` contract, so they are absent from `server_modules.go`; `server.go` keeps their deps (`server.go` is 692 lines, `NewServer` alone is 346). | medium | P4 |
| D3 | `config/model_resolve.go:155,210,321` calls `client.ModelLister` and `config/server_settings.go:307-314` calls `client.SetTransportConfig`. | `config` (a data package) performs network model listing and mutates the client package's global transport config; this is the only `config → client` edge and half of the `config`/`client`/`protocol` group cycle (§4.1). | medium (needs a seam) | P4 |
| D4 | Server and command options share [config.DefaultProjectsDir](../internal/config/projects_dir.go). | Removed the server dependency on command options. | — | P3b complete [#2677](https://github.com/tingly-dev/tingly-box/pull/2677) |
| D5 | `typ/type.go:9-12` imports `loadbalance`, `routing/smartrouting`, `tool`; `db/rule_store.go:11` imports `routing/smartrouting`; `db/provider_store.go:15` imports `protocol`; `obs/session.go:7` imports `typ`; `catalog/model_list.go:7` imports `db`; `guardrails/utils/credential_store.go` imports `db` and `config/guardrails.go` imports `guardrails/{core,evaluate,utils}`. | The "model" packages (`typ`, `db`, `obs`, `catalog`) reach up into behaviour packages (`routing`, `protocol`, `guardrails`) for type definitions. This is what ties `typ`, `db`, `routing`, `config`, `guardrails`, `catalog`, `client`, `protocol`, `vision`, `vmodel` into one 12-group strongly connected component. | medium–high (type moves) | P5 |
| D6 | `client/vmodel_client.go:8` imports `vmodel/client`; `vmodel` is production (`server`, `module/virtualmodel`) *and* test tooling (§3.3). | The vmodel runtime and its benchmark share one tree. | — | retained by design |

### 3.5 Oversized files and functions (non-test)

Counts on `main`; none of these is wrong by itself, they set the order for P4.

| File / function | Size | Note |
|---|---|---|
| `server/module/guardrails/handler.go` | 2296 LOC | largest production file; `UpdateGuardrailsPolicy` 131 lines, `InstallGuardrailsRegistryPolicy` 135 |
| `server/module/oauth/handler.go` | 1424 LOC | `AuthorizeOAuth` 277 lines, `createProviderFromToken` 210, `RefreshOAuthToken` 141 |
| `server/server.go` `NewServer` | 346 lines | the ~60-field `Server` struct wiring (old backlog #3) |
| `server/server_webui_api.go` `UseWebAPIEndpoints` | 275 lines | route table, not logic |
| `server/module/usage/routes.go` `RegisterRoutes` | 262 lines | route table |
| `protocol/stream/openai_responses_to_anthropic_converter.go` `processEvent` | 306 lines | state machine; golden-tested |
| `protocol/stream/openai_passthrough.go` `HandleOpenAIChatStream` | 291 lines | |
| `command/server.go` `startServerWithHook` | 234 lines | |
| `decision/convert.go` `ConvertRequest` / `ConvertResponse` | 233 / 231 lines | |
| `db/bot_access_store.go` 1115, `db/usage_record.go` 1058, `catalog/provider_catalog.go` 1007, `toolengine/generic_stream_interceptor.go` 968, `command/tui/quickstart.go` 935, `protocol/request/anthropic_view.go` 925, `mcp/runtime/runtime.go` 905, `config/migration.go` 905 | | Review cohesion before splitting. The Codex writer moved with B2. |

## 4. Dependency graph

### 4.1 Group-level strongly connected components

Top-level directories (production imports only; `internal/protocol/...` counts as `protocol`):

| SCC | Members | The sub-package edges that close the cycle |
|---|---|---|
| **S1** (12 groups) | `typ`, `routing`, `config`, `db`, `catalog`, `guardrails`, `client`, `protocol`, `forwarding`, `vision`, `obs`, `vmodel` | `typ → routing/smartrouting`, `typ → loadbalance`, `typ → tool` (`typ/type.go:9-12`); `db → routing/smartrouting` (`rule_store.go:11`), `db → protocol` (`provider_store.go:15`); `catalog → db` (`model_list.go:7`); `config → client` (`model_resolve.go:15`, `server_settings.go:10`), `config → guardrails/{core,evaluate,utils}`, `config → routing/smartrouting`; `guardrails/utils → db`; `client → vmodel/client` (`vmodel_client.go:8`), `client → vision/imagegen`; `protocol/stage/upstream → client, forwarding` (`upstream/openai.go:15`, `anthropic.go:14`, `upstream.go:21`); `forwarding → client` (`anthropic.go:10`); `protocol/ops → catalog`; `obs → typ` (`session.go:7`) |
| **S2** (cut in P3b) | `server`, `command`, `app` | Moving `DefaultProjectsDir` to `config` removed the edge from server to command options (D4). |
| **S3** (cut in P3a) | `protocolserver`, `recording` | Recording fixtures now live under `protocolserver`, removing the reverse edge (C2). |

None of these is a Go import cycle: each edge lands in a different sub-package (`smartrouting`, `options`, `recordingtest`, `stage/upstream`, …). They matter because they decide what can move where. In particular, `.design/protocol-client-boundary.md` states the dependency is one-way (`client → protocol`); in fact `protocol/stage/upstream` depends back on `client` (and on `forwarding`, which depends on `client`). The boundary document describes `protocol` outside `stage/`.

### 4.2 What the cycles mean for the plan

- **S2 and S3 were cut in P3.** Keep shared path resolution in `config` and server-dependent recording fixtures in `protocolserver/recordingtest`.
- **S1 cannot be cut by moving packages**; it needs type moves: `smartrouting` types and `loadbalance.Service` out of `typ`'s imports (or `typ` split into a type-only leaf), `protocol/stage/upstream` and `forwarding` moved to the `client` side or behind a small interface, `config`'s model listing behind a seam. That is why it is P5 and why PRs before it must not add new edges into S1.
- Leaves worth protecting from now on: `limits`, `loadbalance`, `clock`, `constant`, `tool`, `decision`, `lock`, and `usecase` (contract-checked).

### 4.3 Packages with one importer (merge/inline candidates)

`internal/protocolserver/servertransform` ← `protocolserver` (B1); `internal/guardrails/{pipeline,mutate}` ← `protocolserver` / `pipeline`; `internal/protocol/stage/{anthropicbridge,sdkstream,upstream}` ← `protocolserver`; `internal/toolengine` ← `protocolserver`; `internal/remotehost` ← `server/module/imbot` (116 LOC); `internal/mcp/local` ← `server/module/mcp`; `internal/otel/exporter` ← `otel`; `internal/server/hooks` ← `server`; `internal/worker/*` ← `server`; `internal/command/tui` ← `command`; `pkg/daemon` ← `command`. A single importer is not a defect (several are deliberate seams); `remotehost` (116 LOC) and `server/hooks` are the only ones small enough to question.

## 5. Status of the 2026-10-01 backlog

| Old item | Now |
|---|---|
| 1. Delete `internal/task` | **Done in P1a.** |
| 2. Move dev/test tooling | P3a moved recording and routing fixtures. The placement of `internal/protocoltest` and its CLI harness remains open (C1, P4a). |
| 3. Server god-struct (~60 fields) | Still open → D2, P4. `server.go` is 692 lines, `NewServer` 346. |
| 4. Remaining helper adoption (11 multi-key errors, ~33 bespoke binds) / root handlers → modules | Not re-measured; root handlers → D2. |
| 5. Protocol/client dedupe | B1, B3 and B4 are resolved. B5 and B7 still need review. |
| 6. Session persistence ×4 | Unverified (B8). |
| 7. Docs hygiene | P1a corrected task references. P4c consolidated the [agent configuration guide](agent-config.md). See A7 for the remaining review. |
| Open question 1 (`pkg/notify`) | Still open (A4). |
| Open question 2 (fold `swagger` / `afk` into root) | Out of scope for `internal/`. |
| Open question 3 (`stage` vs `stream`) | Still open (B6). |

## 6. Phased plan

The phase IDs below track scope. Linked PRs record implementation. For future moves, use `tingly-go move` or `rename` where available and verify callers. Treat `prune` results as review candidates. Run affected builds, vet and tests, check platform-specific code and compare the OpenAPI document for route changes.

| Phase | Status or proposal | Scope | Risk |
|---|---|---|---|
| P1a | **Merged** [#2646](https://github.com/tingly-dev/tingly-box/pull/2646) | Removed the task queue and updated its documentation (A1, A7). | — |
| P1b | **Partial** | Recheck the remaining A2 candidates, including B7. Preserve documented contracts and optional features unless their removal is agreed. | varies |
| P2a | Review optional features | For A3/A4, identify consumers and decide which features to enable, keep optional or retire. Update the corresponding documentation with each decision. | varies |
| P2b | Review test seams and options | A5/A6 need a case-by-case review of callers, compatibility and test coverage. | varies |
| P3a | **Merged** [#2678](https://github.com/tingly-dev/tingly-box/pull/2678), [#2679](https://github.com/tingly-dev/tingly-box/pull/2679) | Moved recording and routing fixtures (C2/C3). Keep `internal/web/dist/PLACEHOLDER.md` for embedding and `obs/PLANNING.md` for the recording design. | — |
| P3b | **Merged** [#2677](https://github.com/tingly-dev/tingly-box/pull/2677), [#2680](https://github.com/tingly-dev/tingly-box/pull/2680) | Shared the Projects directory helper (D4) and renamed the gateway transform package (B1). Retained the production `vmodel/client` dependency (D6). | — |
| P4a | Review the location of `internal/protocoltest` | C1 remains open. Its caller `cli/harness` already lives outside `internal/`. A move must preserve access to internal packages and update task and CI paths. | medium |
| P4b | Move root handlers into server modules | D2: `load_balance`, `log`, `model_request`, `token`, `trace`, `status` onto `module.Module`; also moves D1 (`limits.go` warm start) into `module/limits`. `openapi.json` must stay identical. | medium |
| P4c | **Implemented, awaiting merge** [#3387](https://github.com/tingly-dev/tingly-box/pull/3387) | B2 and C4 are covered by the [agent configuration decision](agent-config.md#who-owns-each-step). [Slot rules](../internal/config/cc_slots.go) and [copying profile routing to the default](../internal/config/cc_default_switch.go) remain box configuration. | medium |
| P4d | Review large files | Start with guardrails and OAuth handlers in §3.5. Keep cohesive files together and split only where responsibilities differ. | low |
| P5 | Break S1 | D3, D5, the `stage/upstream → client` edge: type-only leaf package for `typ`, `config` model-listing seam. One edge per PR, with an import-direction check (`go list`) in CI so S1 cannot regrow. | high |
| — | not planned | B6 (protocol matrix; waits on the Google decision), B8 (needs field-level diff). | — |

## 7. Questions for the owner

1. **A3** — Which remaining optional features should be enabled, retained or retired? Review the failed-login limiter and credential aliasing explicitly. The Claude hook decision is recorded in C4.
2. **A4** — are `openaibridge`/`responsesbridge` and `streamemit` planned work? They carry design docs; recommendation: keep until the stage pipeline decision, delete `pkg/notify` providers/examples if no plan.
3. **C1** — is `internal/protocoltest` allowed to move to a non-`internal/` path (e.g. `tools/`)? It must keep importing `internal/…`, so the target must stay inside the root module.
4. OK to enforce an import-direction check in CI after P5?
