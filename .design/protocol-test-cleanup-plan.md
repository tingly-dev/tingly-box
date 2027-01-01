# Protocol test cleanup plan (`internal/protocol/...` + `internal/protocoltest/...`)

Status: **proposal, no code changed.** Research done on `main` @ ba3e3d03d (2027-01-01).
Goal (from the user): re-examine all tests in both trees and reorganise / merge / delete /
speed up, using **VModel** (`vmodel/`, `virtualserver.NewService()`) as the standard in-process upstream.

How the numbers below were obtained: `go test -count=1 -json` (no `-race`, not `-short`) on
`./internal/protocol/...` and `./internal/protocoltest/...`. The ~445 s `-race` figure is the
user's/CI's earlier measurement and was **not re-measured**. Duplication claims below come from
file/func names and targeted reading, not from diffing assertions — each merge PR must confirm
with a coverage diff (see "Verification rule").

## 1. Inventory

| | files | `Test*` funcs | lines | executed cases (pass) |
|---|---|---|---|---|
| `internal/protocol/...` (24 pkgs) | 150 | 855 | 35.6k | 1703 (plus ~0 skips except live-key ones) |
| `internal/protocoltest/` (1 pkg, + 23.7k lines of non-test harness code) | 54 | 170 | 6.8k | 2042 |

### 1.1 `internal/protocol` by package

| pkg | funcs / lines | covers | fixtures |
|---|---|---|---|
| `request` | 132 / 7.3k | request transforms between every protocol pair, cache_control, images, thinking, tool repair | hand-written Go structs/JSON, many small table tests |
| `stream` | 127 / 6.8k | stream converters (OpenAI↔Anthropic↔Responses↔Google), passthrough, wire events, TTFT, teardown | hand-written SSE/iterators, 3 `*_golden_test.go` (inline goldens), 2 `*_vmodel_e2e_test.go` (vmodel) |
| `transform` | 165 / 4.8k | transform chain, vendor/consistency/thinking/tool-block transforms | Go structs; `fullchain`, `chain`, `vendor`, `consistency` overlap in setup |
| `ops` | 100 / 3.1k | per-vendor request/response ops (deepseek, gemini, kimi, nvidia, cursor, claude-code) | hand JSON; cursor-compat uses `testdata/cursor_compat` golden + `-update` |
| `assembler` (+`streamemit`) | 89 / 2.3k | stream → final-message assemblers | hand-written events |
| `nonstream` | 37 / 1.8k | non-stream response converters | hand-written |
| `stage` (+5 subpkgs) | 66 / 3.5k | Protocol Stage bridges, compose, upstream, toolround | `stage/upstream` uses httptest stubs; others in-memory |
| root `protocol` | 49 / 1.6k | context, loop, upstream error, gjson retention (heap measurement, 4.3 s) | hand-written |
| `token`, `usage`, `metaid`, `thinking`, `ids`, `sse`, `wire`, `toolnamespace` | ~70 / ~2.0k | leaf helpers | table tests |
| `test` | 22 / 1.3k | **no `_test` for CI**: `manual_test.go` (live Google key) + `provider_model_e2e_test.go` (`//go:build e2e`) + empty-ish `benchmark_test.go` | live key / build tag |

### 1.2 `internal/protocoltest` by group

| group | files | what | runtime (non-race, full) |
|---|---|---|---|
| Semantic matrix | `matrix_test`, `matrix_config_test`, `flag_paths_test`, `thinking_limits_test`, `idempotent_mechanism_test` | DefaultPairs × scenarios × stream/non-stream through a real gateway + `VirtualServer` (= `benchmark.Server`, **not** `virtualserver.Service`); 598 + 201 + 141 + 93 cases. `flag_paths`/`thinking_limits` skip in `-short` | tens of s (parallel) |
| In-memory bridge/IR | `bridge_matrix`, `bridge_equivalence`, `ir_roundtrip` (540 lines) | Protocol Stage bridges in memory (no gateway); IR round trips | few s |
| Round-trip/wire e2e | `roundtrip`, `golden`, `content_shapes`, `response_model`, `response_retention`, `cache_*`, `claude_passthrough`, `vendor_transforms`, `google_*`, `xai_responses`, `qoder_anthropic`, `usage_record`, `compaction_state`, `limits_e2e` | named wire expectations per feature | s each |
| Web tools | `native_websearch` (398), `native_websearch_golden`, `server_webtools_e2e`, `guardrails*`, `mcp_*`, `toolround_*memory` | server-tool loops | ~1–3 s each |
| Duo/Trio (load + memory) | `duo_*`, `trio_test` | real gateway under load, memory slope, backpressure. **`duo_test`, `trio_test` skip in `-short`** | **the bulk**: DuoAnthropicMemory 34.8 s, DuoMemory 24.9 s, TrioFunctionalAndLoad 18.6 s, DuoBackpressure 14.3 s, TrioMemory 11.9 s, DuoFunctional 7.1 s ≈ 112 of 157 s |
| Clients/agents | `client_subprocess`, `agent_oauth`, `agent_real`, `virtual_client*`, `virtual_server*` | SDK/CLI drivers, tests of the harness itself | <1–4 s |
| Externally gated | `real_claude_websearch` (needs `TB_REAL_CLAUDE=1`), `codex_completion_e2e` (needs `TINGLY_CODEX_BIN`) | real CLIs | skipped in CI |

Harness code (non-test) in `protocoltest` is 23.7k lines — 3.5× the test code — and is shared with
`cli/harness` and `script/ci/checks/harness-*.sh` (`harness-trio`, `harness-duo-usage`, …). Same
scenarios therefore run up to three times: `go test`, harness CLI `matrix`, and harness CI jobs.

### 1.3 Measured runtime (this machine, non-race)

- `internal/protocol/...`: **6.6 s** total, of which 4.4 s is one test (`TestCopyingBodyDoesNotReduceRetention`,
  heap measurement, already `-short`-gated). Not a runtime problem; the problem there is structure.
- `internal/protocoltest`: **157 s** (one package, so it is also the critical path for `go-root`).
  Under `-race` the user saw ~445 s (≈2.8×). Six Duo/Trio tests are ~70 % of it; everything else is ~45 s.
- Skipped in a plain run: 8 live-key tests in `protocol` (`TestAnthropicNonStreamRequest`, 2× `protocol/test`,
  `TestHandleAnthropicToOpenAIStreamResponse`, 2× chat→responses stream, 2× `TestOpenAIChatToAnthropicStream*`),
  plus `TestRealClaudeWebSearch`, `TestCodexResponsesCompletionE2E`. None ever runs in CI.
- `go-root.sh` runs `go test -race -short` on affected packages, so Duo/Trio/flag_paths/thinking_limits are
  **not** in the PR gate; they run via harness workflows only (`harness-pr.yml`, `harness-matrix.yml`).

## 2. Problems found

1. **Live-key tests that never run** (8 above + `protocol/test/manual_test.go`). They hard-code
   `model := ""` in two of them (`TestOpenAIChatToAnthropicStream` sets `model := ""` then skips when
   empty — it can *never* run even with a key). Dead code. Each has a vmodel-covered sibling or can get one
   (#3524 did this for usage ordering: `*_vmodel_e2e_test.go`).
2. **Tests of nothing / build-tag-only**: `protocol/test/provider_model_e2e_test.go` (20 funcs, `e2e` tag,
   never built in CI; only `transform/e2e_test.go` is run by `Taskfile` `-run TestE2E`). Its name says
   "e2e" but it is a transform-chain unit test with a provider host; it overlaps `transform/fullchain_test.go`
   and `transform/vendor_test.go`. `protocol/test/benchmark_test.go` has 0 `Test` funcs.
3. **Two different "mock providers"**: `protocoltest.VirtualServer` wraps `vmodel/benchmark.Server`
   (scenario responder), whereas `protocol/stream/*_vmodel_e2e_test.go`, and `stage/upstream` each build their
   own server (`virtualserver.NewService()` or hand httptest). Each ad-hoc one re-implements `closeNotifyRecorder`
   (4 copies: `protocol/loop_test.go`, `stream/openai_to_anthropic_test.go`, `protocolserver`, `server`).
4. **Duplicated coverage (to verify per PR)**:
   - Same transform asserted at three levels: `request/*` (func), `transform/*` (chain), `protocoltest` matrix
     (gateway). e.g. Anthropic↔Responses: `request/anthropic_to_responses_test`, `request/openai_responses_to_anthropic_test`,
     `stream/anthropic_beta_to_openai_responses_golden_test`, `protocoltest` matrix + `bridge_matrix` +
     `ir_roundtrip` + `bridge_equivalence`. `bridge_matrix`/`bridge_equivalence`/`ir_roundtrip` are three
     in-memory pair×scenario loops in one package with separate skip logic.
   - Vendor (deepseek/kimi/nvidia/gemini) checks live in `ops/`, `transform/vendor_test` (941 lines),
     `request/*deepseek*`, `protocol/test/provider_model_e2e`, `protocoltest/vendor_transforms`.
   - `transform/`: `chain_test` (547) / `fullchain_test` (689) / `consistency_test` (445) / `vendor_test` each
     define their own context constructor (`newFullChainContext` …).
   - `protocoltest/roundtrip_test.go` (10 named tests) mostly duplicates what `TestMatrixSingle` already exercises.
5. **Slow**: Duo/Trio memory/load tests (≈112 s of 157 s) — by design (they drive real request volume to measure
   heap slope); cause is request count, not I/O. They are correctly skipped in `-short`, but are also
   run by harness jobs (`harness-trio`), i.e. twice. `TestCopyingBodyDoesNotReduceRetention` 4.3 s for a 3-line intent.
6. **Flaky-prone patterns**: ~1285 leftover `*-project` dirs in the thread TMPDIR (`pv-env-*-project`, `duo-*-project`)
   — `TestEnv` makes a sibling `<config dir>-project` beside `t.TempDir()` config dirs and nothing removes it
   (known pitfall, memory `test-config-dir-project-sibling`; since #3446 go-root fails on leftovers).
   Two-minute-scale heap-slope assertions depend on machine load. `time.Sleep` in tests: only 2 occurrences — fine.
   Global mutable `knownGaps` map (written at init; read-only later — OK but untyped).
7. **Goldens**: `-update` exists in 3 places, each with its own `flag.Bool("update")` and README text
   (`protocoltest/golden_test.go`, `native_websearch_golden_test.go` — same package, *one* flag — and
   `ops/request_openai_cursor_compat_golden_test.go`). The three `stream/*_golden_test.go` files keep goldens
   inline in Go with **no** regeneration tooling. 44 files under `testdata`; no single doc on policy.
8. **Stale/misleading**: `test-infrastructure.md` still says protocoltest `VirtualServer` is its own thing, while
   it is now a thin wrapper over `benchmark.Server`; `protocol/test/` package name "test" says nothing;
   `nonstream_test.go` compares a "legacy" helper to the "pure" one — verify the legacy function still has callers;
   `protocoltest` skip messages like "run via `harness matrix --mode=flag_paths`" are correct but make the
   combination suites invisible to the PR gate.
9. **Table-test opportunities**: `request/` has 132 funcs in 7.3k lines (many `TestX_CaseN` of identical shape);
   `ops/request_openai_*` (deepseek/gemini/kimi/nvidia/extensions) are parallel structures; `transform/vendor*`.
10. **Missing coverage** (pair × stream/non-stream × tools): the matrix covers `DefaultPairs()` × `AllScenarios()`,
    but (a) it does not run in `-short`/PR gate for flag_paths and thinking_limits; (b) Google as *upstream* in
    tool-loop and Duo is missing (noted in memory: duo chain lacks Google/tool-loop); (c) mid-stream error /
    truncation per pair exists only for a few pairs (`roundtrip` 3 tests) rather than as matrix scenarios;
    (d) stream converters (`stream/`) are tested on hand-built iterators, never against a real SDK stream of a
    wire-accurate server except 3 vmodel tests.

## 3. VModel's fit

What it already does (from `vmodel/README.md`, `.design/vmodel*.md`, and code):
- Protocol-compliant **Anthropic (v1+beta), OpenAI Chat, OpenAI Responses** endpoints, streaming + non-stream;
  defaults `virtual-gpt-4`, `virtual-claude-3`, `echo-model`; text, tool calls (`ask-user-question`, …),
  reasoning, usage shapes (`RegisterStreamTestMocks`: prompt/completion/cache/reasoning usage).
- Error catalog: `RegisterErrorMocks` / `RegisterExtendedErrorMocks` / `RegisterAllErrorMocks`
  (pre-content 429/500, mid-stream close/event, 401/403/5xx/400), plus `error_injection.go` and `sequence` models
  (ordered responses for retry/failover), `script`, recorded responses, `spec.Definition` YAML/JSON loader.
- Standalone listener (`tb vmodel`, random port, `/healthz`), `vmodel/vmodeltest` client, `vmodel/benchmark`
  scenario server with request capture + endpoint hit counters (this is what `protocoltest` uses), `capture`.
- Harness link: `protocoltest.VirtualServer` → `benchmark.Server`; `cli/harness matrix --config vmodel/testdata/unified.yaml`;
  `script/ci/checks/harness-*.sh` run via `go run ./cli/harness …` against the same server.

Gaps to fill (each must be added *outside* `RegisterDefaults`, per the README registration discipline):
1. **Google generateContent** endpoint in `virtualserver` (`vmodel/benchmark` and the standalone `vmodel/spec` runtime serve Google; the production
   `virtualserver.Service` handlers do not — grep-level finding, confirm in phase 5). Needed to make Google a first-class pair member.
2. **One upstream for tests**: unify `benchmark.Server` (scenario-driven, captures requests) and
   `virtualserver.Service` (model-driven). Proposal: `vmodel/vmodeltest.NewUpstream(t, opts...)` that mounts the
   `virtualserver` handlers **plus** request capture/hit counting, and can load `protocoltest.Scenario` as
   `spec.Definition` — one helper, returns `BaseURL(protocol)`, `Requests()`, `Hits()`.
3. **Scenario ↔ Definition parity**: a scenario library (text, tool call, parallel tool calls, thinking+signature,
   image, cache-usage, truncated `max_tokens`, mid-stream error, pre-stream error) expressed once as `spec.Definition`
   and consumed by both `go test` and harness CLI.
4. **Wire-fidelity sentinels**: usage-chunk after `finish_reason` (done in #3524), `[DONE]` framing, `response.completed`
   ordering for Responses, Anthropic `message_delta` usage — make these named vmodel behaviours, not test-local code.
5. **Deterministic clock/ids** option, so goldens need no scrubbing.

## 4. Target structure

```
internal/protocol/**            unit tests only: pure functions, hand-built inputs, table-driven.
                                NO network, NO env, NO skip. Uses protocoltest/testkit (below).
internal/protocol/stream/...    converters tested via vmodeltest.NewUpstream + real SDK client (few, high value);
                                everything else via hand iterators.
internal/protocoltest/          e2e only: TestEnv(gateway)+upstream. Layout by concern:
   matrix_*                     ONE pair × scenario × stream matrix driven by vmodel scenario library (replaces
                                bridge_matrix / ir_roundtrip / bridge_equivalence / most of roundtrip).
   feature_*                    named-feature wire tests (web tools, cache, thinking, failover, usage) — table tests.
   load_* (tag or TB_LOAD=1)    Duo/Trio memory/load/backpressure — moved out of `go test ./...`, run by harness jobs only.
   live_* (tag `live`)          real claude/codex/keys — explicit tag, documented, never skipped-by-env silently.
internal/protocoltest/testkit   shared helpers: NewUpstream, ClosingRecorder (one closeNotifyRecorder),
                                Golden (one -update flag), temp config dirs incl. the `-project` sibling cleanup.
testdata/                       one policy (below).
```

**Golden policy**: goldens only for *wire output* (SSE/JSON) where a human diff matters; one `testkit.Golden(t, name, got)`
with a single `-update` flag and `UPDATE_GOLDEN=1`; files under the owning package's `testdata/`, never inline Go
strings longer than ~20 lines; nondeterminism removed by vmodel deterministic ids/clock, not ad-hoc scrubbing.
README in each `testdata/` says the one regen command.

**-short policy**: `-short` = everything in `internal/protocol/**` + `protocoltest` matrix at *reduced* breadth
(all pairs × core scenarios {text, tool, error}, streaming both) + feature tests. Full = adds the extended scenario
set (flag_paths, thinking_limits). Load/memory tests never in `go test ./...`; they keep their harness jobs
(so no coverage is lost; they stop running twice). The go-root PR gate then runs a strict superset of today's
(`-race -short`) plus the matrix subset that today only runs in harness workflows — must be benchmarked first.

**Impact estimate (rough guesses, not measured)**:
- Lines: delete ≈ 3–4k lines of tests (dead live-key tests ≈ 0.8k, `protocol/test` ≈ 1.3k, `roundtrip`/`bridge_*` dedupe
  ≈ 0.6k, table-test compaction in `request/ops/transform` ≈ 1.5–2.5k); add ≈ 1k (testkit + scenario library).
  Net ≈ −2.5k to −3k of the 42k test lines (~7 %). The larger win is harness code (23.7k lines) once the
  two mock-server stacks are unified — needs its own estimate after phase 3.
- Runtime: `go test` on protocoltest full: 157 s → ~45 s (load tests moved out); `-race` 445 s → ~130 s estimated
  (same ≈2.8× factor). `-short` gate likely +10–20 s when the matrix subset joins it. `protocol/...` unchanged (≈7 s).

## 5. Phased plan (each phase = one small PR, independently mergeable)

| # | PR | scope | risk | verification |
|---|---|---|---|---|
| 0 | Baseline + coverage tooling | record per-package `-coverprofile` and the case-name list (`go test -json`) into `.research/`; add nothing to code | none | rerunnable script; used by all later PRs as the "no coverage lost" check |
| 1 | Delete dead tests | remove the 8 never-running live-key tests and `protocol/test/manual_test.go`, `benchmark_test.go`; convert the ones with real value (chat→responses stream, anthropic→openai stream) to vmodel (pattern: #3524) | low | `go test ./internal/protocol/...`; coverage of converters ≥ before |
| 2 | Decide fate of `e2e`-tag tests | move `provider_model_e2e` + `transform/e2e_test` into `transform/` as normal tests (drop tag, drop name "e2e"), dedupe against `vendor_test`/`fullchain_test`; remove Taskfile `-tags=e2e` line | low | case-name diff from phase 0; the tests now run in go-root |
| 3 | `testkit` helpers | one `ClosingRecorder`, one `Golden` with a single `-update` flag, temp-config-dir helper that also removes the `-project` sibling (fixes ~1285 leftovers); migrate callers mechanically | low–med (mechanical, many files) | `go vet`, full tests, `ls $TMPDIR` after run shows no leftovers; `script/ci/run changed` |
| 4 | Golden unification | move the 3 inline `stream/*_golden` cases to `testdata/` with `testkit.Golden`; write one `.design` section + per-testdata README; cursor_compat golden onto same helper | low | regenerate with `-update`, `git diff` empty |
| 5 | vmodel upstream unification | add `vmodeltest.NewUpstream`; add Google to `virtualserver`; make `protocoltest.VirtualServer` a wrapper over it (or delete it) while keeping the public API the harness uses; add deterministic id/clock | **med–high** (touches shared harness + CLI + CI checks) | `go run ./cli/harness matrix` before/after identical report; `harness-pr` config; full `protocoltest` |
| 6 | Scenario library in vmodel | move `AllScenarios()` to `spec.Definition`s; add missing scenarios (parallel tools, truncation, mid-stream error per pair, Google tool-loop) | med | matrix case count up, no new red; known-gap registry updated |
| 7 | Merge in-memory matrices | fold `bridge_matrix`, `bridge_equivalence`, `ir_roundtrip`, `roundtrip` into the one matrix (or keep the in-memory variant as a mode of it) | med | case-name diff; removed cases each mapped to a matrix case |
| 8 | Split load tests | move Duo/Trio memory/load/backpressure behind tag `load` (run by harness jobs, which already run them); keep one functional Duo + Trio smoke in default | med (CI wiring; risk of silently losing a regression guard) | harness-duo-usage / harness-trio still green; `go test ./internal/protocoltest` time; `-race` time re-measured |
| 9 | Table-test compaction | `request/`, `ops/request_openai_*`, `transform/vendor*` — one package per PR | low each, but many | per-package coverage ≥ before; line count |
| 10 | Docs | update `test-infrastructure.md`, `vmodel.md` (add "standard upstream" section), this doc's status | none | — |

**Verification rule (all phases):** diff the set of executed test-case names and the package coverage against the phase-0
baseline; any removed case must be mapped to a kept one in the PR description. `script/ci/run changed` green.

## 6. Decisions for the user

1. **Delete vs. convert live-key tests** (phase 1): delete all, or port the 3–4 with real value to vmodel? (recommend: port what has unique assertions, delete the rest.)
2. **Load/memory tests out of `go test`** (phase 8): OK to make them tag-gated and covered only by harness CI jobs? This shrinks local/PR runtime most but changes what "go test passes" means.
3. **Unify on `virtualserver.Service` vs keep `benchmark.Server`** (phase 5): which is the canonical in-process upstream? (recommend: one `vmodeltest.NewUpstream` on top of `virtualserver`, `benchmark` keeps only load/bench.)
4. **Add Google endpoint to `virtualserver`** (production endpoint surface grows?) or keep it test-only in `vmodeltest`. README discipline suggests test-only.
5. **PR-gate budget**: may the `-short` gate grow by ~10–20 s so the core matrix runs on every PR?
6. **Scope of table-test compaction** (phase 9): do it opportunistically only when touching files, or as a dedicated sweep?
7. **Where scenarios live**: `vmodel/spec` (shared with CLI/harness) vs `protocoltest`. (recommend `vmodel/spec`.)
