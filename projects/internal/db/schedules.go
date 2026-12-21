package db

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// Schedule statuses: what happened the last time an entry came due.
const (
	// ScheduleOK means the prompt was accepted by the coordinator (queued
	// behind a running turn counts as accepted).
	ScheduleOK = "ok"
	// ScheduleSkipped means nothing was sent: the project is paused, archived
	// or gone, or the entry was disabled before it could run.
	ScheduleSkipped = "skipped"
	// ScheduleFailed means sending it returned an error.
	ScheduleFailed = "failed"
)

// Schedule is one configured prompt sent to a project's coordinator at the
// times a cron expression names, in an explicit timezone. See
// projects/.design/project-schedules.md.
//
// It is a table rather than a JSON column on Project because the scheduler
// queries it across every project by next_run_at and rewrites its runtime
// fields on each fire, without rewriting project settings.
type Schedule struct {
	ID        string `gorm:"primaryKey;size:36" json:"id"`
	ProjectID string `gorm:"size:36;index;not null" json:"project_id"`
	// Prompt is the message sent to the coordinator.
	Prompt string `gorm:"type:text;not null" json:"prompt"`
	// Cron is a standard 5-field expression; Timezone is the IANA zone it is
	// interpreted in (never the server's local zone).
	Cron     string `gorm:"size:120;not null" json:"cron"`
	Timezone string `gorm:"size:64;not null" json:"timezone"`
	Enabled  bool   `gorm:"not null;index" json:"enabled"`
	// NextRunAt is the next fire, stored UTC. The scheduler orders and filters
	// due entries on it.
	NextRunAt *time.Time `gorm:"index" json:"next_run_at,omitempty"`
	// LastRunAt, LastStatus and LastError describe the last fire.
	LastRunAt  *time.Time `json:"last_run_at,omitempty"`
	LastStatus string     `gorm:"size:20" json:"last_status,omitempty"`
	LastError  string     `gorm:"type:text" json:"last_error,omitempty"`
	// LastSkipped counts occurrences collapsed into the last fire when the app
	// was not running: a catch-up sends the prompt once, not N times.
	LastSkipped int `json:"last_skipped"`
	// RunningAt leases the entry to the instance executing it now; a lease
	// older than the scheduler's lease time may be claimed again. It is empty
	// when nothing runs it.
	RunningAt *time.Time `json:"-"`
	// Version counts edits, starting at 1. An update names the version it read,
	// so a caller that read an older copy cannot overwrite a newer edit.
	Version int `gorm:"not null;default:1" json:"version"`
	// CreatedBy and UpdatedBy are audit labels: "web" for the settings API, or
	// "im:<platform>/<chat> actor:<id> source:<event>" for a coordinator tool
	// call from a chat.
	CreatedBy string    `gorm:"size:300" json:"created_by,omitempty"`
	UpdatedBy string    `gorm:"size:300" json:"updated_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// utc returns t in UTC, keeping nil as nil.
func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// ListSchedules returns a project's schedules, oldest first.
func (s *Store) ListSchedules(projectID string) ([]Schedule, error) {
	out := []Schedule{}
	err := s.db.Where("project_id = ?", projectID).Order("created_at, id").Find(&out).Error
	return out, err
}

// GetSchedule loads one schedule of a project.
func (s *Store) GetSchedule(projectID, id string) (*Schedule, error) {
	var sc Schedule
	if err := s.db.First(&sc, "id = ? AND project_id = ?", id, projectID).Error; err != nil {
		return nil, notFound(err)
	}
	return &sc, nil
}

// CountSchedules is how many schedules a project has.
func (s *Store) CountSchedules(projectID string) (int64, error) {
	var n int64
	err := s.db.Model(&Schedule{}).Where("project_id = ?", projectID).Count(&n).Error
	return n, err
}

// CreateSchedule inserts a schedule. Its times are normalized to UTC. A
// positive limit refuses the insert when the project already has that many,
// counted in the same transaction so two concurrent creates cannot both pass
// the check; zero means no limit.
func (s *Store) CreateSchedule(sc *Schedule, limit int) error {
	sc.NextRunAt, sc.LastRunAt, sc.RunningAt = utc(sc.NextRunAt), utc(sc.LastRunAt), nil
	if sc.ID == "" {
		sc.ID = newID()
	}
	sc.Version = 1
	var err error
	if limit <= 0 {
		err = s.db.Create(sc).Error
	} else {
		err = s.createScheduleLimited(sc, limit)
	}
	if err == nil {
		s.schedulesChanged(sc.ProjectID)
	}
	return err
}

func (s *Store) createScheduleLimited(sc *Schedule, limit int) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&Schedule{}).Where("project_id = ?", sc.ProjectID).Count(&n).Error; err != nil {
			return err
		}
		if n >= int64(limit) {
			return ErrScheduleLimit
		}
		return tx.Create(sc).Error
	})
}

// UpdateSchedule writes the fields a settings edit may change. Runtime fields
// (last run, lease) are left as the scheduler wrote them. expectedVersion is
// the version the caller read: the update applies only while it is still
// current, and ErrVersionConflict says someone else edited the schedule first.
func (s *Store) UpdateSchedule(sc *Schedule, expectedVersion int) error {
	q := s.db.Model(&Schedule{}).Where("id = ? AND project_id = ? AND version = ?", sc.ID, sc.ProjectID, expectedVersion)
	res := q.Updates(map[string]any{
		"prompt":      sc.Prompt,
		"cron":        sc.Cron,
		"timezone":    sc.Timezone,
		"enabled":     sc.Enabled,
		"next_run_at": utc(sc.NextRunAt),
		"updated_by":  sc.UpdatedBy,
		"version":     gorm.Expr("version + 1"),
		"updated_at":  time.Now().UTC(),
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		var n int64
		s.db.Model(&Schedule{}).Where("id = ? AND project_id = ?", sc.ID, sc.ProjectID).Count(&n)
		if n == 0 {
			return ErrNotFound
		}
		return ErrVersionConflict
	}
	s.schedulesChanged(sc.ProjectID)
	return nil
}

// DeleteSchedule removes one schedule of a project.
func (s *Store) DeleteSchedule(projectID, id string) error {
	res := s.db.Where("id = ? AND project_id = ?", id, projectID).Delete(&Schedule{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	s.schedulesChanged(projectID)
	return nil
}

// liveProjectSchedule leaves out the schedules of deleted projects: they
// never fire, and the scheduler does not wake for them.
const liveProjectSchedule = "project_id NOT IN (SELECT id FROM projects WHERE deleted_at IS NOT NULL)"

// DueSchedules returns enabled schedules whose next run is at or before now
// and that no live lease holds, earliest first. A lease older than lease is
// stale and may be claimed again.
func (s *Store) DueSchedules(now time.Time, lease time.Duration, limit int) ([]Schedule, error) {
	out := []Schedule{}
	q := s.db.Model(&Schedule{}).
		Where("enabled = ?", true).
		Where(liveProjectSchedule).
		Where("next_run_at IS NOT NULL AND unixepoch(next_run_at) <= unixepoch(?)", now.UTC()).
		Where("running_at IS NULL OR unixepoch(running_at) < unixepoch(?)", now.Add(-lease).UTC()).
		Order("project_id, next_run_at, created_at")
	if limit > 0 {
		q = q.Limit(limit)
	}
	err := q.Find(&out).Error
	return out, err
}

// NextScheduleWake is the earliest fire time the scheduler should sleep to:
// the first enabled entry that no live lease holds. A zero time means there is
// nothing to wait for. It may be in the past, when a fire is already due.
func (s *Store) NextScheduleWake(now time.Time, lease time.Duration) (time.Time, error) {
	var sc Schedule
	err := s.db.Where("enabled = ?", true).
		Where(liveProjectSchedule).
		Where("next_run_at IS NOT NULL").
		Where("running_at IS NULL OR unixepoch(running_at) < unixepoch(?)", now.Add(-lease).UTC()).
		Order("next_run_at ASC").First(&sc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	if sc.NextRunAt == nil {
		return time.Time{}, nil
	}
	return sc.NextRunAt.UTC(), nil
}

// ClaimSchedule takes the lease on a due entry, so another instance sharing
// the database does not run it too. It reports whether this caller won.
func (s *Store) ClaimSchedule(id string, now time.Time, lease time.Duration) (bool, error) {
	res := s.db.Model(&Schedule{}).
		Where("id = ? AND enabled = ?", id, true).
		Where("next_run_at IS NOT NULL AND unixepoch(next_run_at) <= unixepoch(?)", now.UTC()).
		Where("running_at IS NULL OR unixepoch(running_at) < unixepoch(?)", now.Add(-lease).UTC()).
		UpdateColumn("running_at", now.UTC())
	if res.RowsAffected == 1 {
		s.scheduleChanged(id)
	}
	return res.RowsAffected == 1, res.Error
}

// FinishSchedule records the outcome of a fire and its next run. A zero next
// clears the next run. cron and timezone are the entry's values when the run
// started: next_run_at is only advanced while they are still current, so an
// edit made during the run (which computed its own next run) is not
// overwritten by the stale expression.
func (s *Store) FinishSchedule(id string, at time.Time, next time.Time, cron, timezone, status, errText string, skipped int) error {
	updates := map[string]any{
		"running_at":   nil,
		"last_run_at":  at.UTC(),
		"last_status":  status,
		"last_error":   errText,
		"last_skipped": skipped,
		"updated_at":   at.UTC(),
	}
	if next.IsZero() {
		updates["next_run_at"] = gorm.Expr("CASE WHEN cron = ? AND timezone = ? THEN NULL ELSE next_run_at END", cron, timezone)
	} else {
		updates["next_run_at"] = gorm.Expr("CASE WHEN cron = ? AND timezone = ? THEN ? ELSE next_run_at END", cron, timezone, next.UTC())
	}
	res := s.db.Model(&Schedule{}).Where("id = ?", id).Updates(updates)
	if res.RowsAffected > 0 {
		s.scheduleChanged(id)
	}
	return res.Error
}

// TableName keeps the table name explicit for the migration list.
func (*Schedule) TableName() string { return "schedules" }

// ClaimScheduleRun takes the lease on an entry for a run the user asked for
// now, whatever its next run or switch: only a live lease (a run in flight,
// scheduled or not) refuses it. It reports whether this caller won.
func (s *Store) ClaimScheduleRun(projectID, id string, now time.Time, lease time.Duration) (bool, error) {
	res := s.db.Model(&Schedule{}).
		Where("id = ? AND project_id = ?", id, projectID).
		Where("running_at IS NULL OR unixepoch(running_at) < unixepoch(?)", now.Add(-lease).UTC()).
		UpdateColumn("running_at", now.UTC())
	if res.RowsAffected == 1 {
		s.scheduleChanged(id)
	}
	return res.RowsAffected == 1, res.Error
}

// FinishScheduleRun records the outcome of a run the user asked for and
// releases its lease. The next run, switch and expression stay as they are.
func (s *Store) FinishScheduleRun(id string, at time.Time, status, errText string) error {
	res := s.db.Model(&Schedule{}).Where("id = ?", id).Updates(map[string]any{
		"running_at":   nil,
		"last_run_at":  at.UTC(),
		"last_status":  status,
		"last_error":   errText,
		"last_skipped": 0,
		"updated_at":   at.UTC(),
	})
	if res.RowsAffected > 0 {
		s.scheduleChanged(id)
	}
	return res.Error
}
