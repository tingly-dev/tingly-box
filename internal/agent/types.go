package agent

import aiagent "github.com/tingly-dev/tingly-box/ai/agent"

// ApplyAgentRequest identifies the agent to configure and optional routing changes.
// Supplying both Provider (a UUID) and Model also updates the routing rules.
type ApplyAgentRequest struct {
	AgentType         aiagent.AgentType
	Provider          string
	Model             string
	Unified           bool // Deprecated and ignored. Claude Code uses rule slots.
	InstallStatusLine bool // Claude Code only
}

// ApplyAgentResult represents the result of applying agent configuration
type ApplyAgentResult struct {
	// Success indicates whether the operation completed successfully
	Success bool

	// AgentType is the type of agent that was configured
	AgentType aiagent.AgentType

	// ProviderName is the name of the provider that was selected
	ProviderName string

	// ProviderUUID is the UUID of the provider that was selected
	ProviderUUID string

	// Model is the model name that was selected
	Model string

	// ConfigFiles lists the files that were created or updated
	ConfigFiles []string

	// BackupPaths lists the paths to backup files created
	BackupPaths []string

	// RulesCreated indicates how many new routing rules were created
	RulesCreated int

	// RulesUpdated indicates how many existing routing rules were updated
	RulesUpdated int

	// Warnings records non-fatal issues such as a failed routing rule update.
	Warnings []string

	// Message contains a human-readable result message
	Message string
}

// RestoreAgentRequest represents a request to restore agent configuration
// from the most recent on-disk backup.
type RestoreAgentRequest struct {
	// AgentType is the type of agent to restore (required)
	AgentType aiagent.AgentType
}

// RestoreAgentResult represents the result of restoring agent configuration.
type RestoreAgentResult struct {
	// Success is true only when every relevant config file was restored
	// without error.
	Success bool

	// AgentType is the type of agent that was restored.
	AgentType aiagent.AgentType

	// RestoredFiles lists "<original> <- <backup>" entries for files that
	// were successfully restored.
	RestoredFiles []string

	// PreRestoreBackups lists the safety snapshots taken of each live file
	// before the restore overwrote it.
	PreRestoreBackups []string

	// Failures lists per-file error messages, e.g. "no backup found".
	// Non-empty Failures with empty RestoredFiles means Success == false.
	Failures []string

	// Message is a human-readable summary suitable for CLI output.
	Message string
}
