package model

// ClaudeSettingsPayload contains the generated environment. Existing settings
// remain dynamic so the merge preserves keys and values owned by the user.
type ClaudeSettingsPayload struct {
	Env map[string]string `json:"env"`
}

type ClaudeCommand struct {
	Command string `json:"command"`
	Type    string `json:"type"`
}

// ClaudeHookEntry describes a single generated command for a matcher.
type ClaudeHookEntry struct {
	Hooks   [1]ClaudeCommand `json:"hooks"`
	Matcher string           `json:"matcher"`
}

type ClaudeOnboarding struct {
	HasCompletedOnboarding bool `json:"hasCompletedOnboarding"`
}
