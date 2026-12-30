package quota

import (
	"errors"
	"fmt"
	"regexp"
	"time"
)

// A failed fetch keeps the last good reading so people can still look at it
// (see LatestAfterSave). That reading is for display only: routing, limits,
// the relay to another box and anything an agent reads must not take it as
// current quota. Freshness is the one verdict every reader goes by.
// See .design/quota-freshness.md.

// Freshness says whether a stored reading describes the provider now.
type Freshness string

const (
	// FreshnessFresh: the newest attempt succeeded and is at most FreshFor old.
	FreshnessFresh Freshness = "fresh"
	// FreshnessStale: no failure since, but the reading is older than FreshFor
	// (quota fetching off for the provider, provider disabled, server down).
	FreshnessStale Freshness = "stale"
	// FreshnessFailed: the newest attempt failed; any reading is last-known.
	FreshnessFailed Freshness = "failed"
	// FreshnessUnauthorized: as failed, but the upstream refused the
	// credential (401/403, or a key without quota scope).
	FreshnessUnauthorized Freshness = "unauthorized"
)

// DefaultFreshFor is how long a successful reading counts as current. A
// failure ends it at once, whatever the age.
const DefaultFreshFor = 24 * time.Hour

// ErrQuotaNotCurrent is returned by Manager.CurrentQuota when the stored
// reading is not fresh: decision paths treat it as unknown.
var ErrQuotaNotCurrent = errors.New("quota is not current")

// NotCurrentError says why a stored reading is not current.
type NotCurrentError struct {
	Freshness Freshness
	Reason    string
}

func (e *NotCurrentError) Error() string {
	if e.Reason == "" {
		return fmt.Sprintf("quota is not current (%s)", e.Freshness)
	}
	return fmt.Sprintf("quota is not current (%s): %s", e.Freshness, e.Reason)
}

func (e *NotCurrentError) Unwrap() error { return ErrQuotaNotCurrent }

// unauthorizedPattern recognises a refused credential in a fetcher's error
// text. Fetchers report failures as free text (.design/quota-backoff.md §6),
// so the class is read from it rather than stored. It keys on the fetchers'
// HTTP status phrasing ("status 403", "unexpected status code: 401") and
// upstream refusal wording, not on a bare number or "permission", which a
// path or a local I/O error can carry too.
var unauthorizedPattern = regexp.MustCompile(`(?i)\bstatus(?: code)?:? 40[13]\b|unauthori[sz]ed|forbidden|permission_denied|does not share quota|quota scope|no api key available`)

// readingTime prevents repeated pulls from extending a relayed reading's lifetime.
func (p *ProviderUsage) readingTime() time.Time {
	if p.UpstreamFetchedAt != nil && p.UpstreamFetchedAt.Before(p.FetchedAt) {
		return *p.UpstreamFetchedAt
	}
	return p.FetchedAt
}

// FreshnessAt judges the reading at now. A failure newer than the last
// success makes it not fresh at once; otherwise it is fresh for freshFor
// (DefaultFreshFor when zero) after the original reading.
func (p *ProviderUsage) FreshnessAt(now time.Time, freshFor time.Duration) (Freshness, string) {
	if p == nil {
		return FreshnessFailed, "no reading"
	}
	if p.LastError != "" && (p.LastErrorAt == nil || !p.LastErrorAt.Before(p.FetchedAt)) {
		if unauthorizedPattern.MatchString(p.LastError) {
			return FreshnessUnauthorized, p.LastError
		}
		return FreshnessFailed, p.LastError
	}
	if freshFor <= 0 {
		freshFor = DefaultFreshFor
	}
	if readAt := p.readingTime(); readAt.IsZero() || now.Sub(readAt) > freshFor {
		return FreshnessStale, fmt.Sprintf("last read %s", readAt.Format(time.RFC3339))
	}
	return FreshnessFresh, ""
}

// Verdict is the reading's freshness: the Manager's verdict when it annotated
// the usage (GetQuota/ListQuota/CurrentQuota and refresh results, which honour
// Config.FreshFor), judged here with DefaultFreshFor otherwise — so a usage
// built elsewhere is never current by accident.
func (p *ProviderUsage) Verdict() Freshness {
	if p == nil {
		return FreshnessFailed
	}
	if p.Freshness != "" {
		return p.Freshness
	}
	f, _ := p.FreshnessAt(time.Now(), 0)
	return f
}

// IsCurrent reports whether the reading is fresh (see Verdict).
func (p *ProviderUsage) IsCurrent() bool {
	return p.Verdict() == FreshnessFresh
}

// RequireCurrent passes a current reading through and turns any other into a
// *NotCurrentError: the gate every decision read goes through.
func RequireCurrent(usage *ProviderUsage) (*ProviderUsage, error) {
	if !usage.IsCurrent() {
		reason := ""
		if usage != nil {
			reason = usage.FreshnessReason
		}
		return nil, &NotCurrentError{Freshness: usage.Verdict(), Reason: reason}
	}
	return usage, nil
}

// annotateFreshness fills in the derived Freshness fields. Never stored.
func (p *ProviderUsage) annotateFreshness(now time.Time, freshFor time.Duration) {
	if p == nil {
		return
	}
	p.Freshness, p.FreshnessReason = p.FreshnessAt(now, freshFor)
}
