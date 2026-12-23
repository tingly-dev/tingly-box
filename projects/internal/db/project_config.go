package db

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// A project's config is one wide JSON column (Project.ConfigJSON): settings
// that belong to one project and are read with it, but do not deserve a column
// of their own. Notification preferences are its first section
// (.design/notification-settings.md); later settings — output style details,
// composer behaviour, per-project display choices — can move here without a
// migration, because the column is sparse and every section has a default.
//
// The stored JSON is sparse on purpose: a value equal to its default is not
// written, so a project that never touched a setting follows the built-in value
// (and a later change of a default reaches it). Keys this version does not know
// (a newer version's section, or a kind added later) are kept as they are when
// a save rewrites another part.
//
// Whatever is stored, an unknown or empty value reads as the default; every
// reader goes through ParseProjectConfig (or Project.Notify), never through the
// raw text.

// ProjectConfigVersion is the version written into config_json. It exists so a
// later change of the shape can be migrated; reading is tolerant of any value.
const ProjectConfigVersion = 1

// NotificationKind names what a project can be told about. Each is one row in
// the project's notification settings.
type NotificationKind string

const (
	// NotifyCoordinator: the coordinator's reply ended its turn.
	NotifyCoordinator NotificationKind = "coordinator"
	// NotifyThreads: a thread's turn ended with a new report (its result).
	NotifyThreads NotificationKind = "threads"
	// NotifyNeedsYou: the user is asked something — a question, a decision
	// card, a thread that waits on input.
	NotifyNeedsYou NotificationKind = "needs_you"
	// NotifyPermissions: a permission request waits for the user (an approval
	// card, request_permission); its own switch because approvals arrive far
	// more often in some projects than questions do.
	NotifyPermissions NotificationKind = "permissions"
	// NotifyFailures: a turn ended in an error.
	NotifyFailures NotificationKind = "failures"
)

// NotificationKinds are the kinds in the order the settings show them.
var NotificationKinds = []NotificationKind{NotifyCoordinator, NotifyThreads, NotifyNeedsYou, NotifyPermissions, NotifyFailures}

// NotificationChannel is how the user is told.
type NotificationChannel string

const (
	ChannelBrowser NotificationChannel = "browser"
	ChannelIM      NotificationChannel = "im"
)

// NotificationChannels are the channels, in the order the settings show them.
var NotificationChannels = []NotificationChannel{ChannelBrowser, ChannelIM}

// ChannelSwitches is one kind's two switches.
type ChannelSwitches struct {
	Browser bool `json:"browser"`
	IM      bool `json:"im"`
}

// On is the switch of one channel; a channel this version does not know is
// off.
func (c ChannelSwitches) On(channel NotificationChannel) bool {
	switch channel {
	case ChannelBrowser:
		return c.Browser
	case ChannelIM:
		return c.IM
	}
	return false
}

// Notifications says, per kind, which channels tell the user. Every cell is on
// by default: that is what every project did before the setting existed.
type Notifications struct {
	Coordinator ChannelSwitches `json:"coordinator"`
	Threads     ChannelSwitches `json:"threads"`
	NeedsYou    ChannelSwitches `json:"needs_you"`
	Permissions ChannelSwitches `json:"permissions"`
	Failures    ChannelSwitches `json:"failures"`
}

// DefaultNotifications is every kind on both channels.
func DefaultNotifications() Notifications {
	all := ChannelSwitches{Browser: true, IM: true}
	return Notifications{Coordinator: all, Threads: all, NeedsYou: all, Permissions: all, Failures: all}
}

// Channels returns one kind's switches; false for a kind this version does not
// know.
func (n Notifications) Channels(kind NotificationKind) (ChannelSwitches, bool) {
	switch kind {
	case NotifyCoordinator:
		return n.Coordinator, true
	case NotifyThreads:
		return n.Threads, true
	case NotifyNeedsYou:
		return n.NeedsYou, true
	case NotifyPermissions:
		return n.Permissions, true
	case NotifyFailures:
		return n.Failures, true
	}
	return ChannelSwitches{}, false
}

// Enabled reports whether a kind tells the user on a channel; a kind or
// channel this version does not know is off (nothing could send it anyway).
func (n Notifications) Enabled(kind NotificationKind, channel NotificationChannel) bool {
	switches, ok := n.Channels(kind)
	if !ok {
		return false
	}
	switch channel {
	case ChannelBrowser:
		return switches.Browser
	case ChannelIM:
		return switches.IM
	}
	return false
}

// Set writes one switch; a kind or channel this version does not know is
// ignored.
func (n *Notifications) Set(kind NotificationKind, channel NotificationChannel, on bool) {
	var channels *ChannelSwitches
	switch kind {
	case NotifyCoordinator:
		channels = &n.Coordinator
	case NotifyThreads:
		channels = &n.Threads
	case NotifyNeedsYou:
		channels = &n.NeedsYou
	case NotifyPermissions:
		channels = &n.Permissions
	case NotifyFailures:
		channels = &n.Failures
	default:
		return
	}
	switch channel {
	case ChannelBrowser:
		channels.Browser = on
	case ChannelIM:
		channels.IM = on
	}
}

// ProjectConfig is a project's config as the API and the app see it: every
// setting present, with the defaults applied. It is never the stored text;
// see Project.ConfigJSON.
type ProjectConfig struct {
	Notifications Notifications `json:"notifications"`
	// ProjectFiles turns on the Project files tab: reading the project's
	// directories from the app (.design/project-files-tab.md). Off by default,
	// so nothing on disk is served until the user asks for it.
	ProjectFiles bool `json:"project_files"`
}

// DefaultProjectConfig is the config of a project that never set one.
func DefaultProjectConfig() ProjectConfig {
	return ProjectConfig{Notifications: DefaultNotifications()}
}

// ParseProjectConfig reads stored config JSON into effective values. Text that
// is empty or not JSON reads as the defaults; a value of the wrong type is
// ignored for that cell only.
func ParseProjectConfig(raw string) ProjectConfig {
	n := DefaultNotifications()
	var stored struct {
		Notifications map[string]map[string]bool `json:"notifications"`
		ProjectFiles  *bool                      `json:"project_files"`
	}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &stored)
	}
	for kind, channels := range stored.Notifications {
		for channel, on := range channels {
			n.Set(NotificationKind(kind), NotificationChannel(channel), on)
		}
	}
	return ProjectConfig{Notifications: n, ProjectFiles: stored.ProjectFiles != nil && *stored.ProjectFiles}
}

// ProjectFilesOn reports whether the project's directories may be read from
// the app (the Project files tab).
func (p *Project) ProjectFilesOn() bool {
	return ParseProjectConfig(p.ConfigJSON).ProjectFiles
}

// Notify reports whether the project tells the user about kind on channel.
// It is the one question the browser engine's server-side counterpart (the IM
// relay) asks; a project with no config says yes to everything, which is what
// it did before the setting existed.
func (p *Project) Notify(kind NotificationKind, channel NotificationChannel) bool {
	return ParseProjectConfig(p.ConfigJSON).Notifications.Enabled(kind, channel)
}

// ConfigPatch is the config part of a project's PATCH: the settings it names
// are changed, everything else is kept. It is also where a config request is
// validated: a key this version does not know is an error rather than a silent
// no-op, so a typo in a setting's name is caught.
type ConfigPatch struct {
	Notifications *NotificationPatch `json:"notifications,omitempty"`
	ProjectFiles  *bool              `json:"project_files,omitempty"`
}

// NotificationPatch changes the switches it names.
type NotificationPatch struct {
	Coordinator *ChannelPatch `json:"coordinator,omitempty"`
	Threads     *ChannelPatch `json:"threads,omitempty"`
	NeedsYou    *ChannelPatch `json:"needs_you,omitempty"`
	Permissions *ChannelPatch `json:"permissions,omitempty"`
	Failures    *ChannelPatch `json:"failures,omitempty"`
}

// ChannelPatch changes the channel switches it names.
type ChannelPatch struct {
	Browser *bool `json:"browser,omitempty"`
	IM      *bool `json:"im,omitempty"`
}

// UnmarshalJSON decodes a config patch and refuses keys this version does not
// know (the setting itself, a kind, or a channel), so the client cannot save a
// name the server would silently drop. A type error (a string for a switch)
// fails here too.
func (p *ConfigPatch) UnmarshalJSON(b []byte) error {
	type plain ConfigPatch
	var v plain
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		return fmt.Errorf("config must be an object")
	}
	for key := range top {
		if key != "notifications" && key != "project_files" {
			return fmt.Errorf("unknown config setting %q", key)
		}
	}
	if raw, ok := top["notifications"]; ok && !isNull(raw) {
		var kinds map[string]json.RawMessage
		if err := json.Unmarshal(raw, &kinds); err != nil {
			return fmt.Errorf("notifications must be an object")
		}
		for kind, rawChannels := range kinds {
			if _, known := DefaultNotifications().Channels(NotificationKind(kind)); !known {
				return fmt.Errorf("unknown notification kind %q", kind)
			}
			if isNull(rawChannels) {
				continue
			}
			var channels map[string]json.RawMessage
			if err := json.Unmarshal(rawChannels, &channels); err != nil {
				return fmt.Errorf("notification kind %q must be an object", kind)
			}
			for channel := range channels {
				switch NotificationChannel(channel) {
				case ChannelBrowser, ChannelIM:
				default:
					return fmt.Errorf("unknown notification channel %q", channel)
				}
			}
		}
	}
	*p = ConfigPatch(v)
	return nil
}

// ApplyConfig writes a validated patch over a project's stored config and
// returns the new config_json. raw is the project's current text (empty for a
// project that has none). The result is sparse — only values that differ from
// the defaults are written — and keeps every key this version does not know,
// so a save never drops a newer version's settings.
func ApplyConfig(raw string, patch ConfigPatch) (string, error) {
	cfg := ParseProjectConfig(raw)
	n := cfg.Notifications
	if patch.ProjectFiles != nil {
		cfg.ProjectFiles = *patch.ProjectFiles
	}
	if p := patch.Notifications; p != nil {
		for _, item := range []struct {
			kind     NotificationKind
			channels *ChannelPatch
		}{
			{NotifyCoordinator, p.Coordinator},
			{NotifyThreads, p.Threads},
			{NotifyNeedsYou, p.NeedsYou},
			{NotifyPermissions, p.Permissions},
			{NotifyFailures, p.Failures},
		} {
			if item.channels == nil {
				continue
			}
			if item.channels.Browser != nil {
				n.Set(item.kind, ChannelBrowser, *item.channels.Browser)
			}
			if item.channels.IM != nil {
				n.Set(item.kind, ChannelIM, *item.channels.IM)
			}
		}
	}
	return encodeConfig(raw, n, cfg.ProjectFiles)
}

// encodeConfig is ApplyConfig's writer: it keeps the stored object as it is
// except for the settings it knows, which it writes only when they differ from
// the default, and the version it stamps.
func encodeConfig(raw string, n Notifications, projectFiles bool) (string, error) {
	top := map[string]json.RawMessage{}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &top); err != nil {
			// Unreadable text is replaced rather than blocking every save.
			top = map[string]json.RawMessage{}
		}
	}
	kinds := map[string]json.RawMessage{}
	if stored, ok := top["notifications"]; ok && !isNull(stored) {
		if err := json.Unmarshal(stored, &kinds); err != nil {
			kinds = map[string]json.RawMessage{}
		}
	}
	defaults := DefaultNotifications()
	for _, kind := range NotificationKinds {
		channels := map[string]json.RawMessage{}
		if stored, ok := kinds[string(kind)]; ok && !isNull(stored) {
			if err := json.Unmarshal(stored, &channels); err != nil {
				channels = map[string]json.RawMessage{}
			}
		}
		current, _ := n.Channels(kind)
		want, _ := defaults.Channels(kind)
		for _, channel := range NotificationChannels {
			on := current.On(channel)
			switch {
			case on == want.On(channel):
				delete(channels, string(channel))
			case on:
				channels[string(channel)] = json.RawMessage("true")
			default:
				channels[string(channel)] = json.RawMessage("false")
			}
		}
		if len(channels) == 0 {
			delete(kinds, string(kind))
			continue
		}
		b, err := json.Marshal(channels)
		if err != nil {
			return "", err
		}
		kinds[string(kind)] = b
	}
	if len(kinds) == 0 {
		delete(top, "notifications")
	} else {
		b, err := json.Marshal(kinds)
		if err != nil {
			return "", err
		}
		top["notifications"] = b
	}
	if projectFiles {
		top["project_files"] = json.RawMessage("true")
	} else {
		delete(top, "project_files")
	}
	top["v"] = json.RawMessage(strconv.Itoa(ProjectConfigVersion))
	b, err := json.Marshal(top)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func isNull(raw json.RawMessage) bool {
	return strings.TrimSpace(string(raw)) == "null"
}

// ConfigWithoutGrants is raw with the settings that are granted per project
// switched off: project_files, which lets the project's directories be read
// from the web. A fork and a project made from the defaults start without it
// (like github_auto and auto-start); everything else, the notification
// switches and keys this version does not know, is kept as it is.
func ConfigWithoutGrants(raw string) string {
	if !strings.Contains(raw, "project_files") {
		return raw
	}
	off := false
	out, err := ApplyConfig(raw, ConfigPatch{ProjectFiles: &off})
	if err != nil {
		return raw
	}
	return out
}
