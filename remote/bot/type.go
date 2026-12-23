package bot

import (
	"context"

	"github.com/tingly-dev/tingly-box/imbot"
)

// SettingsStore is the read surface the bot lifecycle needs from the settings
// store. It returns remote-owned BotSetting values; the host bridges its own
// persistence type onto this interface (see the host's remotehost package).
type SettingsStore interface {
	// GetSettingsByUUID returns the settings record for a bot.
	GetSettingsByUUID(uuid string) (BotSetting, error)
	// ListEnabledSettings returns all enabled settings records.
	ListEnabledSettings() ([]BotSetting, error)
}

// runningBot tracks a running bot instance
type runningBot struct {
	cancel   context.CancelFunc
	stopped  bool          // marker to indicate if the bot is being stopped
	doneChan chan struct{} // closed when the goroutine finishes
	bot      imbot.Bot     // the platform bot once connected; guarded by Manager.mu
	// mounts names the consumers the bot was started with, in dispatch
	// order. Consumers are attached once at start, so Sync compares this with
	// the current mounts and restarts the bot when they differ.
	mounts string
}
