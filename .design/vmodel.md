# vmodel — design index

`vmodel` ships production-grade, protocol-compliant synthetic LLM behavior: it
backs the public `/virtual/v1/*` endpoint (onboarding, demos, dry-runs without
a real upstream) and doubles as the in-process LLM substitute reused by test
packages (`internal/protocoltest`, `internal/servertest`, `cli/harness`).

This file is the **entry point** for vmodel design notes. Per-topic rationale,
trade-offs, and wiring details live in the linked documents below; the
**code-level usage guide is [`vmodel/README.md`](../vmodel/README.md)** (layout,
interfaces, registration discipline, how to add a model).

## Design documents

| Document | What it covers |
| -------- | -------------- |
| [`vmodel-definitions.md`](./vmodel-definitions.md) | Common id/kind JSON/YAML contract, strict loading, named Go behaviors, standalone `tb vmodel`, and shared harness execution. |
| [`vmodel-scenario.md`](./vmodel-scenario.md) | Fixed builtin-model address, scene visibility and independent CLI instances without automatic registration. |
| [`vmodel-sequence.md`](./vmodel-sequence.md) | The `sequence` virtual model — a configurable program of per-request outcomes (e.g. `200, 200, 429`) that simulates a flaky upstream. Covers the per-request resolver pattern and why the cursor is a shared atomic. |
| [`vmodel-benchmark.md`](./vmodel-benchmark.md) | Elevating `vmodel` into the single shared real-world test-bench for `*test` packages, plus the reusable preset check-logic layer. |
| [`vmodel-transport.md`](./vmodel-transport.md) | Dispatching `vmodel` providers over real HTTP (private in-memory listener, optional unix socket) through the standard SDK + transport chain, instead of the in-memory `vmodel/client` short-circuit. Covers listener choice, the `vmodel://openai|anthropic` base-URL scheme, and the migration plan. |
| [`vmodel-capture.md`](./vmodel-capture.md) | **Proposal.** `tb vmodel --capture <dir>`: record the rawest possible request a real client (e.g. Claude Code) sends — verbatim TCP bytes per connection plus a small index — and answer any model id so the client finishes a round. |
| [`vmodel-script.md`](./vmodel-script.md) | **Proposal.** `kind: script`: predefined per-conversation tracks (matched by the ids we emitted, not arrival order) that drive real agent CLIs and the real Projects process through whole journeys, with request assertions, sync points and a trace. |
| [`vmodel-sdk-modes.md`](./vmodel-sdk-modes.md) | **Proposal.** fuse / advisor as Python-SDK plugin providers: an HTTP provider fans out to or escalates against other tb models and returns one action, wired in with the existing Custom/Dual endpoint + rule flow. |
| [`decision-protocol.md`](./decision-protocol.md) | Decisions as an OpenAI-native endpoint (`{APIBase}/decisions`), and the `decision-*` virtual models that serve it. |

## Related design notes

These live outside the `vmodel-*` namespace but intersect with it:

- [`test-infrastructure.md`](./test-infrastructure.md) — how the test packages consume vmodel primitives.
- [`usage-tracking.md`](./usage-tracking.md) — usage emission exercised by the stream-test mocks.

> Adding a new vmodel design doc? Name it `vmodel-<topic>.md`, drop a one-line
> summary in the table above, and link back here from any code that references it.
