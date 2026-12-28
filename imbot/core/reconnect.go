package core

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ReconnectFailureThreshold is how many failed (re)connect attempts in a row
// put the failure in the bot status and send an error event. One dropped
// connection is routine; three failed attempts in a row (some seconds of
// retries) is an outage the user should see.
const ReconnectFailureThreshold = 3

// reconnectErrorPrefix starts the status error ReportReconnecting sets, so
// ReportReconnected clears only that error and not one another path set.
func (b *BaseBot) reconnectErrorPrefix() string {
	return fmt.Sprintf("cannot reach %s:", GetPlatformName(b.config.Platform))
}

// ReportReconnecting records a failed (re)connect attempt that the platform
// SDK is retrying. attempt counts failures in a row from 1; delay is the
// wait before the next try; cause says why. Below the threshold it logs a
// warning. From ReconnectFailureThreshold on it logs an error and keeps the
// status error current. At the threshold it emits one recoverable
// CONNECTION_FAILED error event. The bot stays connected while its SDK
// retries.
func (b *BaseBot) ReportReconnecting(attempt int, delay time.Duration, cause string) {
	b.mu.Lock()
	if attempt <= 1 || b.reconnectSince.IsZero() {
		b.reconnectSince = time.Now()
	}
	since := b.reconnectSince
	b.mu.Unlock()

	logf := b.logger.Warn
	if attempt >= ReconnectFailureThreshold {
		logf = b.logger.Error
	}
	logf("Connection failed (failure %d in a row, retrying in %v): %s", attempt, delay.Round(time.Millisecond), cause)

	if attempt < ReconnectFailureThreshold {
		return
	}
	msg := fmt.Sprintf("%s %d failed attempts since %s, retrying: %s",
		b.reconnectErrorPrefix(), attempt, since.Format(time.RFC3339), cause)
	b.SetError(errors.New(msg))
	if attempt == ReconnectFailureThreshold {
		b.EmitError(NewBotError(ErrConnectionFailed, msg, true))
	}
}

// ReportReconnected ends a run of failed attempts: it clears the status error
// ReportReconnecting set (and no other) and logs how long the outage lasted.
func (b *BaseBot) ReportReconnected(attempts int) {
	b.mu.Lock()
	since := b.reconnectSince
	b.reconnectSince = time.Time{}
	b.mu.Unlock()

	if strings.HasPrefix(b.Status().Error, b.reconnectErrorPrefix()) {
		b.ClearError()
	}
	if since.IsZero() {
		b.logger.Info("Reconnected after %d failed attempts", attempts)
		return
	}
	b.logger.Info("Reconnected after %d failed attempts (%v)", attempts, time.Since(since).Round(time.Second))
}
