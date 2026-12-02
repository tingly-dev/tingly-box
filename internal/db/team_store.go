package db

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/tingly-dev/tingly-box/internal/typ"
)

const (
	// DefaultTeamID is stable across upgrades so legacy sharing keys can be
	// backfilled deterministically before user-created teams exist.
	DefaultTeamID   = "00000000-0000-0000-0000-000000000001"
	DefaultTeamSlug = "default"
	DefaultTeamName = "Default"
)

// MaxTeamNameBytes is the longest team name the store accepts (the name column
// is size:128 too).
const MaxTeamNameBytes = 128

var legacyDefaultTeamNames = []string{"Default Team", "default"}

// TeamPermission names one capability granted to a Team (a "team account").
// Permissions are additive and default-deny: an empty set is the pre-permission
// behavior. They are stored as one JSON list on the team row, so adding a
// permission needs no schema change — add a constant, register it in
// knownTeamPermissions, and check it where it applies. Unknown keys written by
// a newer version are preserved verbatim on every grant/revoke.
type TeamPermission string

const (
	// TeamPermissionFetchQuota lets the Team's sharing keys read the quota
	// relay (GET /tingly/team[/v1]/quota), e.g. a downstream box pointed at
	// this one.
	TeamPermissionFetchQuota TeamPermission = "fetch_quota"
)

var knownTeamPermissions = map[TeamPermission]struct{}{
	TeamPermissionFetchQuota: {},
}

// Valid reports whether this version knows the permission. Stored values that
// are not known (written by a newer version) are still preserved; they are
// simply never granted or checked here.
func (p TeamPermission) Valid() bool {
	_, ok := knownTeamPermissions[p]
	return ok
}

// TeamScenario is the routing scope a team's rules live under. The default
// team keeps the legacy bare "team" scope so existing rules stay usable
// without a migration; every other team is isolated as "team:<id>".
func TeamScenario(teamID string) typ.RuleScenario {
	if teamID == DefaultTeamID {
		return typ.ScenarioTeam
	}
	return typ.ProfiledScenarioName(typ.ScenarioTeam, teamID)
}

// TeamRecord is an authorization and routing boundary for sharing keys.
// Human-readable names and slugs may change; ID is the durable identity stored
// on tokens, rules, and usage records.
type TeamRecord struct {
	ID        string    `gorm:"primaryKey;column:id;size:36" json:"id"`
	Slug      string    `gorm:"uniqueIndex;column:slug;not null;size:64" json:"slug"`
	Name      string    `gorm:"column:name;not null;size:128" json:"name"`
	Enabled   bool      `gorm:"column:enabled;not null;default:true" json:"enabled"`
	CreatedAt time.Time `gorm:"column:created_at" json:"created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at" json:"updated_at"`

	// Permissions is the team account's granted capability set. Nil/empty
	// denies everything, which keeps existing teams at their current
	// behavior. serializer:json keeps the extensible list in one text column.
	Permissions []TeamPermission `gorm:"column:permissions;type:text;serializer:json" json:"permissions,omitempty"`
}

// HasPermission reports whether the team holds the given permission. A nil
// record or an unknown/future permission is denied.
func (r *TeamRecord) HasPermission(permission TeamPermission) bool {
	return r != nil && slices.Contains(r.Permissions, permission)
}

func (TeamRecord) TableName() string { return "teams" }

// TeamStore persists teams and mirrors them in memory because every sharing
// request must confirm that its owning team still exists and is enabled.
type TeamStore struct {
	storeConn
	mu    sync.RWMutex
	cache map[string]*TeamRecord
}

func NewTeamStore(baseDir string) (*TeamStore, error) {
	db, err := openTinglyDB(baseDir)
	if err != nil {
		return nil, fmt.Errorf("team store: %w", err)
	}
	return newTeamStore(ownedConn(db))
}

func newTeamStore(conn storeConn) (*TeamStore, error) {
	if err := conn.db.AutoMigrate(&TeamRecord{}); err != nil {
		return nil, fmt.Errorf("failed to migrate teams: %w", err)
	}

	defaultTeam := TeamRecord{
		ID:      DefaultTeamID,
		Slug:    DefaultTeamSlug,
		Name:    DefaultTeamName,
		Enabled: true,
	}
	if err := conn.db.Where("id = ?", DefaultTeamID).FirstOrCreate(&defaultTeam).Error; err != nil {
		return nil, fmt.Errorf("failed to ensure default team: %w", err)
	}
	// Existing databases created before the canonical name became "Default"
	// keep their row during FirstOrCreate. Migrate only the legacy generated
	// name so an administrator's intentional rename is never overwritten.
	if err := conn.db.Model(&TeamRecord{}).
		Where("id = ? AND name IN ?", DefaultTeamID, legacyDefaultTeamNames).
		Update("name", DefaultTeamName).Error; err != nil {
		return nil, fmt.Errorf("failed to normalize default team name: %w", err)
	}

	store := &TeamStore{storeConn: conn, cache: make(map[string]*TeamRecord)}
	if err := store.loadCache(); err != nil {
		return nil, fmt.Errorf("failed to load team cache: %w", err)
	}
	return store, nil
}

func (s *TeamStore) loadCache() error {
	var records []TeamRecord
	if err := s.db.Find(&records).Error; err != nil {
		return err
	}
	s.cache = make(map[string]*TeamRecord, len(records))
	for i := range records {
		record := records[i]
		s.cache[record.ID] = &record
	}
	return nil
}

func validateTeamName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("team name cannot be empty")
	}
	if len(name) > MaxTeamNameBytes {
		return fmt.Errorf("team name cannot exceed %d characters", MaxTeamNameBytes)
	}
	return nil
}

func cloneTeam(record *TeamRecord) *TeamRecord {
	if record == nil {
		return nil
	}
	clone := *record
	if record.Permissions != nil {
		clone.Permissions = append([]TeamPermission(nil), record.Permissions...)
	}
	return &clone
}

func (s *TeamStore) Create(name string) (*TeamRecord, error) {
	name = strings.TrimSpace(name)
	if err := validateTeamName(name); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	existingSlugs := make([]string, 0, len(s.cache))
	for _, existing := range s.cache {
		if existing.Name == name {
			return nil, fmt.Errorf("team name '%s' already exists", name)
		}
		existingSlugs = append(existingSlugs, existing.Slug)
	}
	slug := typ.NextFreeNumberedID("t", existingSlugs)
	record := &TeamRecord{ID: uuid.NewString(), Name: name, Slug: slug, Enabled: true}
	if err := s.db.Create(record).Error; err != nil {
		return nil, fmt.Errorf("failed to create team: %w", err)
	}
	s.cache[record.ID] = record
	return cloneTeam(record), nil
}

func (s *TeamStore) Get(id string) (*TeamRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.cache[id]
	if !ok {
		return nil, fmt.Errorf("team '%s' not found", id)
	}
	return cloneTeam(record), nil
}

func (s *TeamStore) List() []TeamRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	records := make([]TeamRecord, 0, len(s.cache))
	for _, record := range s.cache {
		records = append(records, *record)
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].CreatedAt.Equal(records[j].CreatedAt) {
			return records[i].ID < records[j].ID
		}
		return records[i].CreatedAt.Before(records[j].CreatedAt)
	})
	return records
}

func (s *TeamStore) Update(id, name string) (*TeamRecord, error) {
	name = strings.TrimSpace(name)
	if err := validateTeamName(name); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.cache[id]
	if !ok {
		return nil, fmt.Errorf("team '%s' not found", id)
	}
	for otherID, existing := range s.cache {
		if otherID != id && existing.Name == name {
			return nil, fmt.Errorf("team name '%s' already exists", name)
		}
	}
	if err := s.db.Model(&TeamRecord{}).Where("id = ?", id).Updates(map[string]any{
		"name": name,
	}).Error; err != nil {
		return nil, fmt.Errorf("failed to update team: %w", err)
	}
	record.Name = name
	record.UpdatedAt = time.Now()
	return cloneTeam(record), nil
}

func (s *TeamStore) SetEnabled(id string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.cache[id]
	if !ok {
		return fmt.Errorf("team '%s' not found", id)
	}
	if err := s.db.Model(&TeamRecord{}).Where("id = ?", id).Update("enabled", enabled).Error; err != nil {
		return fmt.Errorf("failed to update team enabled state: %w", err)
	}
	record.Enabled = enabled
	record.UpdatedAt = time.Now()
	return nil
}

// HasPermission reports whether one team currently holds permission. A missing
// team is an error; an unknown permission is simply absent.
func (s *TeamStore) HasPermission(id string, permission TeamPermission) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.cache[id]
	if !ok {
		return false, fmt.Errorf("team '%s' not found", id)
	}
	return record.HasPermission(permission), nil
}

// SetPermission grants or revokes one known permission on a team while
// preserving every other stored key, including values written by a newer
// version that this one does not understand. It is the single write path for
// the permissions column.
func (s *TeamStore) SetPermission(id string, permission TeamPermission, granted bool) (*TeamRecord, error) {
	if !permission.Valid() {
		return nil, fmt.Errorf("unknown team permission '%s'", permission)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.cache[id]
	if !ok {
		return nil, fmt.Errorf("team '%s' not found", id)
	}

	next := make([]TeamPermission, 0, len(record.Permissions)+1)
	present := false
	for _, existing := range record.Permissions {
		if existing == permission {
			present = true
			if !granted {
				continue
			}
		}
		next = append(next, existing)
	}
	if granted && !present {
		next = append(next, permission)
	}
	if slices.Equal(next, record.Permissions) {
		return cloneTeam(record), nil
	}

	now := time.Now()
	// Update a copy through the struct (not a map) so the serializer:json
	// column is encoded by GORM, then mirror it into the cache.
	updated := *record
	updated.Permissions = next
	updated.UpdatedAt = now
	if err := s.db.Model(&updated).Select("permissions", "updated_at").Updates(&updated).Error; err != nil {
		return nil, fmt.Errorf("failed to update team permissions: %w", err)
	}
	record.Permissions = next
	record.UpdatedAt = now
	return cloneTeam(record), nil
}

func (s *TeamStore) Delete(id string) error {
	if id == DefaultTeamID {
		return errors.New("default team cannot be deleted")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.cache[id]; !ok {
		return fmt.Errorf("team '%s' not found", id)
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if tx.Migrator().HasTable(&APITokenRecord{}) {
			var tokenCount int64
			if err := tx.Model(&APITokenRecord{}).Where("team_id = ?", id).Count(&tokenCount).Error; err != nil {
				return err
			}
			if tokenCount > 0 {
				return fmt.Errorf("team still owns %d sharing key(s)", tokenCount)
			}
		}
		result := tx.Where("id = ?", id).Delete(&TeamRecord{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("team '%s' not found", id)
		}
		return nil
	}); err != nil {
		return err
	}
	delete(s.cache, id)
	return nil
}
