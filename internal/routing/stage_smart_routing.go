package routing

import (
	"context"
	"strconv"

	"github.com/sirupsen/logrus"
	pkgobs "github.com/tingly-dev/tingly-box/internal/obs"

	"github.com/tingly-dev/tingly-box/ai/quota"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/routing/smartrouting"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// QuotaProvider gives the smart-routing stage read access to quota usage
// (ai/quota) so the service_quota position can compare against provider
// usage. The stage only declares what it needs — usage for a provider —
// and leaves freshness policy to the implementation (quota.Manager serves
// stored data kept fresh by its background refresher). *quota.Manager
// satisfies this.
type QuotaProvider interface {
	GetQuota(ctx context.Context, providerUUID string) (*quota.ProviderUsage, error)
}

// SmartRoutingStage evaluates smart routing rules and returns matched services.
// If multiple services match, applies load balancing within the matched set.
type SmartRoutingStage struct {
	affinityStore AffinityStore
	quotaProvider QuotaProvider       // optional; wires service_quota ops to quota usage
	limits        *LimitsGuard        // optional; wires service_concurrency / service_usage ops to live limit state
	multiLogger   *pkgobs.MultiLogger // optional; used to emit structured smart-routing logs
}

// NewSmartRoutingStage creates a new smart routing stage
func NewSmartRoutingStage(affinity AffinityStore) *SmartRoutingStage {
	return &SmartRoutingStage{affinityStore: affinity}
}

// SetMultiLogger attaches the multi-logger so the stage can emit structured
// smart-routing evaluation logs viewable from the frontend system log page.
func (s *SmartRoutingStage) SetMultiLogger(ml *pkgobs.MultiLogger) {
	s.multiLogger = ml
}

// SetQuotaProvider wires quota lookups into the stage. Optional —
// when unset, service_quota ops see no data and pass through (see
// evaluateServiceQuotaOp in internal/routing/smartrouting/routing.go).
func (s *SmartRoutingStage) SetQuotaProvider(qp QuotaProvider) {
	s.quotaProvider = qp
}

// SetLimits wires live limit state into the stage for the service_concurrency
// and service_usage ops. Optional — when unset those ops pass through.
func (s *SmartRoutingStage) SetLimits(g *LimitsGuard) {
	s.limits = g
}

// Name returns the stage identifier
func (s *SmartRoutingStage) Name() string {
	return SourceSmartRouting
}

// requestHeadLen is intentionally small — the per-op trace already records a
// window around the matched substring (or a small head for non-text ops), so
// the snapshot only needs to surface enough context to recognize *which*
// request a row corresponds to. We avoid storing the full message bodies.
const requestHeadLen = 80

func requestHead(s string) string {
	if len(s) <= requestHeadLen {
		return s
	}
	return s[:requestHeadLen] + "…"
}

// requestSnapshot captures key request fields used during smart routing
// evaluation so operators can correlate decisions with what the request
// actually looked like. Long message bodies are truncated to a short head;
// the per-op trace owns the matched-substring windowing so we don't duplicate
// large payloads in memory.
func requestSnapshot(reqCtx *smartrouting.RequestContext) map[string]interface{} {
	if reqCtx == nil {
		return nil
	}
	return map[string]interface{}{
		"model":            reqCtx.Model,
		"thinking_enabled": reqCtx.ThinkingEnabled,
		"latest_role":      reqCtx.LatestRole,
		"latest_type":      reqCtx.LatestContentType,
		"estimated_tokens": reqCtx.EstimatedTokens,
		"latest_user_head": requestHead(reqCtx.GetLatestUserMessage()),
		"first_user_head":  requestHead(reqCtx.GetFirstUserMessage()),
		"system_msg_count": len(reqCtx.SystemMessages),
		"user_msg_count":   len(reqCtx.UserMessages),
	}
}

// emitTrace writes a structured entry describing the smart-routing evaluation
// to both the standard system log (logrus.Debug) and the dedicated
// smart_routing memory sink (when a multiLogger is configured) so the
// frontend can render an inspectable history.
func (s *SmartRoutingStage) emitTrace(
	ctx *SelectionContext,
	reqCtx *smartrouting.RequestContext,
	trace []smartrouting.RuleEvalResult,
	matchedRuleIndex int,
	matchedServicesCount int,
	finalActiveCount int,
	selectedService *loadbalance.Service,
	outcome string,
	reason string,
) {
	matched := matchedRuleIndex >= 0
	fields := logrus.Fields{
		"rule_uuid":          ctx.Rule.UUID,
		"scenario":           string(ctx.Scenario),
		"request_model":      ctx.Rule.RequestModel,
		"matched":            matched,
		"matched_rule_index": matchedRuleIndex,
		"outcome":            outcome,
		"reason":             reason,
		"matched_services":   matchedServicesCount,
		"final_active_count": finalActiveCount,
		"trace":              trace,
		"request":            requestSnapshot(reqCtx),
		"rules_total":        len(ctx.Rule.SmartRouting),
	}
	if matched && matchedRuleIndex < len(trace) {
		fields["matched_rule_description"] = trace[matchedRuleIndex].Description
	}
	if selectedService != nil {
		fields["selected_provider"] = selectedService.Provider
		fields["selected_model"] = selectedService.Model
	}
	if ctx.GinContext != nil {
		fields["client_ip"] = ctx.GinContext.ClientIP()
		fields["request_id"] = ctx.GinContext.GetString(constant.CtxKeyRequestID)
	}

	if s.multiLogger != nil {
		s.multiLogger.GetLogrusLogger(pkgobs.LogSourceSmartRouting).
			WithFields(fields).
			Info(formatTraceMessage(matched, matchedRuleIndex, ctx.Rule.RequestModel, outcome))
	}
	logrus.WithFields(fields).Debugf("[smart_routing] %s", outcome)
}

func formatTraceMessage(matched bool, idx int, model, outcome string) string {
	if matched {
		return "smart routing matched rule " + strconv.Itoa(idx) + " for " + model + " (" + outcome + ")"
	}
	return "smart routing fell through for " + model + " (" + outcome + ")"
}

// Evaluate evaluates smart routing rules and narrows the candidate set. It
// never terminates the pipeline (final is always nil) — it only decides
// WHICH scope the next stages see. When a matched rule carries op-level
// processors, the stage runs them (the "implicit bypass") so the
// LoadBalancer (global fallback) picks an upstream with the mutated
// request. The mutated request is NOT re-evaluated against the
// smart-routing rules — re-entering evaluation with a post-processor input
// invites surprising matches and is intentionally avoided.
func (s *SmartRoutingStage) Evaluate(ctx *SelectionContext, candidates []*loadbalance.Service) ([]*loadbalance.Service, *SelectionResult, error) {
	rule := ctx.Rule

	// candidates arrives seeded with base ∪ every partition's services — see
	// initialCandidateServices for why. Every exit below that does NOT narrow
	// to a matched partition instead narrows to basePool, so a service that
	// only exists inside an unmatched (or bypassed) partition never reaches
	// the terminal pick. basePool is computed lazily (only the branches that
	// actually take the non-matched exit pay for the intersection + its map
	// allocation) since the common case — a partition matches — never needs it.
	// The intersection can come back empty when health filtering removed
	// every base service from the union while a partition-only service stayed
	// healthy (HealthStage's all-unhealthy guard runs on the union, so it
	// does not fire then). The pipeline driver restores the active base set
	// in that case — see the degrade enforcement in ServiceSelector.Select.
	basePool := func() []*loadbalance.Service { return IntersectServices(candidates, rule.Services) }

	// Skip if smart routing not enabled. When SmartRouting is empty,
	// initialCandidateServices never added anything beyond rule.Services, so
	// candidates already IS the base pool — basePool() would be a provable
	// no-op there (a wasted map-build + scan on every plain, non-smart rule,
	// the common case), so skip straight to returning candidates unchanged.
	if len(rule.SmartRouting) == 0 {
		logrus.Debugf("[smart_routing] skipped - SmartRoutingCount=0")
		return candidates, nil, nil
	}
	if !rule.SmartEnabled || ctx.Request == nil {
		logrus.Debugf("[smart_routing] skipped - SmartEnabled=%v, SmartRoutingCount=%d, Request=%v",
			rule.SmartEnabled, len(rule.SmartRouting), ctx.Request != nil)
		return basePool(), nil, nil
	}

	logrus.Debugf("[smart_routing] evaluating %d rules for model %s", len(rule.SmartRouting), rule.RequestModel)

	// Extract request context (nil for request types smart routing can't inspect)
	reqCtx := smartrouting.ExtractContext(ctx.Request)
	if reqCtx == nil {
		s.emitTrace(ctx, nil, nil, -1, 0, 0, nil, "no_context", "request type not supported for smart routing")
		return basePool(), nil, nil
	}

	// Annotate the request context with the agent.claude_code request kind when
	// the scenario is claude_code. Other scenarios leave the field empty so the
	// agent.claude_code SmartOp simply does not match.
	if ctx.Scenario.Is(typ.ScenarioClaudeCode) {
		reqCtx.ClaudeCodeRequestKind = smartrouting.DetectClaudeCodeRequestKind(reqCtx)
	}

	// Pre-collect capacity info for all services across all smart routing rules.
	// evaluateRule will filter this down to per-rule services when evaluating.
	reqCtx.ServiceCapacity = s.collectAllCapacityInfo(rule.SmartRouting)

	// Pre-collect quota usage the same way. A no-op (nil slice) when
	// no QuotaProvider is wired, so service_quota ops simply pass through.
	reqCtx.ServiceQuota = s.collectAllQuotaInfo(selectionLogContext(ctx), rule.SmartRouting)

	// Live concurrency / usage-window load, same way. Nil unless limits are
	// wired and a rule actually carries one of the two positions.
	reqCtx.ServiceLimits = s.collectAllLimitInfo(rule)

	// Create router and evaluate
	router, err := smartrouting.NewRouter(rule.SmartRouting)
	if err != nil {
		logrus.Debugf("[smart_routing] failed to create router: %v", err)
		s.emitTrace(ctx, reqCtx, nil, -1, 0, 0, nil, "router_invalid", err.Error())
		return basePool(), nil, nil
	}

	matchedServices, matchedRuleIndex, matched, trace := router.Evaluate(reqCtx)
	if !matched || len(matchedServices) == 0 {
		logrus.Debugf("[smart_routing] no rule matched - matched=%v, services=%d", matched, len(matchedServices))
		s.emitTrace(ctx, reqCtx, trace, -1, 0, 0, nil, "no_match", "no rule matched the request")
		return basePool(), nil, nil
	}

	matchedRule := rule.SmartRouting[matchedRuleIndex]

	// If this rule was already bypassed in an earlier pass, do not run its
	// processors again — fall through to the LoadBalancer instead.
	if _, already := ctx.BypassedSmartRules[matchedRuleIndex]; already {
		s.emitTrace(ctx, reqCtx, trace, matchedRuleIndex, len(matchedServices), 0, nil,
			"bypass_already_done", "rule already bypassed by op-level processor; falling through to LoadBalancer")
		return basePool(), nil, nil
	}

	// Implicit bypass: if the matched rule's ops carry registered processors,
	// run them (they mutate ctx.Request in place) and fall through to
	// basePool. We do NOT re-evaluate smart-routing rules against the
	// mutated request — keeping the bypass strictly one-shot prevents
	// post-processor inputs from triggering unintended matches downstream.
	if s.runOpProcessors(ctx, reqCtx, matchedRule, matchedRuleIndex, matchedServices) {
		s.emitTrace(ctx, reqCtx, trace, matchedRuleIndex, len(matchedServices), 0, nil,
			"bypass_processor_run", "op-level processor ran; falling through to LoadBalancer")
		return basePool(), nil, nil
	}

	if len(candidates) > 0 {
		beforeCount := len(matchedServices)
		matchedServices = IntersectServices(matchedServices, candidates)
		logrus.Debugf("[smart_routing] intersection: %d -> %d services", beforeCount, len(matchedServices))
	}
	if len(matchedServices) == 0 {
		logrus.Debugf("[smart_routing] matched rule has no services in current candidate set")
		s.emitTrace(ctx, reqCtx, trace, matchedRuleIndex, 0, 0, nil, "no_candidates",
			"matched rule has no services in current candidate set")
		return basePool(), nil, nil
	}

	// Filter active services
	activeServices := FilterActiveServices(matchedServices)
	if len(activeServices) == 0 {
		logrus.Debugf("[smart_routing] no active services in matched set")
		s.emitTrace(ctx, reqCtx, trace, matchedRuleIndex, len(matchedServices), 0, nil, "no_active_services",
			"matched rule has no active services")
		return basePool(), nil, nil
	}

	// Narrow the candidate set to the matched partition — this stage decides
	// WHERE to route (the content partition); AffinityStage then applies
	// per-partition stickiness and LoadBalancerStage picks WITHIN it. Smart
	// routing used to terminal-select here, but that ran after affinity, so a
	// first-request pin could defeat content routing for the whole session
	// TTL and skip processor ops entirely for pinned sessions.
	ctx.MatchedSmartRuleIndex = matchedRuleIndex
	logrus.Debugf("[smart_routing] rule %d matched, narrowing candidates to %d services",
		matchedRuleIndex, len(activeServices))
	s.emitTrace(ctx, reqCtx, trace, matchedRuleIndex, len(matchedServices), len(activeServices),
		nil, "matched", "candidates narrowed to the matched subset")
	return activeServices, nil, nil
}

// runOpProcessors runs the registered op-level processors of the matched rule
// (they mutate ctx.Request in place) and marks the rule as bypassed. It
// reports whether any processor ran — in which case the caller must fall
// through to the LoadBalancer stage instead of selecting from the rule.
func (s *SmartRoutingStage) runOpProcessors(
	ctx *SelectionContext,
	reqCtx *smartrouting.RequestContext,
	matchedRule smartrouting.SmartRouting,
	matchedRuleIndex int,
	matchedServices []*loadbalance.Service,
) bool {
	type collectedProc struct {
		op   smartrouting.SmartOp
		proc smartrouting.OpProcessor
	}
	var procs []collectedProc
	for _, op := range matchedRule.Ops {
		if p, ok := smartrouting.LookupProcessor(op.Position, op.Operation); ok {
			procs = append(procs, collectedProc{op: op, proc: p})
		}
	}
	if len(procs) == 0 {
		return false
	}

	processorCtx := context.Background()
	if ctx.GinContext != nil && ctx.GinContext.Request != nil {
		processorCtx = ctx.GinContext.Request.Context()
	}
	pctx := &smartrouting.ProcessorContext{
		Ctx:       processorCtx,
		Request:   ctx.Request,
		ReqCtx:    reqCtx,
		RuleIndex: matchedRuleIndex,
		Services:  matchedServices,
	}
	for _, cp := range procs {
		pctx.OpUUID = cp.op.UUID
		if err := cp.proc.Process(pctx); err != nil {
			logrus.Debugf("[smart_routing] processor %s/%s error: %v",
				cp.op.Position, cp.op.Operation, err)
		}
	}
	if ctx.BypassedSmartRules == nil {
		ctx.BypassedSmartRules = make(map[int]struct{})
	}
	ctx.BypassedSmartRules[matchedRuleIndex] = struct{}{}
	return true
}

// collectAllCapacityInfo collects seat-capacity info for all services across all smart routing rules.
// Deduplicates by serviceID. evaluateRule will filter down to per-rule services.
func (s *SmartRoutingStage) collectAllCapacityInfo(rules []smartrouting.SmartRouting) []smartrouting.ServiceCapacityInfo {
	seen := make(map[string]struct{})
	var result []smartrouting.ServiceCapacityInfo
	for _, r := range rules {
		for _, svc := range r.Services {
			id := svc.ServiceID()
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}

			cap := 0
			if svc.ModelCapacity != nil {
				cap = *svc.ModelCapacity
			}

			active := 0
			if s.affinityStore != nil {
				active = s.affinityStore.CountByService(id)
			}

			result = append(result, smartrouting.ServiceCapacityInfo{
				ServiceID:   id,
				Capacity:    cap,
				ActiveCount: active,
			})
		}
	}
	return result
}

// collectAllQuotaInfo collects quota usage for all services across all
// smart routing rules, keyed by each service's provider UUID (svc.Provider).
// Deduplicates by serviceID and memoizes lookups per provider (services in
// one pool usually share an account); evaluateRule filters down to per-rule
// services. Skipped entirely when no QuotaProvider is wired or no rule
// carries a service_quota op — collection does a store read per provider,
// so configs that never read the result must not pay for it. A service is
// omitted (not zeroed) when its provider's standard quota is unknown —
// unknown must never read as 0%.
//
// Uses usage.Pct(quota.WindowKindLimit), not the unfiltered usage.Pct():
// the op reacts only to standard, self-healing quota, never a standing
// balance/credit — see .design/quota-semantics.md §8.1.
func (s *SmartRoutingStage) collectAllQuotaInfo(ctx context.Context, rules []smartrouting.SmartRouting) []smartrouting.ServiceQuotaInfo {
	if s.quotaProvider == nil || !hasServiceQuotaOp(rules) {
		return nil
	}
	seen := make(map[string]struct{})
	pctByProvider := make(map[string]*float64) // nil value = provider quota unknown
	var result []smartrouting.ServiceQuotaInfo
	for _, r := range rules {
		for _, svc := range r.Services {
			id := svc.ServiceID()
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}

			if svc.Provider == "" {
				continue
			}
			pctPtr, looked := pctByProvider[svc.Provider]
			if !looked {
				// A usage carrying LastError is the last good reading kept past a
				// failed refresh, possibly hours old: shown to people, but not
				// something to route on.
				if usage, err := s.quotaProvider.GetQuota(ctx, svc.Provider); err == nil && usage != nil && usage.LastError == "" {
					if pct, ok := usage.Pct(quota.WindowKindLimit); ok {
						pctPtr = &pct
					}
				}
				pctByProvider[svc.Provider] = pctPtr
			}
			if pctPtr == nil {
				continue
			}
			result = append(result, smartrouting.ServiceQuotaInfo{
				ServiceID: id,
				Pct:       *pctPtr,
			})
		}
	}
	return result
}

// collectAllLimitInfo snapshots the live concurrency / usage load of every
// service across all smart routing rules (deduplicated by service ID). Skipped
// when limits are off or no rule uses a service_concurrency / service_usage op.
func (s *SmartRoutingStage) collectAllLimitInfo(rule *typ.Rule) []smartrouting.ServiceLimitInfo {
	if s.limits == nil || s.limits.reg == nil || !hasLimitOp(rule.SmartRouting) {
		return nil
	}
	seen := make(map[string]struct{})
	var result []smartrouting.ServiceLimitInfo
	for _, r := range rule.SmartRouting {
		for _, svc := range r.Services {
			id := svc.ServiceID()
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			subs := s.limits.Subjects(rule.UUID, svc)
			if len(subs) == 0 {
				continue
			}
			u := s.limits.reg.Utilization(subs)
			result = append(result, smartrouting.ServiceLimitInfo{
				ServiceID:      id,
				Concurrency:    u.Concurrency,
				HasConcurrency: u.HasConcurrency,
				Usage:          u.Usage,
				HasUsage:       u.HasUsage,
			})
		}
	}
	return result
}

func hasLimitOp(rules []smartrouting.SmartRouting) bool {
	for _, r := range rules {
		for _, op := range r.Ops {
			if op.Position == smartrouting.PositionServiceConcurrency || op.Position == smartrouting.PositionServiceUsage {
				return true
			}
		}
	}
	return false
}

// hasServiceQuotaOp reports whether any rule carries a service_quota op.
func hasServiceQuotaOp(rules []smartrouting.SmartRouting) bool {
	for _, r := range rules {
		for _, op := range r.Ops {
			if op.Position == smartrouting.PositionServiceQuota {
				return true
			}
		}
	}
	return false
}
