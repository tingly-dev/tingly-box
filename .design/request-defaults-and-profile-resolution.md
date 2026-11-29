# Request defaults and Profile resolution audit

Status: audit complete; this round lands two low-risk fixes, the rest is a design proposal
Date: 2026-11-29

This document audits three things:

- the protocol request chain (client protocol -> gateway conversion -> routing -> servertransform -> upstream), field by field;
- the Claude Code Profile configuration chain (sources, materialization, precedence, effective timing);
- the "default value semantics" that are misused, and a stepwise plan to remove the ambiguity.

Related design docs: `.design/protocol-stage-pipeline.md` (stages and placement rules),
`.design/protocol-transform.md` (transform list), `.design/model-data.md` (catalog data),
`.design/claude-code-config.md` (settings.json shape), `.design/claude-code-slots.md` (model slots),
`.design/rule-flags.md` (how rule flags are injected).

Known instance: issue #2842 (when the catalog misses, `DefaultMaxTokens=8192` is used as a hard
cap). Another thread owns that fix; this document references it and does not re-implement it.

---

## 0. One-paragraph conclusion

The "silently changes the user's setting" cases cluster in three groups:

1. **One constant is both a fill default and the "unknown -> hard cap" value.** `constant.DefaultMaxTokens = 8192`
   (`internal/constant/constant.go:33`) fills a missing Anthropic `max_tokens`, and also becomes the
   model output limit when the catalog has no entry, which `OutputLimitTransform` applies as a hard cap (#2842).
2. **`Value > 0` is used to test "is it set".** `temperature=0` and `top_p=0` are valid and meaningful,
   but are dropped as if unset (fixed this round, see section 6).
3. **Cross-protocol conversions carry only part of the field whitelist.** Anthropic -> Chat/Google carries
   no `temperature` / `top_p` / `top_k` / `stop`; Chat -> Anthropic carries no `temperature` / `top_p` / `stop`.

On the Profile side the main issue is **two asymmetric materialization paths** ("default" uses env only,
"named profile" uses a settings file plus a merged env), plus `launchSignature` omitting fields, so a
change is accepted but the resident process never restarts to pick it up.

---

## 1. Terms: distinguish three semantics first

Every issue below comes from conflating these three:

| Semantics | Meaning | Correct behavior |
|---|---|---|
| **unset** | the field is not present | may fill a default, or leave it absent |
| **explicit** | the user gave a value, including `0` / `false` / `""` | must take effect as-is; only a hard target-protocol rule may rewrite it, and that must be explainable |
| **unknown** | catalog / model data has no limit | **must not cap**; log it and pass through |

and three actions:

| Action | Example | Verdict |
|---|---|---|
| **fill** | `MaxTokensDefaultTransform` fills a missing Anthropic `max_tokens` | fine, but the default must have one source |
| **cap** | `OutputLimitTransform` bounds `max_tokens` | fine, but only for a *known* limit |
| **rewrite/drop** | thinking drops `temperature!=1` / `top_k`, raises `top_p` to 0.95 | a hard target-protocol rule, fine; anything else is suspect |

---

## 2. Matrix A: protocol request chain (defaults / truncation / dropped fields)

Legend: **fill** = add a value when unset; **cap** = lower a value; **pass** = forwarded unchanged;
**drop** = field is not carried; **UNKNOWN** = not confirmable from the code.

| Field | Layer / site (file:line) | Behavior | Verdict |
|---|---|---|---|
| Anthropic `max_tokens` when missing | `MaxTokensDefaultTransform` `internal/protocolserver/servertransform/transform_max_tokens.go:30-42`; enabled `internal/protocolserver/protocol_transform.go:238-240`; value `attempt_plan.go:73` = `config.GetDefaultMaxTokens()`; default `internal/config/config.go:367-368`, `internal/constant/constant.go:33` | fill 8192 | legitimate fill; value is configurable, one source |
| Any shape `max_tokens` / `max_output_tokens` / `max_completion_tokens` | `OutputLimitTransform` `transform_max_tokens.go:91-157`; limit `attempt_plan.go:72` = `GetMaxTokensForModelByProvider`; catalog fallback `internal/catalog/provider_catalog.go:892-897`, nil guard `:876` | cap; **unknown model -> 8192 cap** | **BUG #2842** (other thread fixes it) |
| Chat -> Anthropic, missing limit | `base.go:207` `ConvertOpenAIToAnthropicRequest(req, 4096)`; `internal/protocol/request/openai_to_anthropic.go:158-167` | fill 4096 | hardcoded, ignores server `default_max_tokens`; inconsistent with the Anthropic-client fill |
| Chat -> Google, missing limit | `base.go:249-254`; `internal/protocol/request/any_to_google.go:65-70` | fill 4096 | hardcoded; same inconsistency |
| Chat -> Responses, missing limit | `base.go:150-154` passes `ctx.Config.MaxTokens`, which is 0 on the Chat source path (`protocol_transform.go:188-192`); `openai_chat_to_openai_responses.go:86-91` | no fill | inconsistent with the two rows above |
| Responses -> Chat, missing limit | `base.go:104-116`; `openai_responses_to_chat.go:38-43` uses `ctx.Config.MaxTokens` = `plan.MaxAllowed` (`protocol_transform.go:194-198`) | fill 8192 on catalog miss | same 8192 constant reused as a fill |
| Responses -> Anthropic, missing limit | `openai_responses_to_anthropic.go:66-72`; stage path default `internal/protocol/stage/responsesbridge/bridge.go:20-33` | fill `MaxAllowed`, or 4096 on stage | two different defaults for one conversion |
| Google -> Anthropic, missing limit | `internal/protocol/request/google_to_any.go:255-265` | fill 4096 | hardcoded |
| Stage Chat -> Anthropic | `internal/protocol/stage/openaibridge/bridge.go:18-35,59` | fill 4096 | hardcoded; Anthropic-source stage path is already filled upstream |
| `temperature` / `top_p` same protocol | each vendor path | pass | fine |
| `temperature` / `top_p` Anthropic -> Chat | view has no such fields `internal/protocol/request/anthropic_view.go:30-43`; converter `:278-352` never sets them | **drop** | user-visible: an Anthropic client's sampling settings vanish on a Chat provider |
| `temperature` / `top_p` Anthropic -> Google | `anthropic_view.go:737-778` sets only `MaxOutputTokens` | **drop** | same |
| `temperature` / `top_p` Anthropic -> Responses | `anthropic_v1_to_responses.go:51-59`; `anthropic_beta_to_responses.go:56-62` | pass (now by `Valid()`) | fixed this round |
| `temperature` / `top_p` Chat -> Anthropic | `openai_to_anthropic.go:169-194` sets only model/messages/max_tokens/tools | **drop** | user-visible |
| `temperature` / `top_p` Responses -> Anthropic | `openai_responses_to_anthropic.go:74-82` | pass | fine |
| `temperature` / `top_p` Chat -> Responses | `openai_chat_to_openai_responses.go:93-101` | pass (now by `Valid()`) | fixed this round |
| `temperature` / `top_p` Responses -> Chat | `openai_responses_to_chat.go:46-53` | pass (already by `Valid()`) | fine |
| `temperature` / `top_p` Google -> Chat | `google_to_any.go:20-33` (`*float32` nil check) | pass | fine |
| `temperature=0` / `top_p=0` | the three `Value > 0` guards (see section 6) | **drop** | **fixed this round** |
| `top_k` | only Anthropic wire; no conversion carries it | drop cross-protocol | expected if the target has no field; document only |
| `stop` / `stop_sequences` | no mapping; explicitly commented out `anthropic_beta_to_responses.go:96-98` | **drop** everywhere | user-visible; needs a decision per target |
| `seed` | no mapping anywhere | drop | expected for Anthropic/Google (no seed); Chat/Responses could carry it |
| `response_format` | text conversions never read it (`openai_image*.go` only) | drop on conversion | user-visible for JSON-mode users |
| `stream` | kept on the client request / SDK option, not rewritten here | pass | fine |
| thinking budget | cap: `transform_max_tokens.go:91-131`; reconciliation `internal/protocol/thinking/reconcile.go:18-66`; model dialects `internal/protocol/ops/request_anthropic_model.go:90-177` | cap / rewrite | intentional target-protocol rules (documented in `protocol-stage-pipeline.md`); note `temperature!=1` and `top_k` are dropped whenever thinking is on |
| `tool_choice` | `openai_to_anthropic.go:268-303`, `anthropic_view.go:700-731` | unknown / allowed-tools -> `auto` | silent default; acceptable but should be logged |
| Response `stop_reason` | `internal/protocol/nonstream/openai_to_anthropic.go:68-104`, `:120-126` | default `end_turn`; `length`->`max_tokens`, tool->`tool_use` | fine |
| Response `usage` | `usageconv.FromOpenAI*`; `SkipUsage` strips | no injected default | fine |
| Responses validation | `internal/protocol/transform/consistency.go:342-371` | previously never fired (`!Valid()` inverted) | **fixed this round** |

---

## 3. Matrix B: Profile configuration chain

Sources, in the order the named-profile path composes them (`ResolveCCProfileSettings`,
`internal/agent/cc_settings.go:300-386`):

1. base = user's `~/.claude/settings.json` env, or `DefaultClaudeCodePrefs` when the file is absent
   (`cc_settings.go:306-318`, `internal/agent/prefs.go:191-208`);
2. generated env from connection + model rules (`GenerateCCEnv`, `cc_settings.go:136-163`);
3. profile `Env` overlay / `UnsetEnv` deletes, with the six model-slot keys rejected as rule-owned
   (`cc_settings.go:331-355`, `:270-281`);
4. connection keys always win: `ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN`, `TINGLY_API_URL`
   (`cc_settings.go:357-361`);
5. `NO_PROXY` gets loopback appended (`cc_settings.go:362`);
6. `defaultMode`: profile > settings file > `auto` (`cc_settings.go:363-373`).

The "default" (profile-less) path used to build env from tb's canonical defaults only, ignoring the
user's settings env. **PR #2841** changes that for Projects: `GetClaudeCodeEnv` now layers
`~/.claude/settings.json` over `DefaultClaudeCodePrefs`, with rule models and connection values still
winning, and adds the shared `ApplyConnectionEnv` helper (`internal/tbclient/tb_client.go`,
`internal/agent/prefs.go` on that branch). What #2841 does **not** touch: the `tingly-box cc` default
command still writes `GenerateCCEnv` only (`internal/command/cc_command.go:104-113`), and the named
profile path (`ResolveCCProfileSettings`) still composes the same layers in its own code, so the two
materialization paths continue to duplicate the composition even though they now share the connection
helper.

| Field | Sources and precedence (file:line) | Materialized as | Silent override / drop | Effective timing |
|---|---|---|---|---|
| model / `ANTHROPIC_MODEL` | rule model for the default slot (`cc_settings.go:78-132`); rule-owned so profile env cannot set it (`:270-281`, `:335-337`, `:345-347`, error `:404-405`); thread `ModelOverride` (`projects/internal/project/threads.go:965-973`) | settings env or `--model` (`agentboot/claude/cli_builder.go:40-47`) | deleted at `cc_settings.go:322-325`; `OmitFollowedDefaultModel` deletes when equal to sonnet (`internal/agent/cc_tiers.go:26-34`) | `--model` is live (`agentboot/engine/turn.go:519-525`); the env copy needs restart |
| haiku/sonnet/opus/fable/subagent slots | per-slot rule UUID, else follow default (`cc_settings.go:78-132`) | settings env / tbclient env | user's settings-file slot values are overwritten by generated rule models | restart (env is in `launchSignature`) |
| max output tokens | `CLAUDE_CODE_MAX_OUTPUT_TOKENS`, default `32000` (`prefs.go:77,194`); named profile inherits it only if the user's settings file has the key | settings env / tbclient env | absent key in an existing file means no value at all; server 8192 is a separate upstream fill (`attempt_plan.go:73`) | restart |
| temperature / top_p | **not expressible** in `ClaudeCodePrefs` (`internal/agent/prefs.go:65-114`), no CLI flag in `cli_builder.go` | not sent | a hand-written env key survives `Resolve` but the CLI's use of it is UNKNOWN | UNKNOWN |
| effort / thinking | thread `EffortOverride` (`threads.go:974-976`), project `CoordinatorEffort` (`coordinator_session.go:255`), pinned at creation (`projects/internal/project/threads.go:431-437`) | `--effort` (`cli_builder.go:49-50`), `MAX_THINKING_TOKENS` env | project/thread pin beats the profile | restart (`Effort` in `launchSignature`) |
| permission mode / defaultMode | thread `PermissionMode` else project default `auto` (`threads.go:421-451`); profile `DefaultMode` (`cc_settings.go:367-373`); settings file nested/top-level (`cc_settings.go:215-230`) | `--permission-mode` (`cli_builder.go:77-88`) beats the settings default | thread/project mode silently supersedes the profile's defaultMode; invalid mode logged and skipped | live (`SetPermissionMode`); an empty mode forces restart (`turn.go:529-531`) |
| allowed / disallowed tools, permissions | coordinator fixed list (`coordinator_session.go:255-256`); Projects grants (`threads.go:773-783,817-829`); profile/user permissions only preserved when a settings file is copied | `--allowedTools` / `--disallowedTools`, `permissions` in settings JSON | `writeSettings` writes only `autoMemoryDirectory` + grants (`threads.go:773-783`) | `permissions`/`autoMode` live (`turn.go:611,505-548`); the tool flags are **not** in `launchSignature`, so a change waits for a natural restart |
| MCP servers | `profile.MCPProfile` (`internal/typ/type.go:388-391`), gated on the MCP scenario flag (`internal/agent/cc_mcp.go:28-60`); thread session tools + profile MCP (`threads.go:977-990`) | `mcp.json` + `--mcp-config` / `--strict-mcp-config` (`cli_builder.go:140-167`) | `mcpServers` in user settings are not read; a removed profile removes its `mcp.json` | restart (MCP content is hashed in `launchSignature`) |
| system prompt / instructions / memory | thread `AppendSystemPrompt` (`threads.go:992`); coordinator `CustomSystemPrompt` (`coordinator_session.go:206,255`); `autoMemoryDirectory` (`threads.go:776,1184,1223`) | `--append-system-prompt` / `--system-prompt` (`cli_builder.go:63-75`); settings key | `autoMemoryDirectory` is always overwritten with the project memory dir | prompts are **not** in `launchSignature` and not live-applied: ignored until a natural restart; memory dir needs restart |
| env generally | named profile: user settings env + profile delta (see order above); default: `GenerateCCEnv` or, after #2841, `DefaultClaudeCodePrefs` + the user's settings env (`internal/tbclient/tb_client.go`) | settings `env` block (`internal/config/apply_config_claude.go:40-45` replaces the whole key) | the UI "apply" flow writes the user's real `~/.claude/settings.json` and replaces `env` wholesale, dropping hand-added keys; the `tingly-box cc` default command still writes `GenerateCCEnv` only | restart |
| `ANTHROPIC_BASE_URL` / `AUTH_TOKEN` / `TINGLY_API_URL` | built from server host/port + model token + scenario path (`cc_settings.go:136-141`, `tb_client.go:57-64`, `cc_command.go:94-103`) | settings env | **always overwrites** any user value (intended) | restart |
| `CLAUDE_CONFIG_DIR` | never set by tingly-box; inherited from the parent shell | passthrough env | none | restart; whether the settings `env` form is honored is UNKNOWN |
| `NO_PROXY` | user value + loopback appended (`cc_settings.go:362`, `prefs.go:149-165`) | settings env | user entries preserved | restart |
| sandbox env keep-list | `projects/internal/project/sandbox.go:170-174`, plus every name in the launch env (`:265-271`) | sandbox `Credentials.Env` | host variables outside the list and outside the launch env are not passed | per launch |

Notes on timing: `launchSignature` (`agentboot/engine/turn.go:724-750`) hashes entrypoint, settings
path + non-permission content, effort, sorted env, MCP content and sandbox. Model and permission mode
are deliberately excluded because `applyLive` (`turn.go:505-548`) sets them on the running process;
permission rules and `autoMode` are pushed live (`liveSettingsKeys`, `turn.go:611`). Everything else
that only the process start reads must be in the signature, which is why the omitted fields above are
a real gap.

---

## 4. Silent-rewrite list (user-perceivable vs legitimate)

### 4.1 User-perceivable bugs (a setting the user gave does not reach the provider)

| # | What the user set | What happens | Evidence |
|---|---|---|---|
| P1 | `temperature` / `top_p` on an Anthropic client routed to a Chat or Google provider | dropped | `anthropic_view.go:30-43,278-352,737-778` |
| P2 | `temperature` / `top_p` / `stop` on a Chat client routed to an Anthropic provider | dropped | `openai_to_anthropic.go:169-194` |
| P3 | `temperature=0` or `top_p=0` on Chat->Responses, Chat->Google, Anthropic->Responses | dropped as "unset" | fixed this round, section 6 |
| P4 | `stop` / `seed` / `response_format` in any cross-protocol conversion | dropped | no mapping in `internal/protocol/request/*.go` |
| P5 | a large `max_tokens` on a provider whose catalog has no entry | capped to 8192 | #2842, `provider_catalog.go:892-897` + `transform_max_tokens.go:91-157` |
| P6 | a profile's `defaultMode` on a project thread | superseded by the thread/project `--permission-mode`, default `auto` | `threads.go:421-451`, `cli_builder.go:77-88` |
| P7 | `ANTHROPIC_MODEL` in the user's settings file | deleted when rule generation omits it | `cc_settings.go:322-325`; also `cc_tiers.go:26-34` |
| P8 | env keys hand-added to `~/.claude/settings.json` used to be dropped by default-routed threads | **closed for Projects by #2841** (the launch env now layers the settings); the UI apply still replaces the whole `env` key, and `tingly-box cc` default still drops them | `internal/config/apply_config_claude.go:40-45,177-185`; #2841 `internal/tbclient/tb_client.go` |
| P9 | system prompt / allowed-tools / max-turns changed on a resident thread | accepted but never applied until a natural restart | `turn.go:724-750` signature omits them; `applyLive:505-548` does not handle them |
| P10 | `autoMemoryDirectory` chosen by a profile | always overwritten with the project memory dir | `threads.go:776,1184,1223` |

### 4.2 Legitimate defaults / rewrites (do not "fix" these)

| Behavior | Why it is correct | Evidence |
|---|---|---|
| fill missing Anthropic `max_tokens` | the protocol requires it; value is configurable | `transform_max_tokens.go:30-42`, `config.go:367-368` |
| cap `max_tokens` at a *known* model limit | operator intent | `transform_max_tokens.go` (the bug is only the *unknown* case) |
| drop `temperature!=1` / `top_k` and raise `top_p` to 0.95 when thinking is on | Anthropic rejects them with thinking | `thinking/reconcile.go:50-66` |
| shrink a thinking budget over the model limit | budget must fit `max_tokens` | `transform_max_tokens.go:121-131` |
| `tool_choice` unknown -> `auto` | every target must send something; currently silent | `openai_to_anthropic.go:299-302` (add a log in S2) |
| `defaultMode` default `auto` | a thread must start in some mode | `prefs.go:9` |
| connection base URL/token always win | it is what makes the gateway route at all | `cc_settings.go:357-361` |
| sandbox env keep-list | prevents leaking host secrets | `sandbox.go:170-174` |

---

## 5. Patterns behind all of these

1. **One constant, two meanings (fill vs cap).** `constant.DefaultMaxTokens` is both the fill for a
   missing `max_tokens` and the value returned for an unknown model limit, which the cap transform then
   applies. Any model missing from the catalog is silently clamped to the *fill* default (#2842).
2. **Zero value used as "unset".** `Value > 0` (and equivalent) tests cannot tell an explicit `0` from
   an absent field. Found in `any_to_google.go`, `anthropic_v1_to_responses.go`,
   `openai_chat_to_openai_responses.go` (all fixed), and conceptually in the `max_tokens` path.
3. **Unknown treated as a conservative known value.** The catalog miss becomes 8192; a tool_choice the
   converter does not recognize becomes `auto`; a model not in `claude.models.json` gets the default
   dialect. The first is a silent behavior change; the others are needs-must defaults and should be logged.
4. **Whitelist conversion.** Each converter carries a hand-picked subset of fields. There is no table
   of "field -> carried / dropped / target-unsupported", so a drop is invisible until a user notices.
5. **Validation direction inverted.** A guard written as `!Valid() && out-of-range` can never fire.
   The same shape can hide elsewhere; validation should be tested with a set-but-invalid value.
6. **Two profile materialization paths.** "default" and "named profile" compose env differently
   (`cc_command.go:104-113` vs `cc_settings.go:300-386`). A fix or a default added to one is easy to
   miss in the other.
7. **Hand-maintained signature vs live-apply.** `launchSignature` and `applyLive` are two separate
   lists of what a running process honors. A field added to `ExecutionOptions` lands in neither, and
   its change is silently ignored.

---

## 6. Landed this round (low-risk fixes)

Both are clearly wrong and do not change intended product semantics.

### 6.1 Explicit `0` for temperature / top_p survives conversion

`temperature=0` and `top_p=0` are explicit, meaningful values; treating `0` as "unset" drops them.
Changed the guard from `Value > 0` to `Valid()`:

- `internal/protocol/request/any_to_google.go` (Chat -> Google, temperature and top_p);
- `internal/protocol/request/anthropic_v1_to_responses.go` (Anthropic v1 -> Responses);
- `internal/protocol/request/openai_chat_to_openai_responses.go` (Chat -> Responses).

Tests (each asserts both "explicit 0 preserved" and "omitted stays omitted"):

- `TestConvertOpenAIToGoogleRequest_ExplicitZeroSampling`
- `TestConvertAnthropicV1ToResponsesRequest_ExplicitZeroSampling`
- `TestConvertChatToOpenAIResponses_ExplicitZeroSampling`

### 6.2 Responses sampling validation was dead

`validateResponses` used `!req.Temperature.Valid() && (out of range)`, which is false whenever the
field is set (skips set-but-invalid values) and impossible when unset. Changed to `Valid() && out of
range` for temperature, top_p and max_output_tokens (`internal/protocol/transform/consistency.go`).
Test: `TestConsistencyTransform_validateResponses`.

---

## 7. Refactor design

### 7.1 Principles

1. **Make the three semantics explicit in types.** A limit lookup returns `(value, known bool)`, not a
   sentinel. Fill helpers take "unset" from the SDK's optional type (`.Valid()` / `IsOmitted`), never
   from a zero comparison.
2. **Separate fill defaults from caps.** `DefaultMaxTokens` may remain the fill default; the cap must
   come from a *known* model limit. If the catalog does not know, do not cap (log and pass through).
3. **One default, one source, configurable.** Replace the scattered `4096` fills with one configured
   value, and state per-target whether a missing limit is filled at all (Chat -> Responses currently
   is not; that is a deliberate or accidental inconsistency to settle).
4. **Conversions declare field coverage.** For each source -> target pair, a short table of fields:
   carried, clamped (with the target range), or dropped (with a reason). No `Value > 0` tests.
   Target-unsupported drops are fine; unexplained drops are bugs.
5. **One profile pipeline.** Resolve every source into one typed result with per-field provenance
   (rule / connection / profile / user-settings / default), then materialize once. The default and
   named paths must differ only in which sources are read, not in how they compose.
6. **Declare per-field effect timing.** A single table maps each `ExecutionOptions` field to
   live / next-turn / restart; `launchSignature` and `applyLive` are derived from it (or at least
   tested against it), so adding a field cannot silently fall through.
7. **No new big abstraction.** These are small, local changes: a boolean instead of a sentinel, a
   table instead of a whitelist, a shared resolver instead of two paths.

### 7.2 Stepwise plan (each step independent, tested, revertable)

| Step | Scope | Risk | Needs decision |
|---|---|---|---|
| **S0** | This PR: explicit-0 preservation + Responses validation | low | no |
| **S1** | `GetMaxTokensForModelByProvider` returns `(limit, known)`; `OutputLimitTransform` caps only when known. Unify the `4096`/`8192` fills behind one configured default. This is the #2842 family; coordinate with the thread that owns it so the fix lands once. | medium | yes: unknown = do not cap (recommended) vs a configurable provider default |
| **S2a** | Anthropic -> Chat/Google carry temperature/top_p (extend `anthropicRequestView` and both converters). Decide the range policy for Anthropic 0..1 vs OpenAI 0..2. | medium | yes: clamp vs reject |
| **S2b** | Chat -> Anthropic carry temperature/top_p (with 0..1 validation); decide drop-vs-clamp for values >1. | medium | yes |
| **S2c** | `stop` / `seed` / `response_format`: carry where the target supports it; document the rest. | medium | yes: which targets |
| **S3** | Single fill-default policy per target; replace hardcoded `4096` in `base.go`, `google_to_any.go`, the stage bridges. | low-medium | yes (see S1) |
| **S4** | One profile resolver with provenance. The env-inheritance half is addressed for Projects by #2841; what remains is collapsing the named-profile resolver and the connection-default builder into one composition, the `tingly-box cc` default path, and making the UI apply merge rather than replace `env`. | low-medium | yes: product behavior |
| **S5** | Effect-timing table + add the missing fields to `launchSignature` (or make them live) with a test that enumerates every `ExecutionOptions` field. | low | no (mechanical) |
| **S6** | Log every drop/rewrite with field and reason; optional `X-Tingly-Rewrites` debug header. | low | no |

Recommended first step after this PR: **S5** (pure correctness, no product decision) and **S1** in
coordination with the #2842 thread. S2/S4 carry product decisions and should follow.

---

## 8. Decisions still needed (not implemented)

1. **Unknown limit policy (S1).** Recommend: never cap on unknown. Alternative: a configurable
   provider default cap. The #2842 thread should make this call once for all shapes.
2. **Cross-protocol temperature range (S2a/S2b).** Anthropic accepts 0..1; OpenAI Chat 0..2. When
   carrying Anthropic -> OpenAI, pass through; OpenAI -> Anthropic needs clamp-to-1 or reject.
   Silently dropping (today) is the worst option, but changing it is a product call.
3. **`stop` / `seed` / `response_format` (S2c).** Which targets get them; `response_format` has no
   Anthropic/Google equivalent and may need a prompt-level emulation or an explicit error.
4. **Default profile env (S4).** PR #2841 settles the Projects half: a profile-less/default-routed
   thread now inherits the user's `~/.claude/settings.json` env. Remaining: should `tingly-box cc`
   default do the same, should the UI apply merge `env` instead of replacing it, and do we collapse
   the named-profile resolver and the connection-default builder into one composition?
5. **`defaultMode` precedence (P6).** Project/thread `--permission-mode` (default `auto`) currently
   wins over a profile's `defaultMode`. Is that intended, or should the profile default apply when
   the thread did not pin a mode?
6. **Resident-process prompt/tool changes (P9).** Restart is acceptable for system prompt and tool
   lists, or does the UI need to force a restart when they change?
7. **Surfacing rewrites.** Should the gateway show applied defaults/rewrites in the UI or a debug
   header (S6), so "what I set" and "what was sent" are comparable?

### 8a. S2 questions the user must answer (do not implement before)

S2 is gated on product decisions. The field matrix in section 2 is the evidence; these are the
questions, per field:

- **temperature**: Anthropic accepts 0..1, OpenAI Chat/Responses 0..2, Google 0..2. When carrying
  Anthropic -> OpenAI/Google, pass through unchanged? When carrying OpenAI/Google -> Anthropic,
  clamp to 1, reject with an error, or drop with a log? (Dropping silently is what happens today and
  is the worst option.)
- **top_p**: same range question (both use 0..1, so pass-through is the obvious default for every
  direction; confirm).
- **top_k**: Anthropic-only. Drop with a log on every other target, or emulate (no equivalent)?
- **stop / stop_sequences**: OpenAI Chat, Responses and Google all support stop; Anthropic supports
  it. Should every direction carry it, or only the pairs users actually hit? Any length/encoding
  rules per target?
- **seed**: Chat and Responses support it; Anthropic and Google do not. Carry it between
  OpenAI-shaped targets only, or drop everywhere for consistency?
- **response_format**: OpenAI-only. Drop with a log on Anthropic/Google, reject with an error, or
  emulate JSON mode with a prompt instruction?
- **reasoning_effort vs thinking**: already partly carried (`applyOpenAIEffortAsThinking`); confirm
  the intended mapping for `xhigh` / `max` on non-Claude targets.

---

## 9. UNKNOWN items

- Whether Claude Code's `--settings` merges with, or replaces, the user's `~/.claude/settings.json`
  env. This changes how to read P8/P9 for the *default* path (the named path already merges in code).
- Whether Claude Code reads a `temperature` / `top_p` value placed in the settings `env` block. There
  is no documented env var and no CLI flag, so Profile cannot express them; the value is currently
  ignored (assumed).
- The `fable` slot against older CLI builds that predate it.
- Exact provider behavior when an unknown-limit model is sent a very large `max_tokens` (it may 400
  or clamp itself). This is why "do not cap" should be paired with the provider's own error.

---

## 10. Verification

- `go test ./internal/protocol/request/ ./internal/protocol/transform/` passes.
- `go test ./internal/protocol/... ./internal/protocolserver/...` passes except two failures that
  reproduce on a clean checkout of `main` (`39f1161de`):
  - `TestRuleModelInfo_MatchesByProviderAndUpstreamModel` (catalog template matching);
  - `TestAnthropicNonStreamRequest` (a manual test with a hardcoded localhost:12580 base URL).
- Build and tests used an out-of-tree `go.work` pointing at the populated `libs/*` of the main
  checkout (this worktree's submodules are empty).

