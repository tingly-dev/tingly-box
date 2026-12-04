package bot

import (
	"context"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/commands"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// Default abuse limits. A chat's sender may send at most burst messages in a
// row; the bucket then refills one message every refill, so a sustained flood
// settles at one message per refill instead of reaching the model unbounded.
// The values are deliberately generous for normal conversation: a human
// typing a handful of messages never sees the limit, while a script looping
// over the bot does.
const (
	DefaultTriggerBurst  = 20
	DefaultTriggerRefill = 2 * time.Second
	// DefaultDenialNoticeWindow is how often one sender is told about the same
	// implicit denial (an ordinary message that is refused). Without it, a
	// member flooding a group that does not accept their messages would be
	// answered every time — noise that also advertises what the bot can do to
	// someone who may not use it. Explicit commands and buttons are answered
	// every time so a deliberate retry never looks broken.
	DefaultDenialNoticeWindow = time.Minute
)

type triggerBucket struct {
	tokens float64
	last   time.Time
}

// RateLimiter bounds how often one sender's messages reach a bot, and how
// often the same denial is explained to them. Both are keyed by an opaque
// string the caller builds (bot + chat + actor, optionally + action), so one
// chat's flood never throttles another.
//
// A nil *RateLimiter allows everything, which keeps hosts without an access
// policy (and unit tests) unchanged.
type RateLimiter struct {
	mu              sync.Mutex
	burst           float64
	refillPerSecond float64
	noticeWindow    time.Duration
	now             func() time.Time
	buckets         map[string]*triggerBucket
	noticed         map[string]time.Time
	lastSweep       time.Time
}

// NewRateLimiter returns a limiter allowing burst messages at once and
// refilling one message every refill. noticeWindow bounds how often the same
// denial key is explained; zero or less disables that throttle. A nil return
// from a nil receiver is not possible; callers get a usable limiter.
func NewRateLimiter(burst int, refill, noticeWindow time.Duration) *RateLimiter {
	if burst < 1 {
		burst = 1
	}
	refillSeconds := refill.Seconds()
	if refillSeconds <= 0 {
		refillSeconds = 1
	}
	return &RateLimiter{
		burst:           float64(burst),
		refillPerSecond: 1 / refillSeconds,
		noticeWindow:    noticeWindow,
		now:             time.Now,
		buckets:         make(map[string]*triggerBucket),
		noticed:         make(map[string]time.Time),
	}
}

// Allow reports whether key may trigger one more message now.
func (r *RateLimiter) Allow(key string) bool {
	if r == nil {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	r.sweepLocked(now)
	b := r.buckets[key]
	if b == nil {
		b = &triggerBucket{tokens: r.burst, last: now}
		r.buckets[key] = b
	}
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = math.Min(r.burst, b.tokens+elapsed*r.refillPerSecond)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// NotifyOnce reports whether key should be told now. The first call in each
// noticeWindow is true, later ones are false.
func (r *RateLimiter) NotifyOnce(key string) bool {
	if r == nil || r.noticeWindow <= 0 {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	// Denied messages are claimed by the gate and never reach Allow, so this
	// path must sweep too or a denial flood grows the map without bound.
	r.sweepLocked(now)
	if last, ok := r.noticed[key]; ok && now.Sub(last) < r.noticeWindow {
		return false
	}
	r.noticed[key] = now
	return true
}

// sweepLocked drops buckets and notices that have been idle long enough to be
// indistinguishable from a fresh key, so a long-running bot does not grow a
// map entry per sender forever.
func (r *RateLimiter) sweepLocked(now time.Time) {
	if !r.lastSweep.IsZero() && now.Sub(r.lastSweep) < 10*r.noticeWindow && now.Sub(r.lastSweep) < time.Minute {
		return
	}
	r.lastSweep = now
	idle := time.Hour
	for key, b := range r.buckets {
		if now.Sub(b.last) > idle {
			delete(r.buckets, key)
		}
	}
	if r.noticeWindow <= 0 {
		return
	}
	for key, seen := range r.noticed {
		if now.Sub(seen) > r.noticeWindow {
			delete(r.noticed, key)
		}
	}
}

// TriggerRateLimit is an OnMessage handler that runs after the authorization
// gate and after the prompt router: anything it sees was authorized and is not
// an answer to a pending prompt (the prompt router claimed those first), so a
// message it refuses costs the bot nothing and cannot hang a prompt. It counts
// text and media, not button presses — navigating a folder list or answering a
// card is cheap, and throttling it would break the interaction rather than
// protect anything.
//
// Safety valves are never throttled: /stop must always reach the session, and
// /pair must not be swallowed after a few retries.
func TriggerRateLimit(mgr *imbot.Manager, limiter *RateLimiter) OnMessage {
	return func(msg imbot.Message, platform imbot.Platform, botUUID string) bool {
		if limiter == nil || msg.IsCallback() {
			return false
		}
		if cmd, ok := imbot.ParseSlashCommand(msg.GetText(), msg.IsGroupMessage()); ok {
			switch commands.Canonical(cmd.Name) {
			case "stop", "pair", "bind":
				return false
			}
		}
		chatID := msg.GetReplyTarget()
		actorID := strings.TrimSpace(msg.Sender.ID)
		if chatID == "" || actorID == "" {
			return false
		}
		key := botUUID + "\x00" + chatID + "\x00" + actorID
		if limiter.Allow(key) {
			return false
		}
		logrus.WithFields(logrus.Fields{
			"event":    "bot.trigger.rate_limited",
			"bot_uuid": botUUID,
			"platform": string(platform),
			"chat_id":  chatID,
			"actor_id": actorID,
			"group":    msg.IsGroupMessage(),
		}).Warn("bot trigger rate limited")
		// One refusal per window, not one per dropped message: otherwise a
		// flood turns the limiter into an outbound flood of its own.
		if !limiter.NotifyOnce("ratellimit\x00" + key) {
			return true
		}
		if mgr == nil {
			return true
		}
		bot := mgr.GetBot(botUUID, platform)
		if bot == nil {
			return true
		}
		opts := &imbot.SendMessageOptions{Text: msgcat.Text(msgcat.KeyChatTooManyMessages)}
		ForwardReplyContext(opts, msg)
		_, _ = bot.SendMessage(context.Background(), chatID, opts)
		return true
	}
}
