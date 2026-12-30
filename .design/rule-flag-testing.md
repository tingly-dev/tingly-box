# Rule-Flag Behavior Testing

> For contributors adding or changing a per-rule flag (`typ.RuleFlags`) or
> working in `internal/protocoltest/flag_test.go`.
>
> Sibling of the protocol [`harness-matrix.md`](./harness-matrix.md). The matrix
> tests **protocol conversion** (A→B fidelity) and stays flag-free; this suite
> tests **rule flags** (per-rule request/response behavior). Keeping them
> separate avoids an `pairs × scenarios × flags` blow-up and keeps each
> concern's intent legible.
>
> It is wired into the harness as the **`flags`** section: run it via
> `harness matrix --mode=flags` (also included in `--mode=all`), or as
> `go test -run TestRuleFlags`. See the mode table in
> [`harness-matrix.md`](./harness-matrix.md#4-how-to-run).

---

## 1. What it tests, and why a separate suite

`typ.RuleFlags` are per-rule toggles that change how a request is transformed or
routed (rewrite a field, strip a header, fold a message, pin a session, …).
They are catalogued in `typ.RuleFlagRegistry()` — the single source of truth the
UI and this suite both read.

Before this suite the protocol matrix built every rule with **zero flags**, so
none of these behaviors had gateway coverage — even as flag-driven behavior grew
(e.g. Claude Code / Desktop default-on rules) and a flag-loss regression shipped
because nothing locked the contract.

The suite drives **one request per flag through the real gateway** with
`rule.Flags` set, and asserts the observable effect on either:

- the **upstream request** the mock provider received (`VirtualServer.LastRequest`), or
- the **client response** / chosen endpoint.

It does not re-test protocol conversion — it sets one flag and checks one effect.

---

## 2. Architecture

```
flagScenario()  ── one shared multi-turn mock (all 4 formats, advertises usage)
flagBaseRequest ── one representative multi-turn request that bakes in the
                   material flags act on (rich content, tools, system blocks,
                   max_tokens)
       ↓
SetupRouteWithFlags(src, tgt, flagScenario(), flags)  ── stamps rule.Flags
       ↓
TestEnv.dispatch → real gateway → VirtualServer (mock provider, captures request)
       ↓
assert on VirtualServer.LastRequest(kind)  /  client RoundTripResult  /  EndpointHits
```

Key pieces (all in `internal/protocoltest/`):

| Piece | Role |
|-------|------|
| `flagCase{key, run}` | one flag's full setup→send→assert, keyed by its registry key |
| `flagTB` | the `testing.TB` subset the cases use, so the same bodies run under `go test` (`*testing.T`) and the CLI (a recording shim) |
| `flagScenario()` | the single shared scenario (built from `MultiTurnScenario`'s mocks) |
| `flagBaseRequest(src, model, streaming)` | the unified multi-turn request material |
| `sendFlag(...)` | sends `flagBaseRequest` (+ optional body mutate / headers) through `dispatch` |
| `VirtualServer.LastRequest(kind)` | the forwarded upstream request, for assertions |
| `TestEnv.SetupRouteWithFlags(...)` | wires a route with `rule.Flags` set |
| `Matrix.ExecuteAllFlags()` | CLI executor — runs every case with the recording shim, returns `[]TestResult` |

The cases live in `flags.go` (a non-test file) so the CLI build can see them;
`flag_test.go` is just the two go-test entry points (`TestRuleFlags`,
`TestRuleFlagRegistry_FullyCovered`). Cases assert via the `flagTB` interface,
not `*testing.T` directly, which is what lets `ExecuteAllFlags` reuse the exact
same case bodies from the CLI (its shim records `Errorf`/`Fatalf` into
`AssertionError`s and runs `Cleanup`s).

One unified fixture is intentional: rather than each case crafting a bespoke
request, the multi-turn `flagBaseRequest` already carries the material, so a
case usually just sets its flag and asserts its slice. Only flags whose test is
inherently a field/shape *swap* (`use_max_tokens`, `claude_code_compat`) pass a
small per-case `mutate`.

---

## 3. Coverage matrix

Every flag runs through the gateway with the flag set; the assertion site is
either the **upstream** request the provider received, the **client** response,
or the chosen **endpoint**.

| Flag (registry key) | Route (src→tgt) | Flag value | Asserted effect | Site |
|---------------------|-----------------|------------|-----------------|------|
| `extra_headers` | openai_chat→openai_chat | custom header map | configured header reaches the API-key upstream | upstream header |
| `custom_user_agent` | openai_chat→openai_chat *(stream)* | `"HarnessFlagUA/9.9"` | `User-Agent` header overridden | upstream header |
| `use_max_completion_tokens` | openai_chat→openai_chat | `true` | `max_tokens` rewritten to `max_completion_tokens` | upstream body |
| `use_max_tokens` | openai_chat→openai_chat | `true` | `max_completion_tokens` rewritten to `max_tokens` | upstream body |
| `max_output_tokens` | anthropic_v1→anthropic_beta (omitted), openai_chat→openai_chat, anthropic_beta→Anthropic / Chat / Responses | `1234` / `32` / `256000` | required field filled; 64 → 32; 128K → 256K on all three target shapes | upstream body |
| `block_tools` | openai_chat→openai_chat | `"web_search"` | `web_search` removed, `keep_me` kept | upstream body |
| `skip_usage` | openai_chat→openai_chat | `true` | no `usage` block in response | client response |
| `thinking_effort` | anthropic_v1→anthropic_beta | `high` | `thinking.type == "enabled"` | upstream body |
| `thinking_levels` | openai_chat→openai_chat | `"low,high"`, client `medium` | `reasoning_effort` clamped to `low` | upstream body |
| `claude_code_compat` | anthropic_v1→anthropic_beta | `true` | mid-convo `system`-role message folded away | upstream body |
| `clean_header` | anthropic_v1→anthropic_beta | `true` | `x-anthropic-billing-header` block stripped | upstream body |
| `cursor_compat` | openai_chat→openai_chat | `true` | array content flattened to a string | upstream body |
| `cursor_compat_auto` | openai_chat→openai_chat | `true` + `User-Agent: Cursor/...` | flattened (auto-detected by header) | upstream body |
| `openai_endpoint_override` | openai_chat→openai_responses *(provider mode=both)* | `"responses"` | forwarded to `/v1/responses` | endpoint hits |
| `anthropic_endpoint_override` | openai_chat→openai_chat *(dual-URL provider)* | `"anthropic"` | forwarded to the Anthropic endpoint (converted), not the native OpenAI one | endpoint hits |
| `session_affinity` | one rule, **two** upstreams | `3600` + `X-Tingly-Session-ID` | all N requests pin to the first-chosen upstream | upstream hits |
| `vision_proxy_service` | openai_chat→openai_chat + describer | `{describer, vision-model}` | image block described + replaced; describer called; text spliced upstream | upstream body + describer hits |
| `web_tool` | openai_chat→openai_chat *(Server Tools off + on)* | select `mcp_web_fetch` / subset | rule-selected tool injected when global off (and unselected not); global-on narrows to subset; execution proven in `TestServerWebtoolsGatewayE2E/on-demand-global-off` (real stdio backend returns a result with the global switch off) | upstream body + provider hits |
| `recording` | gateway request with per-rule recording | request-point selection | selected request points recorded; paused response points stay disabled | recording sink |
| `claude_org_id` | real Claude OAuth client path | unset / auto / UUID | no org header / login organization / explicit organization | upstream header |
| `claude_code_version` | real Claude OAuth client path | default / 2.1.86 / 2.1.280 | selected identity, beta and billing profile applied | upstream wire |
| `grok_cli_version` | real Grok OAuth client path | two rules, different versions, stream/nonstream | version header and UA agree; pooled client does not leak rule values | upstream headers |
| `context_1m` | Anthropic path, including `[1m]` routing | true | context beta injected; routing suffix normalized | upstream header + routing |

The matrix summarizes `internal/protocoltest/flags.go`; all 21 registry keys
are represented. Cross-protocol/streaming combinations are separately exercised
by `flag_paths.go` (see `harness-matrix.md`), not all by the single-route fixtures
above. Completeness of the key list does not prove every protocol combination.

Notes on the two non-trivial fixtures:

- **`session_affinity`** uses two distinguishable counting upstreams behind one
  rule; pinning is proven by *all* hits landing on one server, none on the other.
- **`vision_proxy_service`** sends a real `image_url` block and configures a
  describer service. The describer mock must serve an **SSE stream** — the
  vision adapter (`describeViaOpenAI`) always uses the streaming endpoint, so a
  non-streaming mock yields an empty description and the proxy falls back to its
  fail-strip path.

---

## 4. The completeness guard

`TestRuleFlagRegistry_FullyCovered` cross-checks the suite against the registry:

- every `typ.RuleFlagRegistry()` key must have a `flagCase`, and
- no `flagCase` may reference a key that is not in the registry.

This is the point of the suite's structure: **a new flag cannot ship without a
behavior test.** Add a flag to the registry without a case here and CI fails.
This closes the silent-omission class of bug (a flag added but never exercised /
silently dropped on a code path).

---

## 5. Adding a new flag

1. Add the flag to `typ.RuleFlags` and `typ.RuleFlagRegistry()` (and wire its
   transform / handler behavior).
2. Add a `flagCase` to `ruleFlagCases()` in `flag_test.go`:
   - set the flag via `SetupRouteWithFlags`,
   - if the unified `flagBaseRequest` doesn't already carry the material your
     flag needs, either extend `flagBaseRequest` (if broadly useful) or pass a
     small per-case `mutate` to `sendFlag`,
   - assert the observable effect on `LastRequest(kind)`, the client response,
     or `EndpointHits`.
3. Run `go test ./internal/protocoltest/ -run TestRuleFlag`. The
   `..._FullyCovered` guard will also confirm the registry and the suite agree.

### Choosing where to assert

- **Request-mutating flags** (field rewrites, header/tool/message changes,
  vision) → assert on `VirtualServer.LastRequest(kind).JSON()` / `.Headers` /
  `.Body`. Pick `kind` from the target: chat→`EndpointChat`,
  responses→`EndpointResponses`, anthropic→`EndpointAnthropic`.
- **Response-affecting flags** (`skip_usage`) → assert on the client
  `RoundTripResult`.
- **Routing flags** (`openai_endpoint_override`, `session_affinity`) → assert on
  `EndpointHits` or distinguishable upstreams.

---

## 6. How to run

```bash
# CLI — the flags section of the matrix
go run ./cli/harness matrix --mode=flags
go run ./cli/harness matrix --mode=flags --json     # one row per flag

# go test — whole suite + the completeness guard (no e2e tag)
go test ./internal/protocoltest/ -run TestRuleFlag

# A single flag
go test ./internal/protocoltest/ -run 'TestRuleFlags/block_tools' -v
```

The suite spins up the full gateway per case (`NewTestEnv` under `go test`,
`NewTestEnvForCLI` under the CLI), so it runs in the ordinary `go test` path —
unlike the e2e-tagged protocol matrix — which keeps the registry guard cheap to
run on every change. In the CLI table each row's `Scenario` column is the flag
key.

---

## 7. Design decisions

**Why separate from the protocol matrix?** Flags are an orthogonal axis. Folding
them into the matrix would multiply `pairs × scenarios × flags` and conflate
"does conversion preserve semantics" with "does this flag do its one thing." The
matrix stays flag-free; flags get one request each here.

**Why one unified fixture instead of per-case requests?** A single multi-turn
`flagBaseRequest` + `flagScenario` makes each case set just its flag and assert
its slice, instead of 13 bespoke request builders. It also keeps the fixture
realistic (multi-turn, rich content, tools, system blocks) rather than a trivial
single-turn text exchange.

**Why a registry-driven guard?** The failure mode we're defending against is a
flag that exists but is never exercised (and silently regresses). Driving the
guard off `typ.RuleFlagRegistry()` makes "untested flag" a build failure rather
than a thing a reviewer has to notice.
