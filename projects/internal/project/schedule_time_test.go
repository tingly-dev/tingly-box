package project

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNextScheduleRunUsesEntryTimezone(t *testing.T) {
	// 09:00 in Shanghai is 01:00 UTC.
	after := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	next, err := NextScheduleRun("0 9 * * *", "Asia/Shanghai", after)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC), next)

	// The same expression in UTC fires seven hours later.
	next, err = NextScheduleRun("0 9 * * *", "UTC", after)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC), next)
}

func TestNextScheduleRunSkipsNonexistentDSTTime(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	// US spring forward 2026: clocks jump 02:00 -> 03:00 on March 8.
	after := time.Date(2026, 3, 7, 3, 0, 0, 0, loc)
	next, err := NextScheduleRun("30 2 * * *", "America/New_York", after)
	require.NoError(t, err)
	got := next.In(loc)
	// March 8's 02:30 does not exist, so the entry does not fire that day.
	assert.Equal(t, time.Date(2026, 3, 9, 2, 30, 0, 0, loc), got)
	assert.Equal(t, "EDT", got.Format("MST"))
}

func TestNextScheduleRunFallBackFiresOnceOnStandardTime(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	// US fall back 2026: 02:00 EDT -> 01:00 EST on November 1; 02:30 happens once.
	after := time.Date(2026, 10, 31, 3, 0, 0, 0, loc)
	next, err := NextScheduleRun("30 2 * * *", "America/New_York", after)
	require.NoError(t, err)
	got := next.In(loc)
	assert.Equal(t, time.Date(2026, 11, 1, 2, 30, 0, 0, loc), got)
	assert.Equal(t, "EST", got.Format("MST"), "the standard-time occurrence, not the daylight one")
}

func TestScheduleNextRunsPreview(t *testing.T) {
	after := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	runs, err := ScheduleNextRuns("*/15 * * * *", "UTC", after, 3)
	require.NoError(t, err)
	require.Len(t, runs, 3)
	assert.Equal(t, time.Date(2026, 1, 1, 0, 15, 0, 0, time.UTC), runs[0])
	assert.Equal(t, time.Date(2026, 1, 1, 0, 30, 0, 0, time.UTC), runs[1])
	assert.Equal(t, time.Date(2026, 1, 1, 0, 45, 0, 0, time.UTC), runs[2])
}

func TestCountScheduleMissed(t *testing.T) {
	// Hourly from 00:00 to 03:30: 01:00, 02:00 and 03:00 were skipped.
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC)
	assert.Equal(t, 3, CountScheduleMissed("0 * * * *", "UTC", from, now))

	// Nothing was skipped between two adjacent occurrences.
	next := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	assert.Equal(t, 0, CountScheduleMissed("0 * * * *", "UTC", next, now))

	// The count is capped, so a very long outage cannot stall the tick.
	yearAgo := now.AddDate(-1, 0, 0)
	assert.Equal(t, maxMissedCount, CountScheduleMissed("* * * * *", "UTC", yearAgo, now))
}

func TestParseScheduleCronRejects(t *testing.T) {
	for _, expr := range []string{"", "not a cron", "0 0 0 0 0 0", "@every 5m", "@daily"} {
		_, err := ParseScheduleCron(expr)
		if expr == "@daily" {
			// Descriptors are supported by the standard parser.
			assert.NoError(t, err, expr)
			continue
		}
		assert.Error(t, err, expr)
	}
}

func TestNormalizeScheduleTimezone(t *testing.T) {
	tz, err := NormalizeScheduleTimezone("")
	require.NoError(t, err)
	assert.Equal(t, "UTC", tz)
	_, err = NormalizeScheduleTimezone("Mars/Olympus")
	assert.Error(t, err)
}

func TestValidateSchedulePrompt(t *testing.T) {
	assert.Error(t, ValidateSchedulePrompt("   "))
	assert.NoError(t, ValidateSchedulePrompt("brief me"))
	assert.Error(t, ValidateSchedulePrompt(string(make([]byte, MaxSchedulePrompt+1))))
	// The limit counts characters, not bytes: 8000 CJK characters are fine.
	assert.NoError(t, ValidateSchedulePrompt(strings.Repeat("汉", MaxSchedulePrompt)))
	assert.Error(t, ValidateSchedulePrompt(strings.Repeat("汉", MaxSchedulePrompt+1)))
}

// On the fall-back day 01:30 happens twice. The entry fires at the first
// (daylight) occurrence; the next run skips the repeated wall time rather than
// firing again an hour later.
func TestNextScheduleRunAfterSkipsTheRepeatedFallBackWallTime(t *testing.T) {
	prev := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC) // 01:30 EDT
	after := prev.Add(time.Second)

	// Without the previous occurrence, robfig names the EST duplicate.
	plain, err := NextScheduleRun("30 1 * * *", "America/New_York", after)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 11, 1, 6, 30, 0, 0, time.UTC), plain)

	next, err := NextScheduleRunAfter("30 1 * * *", "America/New_York", after, &prev)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 11, 2, 6, 30, 0, 0, time.UTC), next, "the next day's 01:30 EST")

	// A nil previous behaves like NextScheduleRun.
	same, err := NextScheduleRunAfter("30 1 * * *", "America/New_York", after, nil)
	require.NoError(t, err)
	assert.Equal(t, plain, same)
}

// A standard expression that parses but can never match (February 30) is
// refused instead of being stored with no next run.
func TestExpressionsThatNeverFireAreRefused(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, err := NextScheduleRun("0 0 30 2 *", "UTC", now)
	assert.ErrorContains(t, err, "never fires")
	_, err = ScheduleNextRuns("0 0 30 2 *", "UTC", now, 2)
	assert.ErrorContains(t, err, "never fires")
	_, _, err = ValidateScheduleWrite("brief me", "0 0 30 2 *", "UTC", now)
	assert.ErrorContains(t, err, "never fires")
}

func TestValidateScheduleWriteSharesTheRules(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tz, next, err := ValidateScheduleWrite("brief me", "0 9 * * *", "Asia/Shanghai", now)
	require.NoError(t, err)
	assert.Equal(t, "Asia/Shanghai", tz)
	assert.Equal(t, time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC), next)

	// The zone is required, and only the write path enforces that.
	_, _, err = ValidateScheduleWrite("x", "0 9 * * *", " ", now)
	assert.ErrorContains(t, err, "timezone")
	_, _, err = ValidateScheduleWrite("  ", "0 9 * * *", "UTC", now)
	assert.Error(t, err)
	_, _, err = ValidateScheduleWrite("x", "not a cron", "UTC", now)
	assert.Error(t, err)
}

func TestScheduleSpacing(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	assert.False(t, ScheduleSpacingOK(now, now.Add(30*time.Second)), "faster than a minute")
	assert.True(t, ScheduleSpacingOK(now, now.Add(time.Minute)), "exactly a minute is allowed")
	assert.True(t, ScheduleSpacingOK(now, now.Add(2*time.Minute)))
	assert.NoError(t, ValidateScheduleCadence("* * * * *", "UTC", now), "every minute is the finest standard cron")
}
