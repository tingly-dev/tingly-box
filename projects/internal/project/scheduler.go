package project

import (
	"context"
	"errors"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Schedule timing.
const (
	// MaxScheduleSleep caps one sleep: an entry added or edited elsewhere is
	// noticed within this, and a clock change cannot park the loop for long.
	MaxScheduleSleep = 60 * time.Second
	// scheduleDueRetry is the short wait when a fire is already due but this
	// loop did not win its lease (another instance did, or a race): look again
	// shortly instead of spinning.
	scheduleDueRetry = time.Second
	// DefaultScheduleLease is how long a claimed entry is considered running
	// before another instance may claim it again (a crashed run).
	DefaultScheduleLease = 15 * time.Minute
	// DefaultSchedulesPerTick bounds one tick's work.
	DefaultSchedulesPerTick = 100
)

// ScheduleResult is what happened when a schedule's prompt was sent.
type ScheduleResult struct {
	// Status is db.ScheduleOK, db.ScheduleSkipped or db.ScheduleFailed.
	Status string
	// Error is the readable reason for a skip or a failure.
	Error string
}

// ScheduleRunner sends one due schedule. The runtime (Service) implements it
// by posting the prompt to the project's coordinator.
type ScheduleRunner interface {
	RunSchedule(sc *db.Schedule) ScheduleResult
}

// Scheduler fires project schedules. One loop per process; entries shared
// through one database are claimed per row, so several processes cannot fire
// the same occurrence twice. See .design/project-schedules.md.
type Scheduler struct {
	Store  *db.Store
	Runner ScheduleRunner
	// Now is the clock; nil is time.Now (tests inject one).
	Now func() time.Time
	// Lease is how long a claim lasts; zero is DefaultScheduleLease.
	Lease time.Duration
	// MaxPerTick bounds one tick; zero is DefaultSchedulesPerTick.
	MaxPerTick int
}

// NewScheduler builds the scheduler for a runtime.
func NewScheduler(store *db.Store, runner ScheduleRunner) *Scheduler {
	return &Scheduler{Store: store, Runner: runner}
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Scheduler) lease() time.Duration {
	if s.Lease > 0 {
		return s.Lease
	}
	return DefaultScheduleLease
}

func (s *Scheduler) maxPerTick() int {
	if s.MaxPerTick > 0 {
		return s.MaxPerTick
	}
	return DefaultSchedulesPerTick
}

// Run fires due entries until ctx ends. It ticks once immediately (the startup
// catch-up: an entry whose time passed while the app was closed fires once, not
// once per missed occurrence), then sleeps until the earliest next run, and
// never longer than MaxScheduleSleep, so an entry added or edited elsewhere is
// picked up within that. It recomputes the wait after every wake.
func (s *Scheduler) Run(ctx context.Context) {
	s.Tick(ctx)
	for ctx.Err() == nil {
		timer := time.NewTimer(s.sleepFor(s.now()))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		s.Tick(ctx)
	}
}

// sleepFor is how long to wait before looking for due entries again: until the
// earliest next run, capped at MaxScheduleSleep. A run that is due now (lost
// lease race, or added just after a tick) waits only a moment.
func (s *Scheduler) sleepFor(now time.Time) time.Duration {
	d := MaxScheduleSleep
	if s.Store == nil {
		return d
	}
	next, err := s.Store.NextScheduleWake(now, s.lease())
	if err != nil {
		logrus.WithError(err).Warn("read the next project schedule")
		return d
	}
	if next.IsZero() {
		return d
	}
	until := next.Sub(now)
	switch {
	case until <= 0:
		return scheduleDueRetry
	case until < d:
		return until
	}
	return d
}

// Tick fires everything due now, one entry at a time, in due order. Across
// projects this is serial too: a burst of entries must not interleave
// coordinator turns. Entries already claimed by another instance are skipped.
func (s *Scheduler) Tick(ctx context.Context) {
	if s.Store == nil || s.Runner == nil {
		return
	}
	now := s.now()
	due, err := s.Store.DueSchedules(now, s.lease(), s.maxPerTick())
	if err != nil {
		logrus.WithError(err).Warn("read due project schedules")
		return
	}
	for i := range due {
		if ctx.Err() != nil {
			return
		}
		sc := &due[i]
		claimed, err := s.Store.ClaimSchedule(sc.ID, now, s.lease())
		if err != nil {
			logrus.WithError(err).Warn("claim project schedule")
			continue
		}
		if !claimed {
			// Another instance (or an earlier tick) is firing it.
			continue
		}
		s.finishDue(sc, now, s.Runner.RunSchedule(sc))
	}
}

// finishDue records the fire of a due entry and moves it to its next run.
func (s *Scheduler) finishDue(sc *db.Schedule, now time.Time, result ScheduleResult) {
	// previous is the occurrence just fired: on the fall-back day an
	// ambiguous wall time occurs twice, and this skips the second one.
	next, nextErr := NextScheduleRunAfter(sc.Cron, sc.Timezone, now, sc.NextRunAt)
	if nextErr != nil {
		// The stored expression became invalid (it was validated on
		// write): record the failure and leave it unscheduled rather than
		// spinning on it.
		if result.Status == db.ScheduleOK {
			result = ScheduleResult{Status: db.ScheduleFailed, Error: nextErr.Error()}
		}
		next = time.Time{}
	}
	skipped := 0
	if sc.NextRunAt != nil {
		skipped = CountScheduleMissed(sc.Cron, sc.Timezone, *sc.NextRunAt, now)
	}
	if err := s.Store.FinishSchedule(sc.ID, now, next, sc.Cron, sc.Timezone, result.Status, result.Error, skipped); err != nil {
		logrus.WithError(err).Warn("record project schedule run")
	}
	logFailed(sc, result)
}

func logFailed(sc *db.Schedule, result ScheduleResult) {
	if result.Status == db.ScheduleFailed {
		logrus.WithField("schedule", sc.ID).WithField("project", sc.ProjectID).
			Warnf("project schedule failed: %s", result.Error)
	}
}

// ErrScheduleRunning refuses a run now while the entry is already running.
var ErrScheduleRunning = errors.New("this schedule is running now")

// RunNow fires one entry of a project once, now, the way a scheduled fire
// does: the same runner and the same lease, so it cannot overlap a scheduled
// fire of the entry (ErrScheduleRunning). It is recorded as the last run; the
// next run, switch and expression stay as they are. An entry that is due
// anyway is fired as that occurrence and moves on to its next run, so the
// scheduler does not send it a second time right after.
func (s *Scheduler) RunNow(projectID, id string) (*db.Schedule, error) {
	if s.Store == nil || s.Runner == nil {
		return nil, errors.New("the scheduler is not running")
	}
	now := s.now()
	claimed, err := s.Store.ClaimScheduleRun(projectID, id, now, s.lease())
	if err != nil {
		return nil, err
	}
	if !claimed {
		if _, err := s.Store.GetSchedule(projectID, id); err != nil {
			return nil, err
		}
		return nil, ErrScheduleRunning
	}
	sc, err := s.Store.GetSchedule(projectID, id)
	if err != nil {
		return nil, err
	}
	result := s.Runner.RunSchedule(sc)
	if sc.Enabled && sc.NextRunAt != nil && !sc.NextRunAt.After(now) {
		s.finishDue(sc, now, result)
	} else {
		if err := s.Store.FinishScheduleRun(sc.ID, now, result.Status, result.Error); err != nil {
			logrus.WithError(err).Warn("record project schedule run")
		}
		logFailed(sc, result)
	}
	return s.Store.GetSchedule(projectID, id)
}
