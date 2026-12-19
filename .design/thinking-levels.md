# Per-model thinking levels

> Status: **decided and implemented** (issue #3288).
> Audience: contributors touching rule flags, the thinking transforms, `/v1/models`
> `meta`, or the Codex model catalog.
> Related: `rule-flags.md` (`thinking_effort`, `thinking_levels`), `model-data.md`
> (Claude capability catalog), `model-list.md` (`meta`), `codex-config.md`
> (catalog, per-model compact).

## Problem

Models accept different thinking (reasoning effort) levels. DeepSeek V4 and Kimi K3
take `low/high/max`, older OpenAI clones take `low/medium/high`, Claude 4.5+ models
list theirs in `claude.models.json`, and gpt-5.1+ also takes `none`. Before this:

- `thinking_effort` (rule/scenario) picked **one** forced level. Nothing said which
  levels a route accepts.
- Only Anthropic targets were clamped against known support (`clampAnthropicEffort` +
  `ClaudeThinkingCaps.EffortLevels`). OpenAI-compatible targets rely on hard-coded
  vendor tier maps (`deepSeekEffortTiers`, `kimiEffortTiers`, `genericEffortTiers`).
- The Codex catalog gave every model the same four presets (`minimal/low/medium/high`)
  and `default_reasoning_level: "medium"`, so Codex's `/model` picker offered levels
  the upstream rejects and never offered `xhigh`/`max`/`none` where they work.

## Decisions

### D1. Values: the vendors' own level names, plus custom ones

The user picks the levels, so the value space follows the vendors rather than one
gateway ladder (user, 2026-12-19: "这里本来就是用户可选的，所以不如更自由一些").
`thinking.Ladder` orders every level the gateway knows, lowest first:

| Level | Vendors (SDK enums) | Meaning |
|---|---|---|
| `off` | all | strip the thinking parameters (works everywhere) |
| `none` | OpenAI (gpt-5.1+) | the literal `reasoning_effort: "none"`; Anthropic: disabled |
| `minimal` | OpenAI, Gemini | |
| `low` / `medium` / `high` | all | |
| `xhigh` | OpenAI, Anthropic, Gemini | |
| `max` | OpenAI, Anthropic | |
| `ultra` | Codex | the level above max Codex models advertise |

`off` and `none` are the two "no thinking" levels: a set with either means
thinking can be turned off; a set with neither marks thinking as mandatory.

**Custom levels**: any other token (lowercase letters, digits, `-`, `_`, at most 32
characters; `thinking.IsLevelToken`) is a valid member. It is listed and sent as
written, used only when a request asks for it by name, and never a clamp target.
This keeps the gateway out of the way when a vendor ships a level before we name it.

### D2. Where the set comes from (precedence)

The **effective level set** is resolved by one function,
`ProviderCatalogManager.EffectiveThinkingLevels(ruleLevels, provider, model)`:

1. Rule flag `thinking_levels`, when it has at least one valid level.
2. Catalog data for the model (`ThinkingLevelsForModel`):
   the provider template's `ModelInfo.thinking_levels` in `providers.json` first,
   then `claude.models.json` (`supported_efforts`, plus `off` unless `mandatory`;
   Claude models without effort support give no set).
3. Unknown → **no set**: nothing is clamped, nothing is advertised.

The rule flag **replaces** the catalog set rather than intersecting with it: the user
is the authority for their upstream (a proxy may accept more than the catalog says).
On Anthropic targets the vendor stage's `clampAnthropicEffort` still runs afterwards,
so the Claude catalog keeps protecting known models.

Rejected / deferred:
- Rule flag only: every route would have to be configured by hand.
- A provider × model flag. By `provider-flags.md`'s own test ("a fixed property of
  the upstream model → provider/model level") this is where the set belongs
  long-term, but that layer is still an unimplemented proposal. When model flags
  land, `thinking_levels` slots in between steps 1 and 2 with the same value shape.

`providers.json` carries the field but **no data yet**: entries are added only with
a source (`internal/catalog/AGENTS.md`: omit values you can't source). Until then
the catalog fallback covers Claude models only. `catalog check` rejects unknown
level values.

### D3. Rule flag `thinking_levels`

- `RuleFlags.ThinkingLevels string` (`json:"thinking_levels,omitempty"`),
  comma-separated like `recording`/`web_tool`.
- In `RuleFlagRegistry`: `multi_enum`, category `reasoning`, options = the nine
  ladder levels labelled with their vendors, `AllowCustom` for typed-in values,
  **rule-only** (a level set is a property of the model behind a rule, not of a
  scenario).
- Empty = fall back to D2 step 2. `config.AddRule/UpdateRule` reject malformed
  tokens (`RuleFlags.ValidateThinkingLevels`); `catalog check` applies the same rule
  to `providers.json`.
- It complements `thinking_effort`, which still picks the level; `thinking_levels`
  bounds what may be sent.

### D4. Requests: clamp, don't reject

`planAttempt` resolves the set for the provider and model **this attempt** sends to
(so each failover target uses its own catalog entry) and, when non-empty, appends
`ThinkingLevelsTransform` as the last preVendor transform. It runs after
`RuleThinkingTransform`/`RemoveThinkingBudgetTransform`, so it sees the final level
whether it came from the client, the scenario or the rule.

- Read the request's level: Chat `reasoning_effort` (or the effort a conversion left
  in `OpenAIConfig`; `none` stays `none`), Responses `reasoning.effort`, Anthropic
  `output_config.effort` or `budget_tokens` → `EffortFromBudget`, disabled → `off`.
- `thinking.Clamp(level, set)`: a level in the set is kept (custom ones included).
  Otherwise a ladder level goes to the nearest allowed ladder level at or below, else
  above, else an allowed no-thinking level; `off`/`none` swap for each other when only
  the other is allowed, else become the lowest allowed thinking level. A custom level
  not in the set is left alone. `clampAnthropicEffort` uses the same function
  (`ultra` lands on the model's top level, `none`/custom count as `medium`).
- Writing: `off` and the budgeted levels (`minimal`..`max`) go through
  `RuleThinkingTransform`. `none`, `ultra` and custom levels are written verbatim:
  OpenAI Chat/Responses get the literal effort (`none` also marks thinking off for the
  vendor stage, whose tier maps pass unknown values through); Anthropic gets thinking
  disabled for `none`, else thinking enabled like `max` (`ultra`) or `medium` (custom)
  with the literal `output_config.effort`, which the vendor stage still reconciles for
  cataloged Claude models.
- A request without a thinking level is left alone: the set never turns thinking on.
- A changed level is written through `RuleThinkingTransform`, so dialect mapping,
  budget fitting and the config sync stay in one place.
- Shapes covered: Anthropic v1/beta, OpenAI Chat, OpenAI Responses. **Gemini targets
  are not clamped** (`ApplyThinkingEffort` has no Gemini writer); add it there first.
- The vendor tier maps still run after it; with a correct set they are identity for
  the allowed values.

Clamping was chosen over a 400 (breaks clients such as Codex that send a fixed
default) and over advertising only (does not fix upstream rejections).

### D5. `/v1/models` `meta.thinking_levels`

`ModelMeta.ThinkingLevels` is the effective set in ladder order, omitted when unknown,
taken from the same upstream as `max_output_tokens` (`Config.PrimaryRuleService`: the
rule's first active service whose provider resolves). OpenAI and Anthropic list
formats agree. Anthropic-format `capabilities.effort` is unchanged.

### D6. Codex catalog follows the set

- `BuildThinkingLevelsFromRules(cfg)` → `map[request model][]level` for active Codex
  rules, same resolution via `PrimaryRuleService`.
- Carried as `CodexPrefs.ModelThinkingLevels` (`json:"-"`), filled in
  `agent.CodexRuleInputs`, so the UI Auto Config and the agent/CLI apply both get it.
- Per catalog entry: `supported_reasoning_levels` = the set as Codex values (`off`
  → `none`, merged with a listed `none`; `ultra` and custom levels as written), each
  with a description from `codexReasoningDescriptions` ("Custom reasoning level" for
  custom ones); models with no set keep the four default presets.
  `default_reasoning_level` = the Quick form's `model_reasoning_effort` (`medium` when
  unset) clamped into the list, else medium's place, else the first listed level, so
  it is always a listed level.
- Top-level `model_reasoning_effort` in `config.toml` is unchanged; the gateway clamp
  covers any leftover mismatch.
- Not read back and not part of the config status diff (same as per-model compact):
  the sets are re-derived from rules on every apply.

### D7. UI: reuse what exists

- **Rule Plugins dialog**: `thinking_levels` renders through the generic `multi_enum`
  checkbox group in `FlagCatalogDialog`. A registry spec with `allow_custom` adds an
  "Other values" text field (comma-separated) under the checkboxes for values outside
  the options; it is the generic `multi_enum` renderer, not a thinking-specific one.
- In the same dialog, the rule's **Thinking** select disables levels the server would
  change under the rule's own `thinking_levels` ("Medium (not in Thinking levels)";
  Off stays enabled when `none` is allowed; a set of only custom levels disables
  nothing). It uses only the rule flag: the catalog set is not fetched into the
  dialog, and requests are clamped on the server either way. `thinking_effort` itself
  keeps its options; `none`/`ultra`/custom are reached through the clamp.
- The scenario-level Thinking menu (`ThinkingEffortControl`) and the Codex Quick form
  are unchanged; the Codex Manual tab preview already shows the rendered catalog.
- Frontend `ModelMeta` type gains `thinking_levels`.

## Not in scope

- Filling `thinking_levels` in `providers.json` (needs sourced data per model).
- Clamping Gemini targets.
- Removing the vendor tier maps; that can follow once catalog data covers them.
- Other agent configs; only Codex renders a per-model level list today.
