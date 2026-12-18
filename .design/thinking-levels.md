# Per-model thinking levels

> Status: **proposed** (issue #3288). Not implemented yet.
> Audience: contributors touching rule flags, the thinking transforms, `/v1/models`
> `meta`, or the Codex model catalog.
> Related: `rule-flags.md` (`thinking_effort`), `model-data.md` (Claude capability
> catalog), `model-list.md` (`meta`), `codex-config.md` (catalog, per-model compact).

## Problem

Models accept different thinking (reasoning effort) levels. DeepSeek V4 and Kimi K3
take `low/high/max`, older OpenAI clones take `low/medium/high`, Claude 4.5+ models
list theirs in `claude.models.json`, and gpt-5.1+ also takes `none`. Today:

- `thinking_effort` (rule/scenario) picks **one** forced level. Nothing says which
  levels a route accepts.
- Only Anthropic targets clamp against known support (`clampAnthropicEffort` +
  `ClaudeThinkingCaps.EffortLevels`). OpenAI-compatible targets rely on hard-coded
  vendor tier maps (`deepSeekEffortTiers`, `kimiEffortTiers`, `genericEffortTiers`),
  so a new vendor with a different ladder needs a code change.
- The Codex catalog (`RenderCodexModelCatalogWithPrefs`) gives every model the same
  four presets (`minimal/low/medium/high`) and `default_reasoning_level: "medium"`.
  Codex's `/model` picker then offers levels the upstream rejects, and never offers
  `xhigh`/`max`/`none` where they work.

## Decisions

### D1. One value set: the canonical ladder

Levels are values of `internal/protocol/thinking`: `off`, `minimal`, `low`, `medium`,
`high`, `xhigh`, `max`. `off` in a set means "this model can run with thinking
disabled"; a set without `off` marks thinking as mandatory for that route. No vendor
spellings are stored; dialect mapping stays in the vendor stage (Codex `none` ⇄ `off`,
Anthropic has no `minimal`, and so on).

### D2. Where the set comes from (precedence)

The **effective level set** of a rule is resolved once, in one helper
(`typ`/`protocolserver`, next to `ruleModelInfo`):

1. Rule flag `thinking_levels`, when non-empty.
2. Catalog data for the rule's primary target model (first active service, the same
   lookup `ruleModelInfo` uses for `max_output_tokens`):
   Claude → `claude.models.json` `supported_efforts` (+ `off` unless `mandatory`);
   others → new optional `thinking_levels` on `catalog.ModelInfo` in `providers.json`.
3. Unknown → **no set**: today's behaviour, nothing clamped, nothing advertised.

The rule flag **replaces** the catalog set rather than intersecting with it: the user
is the authority for their upstream (a proxy may accept more than the catalog says).
On Anthropic targets the existing `clampAnthropicEffort` still runs afterwards, so
the catalog keeps protecting known Claude models.

- **Option A (recommended): rule flag + catalog fallback** as above.
- Option B: rule flag only. Smaller, but every Codex/DeepSeek route has to be
  configured by hand and `meta` is empty for most models.
- Option C: a provider × model flag. By `provider-flags.md`'s own test ("a fixed
  property of the upstream model → provider/model level") this is where the set
  belongs long-term, but that layer is still an unimplemented proposal and there is
  no server-side per-model store (`model-list.md` §5). Deferred: when model flags
  land, `thinking_levels` slots in between steps 1 and 2 with the same value shape.

### D3. Rule flag `thinking_levels`

- `RuleFlags.ThinkingLevels string` (`json:"thinking_levels,omitempty"`),
  comma-separated like `recording`/`web_tool`.
- Registered in `RuleFlagRegistry`: `Type: multi_enum`, `Category: reasoning`,
  options = the seven ladder values, **rule-only** (`Shared: false`; a level set is a
  property of the model behind a rule, not of a scenario).
- Empty = inactive (fall through to D2 step 2). Validated in `config.AddRule/UpdateRule`
  (`ValidateThinkingLevels`): known values only, at least one value.
- It complements `thinking_effort`, which still picks the level; `thinking_levels`
  bounds what may be sent.

### D4. Requests: clamp, don't reject

A new `ThinkingLevelsTransform` runs in the **preVendor** slot, after
`RuleThinkingTransform`/`RemoveThinkingBudgetTransform`, so it sees the final level
whether it came from the client, the scenario or the rule. It is added only when the
effective set is non-empty (zero cost otherwise).

- Read the request's level: Chat `reasoning_effort`, Responses `reasoning.effort`,
  Anthropic `output_config.effort` (or `budget_tokens` → `EffortFromBudget`), Gemini
  `thinking_level`/`thinking_budget`.
- Clamp with the rule `clampAnthropicEffort` already uses, lifted into
  `thinking.Clamp(level, set)`: nearest supported level at or below, else the nearest
  above. `clampAnthropicEffort` is rewritten on top of it.
- Requested `off` with no `off` in the set → lowest level in the set. A level
  requested on a set that is only `off` → thinking disabled.
- Write the result back into the same field (budget targets get
  `BudgetMapping[level]`, fitted by `FitAnthropicThinkingBudget`), then sync
  `TransformContext` config like `RuleThinkingTransform.syncConfig` does.
- The vendor tier maps keep running after it. With a set configured they become
  identity for the allowed values, so a correct set makes them redundant but harmless.

Options: **clamp (recommended)**, reject with 400 (breaks clients such as Codex that
send a fixed default), or advertise only and pass through (does not fix 400s).

### D5. `/v1/models` `meta.thinking_levels`

`ModelMeta` gets `ThinkingLevels []string \`json:"thinking_levels,omitempty"\``: the
effective set from D2 in ladder order, omitted when unknown. Same source, same
service as `max_output_tokens`, so OpenAI and Anthropic list formats agree. The
frontend `ModelMeta` type gets the same field. Anthropic-format
`capabilities.effort` is left as is.

### D6. Codex catalog follows the set

- `BuildThinkingLevelsFromRules(cfg)` → `map[model][]level`, keyed by the rule's
  request model like `BuildCompactPercentsFromRules`, using the D2 resolution.
- Carried as `CodexPrefs.ModelThinkingLevels map[string][]string \`json:"-"\``
  (never settable from a request), filled in `agent.CodexRuleInputs`, so the UI Auto
  Config and the agent/CLI apply bridge both get it.
- Per catalog entry:
  - `supported_reasoning_levels` = the set mapped to Codex values (`off` → `none`),
    each with a fixed description from one table (the current four descriptions plus
    `none`, `xhigh`, `max`). A model with no set keeps today's four presets.
  - `default_reasoning_level` = the Quick form's `model_reasoning_effort` clamped
    into the set (falls back to `medium` clamped). Never a level outside the list.
- Top-level `model_reasoning_effort` in `config.toml` is unchanged; Codex picks the
  per-model default when the user switches model, and the gateway clamp (D4) covers
  any leftover mismatch.
- Read-back (`restoreCodexCatalogHeadroom`) does not need to restore sets: they are
  re-derived from rules on every apply.

### D7. UI: reuse what exists

- **Rule Plugins catalog**: the flag renders through the generic `multi_enum`
  checkbox group in `FlagCatalogDialog`, no new component.
- **Rule Thinking menu** (`ThinkingEffortControl` at rule level): levels outside the
  effective set are shown disabled with the tooltip "Not supported by this model";
  the scenario-level menu is unchanged (it spans many models).
- **Codex Auto Config**: no new control. The Manual tab preview already shows the
  rendered catalog with the per-model levels.

## Not in scope

- Filling `thinking_levels` for every model in `providers.json`. The first pass
  covers the families we already special-case (DeepSeek V4, Kimi K3, gpt-5.x);
  the rest stay unknown (= today's behaviour).
- Removing the vendor tier maps; that can follow once catalog data covers them.
- Claude Code / other agent configs; only Codex renders a per-model level list today.

## Files expected to change

`internal/typ/type.go`, `flag_registry.go` (+ test), `internal/protocol/thinking`
(`Clamp`), `internal/protocol/ops` + `transform` (new transform, `clampAnthropicEffort`
on `Clamp`), `internal/protocolserver/rule_flags.go`, `model_list_helper.go`,
`internal/catalog/provider_catalog.go` + `providers.json`,
`internal/config/apply_config_codex.go` (+ test), `internal/agent/tool_apply.go`,
`frontend/src/types/model.ts`, `ThinkingEffortControl.tsx`, `rule-flags.md` table,
`codex-config.md`, `rule-flag-testing.md` matrix.
