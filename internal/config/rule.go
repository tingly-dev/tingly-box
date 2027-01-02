package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/routing/smartrouting"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Wildcard rule names that match any model
const (
	WildcardRuleName = "*"
)

// GetEffectiveAffinity returns the effective affinity TTL for a rule.
// session_affinity is rule-only — there is no scenario-level inheritance.
// The built-in Claude Code / Claude Desktop / Codex rules seed 1800s by
// default (init + migration), and new Team rules get it at creation
// (applyScenarioCreateDefaults); every other rule is disabled unless it sets
// an explicit value. Returns 0 (disabled) when the rule's value is 0.
func (c *Config) GetEffectiveAffinity(rule *typ.Rule) time.Duration {
	if rule.Flags.SessionAffinity > 0 {
		return time.Duration(rule.Flags.SessionAffinity) * time.Second
	}
	return 0
}

// applyScenarioCreateDefaults seeds sensible per-scenario flag defaults on a
// rule at creation time. It lives here, in the AddRule choke point, so every
// creation path benefits — HTTP, CLI, TUI, agent, and import all funnel through
// AddRule. Loading an existing config never calls AddRule, so a user who later
// turns a default off is never re-seeded.
//
// Team: rules under the team scenario are almost always fronted by Claude Code
// clients pointed at /tingly/team, so they hit the same third-party-provider
// incompatibilities the built-in Claude Code rules already default around —
// mid-conversation system-role messages that strict Anthropic-compatible
// providers reject (ClaudeCodeCompat) and Claude Code's injected billing header
// that must not leak upstream (CleanHeader). Default both on so team rules work
// out of the box. They also get the 30-minute session affinity the built-in
// agent rules have: a team's clients keep a conversation on one upstream, so
// prompt-cache hits survive. This covers every team scope ("team" and
// "team:<id>"). Only seed when the caller sent no flags at all, so an explicit
// payload that sets any flag is left untouched; existing rules are never
// back-filled (see .design/team.md).
//
// Cursor: every request routed through /tingly/cursor is, by construction,
// from the Cursor IDE — that's the whole point of giving it its own scenario
// instead of relying on the generic cursor_compat_auto header sniff. So skip
// the sniff and turn cursor_compat on directly, the same way the dedicated
// scenario page implies it should behave out of the box.
func applyScenarioCreateDefaults(rule *typ.Rule) {
	if rule.Scenario.Is(typ.ScenarioTeam) && rule.Flags.IsZero() {
		rule.Flags.ClaudeCodeCompat = true
		rule.Flags.CleanHeader = true
		rule.Flags.SessionAffinity = defaultSessionAffinitySeconds
	}
	if rule.Scenario.Is(typ.ScenarioCursor) && rule.Flags.IsZero() {
		rule.Flags.CursorCompat = true
	}
}

// validateRuleExtraHeaders rejects invalid extra_headers on the rule flags and
// canonicalizes accepted names. Lives in the AddRule/UpdateRule choke points
// so every write path (HTTP, CLI, TUI, import) shares the same gate as the
// provider- and model-level headers (typ.ValidateExtraHeaders).
func validateRuleExtraHeaders(rule *typ.Rule) error {
	if err := typ.ValidateExtraHeaders(rule.Flags.ExtraHeaders); err != nil {
		return fmt.Errorf("extra_headers: %w", err)
	}
	rule.Flags.ExtraHeaders = typ.CanonicalizeExtraHeaders(rule.Flags.ExtraHeaders)
	return nil
}

// validateRuleMaxOutputTokens rejects an out-of-range rule-level output limit.
// Lives in the AddRule/UpdateRule choke points so HTTP, CLI, TUI and import
// share one gate (typ.RuleFlags.ValidateMaxOutputTokens).
func validateRuleMaxOutputTokens(rule *typ.Rule) error {
	if err := rule.Flags.ValidateMaxOutputTokens(); err != nil {
		return fmt.Errorf("rule flags: %w", err)
	}
	return nil
}

// validateRuleWebTool rejects a web_tool selection naming a tool that is not
// a registered builtin web tool. Lives in the AddRule/UpdateRule choke points so
// HTTP, CLI, TUI and import share one gate (typ.RuleFlags.ValidateWebTool).
func validateRuleWebTool(rule *typ.Rule) error {
	if err := rule.Flags.ValidateWebTool(); err != nil {
		return fmt.Errorf("rule flags: %w", err)
	}
	return nil
}

// AddRule updates the default Rule
func (c *Config) AddRule(rule typ.Rule) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	ensureRuleUUID(&rule)
	applyScenarioCreateDefaults(&rule)
	if err := c.checkCCFixedNameLocked(rule); err != nil {
		return err
	}

	// A brand-new rule has no grandfathered references — validate everything.
	if err := c.validateRuleServices(rule, nil); err != nil {
		return err
	}
	if err := validateSmartRoutingRules(rule); err != nil {
		return err
	}
	if err := typ.ValidateGrokCLIVersion(rule.Flags.GrokCLIVersion); err != nil {
		return err
	}
	if err := validateRuleExtraHeaders(&rule); err != nil {
		return err
	}
	if err := validateRuleMaxOutputTokens(&rule); err != nil {
		return err
	}
	if err := validateRuleWebTool(&rule); err != nil {
		return err
	}
	if err := rule.Flags.ValidateThinkingLevels(); err != nil {
		return fmt.Errorf("rule flags: %w", err)
	}
	if err := validateAndNormalizeRuleRecording(&rule); err != nil {
		return err
	}

	normalizeRuleServiceTiers(&rule)

	// Guard name unique within same scenario
	for _, rc := range c.Rules {
		if rc.RequestModel == rule.RequestModel && rc.Scenario == rule.Scenario {
			if rc.UUID != rule.UUID {
				return fmt.Errorf("rule with Name %s already exists in same scenario", rule.RequestModel)
			}
		}
	}

	for _, rc := range c.Rules {
		if rc.UUID == rule.UUID {
			return fmt.Errorf("rule with UUID %s already exists", rule.UUID)
		}
	}

	// If not found, append new config
	c.Rules = append(c.Rules, rule)
	return c.saveLocked()
}

func (c *Config) UpdateRule(uid string, rule typ.Rule) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// A payload without a UUID keeps the identity it is replacing.
	if rule.UUID == "" {
		rule.UUID = uid
	}

	prev := c.findRuleByUUID(uid)

	// Incremental validation: references the persisted rule already carries
	// stay editable even if their provider was disabled/deleted since.
	if err := c.validateRuleServices(rule, prev); err != nil {
		return err
	}
	if err := validateSmartRoutingRules(rule); err != nil {
		return err
	}
	if err := typ.ValidateGrokCLIVersion(rule.Flags.GrokCLIVersion); err != nil {
		return err
	}
	if err := validateRuleExtraHeaders(&rule); err != nil {
		return err
	}
	if err := validateRuleMaxOutputTokens(&rule); err != nil {
		return err
	}
	if err := validateRuleWebTool(&rule); err != nil {
		return err
	}
	if err := rule.Flags.ValidateThinkingLevels(); err != nil {
		return fmt.Errorf("rule flags: %w", err)
	}
	if err := validateAndNormalizeRuleRecording(&rule); err != nil {
		return err
	}

	normalizeRuleServiceTiers(&rule)

	// Claude Desktop pulls its model picker from /v1/models, which lists rule
	// request models verbatim — the [1m] context-window advertisement must
	// therefore live on the rule name itself. Keep the name suffix in sync
	// with the context_1m flag so toggling the flag renames the rule.
	// Claude Code is intentionally excluded: its [1m] advertisement travels
	// via the launcher env, and the rule keeps its bare routing name.
	if rule.Scenario.Is(typ.ScenarioClaudeDesktop) {
		rule.RequestModel = syncContext1MSuffix(rule.RequestModel, rule.Flags.Context1M)
		rule.ResponseModel = syncContext1MSuffix(rule.ResponseModel, rule.Flags.Context1M)
	}

	// A rename onto another Claude Code slot's fixed name is refused; a rule
	// that already has one (an older config) stays editable.
	if prev == nil || prev.RequestModel != rule.RequestModel {
		if err := c.checkCCFixedNameLocked(rule); err != nil {
			return err
		}
	}

	// Guard name unique
	for _, rc := range c.Rules {
		if rc.RequestModel == rule.RequestModel && rc.GetScenario() == rule.Scenario {
			if rc.UUID != rule.UUID {
				return fmt.Errorf("rule with Name %s already exists in same scenario", rule.RequestModel)
			}
		}
	}

	// Find existing config with same request model
	for i, rc := range c.Rules {
		if rc.UUID == uid {
			c.Rules[i] = rule
			return c.saveLocked()
		}
	}

	return nil
}

// AddRequestConfig adds a new Rule. If a rule with the same UUID already exists,
// it is rejected instead of adding a duplicate.
func (c *Config) AddRequestConfig(reqConfig typ.Rule) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	ensureRuleUUID(&reqConfig)

	// Check if rule with same UUID already exists
	for _, rule := range c.Rules {
		if rule.UUID == reqConfig.UUID {
			return nil
		}
	}

	// No existing rule, append new one
	c.Rules = append(c.Rules, reqConfig)
	return c.saveLocked()
}

// GetRequestConfigs returns all Rules
func (c *Config) GetRequestConfigs() []typ.Rule {
	c.mu.RLock()
	defer c.mu.RUnlock()

	return c.Rules
}

// IsRequestModel checks if the given model name is a request model in any config
func (c *Config) IsRequestModel(modelName string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	for _, rc := range c.Rules {
		if rc.RequestModel == modelName {
			return true
		}
	}
	return false
}

// GetUUIDByRequestModel returns the UUID for the given request model name
func (c *Config) GetUUIDByRequestModel(requestModel string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	for _, rule := range c.Rules {
		if rule.RequestModel == requestModel {
			return rule.UUID
		}
	}
	return ""
}

// GetRuleByUUID returns the Rule for the given request uuid
func (c *Config) GetRuleByUUID(UUID string) *typ.Rule {
	c.mu.RLock()
	defer c.mu.RUnlock()

	for _, rule := range c.Rules {
		if rule.UUID == UUID {
			return &rule
		}
	}
	return nil
}

// GetRuleByRequestModelAndScenario returns the Rule for the given request model and scenario
func (c *Config) GetRuleByRequestModelAndScenario(requestModel string, scenario typ.RuleScenario) *typ.Rule {
	c.mu.RLock()
	defer c.mu.RUnlock()

	for _, rule := range c.Rules {
		if rule.RequestModel == requestModel && rule.GetScenario() == scenario {
			return &rule
		}
	}
	return nil
}

// GetUUIDByRequestModelAndScenario returns the UUID for the given request model and scenario
func (c *Config) GetUUIDByRequestModelAndScenario(requestModel string, scenario typ.RuleScenario) string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	for _, rule := range c.Rules {
		if rule.RequestModel == requestModel && rule.GetScenario() == scenario {
			return rule.UUID
		}
	}
	return ""
}

// IsRequestModelInScenario checks if the given model name is a request model in the given scenario
func (c *Config) IsRequestModelInScenario(modelName string, scenario typ.RuleScenario) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	for _, rc := range c.Rules {
		if rc.RequestModel == modelName && rc.GetScenario() == scenario {
			return true
		}
	}
	return false
}

// IsWildcardRuleName checks if the given rule name is a wildcard that matches any model.
// This function is thread-safe as it only performs constant string comparisons
// and does not access any shared state. It can be called without holding Config.mu.
func IsWildcardRuleName(name string) bool {
	return name == WildcardRuleName
}

// ampAPIPreviewSuffix is an alias suffix Amp may append to a model id; the
// provider API does not know it (as observed by ampcode-connector).
const ampAPIPreviewSuffix = "-api-preview"

// NormalizeAmpModelID reduces an Amp model id to the bare provider id used
// for rule matching: a leading "provider/" (Amp's Custom URL mapping syntax,
// e.g. "anthropic/claude-opus-4-6") and a trailing "-api-preview" are dropped.
// Matching is case-sensitive like every other rule match.
func NormalizeAmpModelID(id string) string {
	id = strings.TrimSpace(id)
	if i := strings.IndexByte(id, '/'); i >= 0 {
		id = id[i+1:]
	}
	return strings.TrimSuffix(id, ampAPIPreviewSuffix)
}

// ccFixedRequestNames maps the names Claude Code settings files carry for a
// slot whatever its rule is called now — the seeded short names ("cc",
// "sonnet", ...), separate mode's "default" tier and the old "tingly/cc*"
// names (TEP-2197) — to that slot. They resolve to the slot rule's UUID, so a
// renamed rule keeps answering to them, and no other rule may take them
// (checkCCFixedNameLocked).
var ccFixedRequestNames = map[string]string{
	"cc":                 "cc",
	"tingly/cc":          "cc",
	"tingly/cc-default":  "cc",
	"default":            "cc",
	"haiku":              "haiku",
	"tingly/cc-haiku":    "haiku",
	"sonnet":             "sonnet",
	"tingly/cc-sonnet":   "sonnet",
	"opus":               "opus",
	"tingly/cc-opus":     "opus",
	"subagent":           "subagent",
	"tingly/cc-subagent": "subagent",
	"fable":              "fable",
	"tingly/cc-fable":    "fable",
	"classifier":         "classifier",
}

// ccFixedNameOwnerLocked returns the slot a fixed Claude Code name belongs to
// in scenario and that slot's rule; the rule is nil when the name is not fixed
// or the slot has no rule.
func (c *Config) ccFixedNameOwnerLocked(scenario typ.RuleScenario, name string) (string, *typ.Rule) {
	if !scenario.Is(typ.ScenarioClaudeCode) {
		return "", nil
	}
	slot, ok := ccFixedRequestNames[TrimContext1M(name)]
	if !ok {
		return "", nil
	}
	return slot, c.ccRuleLocked(scenario, slot)
}

// checkCCFixedNameLocked rejects giving rule a name that is fixed to another
// slot's rule of its Claude Code scenario: a settings file naming it would
// reach the wrong rule.
func (c *Config) checkCCFixedNameLocked(rule typ.Rule) error {
	slot, owner := c.ccFixedNameOwnerLocked(rule.GetScenario(), rule.RequestModel)
	if owner == nil || owner.UUID == rule.UUID {
		return nil
	}
	return fmt.Errorf("request model %q is reserved for the Claude Code %s rule (now %q); pick another name",
		rule.RequestModel, slot, owner.RequestModel)
}

// warnCCFixedNameConflicts logs rules that already answer to a name fixed to
// another Claude Code slot (configs from before the check, or a duplicate "cc"
// rule an older apply created). They keep working as before: the exact name
// match wins. Nothing is rewritten.
func (c *Config) warnCCFixedNameConflicts() {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, r := range c.Rules {
		if err := c.checkCCFixedNameLocked(r); err != nil {
			logrus.WithFields(logrus.Fields{"rule_uuid": r.UUID, "scenario": r.GetScenario()}).
				Warnf("Claude Code rule name conflict: %v", err)
		}
	}
}

// MatchRuleByModelAndScenario finds a rule by model name with wildcard support
// Priority: exact match > wildcard match
// Returns nil if no rule matches
func (c *Config) MatchRuleByModelAndScenario(requestModel string, scenario typ.RuleScenario) *typ.Rule {
	c.mu.RLock()
	defer c.mu.RUnlock()

	// First, try exact match
	for _, rule := range c.Rules {
		if rule.RequestModel == requestModel && rule.GetScenario() == scenario {
			return &rule
		}
	}

	// Claude scenarios advertise the 1M context window via a "[1m]"
	// model-name suffix that may be present on either side independently:
	// Claude Code strips it from outgoing requests while the env carries it,
	// Claude Desktop picks names verbatim from /v1/models where renamed
	// rules list it, and a stale client config may still send a suffix the
	// rule no longer has. Normalize both sides before comparing.
	if base := scenario.Base(); base == typ.ScenarioClaudeCode || base == typ.ScenarioClaudeDesktop {
		want := TrimContext1M(requestModel)
		for _, rule := range c.Rules {
			if TrimContext1M(rule.RequestModel) == want && rule.GetScenario() == scenario {
				return &rule
			}
		}
	}

	// A fixed slot name ("cc", "tingly/cc-sonnet", ...) reaches that slot's
	// rule by UUID, whatever it is called now: settings written before a
	// rename or before the short names (TEP-2197) keep routing.
	if _, owner := c.ccFixedNameOwnerLocked(scenario, requestModel); owner != nil {
		rule := *owner
		return &rule
	}

	// Amp sends bare provider ids ("claude-opus-4-6"), sometimes with an
	// "-api-preview" alias suffix, while users may write rules in Amp's
	// Custom URL syntax ("anthropic/claude-opus-4-6"). Compare both sides in
	// one form so either spelling of a rule wins over the wildcard.
	if scenario.Is(typ.ScenarioAmp) {
		if want := NormalizeAmpModelID(requestModel); want != "" {
			for _, rule := range c.Rules {
				if rule.GetScenario() == scenario && !IsWildcardRuleName(rule.RequestModel) &&
					NormalizeAmpModelID(rule.RequestModel) == want {
					return &rule
				}
			}
		}
	}

	// Then, try wildcard match
	for _, rule := range c.Rules {
		if IsWildcardRuleName(rule.RequestModel) && rule.GetScenario() == scenario {
			return &rule
		}
	}

	return nil
}

// SetRequestConfigs updates all Rules
func (c *Config) SetRequestConfigs(requestConfigs []typ.Rule) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	ensureRuleUUIDs(requestConfigs)
	c.Rules = requestConfigs

	return c.saveLocked()
}

// UpdateRequestConfigAt updates the Rule at the given index
func (c *Config) UpdateRequestConfigAt(index int, reqConfig typ.Rule) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if index < 0 || index >= len(c.Rules) {
		return fmt.Errorf("index %d is out of bounds for Rules (length %d)", index, len(c.Rules))
	}

	// A payload without a UUID keeps the identity it is replacing.
	if reqConfig.UUID == "" {
		reqConfig.UUID = c.Rules[index].UUID
	}
	ensureRuleUUID(&reqConfig)

	c.Rules[index] = reqConfig
	return c.saveLocked()
}

// UpdateRequestConfigByRequestModel updates a Rule by its request model name
func (c *Config) UpdateRequestConfigByRequestModel(requestModel string, reqConfig typ.Rule) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	for i, rule := range c.Rules {
		if rule.RequestModel == requestModel {
			// A payload without a UUID keeps the identity it is replacing.
			if reqConfig.UUID == "" {
				reqConfig.UUID = rule.UUID
			}
			ensureRuleUUID(&reqConfig)
			c.Rules[i] = reqConfig
			return c.saveLocked()
		}
	}

	return fmt.Errorf("rule with request model '%s' not found", requestModel)
}

// UpdateRequestConfigByUUID updates a Rule by its UUID
func (c *Config) UpdateRequestConfigByUUID(uuid string, reqConfig typ.Rule) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	for i, rule := range c.Rules {
		if rule.UUID == uuid {
			// A payload without a UUID keeps the identity it is replacing.
			if reqConfig.UUID == "" {
				reqConfig.UUID = uuid
			}
			c.Rules[i] = reqConfig
			return c.saveLocked()
		}
	}

	return fmt.Errorf("rule with UUID '%s' not found", uuid)
}

// AddOrUpdateRequestConfigByRequestModel adds a new Rule or updates an existing one by request model name
func (c *Config) AddOrUpdateRequestConfigByRequestModel(reqConfig typ.Rule) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	for i, rule := range c.Rules {
		if rule.RequestModel == reqConfig.RequestModel {
			// A payload without a UUID keeps the identity it is replacing.
			if reqConfig.UUID == "" {
				reqConfig.UUID = rule.UUID
			}
			ensureRuleUUID(&reqConfig)
			c.Rules[i] = reqConfig
			return c.saveLocked()
		}
	}

	// Rule not found, add new one
	ensureRuleUUID(&reqConfig)
	c.Rules = append(c.Rules, reqConfig)
	return c.saveLocked()
}

// IsTacticValid checks if the tactic params are valid (not zero values)
func IsTacticValid(tactic *typ.Tactic) bool {
	if tactic.Params == nil {
		return false
	}

	// Check for invalid zero values in params
	switch p := tactic.Params.(type) {
	case *typ.RandomParams:
		// Random params has no fields, always valid if not nil
		return true
	case typ.RandomParams:
		return true
	case *typ.TierParams:
		return tactic.Type == loadbalance.TacticTier && p.WithinTierTactic != loadbalance.TacticTier
	case typ.TierParams:
		return tactic.Type == loadbalance.TacticTier && p.WithinTierTactic != loadbalance.TacticTier
	default:
		// Unknown params type, treat as invalid
		return false
	}
}

func (c *Config) DeleteRule(ruleUUID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	var found = false
	var index = 0
	for i := range c.Rules {
		if c.Rules[i].UUID == ruleUUID {
			index = i
			found = true
		}
	}

	if !found {
		// Rule not found - return an error
		return fmt.Errorf("rule with UUID %s not found", ruleUUID)
	}

	c.Rules = append(c.Rules[:index], c.Rules[index+1:]...)
	return c.saveLocked()
}

// ReorderRules moves one scenario's rules into the given UUID order and writes
// the new positions through to the store. It is the single entry point behind
// POST /rules/reorder (the Web UI's pin-to-top / move buttons, and any future
// drag-and-drop — all of which submit the whole visible list). The order is
// hard state: it drives /v1/models listing, same-tier match priority in
// MatchRuleByModelAndScenario, and the model order written into client
// configs, because every consumer walks the same array.
//
// Semantics:
//   - orderedUUIDs must be duplicate-free and name only rules of the scenario;
//     anything else is a caller error (HTTP 400 material).
//   - Scenario rules missing from orderedUUIDs (e.g. created on another
//     surface after the caller loaded the page) keep their current relative
//     order and follow the named ones — a tolerant merge so a stale client
//     submission can never drop a rule it has not seen.
//   - Rules of other scenarios keep their exact positions in c.Rules: the
//     scenario's rules permute among the slots they already occupy, so a
//     reorder of one scenario never shifts another scenario's rules.
func (c *Config) ReorderRules(scenario typ.RuleScenario, orderedUUIDs []string) ([]typ.Rule, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(orderedUUIDs) == 0 {
		return nil, fmt.Errorf("ordered_uuids is empty")
	}

	seen := make(map[string]bool, len(orderedUUIDs))
	for _, uuid := range orderedUUIDs {
		if seen[uuid] {
			return nil, fmt.Errorf("uuid %s appears more than once in ordered_uuids", uuid)
		}
		seen[uuid] = true
	}

	// Index the current rules: every named uuid must exist and belong to the
	// scenario; unnamed scenario rules (if any) queue up after the named ones.
	scenarioOf := make(map[string]typ.RuleScenario, len(c.Rules))
	for i := range c.Rules {
		scenarioOf[c.Rules[i].UUID] = c.Rules[i].GetScenario()
	}
	for _, uuid := range orderedUUIDs {
		if _, ok := scenarioOf[uuid]; !ok {
			return nil, fmt.Errorf("rule with UUID %s not found", uuid)
		}
		if scenarioOf[uuid] != scenario {
			return nil, fmt.Errorf("rule %s belongs to scenario %s, not %s", uuid, scenarioOf[uuid], scenario)
		}
	}

	next := make([]string, 0, len(orderedUUIDs))
	next = append(next, orderedUUIDs...)
	for i := range c.Rules {
		rule := &c.Rules[i]
		if rule.GetScenario() == scenario && !seen[rule.UUID] {
			next = append(next, rule.UUID)
		}
	}

	// Splice: emit the scenario's rules in the new order wherever they sit,
	// leave every other rule's slot untouched. Snapshot the block by value
	// first — the pointers into c.Rules would alias the slots being written.
	ruleByUUID := make(map[string]typ.Rule, len(next))
	for i := range c.Rules {
		rule := &c.Rules[i]
		if rule.GetScenario() == scenario {
			ruleByUUID[rule.UUID] = *rule
		}
	}
	nextIdx := 0
	reordered := make([]typ.Rule, 0, len(next))
	for i := range c.Rules {
		if c.Rules[i].GetScenario() == scenario {
			c.Rules[i] = ruleByUUID[next[nextIdx]]
			reordered = append(reordered, c.Rules[i])
			nextIdx++
		}
	}

	if err := c.saveLocked(); err != nil {
		return nil, err
	}
	return reordered, nil
}

// validateSmartRoutingRules rejects invalid configured predicates before saving a rule.
// Empty smart-routing blocks are editor drafts: the frontend creates one before
// the user adds conditions and services, so full rule validation remains in
// Router construction when the rule can actually be evaluated.
func validateSmartRoutingRules(rule typ.Rule) error {
	if !rule.SmartEnabled {
		return nil
	}
	for i := range rule.SmartRouting {
		for j := range rule.SmartRouting[i].Ops {
			if err := smartrouting.ValidateSmartOp(&rule.SmartRouting[i].Ops[j]); err != nil {
				return fmt.Errorf("invalid smart routing rule[%d] op[%d]: %w", i, j, err)
			}
		}
	}
	return nil
}

// normalizeRuleServiceTiers keeps every service pool's tier numbering
// contiguous from 0 (T0 always exists, no gaps): deleting or moving the last
// T0 service automatically promotes the tiers below. The rule's default pool
// and each smart-routing partition are independent pools, normalized
// separately. Returns true when any tier was rewritten.
func normalizeRuleServiceTiers(rule *typ.Rule) bool {
	changed := loadbalance.NormalizeServiceTiers(rule.Services)
	for i := range rule.SmartRouting {
		if loadbalance.NormalizeServiceTiers(rule.SmartRouting[i].Services) {
			changed = true
		}
	}
	return changed
}

// validateRuleServices checks provider references incrementally: only
// references *newly introduced* by this save (absent from the persisted rule,
// when one exists) must point at an existing, enabled provider — those are
// genuine input errors (typo, stale UUID, picking a disabled provider outside
// the normal UI flow). References the rule already carried are always allowed
// through, even when their provider has since been disabled or deleted:
// disabling a provider is a temporary, reversible state the runtime already
// tolerates (the selector skips such services at dispatch time), and blocking
// every edit of the rule — tier moves, renames, even removing the dead
// reference itself — would make the rule read-only from an unrelated surface.
func (c *Config) validateRuleServices(rule typ.Rule, existing *typ.Rule) error {
	if c.providerStore == nil {
		return nil // Skip validation if provider store is not initialized
	}

	// Grandfathering is per exact (provider, model) reference, not per
	// provider UUID: a provider-level pass would also waive validation for
	// brand-new services that happen to reuse an already-referenced (but
	// disabled/deleted) provider, letting a rule accumulate fresh dangling
	// references. Pair granularity keeps the promised edits working — tier
	// moves, renames, removing the dead reference — while any new reference
	// still has to point at an existing, enabled provider.
	var grandfathered map[string]struct{}
	if existing != nil {
		grandfathered = make(map[string]struct{})
		addRefs := func(services []*loadbalance.Service) {
			for _, svc := range services {
				if svc != nil {
					grandfathered[svc.ServiceID()] = struct{}{}
				}
			}
		}
		addRefs(existing.Services)
		for _, sr := range existing.SmartRouting {
			addRefs(sr.Services)
		}
	}

	check := func(svc *loadbalance.Service, context string) error {
		if _, ok := grandfathered[svc.ServiceID()]; ok {
			return nil
		}
		provider, err := c.providerStore.GetByUUID(svc.Provider)
		if err != nil {
			return fmt.Errorf("%s references non-existent provider '%s': %w", context, svc.Provider, err)
		}
		if provider == nil {
			return fmt.Errorf("%s references non-existent provider '%s'", context, svc.Provider)
		}
		if !provider.Enabled {
			return fmt.Errorf("%s references disabled provider '%s'", context, svc.Provider)
		}
		return nil
	}

	for _, svc := range rule.Services {
		if svc == nil {
			continue
		}
		if err := check(svc, "service"); err != nil {
			return err
		}
	}

	for _, sr := range rule.SmartRouting {
		for _, svc := range sr.Services {
			if svc == nil {
				continue
			}
			if err := check(svc, "smart routing service"); err != nil {
				return err
			}
		}
	}

	return nil
}

// validateAndNormalizeRuleRecording rejects unknown capture points in the
// rule's recording flag at the write boundary (ParseRecordingMode would
// silently drop them), then stores the normalized point set so legacy values
// converge on the point-set form.
func validateAndNormalizeRuleRecording(rule *typ.Rule) error {
	if !typ.IsValidRecordingMode(rule.Flags.Recording) {
		return fmt.Errorf("invalid recording value: %s (must be empty or a comma-separated set of capture points client_request/upstream_request/upstream_response/final_response)", rule.Flags.Recording)
	}
	rule.Flags.Recording = string(typ.ParseRecordingMode(rule.Flags.Recording))
	return nil
}
