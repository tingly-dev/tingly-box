package project

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A file delivery gets the longer file budget, not the 30 s a text message
// gets: the upload before the send (WeChat's CDN POST with its retries) ran
// out of 30 s on an ordinary PNG and the chat never got it.
func TestRelayGivesAFileTheFileBudget(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { return nil })
	main := mainThread(t, f.store, f.project.ID)
	require.NoError(t, f.store.UpsertChannelBinding(&db.ChannelBinding{Platform: "weixin", ChatID: "u@im.wechat", ChatTitle: "u", ThreadID: main, TargetProjectID: f.project.ID}))
	sink := newFakeSink()
	relay := NewRelay(f.store, sink)
	thread, err := f.store.GetThread(main)
	require.NoError(t, err)

	relay.File(*thread, filepath.Join(t.TempDir(), "happy-puppy.png"), Attachment{Name: "happy-puppy.png", Type: "image/png"}, "a puppy")
	require.Eventually(t, func() bool { return len(sink.sentFiles()) == 1 }, 5*time.Second, 10*time.Millisecond)

	sink.mu.Lock()
	budget := sink.fileBudget
	sink.mu.Unlock()
	assert.Greater(t, budget, relaySendTimeout, "file send ran under the text-message deadline")
	assert.LessOrEqual(t, budget, relayFileSendTimeout)
}
