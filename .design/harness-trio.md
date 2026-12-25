# Three-instance harness

## Goal and topology

Validate the common client TB → mid TB server → upstream TB server deployment
in `harness trio`. Preserve `duo` and reuse its child boot contract, production
`server.Start`, HTTP authentication, functional assertions, slow vmodels and
memory measurement engine. All phases share three child processes and real TCP.

The request driver is a fourth, unmeasured process. Upstream serves deterministic
vmodels through production `/virtual` endpoints, mid routes to those endpoints,
and client TB routes to mid's production `/tingly` endpoints. Each child owns its
configuration, tokens, SQLite store, Go runtime and debug endpoints. Processes
boot upstream first and close through the existing lifecycle, including partial
boot failure cleanup. No external model credentials are required.

## Route space

Anthropic {v1,beta} client × {Chat,Responses,Anthropic} first link ×
{Chat,Responses,Anthropic} upstream link = 18 routes. Their names follow the
existing usage-chain convention, e.g. `beta-to-chat-to-responses`. The same model
name survives the first hop; mid maps it to the appropriate upstream vmodel.
Each route has a `-slow` version. Fast and slow rules are distinct, so pressure
traffic cannot silently select the fast response.

This extends the existing multi-hop *usage* checks, which exercise three real
forwarding gateways plus a parent mock; it does not change their contract.
Trio's upstream is itself the deterministic model server, as in duo.

## Verification and reporting

1. Function: shared duo streaming and nonstream assertions across all 18 routes,
   including exact reconstructed text equality against a direct upstream baseline.
2. Load: warmup per route, then a closed workload with configurable workers,
   requests per worker and rounds on the same running instances. Validate every
   complete response, including the same exact content comparison; record failures
   and successful latency percentiles, wire
   TTFB and successful throughput per round. Fail on any invalid request; optional
   p95 latency budget. Driver does not retry. Production gateway policies remain.
3. Memory: observe all three runtimes concurrently, reusing post-GC settled
   samples and batch-to-batch slope. Include all instances in the failure gate,
   profiles, RSS/heap timeline, allocation churn and burst/goroutine report. Every
   streaming memory request also passes the shared content and stream checks.

JSON carries role-named URLs; numeric memory slots retain compatibility with duo
(TB1 upstream, TB2 mid, TB3 client). A missing TB3 leaves duo's JSON and CSV
unchanged. The instance field is the human-readable role. HTTP/client timeouts
continue to cap individual requests. Large soak runs can select only load routes
and disable functional/memory phases; rounds remain individually inspectable.

CI runs deterministic function/load coverage with no latency threshold. Local Go
regressions cover the full route matrix (including slow routes), repeated load,
failed-request accounting and three-instance memory sampling. Shared-runner
memory/performance budgets are intentionally excluded, as with duo.

## Shared duo/trio content contract

Fetch a nonstream baseline directly from the upstream TB using the route's native
provider protocol and terminal vmodel. Both streaming and nonstream gateway
results must reconstruct that exact text, preserving whitespace, Unicode and
order; added, missing, duplicated or changed text fails. Baselines are cached
before measured load, and memory-only runs fetch them during warmup. A baseline
fetch failure fails verification rather than disabling the check. Diagnostics
report the first differing byte and lengths instead of dumping large replies.

The shared parser concatenates all nonstream text blocks and includes text from
stream block-start frames. Streaming verification parses SSE frame boundaries,
rejects explicit errors, malformed JSON, invalid block lifecycles and premature
or duplicate message termination. Multi-line data payloads and large text frames
are supported without Scanner's implicit 64 KiB cutoff; read failures propagate.
These checks apply only to the normalized Anthropic client response read by the
harness, never to raw provider input (e.g. OpenAI data-only SSE). Client events
need real names because Anthropic SDKs ignore unnamed events. New block indices
continue after any blocks already present in the initial message. Initial text,
interleaved deltas and unknown extra JSON fields are accepted when SDKs preserve
the same content; no empty-start or fixed content-frame shape is required.
Regression tests compare functional, memory and load decisions with both v1 and
beta SDK accumulators, including these tolerated variations.


Duo uses the same checks, including its memory/burst workload and Web Tool routes.
For the Web Tool fixture, streaming intentionally forwards the first model round's
explanation followed by the final reply, whereas nonstream returns only the final
reply. The baseline fetches these upstream replies independently and applies
that existing composition contract. This is text equality after protocol parsing,
not equality of JSON envelopes, request context, tool arguments or thinking blocks.

## Limits

Initial coverage is Anthropic clients with text and usage. Existing matrix,
replay and usage commands retain tool, cache-accounting and broader client
coverage. This mode does not claim real-provider performance, fault-injection,
restart recovery, cancellation or an automated long-duration soak. Soaks use
configurable rounds and must be run for the desired duration on a stable runner.
