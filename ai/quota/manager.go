package quota

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	typ "github.com/tingly-dev/tingly-box/ai"
)

const maxConcurrentRefreshes = 5

// warningUsedPercent is where a provider counts as close to running out.
const warningUsedPercent = 80

// Manager coordinates quota fetching, storage, and refreshes.
type Manager struct {
	config      *Config
	store       Store
	registry    *Registry
	providerMgr ProviderManager
	logger      *logrus.Logger
	refresher   *Refresher
	backoff     *backoffBook
	redeeming   redeemGuard
	autoClaimed autoClaimLog
}

// ProviderManager provides access to configured providers.
type ProviderManager interface {
	GetProviderByUUID(uuid string) (*typ.Provider, error)
	ListProviders() []*typ.Provider
}

// NewManager creates a quota manager.
func NewManager(config *Config, store Store, providerMgr ProviderManager, logger *logrus.Logger) *Manager {
	if config == nil {
		config = DefaultConfig()
	}

	m := &Manager{
		config:      config,
		store:       store,
		registry:    NewRegistry(),
		providerMgr: providerMgr,
		logger:      logger,
		backoff:     newBackoffBook(),
	}

	// Create the background refresher.
	m.refresher = NewRefresher(m, logger)

	return m
}

// RegisterFetcher registers a quota fetcher.
func (m *Manager) RegisterFetcher(fetcher Fetcher) error {
	if err := m.registry.Register(fetcher); err != nil {
		return fmt.Errorf("failed to register fetcher: %w", err)
	}
	m.logger.Debugf("registered quota fetcher: %s for provider type: %s", fetcher.Name(), fetcher.ProviderType())
	return nil
}

// Refresh refreshes quota data for every enabled provider. It is a request
// from a person (or the CLI), so it asks every provider whatever their failure
// backoff says; the background refresher uses RefreshDue.
func (m *Manager) Refresh(ctx context.Context) ([]*ProviderUsage, error) {
	return m.refresh(ctx, false)
}

// RefreshDue refreshes the enabled providers whose failure backoff has run
// out. It is the background refresher's entry point: a provider that keeps
// failing is asked less and less often.
func (m *Manager) RefreshDue(ctx context.Context) ([]*ProviderUsage, error) {
	return m.refresh(ctx, true)
}

func (m *Manager) refresh(ctx context.Context, auto bool) ([]*ProviderUsage, error) {
	providers := m.providerMgr.ListProviders()
	if len(providers) == 0 {
		return []*ProviderUsage{}, nil
	}

	enabled := make([]*typ.Provider, 0, len(providers))
	for _, provider := range providers {
		if !m.isProviderEnabled(provider) {
			continue
		}
		if auto {
			if until, ok := m.backoff.due(provider.UUID, m.config.RefreshInterval/4); !ok {
				m.logger.WithFields(logrus.Fields{
					"provider_uuid": provider.UUID,
					"provider_name": provider.Name,
					"retry_at":      until,
				}).Debug("skipping quota fetch: backing off after repeated failures")
				continue
			}
		}
		enabled = append(enabled, provider)
	}
	if len(enabled) == 0 {
		return []*ProviderUsage{}, nil
	}

	workerCount := min(maxConcurrentRefreshes, len(enabled))
	jobs := make(chan *typ.Provider)
	results := make(chan *ProviderUsage, len(enabled))
	var wg sync.WaitGroup
	wg.Add(workerCount)
	for range workerCount {
		go func() {
			defer wg.Done()
			for provider := range jobs {
				usage, err := m.fetchProviderQuota(ctx, provider, auto)
				if errors.Is(err, ErrProviderUnsupported) {
					continue
				}
				if err != nil {
					m.loggerWithError(provider, err).Warn("failed to fetch quota")
					continue
				}
				results <- usage
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, provider := range enabled {
			select {
			case jobs <- provider:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	collected := make([]*ProviderUsage, 0, len(enabled))
	for usage := range results {
		collected = append(collected, usage)
	}
	return collected, nil
}

// RefreshProvider refreshes quota data for one provider.
func (m *Manager) RefreshProvider(ctx context.Context, providerUUID string) (*ProviderUsage, error) {
	provider, err := m.providerMgr.GetProviderByUUID(providerUUID)
	if err != nil {
		return nil, fmt.Errorf("provider not found: %w", err)
	}

	return m.fetchProviderQuota(ctx, provider, false)
}

// GetQuota returns the latest quota data stored in the database. It never
// fetches from the upstream provider: reads must not add upstream pressure
// or couple caller latency (the routing hot path among them) to a provider
// API — with sync fetch-on-expiry, an expired entry would turn every
// concurrent read into its own upstream call. Freshness is the background
// refresher's job (StartAutoRefresh); RefreshInterval < CacheTTL keeps
// stored data live in steady state, and explicit refresh paths
// (Refresh/RefreshProvider) cover the rest.
//
// Both ErrUsageNotFound and ErrProviderUnsupported mean "there is nothing to
// show for this provider" and reach the caller unwrapped, so handlers can skip
// them instead of reporting a failure.
//
// A not-found store lookup returns ErrUsageNotFound UNWRAPPED — callers
// (e.g. the provider-quota HTTP handlers) compare against that sentinel
// with == to treat "no data yet" as a skip rather than an error; wrapping it
// here (as this used to do, via fmt.Errorf) silently broke that comparison
// and turned every "no quota data" provider into a hard error upstream.
func (m *Manager) GetQuota(ctx context.Context, providerUUID string) (*ProviderUsage, error) {
	usage, err := m.store.Get(ctx, providerUUID)
	if err == nil {
		m.annotate(usage)
	}
	return usage, err
}

// CurrentQuota is the read for decisions — routing, limits, the relay to
// another box, anything an agent reads. It returns the stored reading only
// when it is fresh (FreshnessAt); otherwise a *NotCurrentError wrapping
// ErrQuotaNotCurrent, which callers treat as unknown. A kept last-known
// reading after a failed fetch is for people to look at through GetQuota, never
// for this. ErrUsageNotFound / ErrProviderUnsupported pass through as GetQuota
// returns them.
func (m *Manager) CurrentQuota(ctx context.Context, providerUUID string) (*ProviderUsage, error) {
	// The routing hot path: judge freshness only, without the backoff
	// annotation a decision never reads.
	usage, err := m.store.Get(ctx, providerUUID)
	if err != nil {
		return nil, err
	}
	usage.annotateFreshness(time.Now(), m.config.FreshFor)
	return RequireCurrent(usage)
}

// ListQuota returns quota data for all providers.
func (m *Manager) ListQuota(ctx context.Context) ([]*ProviderUsage, error) {
	usages, err := m.store.List(ctx)
	if err == nil {
		for _, usage := range usages {
			m.annotate(usage)
		}
	}
	return usages, err
}

// annotate fills in the derived, never-stored fields a reader needs: the
// reading's freshness, and whether automatic refreshes of this provider are
// being held back, and until when. A backoff window already past is not
// reported: the next tick asks, so there is nothing left to wait for.
func (m *Manager) annotate(usage *ProviderUsage) {
	if usage == nil {
		return
	}
	usage.annotateFreshness(time.Now(), m.config.FreshFor)
	usage.Backoff = nil
	if failures, next, ok := m.backoff.window(usage.ProviderUUID); ok && next.After(m.backoff.now()) {
		usage.Backoff = &UsageBackoff{Failures: failures, NextAttemptAt: next}
	}
}

// QuotaHistory returns stored snapshots without contacting upstream providers.
func (m *Manager) QuotaHistory(ctx context.Context, query HistoryQuery) ([]*ProviderUsage, error) {
	historyStore, ok := m.store.(interface {
		History(context.Context, HistoryQuery) ([]*ProviderUsage, error)
	})
	if !ok {
		return nil, errors.New("quota store does not support history")
	}
	return historyStore.History(ctx, query)
}

// Summary returns aggregate quota statistics.
func (m *Manager) Summary(ctx context.Context) (*Summary, error) {
	usages, err := m.store.List(ctx)
	if err != nil {
		return nil, err
	}

	summary := &Summary{
		TotalProviders: len(usages),
		ByStatus:       make(map[string]int),
		ByType:         make(map[ProviderType]int),
	}

	now := time.Now()
	for _, usage := range usages {
		usage.annotateFreshness(now, m.config.FreshFor)
		// Count providers by status.
		if usage.LastError != "" {
			summary.ErrorProviders++
			summary.ByStatus["error"]++
		} else {
			summary.OKProviders++
			summary.ByStatus["ok"]++
		}

		// Count providers by type.
		summary.ByType[usage.ProviderType]++

		// Count providers close to running out. Pct is the tightest window, so
		// this catches the one that will run out first rather than whichever
		// window happens to come first, and skips providers whose usage is
		// unknown instead of reading them as unused.
		if pct, ok := usage.Pct(); ok && usage.IsCurrent() && pct >= warningUsedPercent {
			summary.WarningProviders++
		}
	}

	return summary, nil
}

// StartAutoRefresh starts periodic quota refreshes.
func (m *Manager) StartAutoRefresh(ctx context.Context) {
	if !m.config.Enabled {
		m.logger.Info("auto-refresh disabled by config")
		return
	}
	m.refresher.Start(ctx, m.config.RefreshInterval)
}

// StopAutoRefresh stops periodic quota refreshes.
func (m *Manager) StopAutoRefresh() {
	m.refresher.Stop()
}

// isProviderEnabled reports whether quota fetching is enabled for a provider.
func (m *Manager) isProviderEnabled(provider *typ.Provider) bool {
	// Honor the global switch.
	if !m.config.Enabled {
		return false
	}

	// The provider itself must be enabled.
	if !provider.Enabled {
		return false
	}

	// Apply provider-specific configuration when present.
	if cfg, ok := m.config.Providers[provider.Name]; ok {
		return cfg.Enabled
	}

	// Enable providers by default.
	return true
}

// IsProviderSupported reports whether the provider has a registered quota
// fetcher. When false, the caller should skip quota fetching rather than
// emitting a misleading "unsupported provider type" error for the response.
func (m *Manager) IsProviderSupported(providerUUID string) bool {
	provider, err := m.providerMgr.GetProviderByUUID(providerUUID)
	if err != nil || provider == nil {
		return false
	}
	f, ok := m.registry.Get(inferProviderType(provider))
	if !ok {
		return false
	}
	return f.RequiresAuth() != typ.AuthTypeOAuth || provider.AuthType == typ.AuthTypeOAuth
}

// fetchProviderQuota fetches and stores quota data for one provider.
// It always returns ProviderUsage, either successful or containing error details.
// auto says the background refresher asked, which is what lets a failure
// widen the provider's backoff window; a manual refresh never does.
func (m *Manager) fetchProviderQuota(ctx context.Context, provider *typ.Provider, auto bool) (*ProviderUsage, error) {
	providerType := inferProviderType(provider)
	now := time.Now()

	// Log here rather than in the callers: a quota read is reached from the
	// background ticker, the manual refresh endpoint, and cache expiry, and
	// every one of those used to fail silently into a stored LastError.
	log := m.logger.WithFields(logrus.Fields{
		"provider_uuid": provider.UUID,
		"provider_name": provider.Name,
		"provider_type": providerType,
	})

	// Verify that a fetcher is registered. No fetcher is the ordinary case for
	// most providers, so it is reported as a skip, not stored as a failure:
	// persisting it put "unsupported provider type" in the record's LastError,
	// which the UI then showed as if the provider had broken. Any such record
	// left by an earlier version is dropped here.
	f, ok := m.registry.Get(providerType)
	if !ok {
		log.Debug("skipping quota fetch: no fetcher for this provider type")
		_ = m.store.Delete(ctx, provider.UUID)
		return nil, ErrProviderUnsupported
	}
	// An OAuth-only usage endpoint has nothing to say about an API key on the
	// same host (an Anthropic API key is not a Claude subscription), and asking
	// anyway stores a 401 that the UI shows as a broken provider.
	if f.RequiresAuth() == typ.AuthTypeOAuth && provider.AuthType != typ.AuthTypeOAuth {
		log.Debug("skipping quota fetch: this provider type only reports usage for OAuth credentials")
		_ = m.store.Delete(ctx, provider.UUID)
		return nil, ErrProviderUnsupported
	}
	log = log.WithField("fetcher", f.Name())

	// Validate the provider configuration.
	if err := f.Validate(provider); err != nil {
		log.WithError(err).Warn("quota fetch skipped: provider failed validation")
		usage := m.unreadable(provider, providerType, now,
			fmt.Sprintf("validation failed: %v", err))
		return m.saveUsage(ctx, log, provider.UUID, usage, auto), nil
	}

	// Fetch quota data.
	start := time.Now()
	usage, err := f.Fetch(ctx, provider)
	elapsed := time.Since(start)
	if err != nil {
		log.WithFields(logrus.Fields{
			"duration_ms": elapsed.Milliseconds(),
			"error":       err.Error(),
		}).Warn("quota fetch failed")
		usage = m.unreadable(provider, providerType, now, err.Error())
	} else {
		fields := logrus.Fields{
			"duration_ms": elapsed.Milliseconds(),
			"windows":     len(usage.Windows),
		}
		if pct, ok := usage.Pct(); ok {
			fields["used_percent"] = pct
		}
		log.WithFields(fields).Debug("quota fetched")
		// A tingly-box upstream that answered but relays a not-current reading
		// (.design/quota-freshness.md) carries LastError while working fine:
		// backing off would only delay seeing it recover upstream.
		if providerType == ProviderTypeTinglyBox && usage.LastError != "" {
			auto = false
			m.backoff.succeeded(provider.UUID) // the upstream box itself answered
		}
	}

	return m.saveUsage(ctx, log, provider.UUID, usage, auto), nil
}

// saveUsage persists a fetch result, settles the provider's backoff window by
// it, and returns what is now stored.
//
// A failure is not stored over the last reading: the store keeps the readings
// and only swaps in the error (see GormStore.Save), so what comes back for a
// failed fetch is the stored record — the last successful reading, FetchedAt
// still that success's time, LastError saying the latest attempt failed.
func (m *Manager) saveUsage(ctx context.Context, log *logrus.Entry, uuid string, usage *ProviderUsage, auto bool) *ProviderUsage {
	if saveErr := m.store.Save(ctx, usage); saveErr != nil {
		log.WithError(saveErr).Error("failed to save quota")
	}

	if usage.LastError == "" {
		m.backoff.succeeded(uuid)
		usage.annotateFreshness(time.Now(), m.config.FreshFor)
		usage.Backoff = nil // just cleared
		return usage
	}
	// Only an automatic refresh widens the window, and a cancelled context is
	// the server stopping, not the upstream refusing.
	if auto && ctx.Err() == nil {
		m.backoff.failed(uuid, m.config.RefreshInterval, cmp.Or(m.config.MaxBackoff, defaultMaxBackoff))
	}
	if !usage.HasReading() {
		if stored, err := m.store.Get(ctx, uuid); err == nil && stored.HasReading() {
			usage = stored
		}
	}
	m.annotate(usage)
	return usage
}

// unreadable records a provider whose quota could not be read.
func (m *Manager) unreadable(provider *typ.Provider, providerType ProviderType, now time.Time, reason string) *ProviderUsage {
	return Unreadable(provider.UUID, provider.Name, providerType, reason, now, m.config.CacheTTL)
}

// inferProviderType infers the provider type from OAuth metadata or the API base URL.
func inferProviderType(provider *typ.Provider) ProviderType {
	// OAuth providers: use OAuthDetail.GetIssuer() which handles backward compatibility
	switch provider.OAuthIssuer() {
	case typ.IssuerAnthropic, typ.IssuerClaudeCode:
		return ProviderTypeAnthropic
	case typ.IssuerGoogle:
		return ProviderTypeGemini
	//case typ.IssuerOpenAI:
	//	return ProviderTypeOpenAI
	case typ.IssuerCopilot:
		return ProviderTypeCopilot
	case typ.IssuerCursor:
		return ProviderTypeCursor
	case typ.IssuerCodex:
		return ProviderTypeCodex
	case typ.IssuerXAI:
		return ProviderTypeXAI
	case typ.IssuerKimiCode, typ.IssuerKimiCodeIntl:
		return ProviderTypeKimiCode
	case typ.IssuerWorkBuddy, typ.IssuerWorkBuddyCN:
		return ProviderTypeWorkBuddy
	}

	// Another tingly-box. Checked before the host rules: an edge reaches its
	// central box on any host, local or remote, and the route shape is what
	// says a gateway answers there.
	if _, ok := GatewayQuotaURL(provider.APIBase); ok {
		return ProviderTypeTinglyBox
	}

	// Fallback: infer from the APIBase host.
	//
	// The host, never the whole URL. Matching the URL made any path segment
	// speak for the vendor: a local gateway at
	// http://localhost:12581/tingly/codex1 was read as Codex — and the Codex
	// fetcher would then take that provider's token to chatgpt.com. Paths are
	// user-chosen names; only the host says who answers.
	host, path := apiBaseHostPath(provider.APIBase)
	if host == "" || isLocalAPIHost(host) {
		return ""
	}
	switch {
	case hostIs(host, "anthropic.com"):
		return ProviderTypeAnthropic
	case hostIs(host, "api.deepseek.com"):
		return ProviderTypeDeepSeek
	//case hostIs(host, "openai.com", "openai.azure.com"):
	//	return ProviderTypeOpenAI
	case hostIs(host, "googleapis.com"), strings.Contains(host, "gemini"):
		return ProviderTypeGemini
	case strings.Contains(host, "cursor"):
		return ProviderTypeCursor
	case strings.Contains(host, "copilot"):
		return ProviderTypeCopilot
	case strings.Contains(host, "vertex"):
		return ProviderTypeVertexAI
	// Z.ai's API lives on api.z.ai; zai.app is an older alias. Both plan
	// endpoints (/api/anthropic, /api/coding/paas/v4) share the host, and the
	// quota endpoint takes the same plan key either way.
	case hostIs(host, "z.ai", "zai.app"):
		return ProviderTypeZai
	case hostIs(host, "bigmodel.cn"):
		return ProviderTypeGLM
	case hostIs(host, "moonshot.cn"):
		return ProviderTypeKimiK2
	// Kimi's coding product shares a host with the rest of kimi.com, so this
	// one pair genuinely needs the path to tell them apart.
	case hostIs(host, "kimi.com") && strings.HasPrefix(path, "/coding"):
		return ProviderTypeKimiCode
	case hostIs(host, "openrouter.ai"):
		return ProviderTypeOpenRouter
	case hostIs(host, "fireworks.ai"):
		return ProviderTypeFireworks
	case hostIs(host, "minimaxi.com"):
		return ProviderTypeMiniMaxCN
	case strings.Contains(host, "minimax"):
		return ProviderTypeMiniMax
	case hostIs(host, "chatgpt.com"), strings.Contains(host, "codex"):
		return ProviderTypeCodex
	// One host serves both OpenCode products: /zen/v1 bills the prepaid
	// balance, /zen/go/v1 the Go subscription. The fetcher reads the
	// subscription either way and says so when the key has no plan, so the
	// path does not need to split them here.
	case hostIs(host, "opencode.ai"):
		return ProviderTypeOpenCode
	}
	return ""
}

// apiBaseHostPath splits a configured API base into its lowercased host and
// path. A base without a scheme ("api.openai.com/v1") is still understood.
func apiBaseHostPath(apiBase string) (host, path string) {
	trimmed := strings.TrimSpace(apiBase)
	if trimmed == "" {
		return "", ""
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "http://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", ""
	}
	return strings.ToLower(parsed.Hostname()), strings.ToLower(parsed.Path)
}

// hostIs reports whether host is one of the domains, or a subdomain of one.
// Suffix matching, not substring: "notopenai.com.evil.test" is not OpenAI.
func hostIs(host string, domains ...string) bool {
	for _, domain := range domains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

// isLocalAPIHost reports whether the host is this machine or a private
// network. A provider pointing there is a local gateway — frequently
// tingly-box itself — and no vendor heuristic may claim it.
func isLocalAPIHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast()
	}
	// A bare name with no dot is a LAN or container hostname, not a vendor.
	return !strings.Contains(host, ".")
}

// Summary contains aggregate quota statistics.
type Summary struct {
	TotalProviders   int                  `json:"total_providers"`
	OKProviders      int                  `json:"ok_providers"`
	ErrorProviders   int                  `json:"error_providers"`
	WarningProviders int                  `json:"warning_providers"`
	ByStatus         map[string]int       `json:"by_status"`
	ByType           map[ProviderType]int `json:"by_type"`
}

// loggerWithError creates a provider-scoped log entry.
func (m *Manager) loggerWithError(provider *typ.Provider, err error) *logrus.Entry {
	return m.logger.WithFields(logrus.Fields{
		"provider_uuid": provider.UUID,
		"provider_name": provider.Name,
		"error":         err.Error(),
	})
}
