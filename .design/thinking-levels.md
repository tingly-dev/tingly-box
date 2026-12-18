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

### D1. One value set: the canonical ladder

Levels are values of `internal/protocol/thinking` (`thinking.Ladder`): `off`,
`minimal`, `low`, `medium`, `high`, `xhigh`, `max`. `off` in a set means "this model
can run with thinking disabled"; a set without `off` marks thinking as mandatory for
that route. No vendor spellings are stored; dialect mapping stays where it was
(Codex `none` ⇄ `off`, Anthropic has no `minimal`, and so on).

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
- In `RuleFlagRegistry`: `multi_enum`, category `reasoning`, options = the seven
  ladder values, **rule-only** (a level set is a property of the model behind a
  rule, not of a scenario).
- Empty = fall back to D2 step 2. `config.AddRule/UpdateRule` reject unknown values
  (`RuleFlags.ValidateThinkingLevels`).
- It complements `thinking_effort`, which still picks the level; `thinking_levels`
  bounds what may be sent.

### D4. Requests: clamp, don't reject

`planAttempt` resolves the set for the provider and model **this attempt** sends to
(so each failover target uses its own catalog entry) and, when non-empty, appends
`ThinkingLevelsTransform` as the last preVendor transform. It runs after
`RuleThinkingTransform`/`RemoveThinkingBudgetTransform`, so it sees the final level
whether it came from the client, the scenario or the rule.

- Read the request's level: Chat `reasoning_effort` (or the effort a conversion left
  in `OpenAIConfig`), Responses `reasoning.effort`, Anthropic `output_config.effort`
  or `budget_tokens` → `EffortFromBudget`, disabled thinking → `off`.
- `thinking.Clamp(level, set)`: nearest allowed level at or below, else the nearest
  above. `off` stays when allowed, else becomes the lowest allowed level; any level on
  an `off`-only set turns thinking off. `clampAnthropicEffort` now uses the same
  function.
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
- Per catalog entry: `supported_reasoning_levels` = the set mapped to Codex values
  (`off` → `none`), each with a fixed description (`codexReasoningDescriptions`);
  models with no set keep the four default presets. `default_reasoning_level` = the
  Quick form's `model_reasoning_effort` (`medium` when unset) clamped into the list,
  so it is always a listed level.
- Top-level `model_reasoning_effort` in `config.toml` is unchanged; the gateway clamp
  covers any leftover mismatch.
- Not read back and not part of the config status diff (same as per-model compact):
  the sets are re-derived from rules on every apply.

### D7. UI: reuse what exists

- **Rule Plugins dialog**: `thinking_levels` renders through the generic `multi_enum`
  checkbox group in `FlagCatalogDialog`.
- In the same dialog, the rule's **Thinking** select disables levels outside the
  rule's own `thinking_levels` ("Medium (not in Thinking levels)"). It uses only the
  rule flag: the catalog set is not fetched into the dialog, and requests are clamped
  on the server either way.
- The scenario-level Thinking menu (`ThinkingEffortControl`) and the Codex Quick form
  are unchanged; the Codex Manual tab preview already shows the rendered catalog.
- Frontend `ModelMeta` type gains `thinking_levels`.

## Not in scope

- Filling `thinking_levels` in `providers.json` (needs sourced data per model).
- Clamping Gemini targets.
- Removing the vendor tier maps; that can follow once catalog data covers them.
- Other agent configs; only Codex renders a per-model level list today.
