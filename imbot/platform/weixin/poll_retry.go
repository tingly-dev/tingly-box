package weixin

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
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
)

// closeIdleConnections drops the idle keep-alive connections the Weixin SDK
// would reuse. The SDK sends every iLink call (getupdates and sendmessage)
// through http.DefaultTransport. After a reset, the other idle connections to
// iLink most likely went over the same broken path (a network change, a NAT
// or middlebox that dropped its state), and reusing one fails the next
// request too. A POST that fails on a reused connection is not retried by
// net/http, so that request, often a reply, is lost. Only idle connections
// are closed; requests in flight are left alone. A var so tests can see it.
var closeIdleConnections = func() {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		t.CloseIdleConnections()
	}
}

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

// isTransportError reports whether err came from the connection (reset, EOF,
// dial or TLS failure, timeout) rather than from an iLink answer.
func isTransportError(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

// pollHealth tracks failed getupdates in a row for the poll loop.
type pollHealth struct {
	failures int
	since    time.Time
}

// failed records a failed getupdates and returns how long to wait before the
// next one. It logs every failure, flushes idle connections after transport
// errors, and once failures pass pollFailureThreshold keeps the bot status
// error up to date (the bot stays connected: the loop keeps retrying).
func (b *Bot) pollFailed(h *pollHealth, err error) time.Duration {
	h.failures++
	if h.failures == 1 {
		h.since = time.Now()
	}
	delay := pollRetryDelay(h.failures, b.pollRetryBase, b.pollRetryMax)
	if isTransportError(err) {
		closeIdleConnections()
	}
	b.Logger().Error("Failed to get updates (failure %d in a row, retrying in %v): %v",
		h.failures, delay.Round(time.Millisecond), err)

	if h.failures >= pollFailureThreshold {
		msg := fmt.Sprintf("cannot reach Weixin: %d failed polls since %s, retrying: %v",
			h.failures, h.since.Format(time.RFC3339), err)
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
	if h.failures >= pollFailureThreshold {
		b.ClearError()
	}
	b.Logger().Info("Weixin polling recovered after %d failed polls (%v)",
		h.failures, time.Since(h.since).Round(time.Second))
	*h = pollHealth{}
}
