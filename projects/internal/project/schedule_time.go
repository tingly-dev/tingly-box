package project

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	// IANA zones must load on every platform the standalone binary runs on,
	// including hosts without the system zone files (Windows).
	_ "time/tzdata"

	"github.com/robfig/cron/v3"
)

// Limits for one project schedule (see .design/project-schedules.md).
const (
	MaxSchedulePrompt      = 8000
	MaxScheduleCron        = 120
	MaxSchedulesPerProject = 50
	// DefaultScheduleTimezone is what an empty zone means before validation.
	// The settings API and the coordinator tool both require an explicit zone;
	// the instructions UI sends the browser's.
	DefaultScheduleTimezone = "UTC"
	// MinScheduleInterval is the shortest gap between two runs. Standard cron
	// is minute-granular, so this only guards a future finer syntax.
	MinScheduleInterval = time.Minute
)

// maxMissedCount caps how many collapsed occurrences a catch-up counts, so a
// long downtime with a minute cron cannot stall a tick.
const maxMissedCount = 100

// ParseScheduleCron parses a standard 5-field cron expression. Six-field
// (seconds) expressions and @every are not accepted in v1.
func ParseScheduleCron(expr string) (cron.Schedule, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, fmt.Errorf("cron expression is required")
	}
	if len(expr) > MaxScheduleCron {
		return nil, fmt.Errorf("cron expression is too long (max %d characters)", MaxScheduleCron)
	}
	// @every is a duration, not a wall-clock cron, and is not part of v1.
	if strings.HasPrefix(expr, "@every") {
		return nil, fmt.Errorf("@every is not supported; use a cron expression")
	}
	sched, err := cron.ParseStandard(expr)
	if err != nil {
		return nil, fmt.Errorf("invalid cron expression: %w", err)
	}
	return sched, nil
}

// LoadScheduleLocation validates an IANA timezone name. An empty name is UTC:
// the server's local zone is never an implicit input.
func LoadScheduleLocation(tz string) (*time.Location, error) {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = DefaultScheduleTimezone
	}
	if len(tz) > 64 {
		return nil, fmt.Errorf("timezone name is too long")
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("unknown timezone %q", tz)
	}
	return loc, nil
}

// NormalizeScheduleTimezone returns the stored name for tz (UTC when empty).
func NormalizeScheduleTimezone(tz string) (string, error) {
	loc, err := LoadScheduleLocation(tz)
	if err != nil {
		return "", err
	}
	return loc.String(), nil
}

// scheduleNext is cron.Schedule.Next, refusing an expression that never fires
// (robfig returns the zero time after its year limit) instead of storing a row
// that silently never runs.
func scheduleNext(sched cron.Schedule, t time.Time) (time.Time, error) {
	next := sched.Next(t)
	if next.IsZero() {
		return time.Time{}, fmt.Errorf("cron expression never fires")
	}
	return next, nil
}

// NextScheduleRun is the first occurrence strictly after after, evaluated in
// the entry's zone, as a UTC instant. DST follows robfig/cron: a wall time
// that does not exist on the spring-forward day is skipped.
func NextScheduleRun(expr, tz string, after time.Time) (time.Time, error) {
	loc, err := LoadScheduleLocation(tz)
	if err != nil {
		return time.Time{}, err
	}
	sched, err := ParseScheduleCron(expr)
	if err != nil {
		return time.Time{}, err
	}
	next, err := scheduleNext(sched, after.In(loc))
	if err != nil {
		return time.Time{}, err
	}
	return next.UTC(), nil
}

// NextScheduleRunAfter is the next occurrence after after, excluding a wall
// time that previous (the occurrence just fired) already covered. On the
// fall-back day an ambiguous 01:30 occurs twice (daylight, then standard time);
// the scheduler fires the first and this skips the second, so an entry runs
// once at that wall time rather than twice. A nil previous is NextScheduleRun.
func NextScheduleRunAfter(expr, tz string, after time.Time, previous *time.Time) (time.Time, error) {
	if previous == nil {
		return NextScheduleRun(expr, tz, after)
	}
	loc, err := LoadScheduleLocation(tz)
	if err != nil {
		return time.Time{}, err
	}
	sched, err := ParseScheduleCron(expr)
	if err != nil {
		return time.Time{}, err
	}
	next, err := scheduleNext(sched, after.In(loc))
	if err != nil {
		return time.Time{}, err
	}
	prev := previous.In(loc)
	// At most one extra step: the only repeated wall time is the ambiguous
	// hour of a fall-back transition.
	for i := 0; i < 2 && sameScheduleWall(next.In(loc), prev); i++ {
		next, err = scheduleNext(sched, next)
		if err != nil {
			return time.Time{}, err
		}
	}
	return next.UTC(), nil
}

// sameScheduleWall reports whether two instants name the same wall-clock
// minute in their location, ignoring the UTC offset.
func sameScheduleWall(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	ah, amin, _ := a.Clock()
	bh, bmin, _ := b.Clock()
	return ay == by && am == bm && ad == bd && ah == bh && amin == bmin
}

// ScheduleNextRuns lists the next n occurrences after after (for the settings
// preview).
func ScheduleNextRuns(expr, tz string, after time.Time, n int) ([]time.Time, error) {
	loc, err := LoadScheduleLocation(tz)
	if err != nil {
		return nil, err
	}
	sched, err := ParseScheduleCron(expr)
	if err != nil {
		return nil, err
	}
	out := make([]time.Time, 0, n)
	t := after.In(loc)
	for i := 0; i < n; i++ {
		t, err = scheduleNext(sched, t)
		if err != nil {
			return nil, err
		}
		out = append(out, t.UTC())
	}
	return out, nil
}

// CountScheduleMissed counts occurrences strictly after nextRun and at or
// before now: the ones collapsed into a single catch-up fire. It is capped at
// maxMissedCount so a long outage cannot stall the tick.
func CountScheduleMissed(expr, tz string, nextRun, now time.Time) int {
	loc, err := LoadScheduleLocation(tz)
	if err != nil {
		return 0
	}
	sched, err := ParseScheduleCron(expr)
	if err != nil {
		return 0
	}
	missed := 0
	t := nextRun.In(loc)
	for missed < maxMissedCount {
		next := sched.Next(t)
		if next.IsZero() || next.After(now) {
			break
		}
		missed++
		t = next
	}
	return missed
}

// ScheduleSpacingOK reports whether two consecutive runs are at least
// MinScheduleInterval apart.
func ScheduleSpacingOK(first, second time.Time) bool {
	return !second.Before(first.Add(MinScheduleInterval))
}

// ValidateScheduleCadence refuses an expression that would run more often than
// once a minute. Standard cron cannot, but the guard keeps the promise if a
// finer syntax is added later.
func ValidateScheduleCadence(expr, tz string, after time.Time) error {
	runs, err := ScheduleNextRuns(expr, tz, after, 2)
	if err != nil {
		return err
	}
	if !ScheduleSpacingOK(runs[0], runs[1]) {
		return fmt.Errorf("schedule must not run more often than once a minute")
	}
	return nil
}

// ValidateSchedulePrompt checks a prompt's length. The limit counts
// characters (runes), matching what the settings UI counts.
func ValidateSchedulePrompt(prompt string) error {
	if strings.TrimSpace(prompt) == "" {
		return fmt.Errorf("prompt is required")
	}
	if utf8.RuneCountInString(prompt) > MaxSchedulePrompt {
		return fmt.Errorf("prompt is too long (max %d characters)", MaxSchedulePrompt)
	}
	return nil
}

// ValidateScheduleWrite normalizes a create or update and computes its first
// next run. The settings API and the coordinator tools share it, so they cannot
// drift: the zone is required and validated, the prompt and cron are checked,
// the cadence is at least a minute, and an expression that never fires is
// refused. It returns the stored zone name and the next run as UTC.
func ValidateScheduleWrite(prompt, expr, timezone string, now time.Time) (string, time.Time, error) {
	if strings.TrimSpace(timezone) == "" {
		return "", time.Time{}, fmt.Errorf("timezone is required: an IANA name such as Asia/Shanghai")
	}
	if err := ValidateSchedulePrompt(prompt); err != nil {
		return "", time.Time{}, err
	}
	loc, err := LoadScheduleLocation(timezone)
	if err != nil {
		return "", time.Time{}, err
	}
	sched, err := ParseScheduleCron(expr)
	if err != nil {
		return "", time.Time{}, err
	}
	first, err := scheduleNext(sched, now.In(loc))
	if err != nil {
		return "", time.Time{}, err
	}
	second, err := scheduleNext(sched, first)
	if err != nil {
		return "", time.Time{}, err
	}
	if !ScheduleSpacingOK(first, second) {
		return "", time.Time{}, fmt.Errorf("schedule must not run more often than once a minute")
	}
	return loc.String(), first.UTC(), nil
}
