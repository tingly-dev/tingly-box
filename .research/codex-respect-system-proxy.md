# Codex `respect_system_proxy`: what it does (2026-12-18)

Source: `openai/codex` main, read through the GitHub API on 2026-12-18.

- `codex-rs/features/src/lib.rs`: `Feature::RespectSystemProxy`, key
  `respect_system_proxy`, `Stage::Experimental { name: "System proxy",
  menu_description: "Use macOS or Windows system proxy settings for Codex
  requests." }`, `default_enabled: false`. There is also
  `system_proxy_fallback` (stable, default **on**): "Retry eligible bootstrap
  requests through the system proxy after normal routing fails". It covers
  bootstrap requests only, not the WebSocket.
- `codex-rs/core/config.schema.json`: `features.respect_system_proxy` is a
  boolean, at the root and in `ConfigProfile.features`. Both are schema-valid,
  as `codex-config.md` requires.
- `codex-rs/http-client/README.md` and `src/outbound_proxy.rs`: two policies.
  - `ReqwestDefault` (flag off) is the transport's legacy behaviour.
  - `RespectSystemProxy` (flag on) resolves the route per full URL: platform
    system settings and PAC/WPAD first, then `HTTP(S)_PROXY` env, then direct.
  - Route classes include `WebSocket`. `wss` resolves through its `https`
    equivalent, and the env fallback for `wss` reads `HTTPS_PROXY`.
- Codex tests that exercise it: `core/tests/suite/client_websockets.rs`,
  `responses_system_proxy.rs`, `realtime_system_proxy.rs`.
- `ModelProviderInfo.supports_websockets` defaults to false. tb's
  `[model_providers.tingly-box]` doesn't set it, so gateway traffic stays on
  HTTP/SSE. The WebSocket path is ChatGPT-login traffic to OpenAI: Direct mode,
  and the official-login parts of hybrid mode.

Not verified: whether macOS system resolution returns DIRECT for `localhost`
when the bypass list lacks it. This decides open question 1 in
`.design/codex-system-proxy.md`.
