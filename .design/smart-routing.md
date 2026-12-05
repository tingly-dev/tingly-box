# Smart Routing — content-based service partitions

Smart routing (智能路由) lets a rule choose a *subset* of services based on
what a request contains, before the load balancer runs. It is the
`SmartRoutingStage` in the request pipeline (`internal/routing/`). The
implementation and its package-level design live in
[`internal/routing/smartrouting/README.md`](../internal/routing/smartrouting/README.md);
this file records the position catalogue and the meaning of the user-message
positions, which are the ones most easily confused.

A smart rule is `[]Op + []Service`. Ops are ANDed; rules are evaluated top to
bottom and the first matching rule wins, otherwise the rule's default services
are used. Each op is `position + operation + value`.

## Positions

| Position | Reads |
|---|---|
| `model` | request model name |
| `thinking` | thinking-enabled flag |
| `context_system` | every system message, concatenated |
| `context_user` | every user message with text, concatenated |
| `latest_user` | text/content type of the most recent user turn |
| `first_user` | text/content type of the earliest user turn in the request |
| `token` | estimated token count (chars/4) |
| `service_ttft` / `service_capacity` / `service_quota` / `service_concurrency` / `service_usage` | per-rule service runtime characteristics |
| `agent.claude_code` | detected Claude Code request kind (`main` / `subagent` / `compact`) |
| `time` | current wall-clock time in a timezone |

## User-message positions

Both `latest_user` and `first_user` are read from the `messages` array this
request carries — smart routing is **stateless across requests**, it never
remembers a conversation.

- **`latest_user`** — the most recent user turn. It matches only when the
  request's *last* message has role `user` and that message carries text. If
  the last user message is a `tool_result` (no text), it does not fall back to
  an earlier text message: no match, so the request can fall through to the
  default services.
- **`first_user`** — the conversation's opening prompt, i.e. the **earliest
  `role=user` message in the provided history**. On a full-history multi-turn
  request this value is stable from turn to turn while `latest_user` changes.
  It matches only when that earliest user message itself carries text.

### `first_user` absence and limitations

`first_user` is empty (and therefore never matches) when:

- the request has no user message (empty history, or only assistant/system
  messages are present);
- the earliest user-role message carries no extractable text — for example
  history was truncated or compacted so it now starts on a `tool_result`; or
- the provider sends only a **delta** rather than the conversation's full
  history, so the opening prompt is simply not in the request.

It deliberately does **not** promote a later user message to "first": a rule
like "initial prompt mentions refactor" must not fire because a mid-conversation
message happens to contain the word. Callers that need a stable key for the
conversation should treat an empty `first_user` as "unknown", not as "the
first message was empty".

Text extraction ignores `tool_result` blocks; an image block is represented as
`[image]`, so `type: image` matches an image-bearing first message. This mirrors
`latest_user` exactly.
