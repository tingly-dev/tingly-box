package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/tingly-dev/tingly-box/ai/quota"
)

// QuotaStore is the SQLite implementation of quota.Store, quota.HistoryStore
// and quota.HistoryCompactor on tingly.db: the latest quota per provider
// (provider_usage) and every saved snapshot (provider_usage_history).
//
// ai/quota owns the quota model and the rules a store applies
// (quota.LatestAfterSave, quota.DailyExtremeIDs, quota.HistoryRetention,
// quota.MaxHistoryLimit); this file only maps them onto tables. See
// .design/sqlite-open.md ("libraries in ai/ define interfaces and don't own
// databases").
type QuotaStore struct {
	storeConn
	mu sync.RWMutex
}

var (
	_ quota.Store            = (*QuotaStore)(nil)
	_ quota.HistoryStore     = (*QuotaStore)(nil)
	_ quota.HistoryCompactor = (*QuotaStore)(nil)
)

func newQuotaStore(conn storeConn) (*QuotaStore, error) {
	s := &QuotaStore{storeConn: conn}
	if conn.schemaCurrent {
		return s, nil
	}
	if err := s.migrate(); err != nil {
		return nil, fmt.Errorf("failed to migrate quota database: %w", err)
	}
	return s, nil
}

// NewQuotaStore opens a standalone store on baseDir's tingly.db (tests,
// tools); the server and CLI use the one owned by StoreManager.
func NewQuotaStore(baseDir string) (*QuotaStore, error) {
	db, err := openTinglyDB(baseDir)
	if err != nil {
		return nil, fmt.Errorf("quota store: %w", err)
	}
	s, err := newQuotaStore(ownedConn(db))
	if err != nil {
		if sqlDB, e := db.DB(); e == nil {
			_ = sqlDB.Close()
		}
		return nil, err
	}
	return s, nil
}

// ProviderUsageRecord is the GORM persistence model for provider usage.
type ProviderUsageRecord struct {
	ProviderUUID              string `gorm:"primaryKey;column:provider_uuid"`
	ProviderUsageRecordFields `gorm:"embedded"`
}

// ProviderUsageRecordFields is the shared relational mapping used by both the
// latest-value table and the append-only history table. ProviderUUID stays on
// the containing records because it is the primary key only for the latest
// table; history uses an auto-increment ID and indexes the provider instead.
type ProviderUsageRecordFields struct {
	ProviderName string `gorm:"column:provider_name"`
	ProviderType string `gorm:"column:provider_type"`

	// Primary window
	PrimaryUsed       *float64   `gorm:"column:primary_used"`
	PrimaryLimit      *float64   `gorm:"column:primary_limit"`
	PrimaryType       *string    `gorm:"column:primary_type"`
	PrimaryUnit       *string    `gorm:"column:primary_unit"`
	PrimaryResetsAt   *time.Time `gorm:"column:primary_resets_at"`
	PrimaryWindowMins *int       `gorm:"column:primary_window_mins"`
	PrimaryLabel      *string    `gorm:"column:primary_label"`
	PrimaryDesc       *string    `gorm:"column:primary_desc"`

	// Secondary window
	SecondaryUsed       *float64   `gorm:"column:secondary_used"`
	SecondaryLimit      *float64   `gorm:"column:secondary_limit"`
	SecondaryType       *string    `gorm:"column:secondary_type"`
	SecondaryUnit       *string    `gorm:"column:secondary_unit"`
	SecondaryResetsAt   *time.Time `gorm:"column:secondary_resets_at"`
	SecondaryWindowMins *int       `gorm:"column:secondary_window_mins"`
	SecondaryLabel      *string    `gorm:"column:secondary_label"`
	SecondaryDesc       *string    `gorm:"column:secondary_desc"`

	// Tertiary window
	TertiaryUsed       *float64   `gorm:"column:tertiary_used"`
	TertiaryLimit      *float64   `gorm:"column:tertiary_limit"`
	TertiaryType       *string    `gorm:"column:tertiary_type"`
	TertiaryUnit       *string    `gorm:"column:tertiary_unit"`
	TertiaryResetsAt   *time.Time `gorm:"column:tertiary_resets_at"`
	TertiaryWindowMins *int       `gorm:"column:tertiary_window_mins"`
	TertiaryLabel      *string    `gorm:"column:tertiary_label"`
	TertiaryDesc       *string    `gorm:"column:tertiary_desc"`

	// Cost
	CostUsed     *float64   `gorm:"column:cost_used"`
	CostLimit    *float64   `gorm:"column:cost_limit"`
	CostCurrency *string    `gorm:"column:cost_currency"`
	CostResetsAt *time.Time `gorm:"column:cost_resets_at"`
	CostLabel    *string    `gorm:"column:cost_label"`

	// Account
	AccountID    *string `gorm:"column:account_id"`
	AccountName  *string `gorm:"column:account_name"`
	AccountEmail *string `gorm:"column:account_email"`
	AccountTier  *string `gorm:"column:account_tier"`
	AccountOrgID *string `gorm:"column:account_org_id"`

	// Variable quota data
	WindowsJSON    *string `gorm:"column:windows;type:text"`
	BreakdownsJSON *string `gorm:"column:breakdowns;type:text"`

	// Metadata
	FetchedAt         time.Time  `gorm:"column:fetched_at"`
	UpstreamFetchedAt *time.Time `gorm:"column:upstream_fetched_at"`
	ExpiresAt         time.Time  `gorm:"column:expires_at"`
	LastError         *string    `gorm:"column:last_error"`
	LastErrorAt       *time.Time `gorm:"column:last_error_at"`
	RawResponse       *string    `gorm:"column:raw_response;type:text"` // Raw API response JSON.
}

// ProviderUsageHistoryRecord uses the same quota column mapping as
// ProviderUsageRecord, but permits multiple rows for each provider.
type ProviderUsageHistoryRecord struct {
	ID                        uint   `gorm:"primaryKey"`
	ProviderUUID              string `gorm:"column:provider_uuid"`
	ProviderUsageRecordFields `gorm:"embedded"`
}

func (ProviderUsageHistoryRecord) TableName() string { return "provider_usage_history" }

func (ProviderUsageRecord) TableName() string {
	return "provider_usage"
}

// toProviderUsage converts record to domain model
func (r *ProviderUsageRecord) toProviderUsage() *quota.ProviderUsage {
	return providerUsageFromRecord(r.ProviderUUID, &r.ProviderUsageRecordFields)
}

func (r *ProviderUsageHistoryRecord) toProviderUsage() *quota.ProviderUsage {
	return providerUsageFromRecord(r.ProviderUUID, &r.ProviderUsageRecordFields)
}

func providerUsageFromRecord(providerUUID string, r *ProviderUsageRecordFields) *quota.ProviderUsage {
	usage := &quota.ProviderUsage{
		ProviderUUID:      providerUUID,
		ProviderName:      r.ProviderName,
		ProviderType:      quota.ProviderType(r.ProviderType),
		FetchedAt:         r.FetchedAt,
		UpstreamFetchedAt: r.UpstreamFetchedAt,
		ExpiresAt:         r.ExpiresAt,
		RawResponse:       rawMessageFromString(r.RawResponse),
	}

	if r.LastError != nil {
		usage.LastError = *r.LastError
	}
	if r.LastErrorAt != nil {
		usage.LastErrorAt = r.LastErrorAt
	}

	// Cost
	if r.CostUsed != nil || r.CostLimit != nil {
		usage.Cost = &quota.UsageCost{
			Used:         derefFloat64(r.CostUsed),
			Limit:        derefFloat64(r.CostLimit),
			CurrencyCode: derefString(r.CostCurrency),
			ResetsAt:     r.CostResetsAt,
			Label:        derefString(r.CostLabel),
		}
	}

	// Account
	if r.AccountID != nil || r.AccountName != nil {
		usage.Account = &quota.UsageAccount{
			ID:             derefString(r.AccountID),
			Name:           derefString(r.AccountName),
			Email:          derefString(r.AccountEmail),
			Tier:           derefString(r.AccountTier),
			OrganizationID: derefString(r.AccountOrgID),
		}
	}

	// Variable quota data
	usage.Windows = decodeQuotaJSON[[]*quota.UsageWindow](r.WindowsJSON)
	usage.Breakdowns = decodeQuotaJSON[[]*quota.UsageBreakdown](r.BreakdownsJSON)
	usage.NormalizeWindows()

	return usage
}

// quotaRecord converts the domain model to a provider_usage row.
func quotaRecord(usage *quota.ProviderUsage) *ProviderUsageRecord {
	record := &ProviderUsageRecord{
		ProviderUUID: usage.ProviderUUID,
		ProviderUsageRecordFields: ProviderUsageRecordFields{
			ProviderName:      usage.ProviderName,
			ProviderType:      string(usage.ProviderType),
			FetchedAt:         usage.FetchedAt,
			UpstreamFetchedAt: usage.UpstreamFetchedAt,
			ExpiresAt:         usage.ExpiresAt,
		},
	}

	if usage.LastError != "" {
		record.LastError = &usage.LastError
	}
	if usage.LastErrorAt != nil {
		record.LastErrorAt = usage.LastErrorAt
	}
	if len(usage.RawResponse) > 0 {
		rawResponse := string(usage.RawResponse)
		record.RawResponse = &rawResponse
	}

	// Cost
	if usage.Cost != nil {
		record.CostUsed = &usage.Cost.Used
		record.CostLimit = &usage.Cost.Limit
		record.CostCurrency = &usage.Cost.CurrencyCode
		record.CostResetsAt = usage.Cost.ResetsAt
		record.CostLabel = &usage.Cost.Label
	}

	// Account
	if usage.Account != nil {
		record.AccountID = &usage.Account.ID
		record.AccountName = &usage.Account.Name
		if usage.Account.Email != "" {
			record.AccountEmail = &usage.Account.Email
		}
		if usage.Account.Tier != "" {
			record.AccountTier = &usage.Account.Tier
		}
		if usage.Account.OrganizationID != "" {
			record.AccountOrgID = &usage.Account.OrganizationID
		}
	}

	// Variable quota data
	usage.NormalizeWindows()
	record.WindowsJSON = encodeQuotaJSON(usage.Windows)
	record.BreakdownsJSON = encodeQuotaJSON(usage.Breakdowns)

	return record
}

// Helper functions
func decodeQuotaJSON[T any](value *string) T {
	var zero T
	if value == nil || *value == "" {
		return zero
	}
	if err := json.Unmarshal([]byte(*value), &zero); err != nil {
		return *new(T)
	}
	return zero
}

func encodeQuotaJSON[T any](value T) *string {
	data, err := json.Marshal(value)
	if err != nil || string(data) == "null" || string(data) == "[]" {
		return nil
	}
	encoded := string(data)
	return &encoded
}

func rawMessageFromString(value *string) json.RawMessage {
	if value == nil || *value == "" {
		return nil
	}
	return json.RawMessage(*value)
}

func derefFloat64(f *float64) float64 {
	if f == nil {
		return 0
	}
	return *f
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// quotaIndexDDL is part of the startup schema fingerprint (schema_gate.go).
var quotaIndexDDL = []string{
	"CREATE INDEX IF NOT EXISTS idx_provider_usage_type ON provider_usage(provider_type)",
	"CREATE INDEX IF NOT EXISTS idx_provider_usage_fetched ON provider_usage(fetched_at)",
	"CREATE INDEX IF NOT EXISTS idx_quota_history_provider_fetched ON provider_usage_history(provider_uuid, fetched_at)",
	"CREATE INDEX IF NOT EXISTS idx_quota_history_fetched ON provider_usage_history(fetched_at)",
	"CREATE INDEX IF NOT EXISTS idx_quota_history_epoch ON provider_usage_history(unixepoch(fetched_at))",
}

func (s *QuotaStore) migrate() error {
	if err := s.db.AutoMigrate(&ProviderUsageRecord{}, &ProviderUsageHistoryRecord{}); err != nil {
		return err
	}
	for _, statement := range quotaIndexDDL {
		if err := s.db.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *QuotaStore) Save(ctx context.Context, usage *quota.ProviderUsage) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	record := quotaRecord(usage)
	history := &ProviderUsageHistoryRecord{
		ProviderUUID:              record.ProviderUUID,
		ProviderUsageRecordFields: record.ProviderUsageRecordFields,
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		latest := record
		// What the latest row keeps after a failed read is quota's rule
		// (quota.LatestAfterSave); only load the previous row when it can apply.
		if usage.LastError != "" && !usage.HasReading() {
			var prev ProviderUsageRecord
			err := tx.Where("provider_uuid = ?", record.ProviderUUID).First(&prev).Error
			switch {
			case err == nil:
				if kept := quota.LatestAfterSave(prev.toProviderUsage(), usage); kept != usage {
					latest = quotaRecord(kept)
				}
			case !errors.Is(err, gorm.ErrRecordNotFound):
				return err
			}
		}
		if err := tx.Save(latest).Error; err != nil {
			return err
		}
		return tx.Create(history).Error
	})
}

func (s *QuotaStore) Get(ctx context.Context, providerUUID string) (*quota.ProviderUsage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var record ProviderUsageRecord
	err := s.db.WithContext(ctx).
		Where("provider_uuid = ?", providerUUID).
		First(&record).Error

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, quota.ErrUsageNotFound
		}
		return nil, err
	}

	return record.toProviderUsage(), nil
}

func (s *QuotaStore) List(ctx context.Context) ([]*quota.ProviderUsage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var records []ProviderUsageRecord
	err := s.db.WithContext(ctx).Find(&records).Error
	if err != nil {
		return nil, err
	}

	usages := make([]*quota.ProviderUsage, len(records))
	for i, r := range records {
		usages[i] = r.toProviderUsage()
	}

	return usages, nil
}

func (s *QuotaStore) History(ctx context.Context, query quota.HistoryQuery) ([]*quota.ProviderUsage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	limit := query.EffectiveLimit()
	db := s.db.WithContext(ctx).Model(&ProviderUsageHistoryRecord{})
	if query.ProviderUUID != "" {
		db = db.Where("provider_uuid = ?", query.ProviderUUID)
	}
	if query.StartTime != nil {
		db = db.Where("unixepoch(fetched_at) >= ?", query.StartTime.Unix())
	}
	if query.EndTime != nil {
		db = db.Where("unixepoch(fetched_at) < ?", query.EndTime.Unix())
	}
	var records []ProviderUsageHistoryRecord
	if query.Daily {
		// Apply the response cap after selecting daily extrema. Limiting raw
		// samples first would let today's five-minute data hide older days.
		var candidates []ProviderUsageHistoryRecord
		if err := db.Omit("raw_response", "breakdowns").Order("unixepoch(fetched_at) ASC, id ASC").Find(&candidates).Error; err != nil {
			return nil, err
		}
		keep := quota.DailyExtremeIDs(historySamples(candidates), time.Local)
		for i := len(candidates) - 1; i >= 0 && len(records) < limit; i-- {
			if keep[candidates[i].ID] {
				records = append(records, candidates[i])
			}
		}
	} else if err := db.Order("unixepoch(fetched_at) DESC, id DESC").Limit(limit).Find(&records).Error; err != nil {
		return nil, err
	}
	usages := make([]*quota.ProviderUsage, 0, len(records))
	for i := range records {
		usages = append(usages, records[i].toProviderUsage())
	}
	return usages, nil
}

func (s *QuotaStore) Delete(ctx context.Context, providerUUID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.db.WithContext(ctx).
		Where("provider_uuid = ?", providerUUID).
		Delete(&ProviderUsageRecord{}).Error
}

func (s *QuotaStore) CleanupExpired(ctx context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := s.db.WithContext(ctx).
		Where("expires_at < ?", time.Now()).
		Delete(&ProviderUsageRecord{})

	return result.RowsAffected, result.Error
}

// historySamples pairs history rows with their snapshots for
// quota.DailyExtremeIDs.
func historySamples(records []ProviderUsageHistoryRecord) []quota.HistorySample {
	samples := make([]quota.HistorySample, len(records))
	for i := range records {
		samples[i] = quota.HistorySample{ID: records[i].ID, Usage: records[i].toProviderUsage()}
	}
	return samples
}

// CompactHistory keeps today's five-minute samples and, on completed local
// days within quota.HistoryRetention, the snapshots quota.DailyExtremeIDs
// selects; older samples are deleted. It keeps original snapshots, so no new
// record format or synthetic quota values are needed.
func (s *QuotaStore) CompactHistory(ctx context.Context, now time.Time) error {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	retention := now.Add(-quota.HistoryRetention)
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("unixepoch(fetched_at) < ?", retention.Unix()).Delete(&ProviderUsageHistoryRecord{}).Error; err != nil {
			return fmt.Errorf("delete old quota history: %w", err)
		}
		var providers []string
		if err := tx.Model(&ProviderUsageHistoryRecord{}).
			Where("unixepoch(fetched_at) >= ? AND unixepoch(fetched_at) < ?", retention.Unix(), today.Unix()).
			Distinct("provider_uuid").Pluck("provider_uuid", &providers).Error; err != nil {
			return fmt.Errorf("list quota history providers: %w", err)
		}
		for _, provider := range providers {
			var records []ProviderUsageHistoryRecord
			if err := tx.Where("provider_uuid = ? AND unixepoch(fetched_at) >= ? AND unixepoch(fetched_at) < ?", provider, retention.Unix(), today.Unix()).
				Omit("raw_response", "breakdowns").Order("unixepoch(fetched_at) ASC, id ASC").Find(&records).Error; err != nil {
				return fmt.Errorf("load quota history for %s: %w", provider, err)
			}
			keep := quota.DailyExtremeIDs(historySamples(records), today.Location())
			if len(keep) == len(records) {
				continue
			}
			ids := make([]uint, 0, len(keep))
			for id := range keep {
				ids = append(ids, id)
			}
			if err := tx.Where("provider_uuid = ? AND unixepoch(fetched_at) >= ? AND unixepoch(fetched_at) < ?", provider, retention.Unix(), today.Unix()).
				Where("id NOT IN ?", ids).Delete(&ProviderUsageHistoryRecord{}).Error; err != nil {
				return fmt.Errorf("remove redundant quota history for %s: %w", provider, err)
			}
		}
		return nil
	})
}
