# Upstream error normalization

Tracking issue: tingly-dev/tingly-box#2245.

## Problem

The OpenAI SDK (`libs/openai-go/internal/requestconfig`, around
`StatusCode >= 400`) decodes the `error` value of a failed response straight
into `apierror.Error`. When that value is a JSON string (`{"error":"text"}`)
the decode fails with `json: cannot unmarshal string into Go value of type
apierror.Error` and the HTTP status is lost. Measured on the bare SDKs against
12 body shapes (`error` object, `error` string, `detail` string/list,
`message`, `error:null`, JSON string body, plain text, HTML, empty): the
OpenAI SDK fails only on the `error`-string shapes; the Anthropic SDK handles
all of them (right status, body kept in the message). Sources of
`{"error":"text"}`: upstreams, proxies and TB's own gateway.

## Decisions

1. **The gateway answers in the envelope.** `contextMiddleware` refusals and the
   two marshal errors in `anthropic_message.go` were `{"error":"text"}`; they
   are `{"error":{"message","type"}}` now (`success:false` is kept on the
   scenario refusals). This removes TB's own source of the error.
2. **`team:<id>` is a team scope, not a profile.** The Team page probes under the
   scenario `team:<id>` (`db.TeamScenario`). `contextMiddleware` used to look the
   suffix up as a profile and answer 400 `unknown profile`, which is what Test
   all on a non-default team ran into; it now checks `Config.HasTeam`. Sharing
   keys are unaffected: they may only use the bare `team` scenario
   (`sharingKeyCanAccessModelSurface`).
3. **A 20-line transport covers third-party upstreams.** `stringErrorTransport`
   (`internal/client/error_envelope_transport.go`) sits on the OpenAI client and
   rewrites only `{"error":"text"}` to `{"error":{"message":"text"}}` on a
   status >= 400. Everything else passes through byte for byte. It is not
   mounted on Anthropic clients, which need nothing. The alternative is a
   3-line fallback in the openai-go fork; it was not taken to avoid a fork
   commit plus a submodule bump.
4. **The probe endpoint shows the upstream's words.** `POST /api/v2/probe`
   reports an SDK API error through `protocol.UpstreamMessage`
   (`Upstream error: 401 Unauthorized: invalid api key`) instead of the SDK's
   bare `OpenAI API error: 401 Unauthorized`. Transport/internal errors keep
   their raw text.
5. **In-stream SSE errors surface the upstream's status (#2052).** A relay
   reporting a failure inside an HTTP 200 SSE stream (`data: {"error":
   {"code":429,...}}`, or a flat `{"type":"stream_error",...}` event the SDK
   decodes as an empty chunk) used to reach the client as a generic 500: the
   SDK's `*ssestream.StreamError` carries no status and its text is the raw
   JSON dump. `protocol.NormalizeInlineStreamError` (OpenAI Chat relay path,
   `HandleOpenAIChatStream`) turns it into a typed `*openai.Error` wrapped with
   the SDK's original text, so the pre-stream failure answers with the real
   status plus a client-safe message, failover can retry on it, and a
   mid-stream SSE error chunk keeps the provider's type/code. The status is
   read from the error object (`code`/`status`/`status_code` as a number or
   numeric string), an explicit "status NNN" / `"code":NNN` inside the
   provider's message, or the standard OpenAI/Anthropic error names
   (`rate_limit_error` → 429, `authentication_error` → 401, ...). `Error()`
   keeps the provider detail (prefixed with the status) because usage records
   store it as `error_code`.

## Tests

- `internal/client/error_envelope_transport_test.go`: 12 body shapes x OpenAI
  (+stream) / Anthropic never produce a decode error and keep the status; string
  errors keep their text.
- `internal/protocolserver/routes_middleware_test.go`: team scope accepted,
  unknown team refused, refusals are envelopes.
- `internal/servertest/team_probe_test.go`: probe through a Team rule whose
  upstream answers `{"error":"..."}` against the real gateway, via the prober
  and via `/api/v2/probe`.
- `internal/protocol/inline_stream_error_test.go`: status/message extraction
  for wrapped `error` objects (numeric code, status in message, error names),
  error-string events, flat `stream_error` events, pass-through cases.
- `internal/protocol/stream/openai_chat_inline_error_test.go`: mock 200 SSE
  upstream feeding `HandleOpenAIChatStream`; stream-start answers with the
  upstream status (429, 503, 401) instead of 500, mid-stream and flat
  stream_error events end with an error chunk carrying the upstream detail.
- `internal/protocolserver/usage_tracking_test.go`: normalized error keeps the
  provider detail in `error_code` and classifies as `rate_limit`/`upstream_5xx`/
  `auth_401`.

## Not covered

`detail` / `message` / plain-text bodies keep only status + status text on the
OpenAI SDK (no decode error). In-stream SSE errors are normalized on the OpenAI
Chat relay path only (`HandleOpenAIChatStream`); the Responses/Anthropic/Google
stream handlers and the Google (genai) client still pass their SDK error text
through unchanged.
