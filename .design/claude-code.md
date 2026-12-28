# Claude Code — design index

Claude Code has two independent design surfaces. Choose the document for the
code you are changing; subprocess lifecycle and upstream OAuth identity do not
share an implementation contract.

| Document | Scope | Status |
|---|---|---|
| [agentboot-runtime.md](https://github.com/tingly-dev/agentboot/blob/main/.design/agentboot-runtime.md) | How agentboot runs Claude Code: one resident process per session, the pool, crash recovery, live control, state | Implemented |
| [claude-code-oauth-compat.md](./claude-code-oauth-compat.md) | Claude OAuth wire identity, `claude_code_version`, headers, betas and billing hash | Implemented profiles; limits and upgrade checklist in the document |
| [claude-code-config.md](./claude-code-config.md) | Quick Config, model slots and generated client settings | Current design |
| [claude-profile-mcp.md](./claude-profile-mcp.md) | Tingly Box MCP for Claude Code profiles (`--mcp-config`, MCP token, no injection) | Partly built; Projects launches next |
| [`.research/claude-code/`](../.research/claude-code/README.md) | Per-release analyses of the official CLI (latest: 2.1.347) with gap lists against our OAuth and request handling | Research, one file per version |

## Auto mode and `CLAUDE_CODE_AUTO_MODE_SERVER`

> TEP-2463. The option below is the default until the gateway can pass the
> server review through; the pass-through follows in a stacked change.

In auto mode Claude Code can have the Anthropic server review actions inside
the session's own model requests at no charge. That needs the gateway to pass
the `anthropic-beta` header and the `safeguards` body field through, and
`safeguard_results` back
([doc](https://code.claude.com/docs/en/auto-mode-classifier-billing)). The
request half is in place: `safeguards` is a Claude Code member paired with
`dangerous-tool-use-2026-09-03` (`.design/claude-code-oauth-compat.md` B9.6),
so it reaches Anthropic's own API (the Claude OAuth profile, or an api_key
provider on `api.anthropic.com`) and is dropped with its beta everywhere else.
The client's value stays readable as `ClaudeCodeClientHints.Safeguards()`
whatever the upstream got. `safeguard_results` is not returned yet, so sessions
would still show the "session isn't eligible" notice (holding the first checked
action in the interactive CLI).

tb therefore sets `CLAUDE_CODE_AUTO_MODE_SERVER=0` by default: Claude Code
sends its own classifier calls, which tb routes like any other request and
bills to the user's upstream provider (the model is whatever the `tingly/cc`
rule maps Sonnet to, not Sonnet 5).

It is a user-visible option, not an Advanced one: the Quick Config page has an
"Auto mode review" row (and profile overrides list it) that writes an explicit
`1` or `0`. Off is `0`, never unset, because unset lets Claude Code ask the
server. The user's choice always wins over the default. Where the default is set:

- `ai/agent` `ClaudeCodeParams.BuildEnv` (`ExtraEnv` overrides)
- `internal/agent` `ClaudeCodePrefs` (typed field, `DefaultClaudeCodePrefs`),
  `ToEnv` and `ResolveCCProfileSettings` (the typed field, `Extra`, the main
  settings file or a profile's `Env` override)
- `agentboot/claude` `buildCleanEnv`, covering `@cc` and Projects threads
  (an exported variable, `CustomEnv`, `opts.Env` or a settings file override)

### Classifier model (`CLAUDE_CODE_AUTO_MODE_MODEL`)

> **Expiry: the local classifier stops working on 2027-02-16 18:00 UTC**, when
> Claude Code ignores `CLAUDE_CODE_AUTO_MODE_SERVER=0`. From then on the
> classifier model setting below is moot until tb implements the server side.

Since Claude Code 2.1.302 `CLAUDE_CODE_AUTO_MODE_MODEL` picks the classifier's
model (otherwise `claude-sonnet-5`, falling back to the session model). tb
sets it by default through the slot mechanism (`claude-code-slots.md`): a
`classifier` slot with rule `builtin:<scenario>:classifier`, request model
`classifier`. While that rule is off or missing (every existing config) the
env is the default slot's request model (`cc`), so the classifier routes
exactly like the main route. Turning the slot on copies the default routing;
the user then edits provider/model. Env key set by `ClaudeCodeSlotModels`
(settings file, default env, Projects) and `ClaudeCodePrefs` (`Extra`/profile
override wins).

### Classifier reply shaping (`internal/autoclassify`)

The local classifier's requests are recognised in `HandleAnthropicMessages`
(system prompt starts "You are a security monitor for autonomous AI coding
agents", no `tools`; `max_tokens` <= 256 is stage 1, else stage 2). The
handler's whole reply, streaming or not, is buffered and rewritten to only
`<severity>N</severity>` (+ `<category>` in stage 2): thinking/prose are
dropped, the last tag wins, severity is clamped to 0-100. No parsable severity
gives the fail-safe `75` (above Claude Code's 50 boundary, so never an allow).
Non-2xx replies pass through unchanged. Streams are re-emitted as a short
well-formed SSE stream, so classifier replies are not incrementally streamed.

`safeguard_results` (server review) is opt-in and off by default: set the
`anthropic` scenario extension `safeguard_results` to true. The shape is public
(gateway docs from LiteLLM and others) and was checked against 2.1.358 with a
mock server: `[{"type":"dangerous_tool_use","status":{"type":"available",
"tool_uses":{"<id>":{"type":"evaluated","outcome":"not_flagged"}}}}]`, at the
top level of a non-streaming message or in `delta` of the final `message_delta`
(not beside `delta`). `flagged` (+ `explanation`) made the client deny the call;
`unavailable` (+ `reason`) makes it ask or deny. A stream passes through live;
only the final `message_delta` is held while the judge runs. No judge model is
wired yet (`ProtocolHandler.safeguardJudge`), so every tool_use is `unavailable`
and never reads as an allow. `autoclassify.ClassifierContextSource` is the seam for
the stripped `classifier_context`; today the handler reads it from the raw body.

Claude Code calls the variable temporary and may remove it; revisit when it
does.

Session lifecycle is in `agentboot-runtime.md`; wire identity in `claude-code-oauth-compat.md`.
