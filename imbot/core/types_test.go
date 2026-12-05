package core

import (
	"testing"
)

func TestPlatformConstants(t *testing.T) {
	tests := []struct {
		name     string
		platform Platform
		want     string
	}{
		{"WhatsApp", PlatformWhatsApp, "whatsapp"},
		{"Telegram", PlatformTelegram, "telegram"},
		{"Discord", PlatformDiscord, "discord"},
		{"Slack", PlatformSlack, "slack"},
		{"GoogleChat", PlatformGoogleChat, "googlechat"},
		{"Signal", PlatformSignal, "signal"},
		{"BlueBubbles", PlatformBlueBubbles, "bluebubbles"},
		{"Feishu", PlatformFeishu, "feishu"},
		{"Tingly", PlatformTingly, "tingly"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(tt.platform); got != tt.want {
				t.Errorf("Platform = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestChatTypeConstants(t *testing.T) {
	tests := []struct {
		name     string
		chatType ChatType
		want     string
	}{
		{"Direct", ChatTypeDirect, "direct"},
		{"Group", ChatTypeGroup, "group"},
		{"Channel", ChatTypeChannel, "channel"},
		{"Thread", ChatTypeThread, "thread"},
		{"Unknown", ChatTypeUnknown, "unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(tt.chatType); got != tt.want {
				t.Errorf("ChatType = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseModeConstants(t *testing.T) {
	tests := []struct {
		name      string
		parseMode ParseMode
		want      string
	}{
		{"Markdown", ParseModeMarkdown, "markdown"},
		{"MarkdownLegacy", ParseModeMarkdownLegacy, "markdown_legacy"},
		{"HTML", ParseModeHTML, "html"},
		{"None", ParseModeNone, "none"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(tt.parseMode); got != tt.want {
				t.Errorf("ParseMode = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestErrorCodeConstants(t *testing.T) {
	tests := []struct {
		name string
		code ErrorCode
		want string
	}{
		{"AuthFailed", ErrAuthFailed, "AUTH_FAILED"},
		{"ConnectionFailed", ErrConnectionFailed, "CONNECTION_FAILED"},
		{"RateLimited", ErrRateLimited, "RATE_LIMITED"},
		{"MessageTooLong", ErrMessageTooLong, "MESSAGE_TOO_LONG"},
		{"InvalidTarget", ErrInvalidTarget, "INVALID_TARGET"},
		{"MediaNotSupported", ErrMediaNotSupported, "MEDIA_NOT_SUPPORTED"},
		{"PlatformError", ErrPlatformError, "PLATFORM_ERROR"},
		{"Timeout", ErrTimeout, "TIMEOUT"},
		{"Unknown", ErrUnknown, "UNKNOWN"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(tt.code); got != tt.want {
				t.Errorf("ErrorCode = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIsValidPlatform(t *testing.T) {
	tests := []struct {
		name     string
		platform string
		want     bool
	}{
		{"Valid WhatsApp", "whatsapp", true},
		{"Valid Telegram", "telegram", true},
		{"Valid Discord", "discord", true},
		{"Valid Slack", "slack", true},
		{"Invalid", "invalid", false},
		{"Empty", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsValidPlatform(tt.platform); got != tt.want {
				t.Errorf("IsValidPlatform(%v) = %v, want %v", tt.platform, got, tt.want)
			}
		})
	}
}

func TestGetPlatformName(t *testing.T) {
	tests := []struct {
		name     string
		platform Platform
		want     string
	}{
		{"WhatsApp", PlatformWhatsApp, "WhatsApp"},
		{"Telegram", PlatformTelegram, "Telegram"},
		{"Discord", PlatformDiscord, "Discord"},
		{"Slack", PlatformSlack, "Slack"},
		{"Google Chat", PlatformGoogleChat, "Google Chat"},
		{"Signal", PlatformSignal, "Signal"},
		{"BlueBubbles", PlatformBlueBubbles, "BlueBubbles (iMessage)"},
		{"Feishu", PlatformFeishu, "Feishu"},
		{"Tingly", PlatformTingly, "Tingly"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := GetPlatformName(tt.platform); got != tt.want {
				t.Errorf("GetPlatformName(%v) = %v, want %v", tt.platform, got, tt.want)
			}
		})
	}
}

func TestNewPlatformInfo(t *testing.T) {
	platform := PlatformTelegram
	name := "Telegram Bot"

	info := NewPlatformInfo(platform, name)

	if info.ID != platform {
		t.Errorf("ID = %v, want %v", info.ID, platform)
	}

	if info.Name != name {
		t.Errorf("Name = %v, want %v", info.Name, name)
	}

	if info.Capabilities == nil {
		t.Error("Capabilities should not be nil")
	}
}

func TestPlatformCapabilities(t *testing.T) {
	tests := []struct {
		name                  string
		platform              Platform
		wantChatTypes         int
		wantFeatures          int
		wantTextLimit         int
		wantSupportsReactions bool
	}{
		{
			name:                  "Telegram",
			platform:              PlatformTelegram,
			wantChatTypes:         4,
			wantFeatures:          9, // reactions, edit, delete, threads, polls, nativeCommands, inlineKeyboards, callbackQueries, messageEditing
			wantTextLimit:         4096,
			wantSupportsReactions: true,
		},
		{
			name:                  "Discord",
			platform:              PlatformDiscord,
			wantChatTypes:         4,
			wantFeatures:          7, // reactions, edit, delete, threads, nativeCommands, mentions, messageEditing ("components" removed: never rendered, see platforms.go)
			wantTextLimit:         2000,
			wantSupportsReactions: true,
		},
		{
			name:                  "Slack",
			platform:              PlatformSlack,
			wantChatTypes:         4,
			wantFeatures:          6, // reactions, edit, delete, threads, mentions, messageEditing ("blockKit" removed: never rendered, see platforms.go)
			wantTextLimit:         40000,
			wantSupportsReactions: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			caps := GetPlatformCapabilities(tt.platform)

			if len(caps.ChatTypes) != tt.wantChatTypes {
				t.Errorf("ChatTypes length = %v, want %v", len(caps.ChatTypes), tt.wantChatTypes)
			}

			if len(caps.Features) != tt.wantFeatures {
				t.Errorf("Features length = %v, want %v", len(caps.Features), tt.wantFeatures)
			}

			if caps.TextLimit != tt.wantTextLimit {
				t.Errorf("TextLimit = %v, want %v", caps.TextLimit, tt.wantTextLimit)
			}

			if got := caps.SupportsFeature("reactions"); got != tt.wantSupportsReactions {
				t.Errorf("SupportsFeature(reactions) = %v, want %v", got, tt.wantSupportsReactions)
			}
		})
	}
}

// TestSupportsInteractionMatchesRenderingPlatforms pins the set of platforms
// whose SendMessage implementation actually renders core.ActionSet into
// clickable controls, plus handles the resulting inbound callback. This
// package cannot import platform code to check that directly (core imports
// no platform package — see imbot/README.md), so this test is a manual
// cross-check: verify it by hand against the platform code whenever this
// list changes.
//
// Background: core/platforms.go used to declare "components"/"blockKit" for
// Discord/Slack even though neither platform's SendMessage reads
// opts.Actions and neither has inbound interaction-click handling. Because
// SupportsInteraction() derives from these flags, imprompter.go believed the
// platform could show a keyboard and skipped appending its text-fallback
// instructions — so a permission/AskUserQuestion prompt on Discord or Slack
// rendered as plain text with no way to answer it at all, worse than
// platforms that correctly declare no interaction support. Do not re-add a
// platform to the true side below without shipping button rendering AND
// inbound callback handling for it in the same change.
func TestSupportsInteractionMatchesRenderingPlatforms(t *testing.T) {
	rendersButtons := []Platform{PlatformTelegram, PlatformFeishu, PlatformLark, PlatformTingly}
	for _, p := range rendersButtons {
		if !GetPlatformCapabilities(p).SupportsInteraction() {
			t.Errorf("%s should declare interaction support", p)
		}
	}

	textOnly := []Platform{PlatformDiscord, PlatformSlack, PlatformDingTalk, PlatformWeixin, PlatformWecom, PlatformWhatsApp}
	for _, p := range textOnly {
		if GetPlatformCapabilities(p).SupportsInteraction() {
			t.Errorf("%s claims interaction support but never renders buttons or handles clicks; this makes prompts unanswerable, see test doc comment", p)
		}
	}
}

func TestBotStatus_IsHealthy(t *testing.T) {
	tests := []struct {
		name   string
		status BotStatus
		want   bool
	}{
		{
			name: "All healthy",
			status: BotStatus{
				Connected:     true,
				Authenticated: true,
				Ready:         true,
				Error:         "",
			},
			want: true,
		},
		{
			name: "Not connected",
			status: BotStatus{
				Connected:     false,
				Authenticated: true,
				Ready:         true,
			},
			want: false,
		},
		{
			name: "Has error",
			status: BotStatus{
				Connected:     true,
				Authenticated: true,
				Ready:         true,
				Error:         "connection error",
			},
			want: false,
		},
		{
			name: "Not ready",
			status: BotStatus{
				Connected:     true,
				Authenticated: true,
				Ready:         false,
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.status.IsHealthy(); got != tt.want {
				t.Errorf("BotStatus.IsHealthy() = %v, want %v", got, tt.want)
			}
		})
	}
}
