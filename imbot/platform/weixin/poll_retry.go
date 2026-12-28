package weixin

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

const (
	// DefaultPollRetryBase is the wait after the first failed getupdates.
	// Each further failure in a row doubles it, up to DefaultPollRetryMax.
	DefaultPollRetryBase = time.Second
	// DefaultPollRetryMax caps the wait between failed getupdates.
	DefaultPollRetryMax = 30 * time.Second
	// pollFailureThreshold is how many failed getupdates in a row put the
	// failure in the bot status and send an error event. One reset is
	// routine on a long-poll; three in a row (about 7s of retries) is not.
	pollFailureThreshold = 3
	// pollErrorPrefix starts the status error pollFailed sets.
	pollErrorPrefix = "cannot reach Weixin:"
)

// A failed poll needs no connection cleanup here: the weixin SDK (since
// tingly-dev/weixin#12) sends through its own transport and closes its idle
// keep-alive connections itself after a request fails on the connection, so
// the next poll or reply dials afresh instead of reusing one over the broken
// path.

// pollRetryDelay returns the wait before the next getupdates after the
// failures-th failure in a row: base doubled per failure and capped at max,
// with "equal jitter" (a random point in the upper half) so many bots that
// lost the same network do not retry in lockstep.
func pollRetryDelay(failures int, base, max time.Duration) time.Duration {
	if failures < 1 {
		failures = 1
	}
	d := base
	for i := 1; i < failures && d < max; i++ {
		d *= 2
	}
	if d > max {
		d = max
	}
	half := d / 2
	if half <= 0 {
		return d
	}
	return half + rand.N(half+1)
}

// pollHealth tracks failed getupdates in a row for the poll loop.
type pollHealth struct {
	failures int
	since    time.Time
}

// pollFailed records a failed getupdates and returns how long to wait before
// the next one. It logs every failure and, from pollFailureThreshold failures
// in a row on, keeps the bot status error up to date (the bot stays
// connected: the loop keeps retrying).
func (b *Bot) pollFailed(h *pollHealth, err error) time.Duration {
	h.failures++
	if h.failures == 1 {
		h.since = time.Now()
	}
	delay := pollRetryDelay(h.failures, b.pollRetryBase, b.pollRetryMax)
	// One failed poll is routine on a long-poll; it is an error once it
	// reaches the threshold.
	logf := b.Logger().Warn
	if h.failures >= pollFailureThreshold {
		logf = b.Logger().Error
	}
	logf("Failed to get updates (failure %d in a row, retrying in %v): %v",
		h.failures, delay.Round(time.Millisecond), err)

	if h.failures >= pollFailureThreshold {
		msg := fmt.Sprintf("%s %d failed polls since %s, retrying: %v",
			pollErrorPrefix, h.failures, h.since.Format(time.RFC3339), err)
		b.SetError(errors.New(msg))
		if h.failures == pollFailureThreshold {
			b.EmitError(core.NewBotError(core.ErrConnectionFailed, msg, true))
		}
	}
	return delay
}

// pollSucceeded ends a run of failures: it clears the status error set by
// pollFailed and logs how long the outage lasted.
func (b *Bot) pollSucceeded(h *pollHealth) {
	if h.failures == 0 {
		return
	}
	// Clear only our own error, not one another path recorded meanwhile.
	if h.failures >= pollFailureThreshold && strings.HasPrefix(b.Status().Error, pollErrorPrefix) {
		b.ClearError()
	}
	b.Logger().Info("Weixin polling recovered after %d failed polls (%v)",
		h.failures, time.Since(h.since).Round(time.Second))
	*h = pollHealth{}
}
