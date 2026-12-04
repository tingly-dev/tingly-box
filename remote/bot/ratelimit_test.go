package bot

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRateLimiterRefillsOverTime(t *testing.T) {
	now := time.Unix(1700000000, 0)
	r := NewRateLimiter(2, 10*time.Second, time.Minute)
	r.now = func() time.Time { return now }

	require.True(t, r.Allow("k"))
	require.True(t, r.Allow("k"))
	require.False(t, r.Allow("k"), "burst is spent")

	now = now.Add(5 * time.Second)
	require.False(t, r.Allow("k"), "half a refill is not a whole message")

	now = now.Add(5 * time.Second)
	require.True(t, r.Allow("k"), "one refill admits one message")
	require.False(t, r.Allow("k"))
}

func TestRateLimiterNilAllowsEverything(t *testing.T) {
	var r *RateLimiter
	for i := 0; i < 100; i++ {
		require.True(t, r.Allow("k"))
		require.True(t, r.NotifyOnce("k"))
	}
}

func TestRateLimiterNotifyOnceWindow(t *testing.T) {
	now := time.Unix(1700000000, 0)
	r := NewRateLimiter(20, time.Second, time.Minute)
	r.now = func() time.Time { return now }

	require.True(t, r.NotifyOnce("denial"))
	require.False(t, r.NotifyOnce("denial"))
	now = now.Add(59 * time.Second)
	require.False(t, r.NotifyOnce("denial"))
	now = now.Add(2 * time.Second)
	require.True(t, r.NotifyOnce("denial"), "the window has passed")
}
