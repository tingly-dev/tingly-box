package quota

import (
	"context"
	"errors"
	"time"
)

var (
	ErrUsageNotFound = errors.New("usage not found")

	// ErrProviderUnsupported means the provider has no quota fetcher — most
	// providers do not, and that is not a failure to report. It is a skip
	// signal for callers, deliberately distinct from a fetch that was tried
	// and failed: only the latter belongs in front of a user.
	ErrProviderUnsupported = errors.New("provider does not support quota")
)

// Store persists provider quota data.
//
// ai/quota defines the interface and the rules a store applies
// (LatestAfterSave, DailyExtremeIDs, HistoryRetention, MaxHistoryLimit); it
// does not own a database. Tingly Box's SQLite implementation is
// internal/db.QuotaStore, reached through StoreManager.Quota(). MemoryStore
// is an in-process implementation for tests and callers without a database.
type Store interface {
	// Save persists a quota snapshot. The latest value becomes
	// LatestAfterSave(previous latest, usage); every attempt is also
	// appended to history when the store keeps one.
	Save(ctx context.Context, usage *ProviderUsage) error

	// Get returns the latest quota data for a provider.
	Get(ctx context.Context, providerUUID string) (*ProviderUsage, error)

	// List returns quota data for all providers.
	List(ctx context.Context) ([]*ProviderUsage, error)

	// Delete removes quota data for a provider.
	Delete(ctx context.Context, providerUUID string) error

	// CleanupExpired removes expired quota data.
	CleanupExpired(ctx context.Context) (int64, error)

	// Close closes the store.
	Close() error
}

// HistoryStore is a Store that also keeps every saved snapshot.
// Manager.QuotaHistory requires it.
type HistoryStore interface {
	History(ctx context.Context, query HistoryQuery) ([]*ProviderUsage, error)
}

// HistoryCompactor is a store whose history the Refresher compacts once a
// day: samples older than HistoryRetention go, and completed local days keep
// only the snapshots DailyExtremeIDs selects.
type HistoryCompactor interface {
	CompactHistory(ctx context.Context, now time.Time) error
}

// HistoryRetention is how long quota history is kept.
const HistoryRetention = 30 * 24 * time.Hour

// MaxHistoryLimit caps one history read, so API callers cannot load an
// unbounded snapshot table. A query Limit of 0 or above it takes this value.
const MaxHistoryLimit = 1000

// HistoryQuery bounds a history read. Limit is capped at MaxHistoryLimit.
// Daily returns, per completed local day, the snapshots DailyExtremeIDs
// selects, with the limit applied after that selection.
type HistoryQuery struct {
	ProviderUUID string
	StartTime    *time.Time
	EndTime      *time.Time
	Limit        int
	Daily        bool
}

// EffectiveLimit returns q.Limit capped to MaxHistoryLimit.
func (q HistoryQuery) EffectiveLimit() int {
	if q.Limit <= 0 || q.Limit > MaxHistoryLimit {
		return MaxHistoryLimit
	}
	return q.Limit
}

// LatestAfterSave returns what a store keeps as a provider's latest quota
// after saving next, given the previously stored latest value (nil if none).
//
// A failed read has nothing to show, and storing it as is would wipe the
// last good reading. The latest value keeps that reading — with its
// FetchedAt, so it still says how old it is — and takes only the error, so
// the latest state is plainly one or the other: LastErrorAt after FetchedAt
// means the newest attempt failed. History is a log of attempts, so stores
// record the failure there as it happened.
func LatestAfterSave(prev, next *ProviderUsage) *ProviderUsage {
	if next.LastError == "" || next.HasReading() || prev == nil || !prev.HasReading() {
		return next
	}
	kept := *prev
	kept.ProviderName = next.ProviderName
	kept.ProviderType = next.ProviderType
	kept.LastError = next.LastError
	kept.LastErrorAt = next.LastErrorAt
	return &kept
}
