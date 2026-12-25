// Package aimodel — failover_dispatch.go
//
// Mid-request failover for the priority routing tactic, built as a
// layered hand-off rather than a smart shim fused into the main path:
//
//   - Producer (the protocol handler) emits chunks normally, unaware of
//     failover. On its first real stream chunk it raises one signal,
//     CommitFirstChunk, and otherwise does nothing differently.
//   - firstChunkGate is a passive, protocol-agnostic byte buffer. It
//     makes no decisions: it records writes until CommitFirstChunk (or
//     the orchestrator's terminal flush) lets them through.
//   - Orchestrator (dispatchWithPriorityFailover) owns the retry
//     decision. It reads the gate's committed/status state after each
//     attempt and either commits, discards + retries the next tier, or
//     flushes the buffered terminal error.
//
// Single-service requests skip the gate entirely, so the common case
// never touches the buffer.

package protocolserver

import (
	"bytes"
	"errors"
	"maps"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/client"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/recording"

	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/stream"
	"github.com/tingly-dev/tingly-box/internal/routing"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// preStreamErrorRecorder narrows the recorder contract to what
// pre-stream failure sites need — both *ProtocolRecorder and
// *streamRecorder fit.
type preStreamErrorRecorder interface {
	RecordError(error)
}

// handlePreStreamFailure emits the canonical "upstream failed
// pre-stream" response: status 500 + JSON error, captured by the
// buffered failover writer so the orchestrator can retry the next
// priority tier.
func (ph *ProtocolHandler) handlePreStreamFailure(c *gin.Context, err error, recorder preStreamErrorRecorder) {
	ph.trackUsageFromContext(c, 0, 0, err)
	stream.SendStreamingError(c, err)
	if recorder != nil {
		recorder.RecordError(err)
	}
}

// failAttemptSetup reports an in-attempt setup failure — target/endpoint
// resolution, the pre-transform chain, or the transform itself — that happens
// before any upstream call. It always writes a 500-class status, which the
// failover gate buffers and treats as retryable, so the orchestrator advances
// to the next candidate (possibly a different API style) instead of terminating
// the whole request on one misconfigured provider. Genuine client errors are
// rejected in the prologue, before the gate is installed, so they remain
// non-retryable and reach the client unchanged.
func (ph *ProtocolHandler) FailAttemptSetup(c *gin.Context, err error) {
	c.Error(attemptSetupError{err}).SetType(gin.ErrorTypePublic)
	c.JSON(http.StatusInternalServerError, ErrorResponse{
		Error: ErrorDetail{
			Message: protocol.UpstreamMessage(err),
			Type:    "api_error",
		},
	})
}

type attemptSetupError struct{ err error }

func (e attemptSetupError) Error() string { return "api_error: " + protocol.UpstreamMessage(e.err) }
func (e attemptSetupError) Unwrap() error { return e.err }

// retryableUpstreamStatuses are the HTTP status codes treated as
// "upstream transiently sick, try the next priority tier".
//
// A 401 identifies a credential failure. A 403 can also mean a policy
// refusal, so it is not sufficient on its own to try another account.
var retryableUpstreamStatuses = map[int]bool{
	http.StatusUnauthorized:        true,
	http.StatusTooManyRequests:     true,
	http.StatusBadGateway:          true,
	http.StatusServiceUnavailable:  true,
	http.StatusGatewayTimeout:      true,
	http.StatusInternalServerError: true,
}

// isRetryableStatus reports whether a buffered status code from a
// dispatch attempt should trigger failover. Status 0 means the writer
// was never touched — treat as terminal (the handler ran to completion
// without writing, retrying would just repeat the no-op).
func isRetryableStatus(status int) bool {
	return status != 0 && retryableUpstreamStatuses[status]
}

// Only consider errors from this attempt. A provider policy decision is
// terminal even when a wrapper reports a normally retryable status.
func allowFailover(status int, errs []*gin.Error) (retry, channelRefused bool) {
	if status == http.StatusInternalServerError && len(errs) == 0 {
		return false, false
	}
	accountRestricted := false
	for _, e := range errs {
		if protocol.IsCodexPolicyError(e.Err) {
			return false, false
		}
		if _, setup := e.Err.(attemptSetupError); setup {
			continue
		}
		if status == http.StatusForbidden {
			api, ok := errors.AsType[*openai.Error](e.Err)
			if !ok || api.StatusCode != status || api.Type != "workbuddy_account_restricted" {
				return false, false
			}
			accountRestricted = true
			continue
		}
		if client.IsWorkBuddyChannelRefusal(e.Err) {
			channelRefused = true
			continue
		}
		// Do not mistake an unclassified local error rendered as 500 for
		// an actual upstream outage.
		if !isRetryableStatus(protocol.UpstreamStatus(e.Err, 0)) {
			return false, false
		}
	}
	return isRetryableStatus(status) || accountRestricted || channelRefused, channelRefused
}

// firstChunkGate is a passive, protocol-agnostic byte buffer placed
// between a dispatch attempt and the real response writer. It makes no
// decisions of its own: it records writes into a buffer until an
// explicit signal commits them. The retry decision lives in the
// orchestrator; the "first real chunk arrived" signal comes from the
// streaming producer via CommitFirstChunk.
//
// Lifecycle:
//   - buffered  — Write/WriteHeader capture into buf/hdr/status.
//   - committed — after CommitFirstChunk or CommitIfBuffered, all I/O
//     passes straight through to the real writer.
//   - discarded — Discard resets the buffer for the next retry tier
//     (valid only while uncommitted).
type firstChunkGate struct {
	gin.ResponseWriter
	real      gin.ResponseWriter
	buf       bytes.Buffer
	hdr       http.Header
	status    int
	committed bool
}

func newFirstChunkGate(w gin.ResponseWriter) *firstChunkGate {
	return &firstChunkGate{
		ResponseWriter: w,
		real:           w,
		hdr:            http.Header{},
	}
}

func (g *firstChunkGate) Header() http.Header {
	if g.committed {
		return g.real.Header()
	}
	return g.hdr
}

func (g *firstChunkGate) Write(p []byte) (int, error) {
	if g.committed {
		return g.real.Write(p)
	}
	if g.status == 0 {
		g.status = http.StatusOK
	}
	return g.buf.Write(p)
}

func (g *firstChunkGate) WriteString(s string) (int, error) {
	return g.Write([]byte(s))
}

func (g *firstChunkGate) WriteHeader(code int) {
	if g.committed {
		g.real.WriteHeader(code)
		return
	}
	g.status = code
}

// WriteHeaderNow is swallowed while buffered, delegated once committed.
func (g *firstChunkGate) WriteHeaderNow() {
	if g.committed {
		g.real.WriteHeaderNow()
	}
}

// Flush is a no-op while buffered (so partial SSE can't leak past the
// gate before commit) and delegates once committed (so streaming clients
// keep getting incremental delivery). ProcessStream type-asserts the
// writer for http.Flusher, so this method must exist concretely.
func (g *firstChunkGate) Flush() {
	if !g.committed {
		return
	}
	if f, ok := g.real.(http.Flusher); ok {
		f.Flush()
	}
}

// Status returns the captured status: 0 while untouched, the recorded
// code otherwise (Write defaults it to 200). Once committed it reflects
// the real writer. The orchestrator treats 0 as terminal (non-retryable).
func (g *firstChunkGate) Status() int {
	if g.committed {
		return g.real.Status()
	}
	return g.status
}

func (g *firstChunkGate) Size() int {
	if g.committed {
		return g.real.Size()
	}
	return g.buf.Len()
}

func (g *firstChunkGate) Written() bool {
	if g.committed {
		return g.real.Written()
	}
	return g.buf.Len() > 0 || g.status != 0
}

// Committed reports whether the gate has flushed to the wire. Once
// committed, retry is impossible — bytes have left the process.
func (g *firstChunkGate) Committed() bool {
	return g.committed
}

// CommitFirstChunk is the producer's "first real chunk arrived" signal.
// It flushes captured headers + status + buffered body to the real
// writer and switches to pass-through. Idempotent.
func (g *firstChunkGate) CommitFirstChunk() {
	g.commit()
}

// CommitFirstChunkIfGate signals "first real chunk arrived" if w is
// currently a *firstChunkGate (installed by DispatchWithPriorityFailover
// when a rule has more than one active service), no-op otherwise. Exported
// so callers outside this package that simulate a streaming success (e.g.
// the load-balance dry-run simulator) can commit the gate without needing
// firstChunkGate itself exported. Returns whether a gate was found and
// committed.
func CommitFirstChunkIfGate(w gin.ResponseWriter) bool {
	gate, ok := w.(*firstChunkGate)
	if !ok {
		return false
	}
	gate.CommitFirstChunk()
	return true
}

// CommitIfBuffered is the orchestrator's deferred terminal flush of an
// uncommitted buffered response (the last error after retries are
// exhausted). No-op when already committed or never touched.
func (g *firstChunkGate) CommitIfBuffered() {
	if g.committed || (g.buf.Len() == 0 && g.status == 0) {
		return
	}
	g.commit()
}

// commit copies captured headers, status, and body to the real writer
// and enters pass-through mode. gin defers WriteHeader to the first
// Write or WriteHeaderNow, so for body-less responses WriteHeaderNow is
// forced explicitly.
func (g *firstChunkGate) commit() {
	if g.committed {
		return
	}
	g.committed = true
	dst := g.real.Header()
	maps.Copy(dst, g.hdr)
	status := g.status
	if status == 0 {
		status = http.StatusOK
	}
	g.real.WriteHeader(status)
	if g.buf.Len() > 0 {
		_, _ = g.real.Write(g.buf.Bytes())
		g.buf.Reset()
	} else {
		g.real.WriteHeaderNow()
	}
}

// Discard resets captured state for the next retry tier. No-op once committed.
func (g *firstChunkGate) Discard() {
	if g.committed {
		return
	}
	g.buf.Reset()
	g.status = 0
	for k := range g.hdr {
		delete(g.hdr, k)
	}
}

// selectFallbackService picks the next priority tier excluding services
// already tried in this request. requireAPIStyle, when non-empty, restricts
// candidates to one API style; callers that re-transform the request per
// attempt pass "" so the pool can span heterogeneous styles
// (Anthropic/OpenAI/Google) and failover can rotate freely across providers.
//
// Returns (nil, nil, nil) when no compatible candidate remains.
func (ph *ProtocolHandler) selectFallbackService(
	rule *typ.Rule,
	excluded map[string]bool,
	requireAPIStyle protocol.APIStyle,
) (*typ.Provider, *loadbalance.Service, error) {
	available := make([]*loadbalance.Service, 0)
	candidateProviders := make(map[string]*typ.Provider)
	for _, svc := range rule.GetActiveServices() {
		if excluded[svc.ServiceID()] {
			continue
		}
		p, err := ph.deps.Config.GetProviderByUUID(svc.Provider)
		if err != nil || p == nil {
			continue
		}
		if requireAPIStyle != "" && p.APIStyle != requireAPIStyle {
			continue
		}
		available = append(available, svc)
		candidateProviders[svc.ServiceID()] = p
	}
	if len(available) == 0 {
		return nil, nil, nil
	}

	// Respect account concurrency/usage limits on the failover path too (it
	// bypasses the routing pipeline). Blocked services are dropped; cool ones
	// are preferred over hot ones. Never waits: the client is already waiting.
	if guard := ph.limitsGuard(); guard != nil {
		available = guard.Filter(rule, available, nil)
		if len(available) == 0 {
			return nil, nil, nil
		}
	}

	tempRule := *rule
	tempRule.Services = available

	// Use tier-aware selection when the rule uses tier-based routing.
	// This ensures fallback respects tier ordering (T0 → T1 → T2...)
	// instead of using the generic load balancer which might select
	// any available service regardless of tier priority.
	tactic := rule.LBTactic.Instantiate()
	if tactic.GetType() == loadbalance.TacticTier {
		// TierTactic already handles tier-ordered selection with breaker awareness
		svc := tactic.SelectService(&tempRule)
		if svc == nil {
			return nil, nil, nil
		}
		return candidateProviders[svc.ServiceID()], svc, nil
	}

	// For non-tier tactics, use the load balancer
	svc, err := ph.deps.LoadBalancer.SelectService(&tempRule)
	if err != nil {
		return nil, nil, err
	}
	if svc == nil {
		return nil, nil, nil
	}
	return candidateProviders[svc.ServiceID()], svc, nil
}

// dispatchAttempt is the per-attempt callback. It writes through
// c.Writer, which is the gate during the failover loop.
type dispatchAttempt func(provider *typ.Provider, model string)

// dispatchWithPriorityFailover runs `attempt` repeatedly, retrying on
// retryable buffered failures until either the gate commits (the
// stream's first real chunk reached the wire, retry impossible) or the
// candidate pool is exhausted (the last buffered error flushes on the
// deferred return).
//
// Single-service requests bypass the gate entirely: with no fallback
// tier, failover is impossible and there is no reason to buffer.
func (ph *ProtocolHandler) DispatchWithPriorityFailover(
	c *gin.Context,
	rule *typ.Rule,
	initialProvider *typ.Provider,
	initialModel string,
	attempt dispatchAttempt,
) {
	activeServices := rule.GetActiveServices()
	if len(activeServices) <= 1 {
		attempt(initialProvider, initialModel)
		return
	}

	realWriter := c.Writer
	gate := newFirstChunkGate(realWriter)
	c.Writer = gate
	defer func() {
		c.Writer = realWriter
		gate.CommitIfBuffered()
	}()

	tried := map[string]bool{}
	provider := initialProvider
	model := initialModel

	// Keep the recorder's bound service in sync per attempt so the
	// breaker store gets fed the right serviceID on failure.
	rec, _ := recording.GetRecorderFromContext(c)

	for i := 0; i < len(activeServices); i++ {
		serviceID := loadbalance.FormatServiceID(provider.UUID, model)
		tried[serviceID] = true

		// Update context before logging/dispatch so request-scoped observability
		// reflects the service currently being tried, and ultimately the last
		// successful service when failover succeeds.
		UpdateTrackingForFailover(c, provider, model)

		fields := failoverLogFields(c, rule, provider, model, serviceID)
		fields["stage"] = "failover_attempt"
		fields["attempt"] = i + 1
		fields["active_services"] = len(activeServices)
		logrus.WithContext(c.Request.Context()).WithFields(fields).Infof("[failover] attempt %d: trying: %s/%s", i+1, provider.UUID, model)

		if rec != nil {
			rec.SetActiveService(provider, model)
		}

		// One child span per attempt: the tracking context only keeps the
		// final winner (UpdateTrackingForFailover overwrites), so the span
		// is the structured record of the retry history.
		attemptSpan := ph.startFailoverAttemptSpan(c.Request.Context(), i+1, serviceID, provider.UUID)

		errorsBeforeAttempt := len(c.Errors)
		attempt(provider, model)

		succeeded := gate.Status() >= 200 && gate.Status() < 400 && len(c.Errors) == errorsBeforeAttempt
		endFailoverAttemptSpan(attemptSpan, succeeded, gate.Status())
		if succeeded {
			c.Set(constant.CtxKeyRecoveredErrorCount, errorsBeforeAttempt)
		}

		// Once bytes reach the wire, retry is impossible, even if streaming fails.
		status, committed := gate.Status(), gate.Committed()
		if committed {
			loadbalance.RecordServiceSuccess(rule.UUID, serviceID)
		}
		retry, channelRefused := allowFailover(status, c.Errors[errorsBeforeAttempt:])
		if committed || !retry {
			fields := failoverLogFields(c, rule, provider, model, serviceID)
			fields["stage"] = "failover_terminal"
			fields["attempt"] = i + 1
			fields["active_services"] = len(activeServices)
			fields["status"] = status
			fields["routed_model"] = model
			fields["routed_provider"] = provider.Name
			if succeeded {
				fields["stage"] = "failover_success"
			}
			entry := logrus.WithContext(c.Request.Context()).WithFields(fields)
			switch {
			case succeeded:
				entry.Infof("[failover] succeeded on attempt %d with %s/%s", i+1, provider.UUID, model)
			case committed:
				entry.Errorf("[failover] stream failed after response committed on attempt %d with %s/%s", i+1, provider.UUID, model)
			default:
				entry.Warnf("[failover] attempt %d returned status %d with %s/%s", i+1, status, provider.UUID, model)
			}
			return
		}

		// Health owns rate-limit/auth availability across requests, while the
		// breaker owns transient 5xx failures within a rule. A successful
		// fallback means final usage tracking only sees the fallback's success,
		// so record a failed 429 attempt here or the next request would select
		// the rate-limited service again before SmartRouting/LB evaluation.
		if ph.deps.HealthMonitor != nil {
			switch status {
			case http.StatusTooManyRequests:
				ph.deps.HealthMonitor.ReportRateLimit(serviceID)
			case http.StatusUnauthorized, http.StatusForbidden:
				// Same reasoning as the 429 case: the fallback's success is all
				// the final usage tracking sees, so the broken credential would
				// keep winning selection on every subsequent request.
				ph.deps.HealthMonitor.ReportAuthError(serviceID, status)
			}
		}

		// A channel refusal does not indicate a transient service outage.
		if !channelRefused {
			loadbalance.RecordServiceFailure(rule.UUID, serviceID)
			state := loadbalance.DefaultBreakerStore().Get(rule.UUID, serviceID).State()
			fields = failoverLogFields(c, rule, provider, model, serviceID)
			fields["stage"] = "breaker_failure_recorded"
			fields["rule_uuid"] = rule.UUID
			fields["status"] = status
			fields["breaker_state"] = state.String()
			logrus.WithContext(c.Request.Context()).WithFields(fields).Warnf("[breaker] recorded failure for %s; state=%s", serviceID, state.String())
		}

		fields = failoverLogFields(c, rule, provider, model, serviceID)
		fields["stage"] = "failover_attempt_failed"
		fields["attempt"] = i + 1
		fields["active_services"] = len(activeServices)
		fields["status"] = status
		fields["retryable"] = true
		logrus.WithContext(c.Request.Context()).WithFields(fields).Warnf("[failover] attempt %d failed with retryable status %d on %s/%s",
			i+1, status, provider.UUID, model)

		// Pass "" so the candidate pool spans all API styles: each attempt
		// re-transforms the request for the selected provider's style, so
		// heterogeneous failover (e.g. Anthropic → OpenAI) is supported.
		nextProvider, nextService, err := ph.selectFallbackServiceLimited(c, rule, tried, serviceID)
		if err != nil {
			fields := failoverLogFields(c, rule, provider, model, serviceID)
			fields["stage"] = "failover_error"
			fields["attempt"] = i + 1
			fields["active_services"] = len(activeServices)
			fields["status"] = status
			fields["error"] = err.Error()
			logrus.WithContext(c.Request.Context()).WithFields(fields).Warnf("[failover] load balancer failed selecting fallback after %d attempt(s) status=%d: %v", i+1, status, err)
			return
		}
		if nextProvider == nil || nextService == nil {
			fields := failoverLogFields(c, rule, provider, model, serviceID)
			fields["stage"] = "failover_exhausted"
			fields["attempt"] = i + 1
			fields["active_services"] = len(activeServices)
			fields["status"] = status
			logrus.WithContext(c.Request.Context()).WithFields(fields).Warnf("[failover] giving up after %d attempt(s) status=%d (no more services)", i+1, status)
			return
		}

		nextServiceID := loadbalance.FormatServiceID(nextProvider.UUID, nextService.Model)
		fields = failoverLogFields(c, rule, provider, model, serviceID)
		fields["stage"] = "failover_retry"
		fields["attempt"] = i + 1
		fields["active_services"] = len(activeServices)
		fields["status"] = status
		fields["from_service"] = serviceID
		fields["to_service"] = nextServiceID
		fields["to_provider"] = nextProvider.Name
		fields["to_model"] = nextService.Model
		logrus.WithContext(c.Request.Context()).WithFields(fields).Warnf("[failover] attempt %d failed with %d, retrying with %s/%s",
			i+1, status, nextProvider.UUID, nextService.Model)

		gate.Discard()
		provider = nextProvider
		model = nextService.Model
	}
}

func failoverLogFields(c *gin.Context, rule *typ.Rule, provider *typ.Provider, model, serviceID string) logrus.Fields {
	fields := logrus.Fields{
		"service":       serviceID,
		"attempt_model": model,
	}
	if provider != nil {
		fields["provider"] = provider.Name
		fields["provider_uuid"] = provider.UUID
	}
	if rule != nil {
		fields["rule_uuid"] = rule.UUID
		fields["request_model"] = rule.RequestModel
		fields["scenario"] = string(rule.GetScenario())
		fields["lb_tactic"] = rule.GetTacticType().String()
	}
	if c != nil {
		if requestModel := c.GetString(ContextKeyRequestModel); requestModel != "" {
			fields["request_model"] = requestModel
		}
		if scenario := c.GetString(ContextKeyScenario); scenario != "" {
			fields["scenario"] = scenario
		}
		if tactic := c.GetString(ContextKeyLBTactic); tactic != "" {
			fields["lb_tactic"] = tactic
		}
	}
	return fields
}

func (ph *ProtocolHandler) limitsGuard() *routing.LimitsGuard {
	if ph.deps.RoutingSelector == nil {
		return nil
	}
	return ph.deps.RoutingSelector.Limits()
}

// selectFallbackServiceLimited picks the next failover candidate and takes its
// account permit. The failed attempt's permit is released first (its slot is
// free again). Losing the race for the last slot excludes that service and
// picks again.
func (ph *ProtocolHandler) selectFallbackServiceLimited(
	c *gin.Context,
	rule *typ.Rule,
	tried map[string]bool,
	failedServiceID string,
) (*typ.Provider, *loadbalance.Service, error) {
	guard := ph.limitsGuard()
	if guard == nil {
		return ph.selectFallbackService(rule, tried, "")
	}
	lease := routing.LeaseFromGin(c)
	lease.Release(failedServiceID)

	excluded := make(map[string]bool, len(tried)+1)
	for k, v := range tried {
		excluded[k] = v
	}
	force := rule.LimitOverflowPolicy() == typ.LimitOverflowIgnore
	for {
		provider, svc, err := ph.selectFallbackService(rule, excluded, "")
		if err != nil || svc == nil {
			return provider, svc, err
		}
		permit, ok := guard.Acquire(rule.UUID, svc, force)
		if ok {
			lease.Hold(svc.ServiceID(), permit)
			return provider, svc, nil
		}
		excluded[svc.ServiceID()] = true
	}
}
