package agent

import (
	"testing"

	aiagent "github.com/tingly-dev/tingly-box/ai/agent"
)

// Tests for ParseAgentType function

func TestParseAgentType(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expected    aiagent.AgentType
		expectError bool
	}{
		// Valid Claude Code aliases
		{"cc alias", "cc", aiagent.AgentTypeClaudeCode, false},
		{"claude alias", "claude", aiagent.AgentTypeClaudeCode, false},
		{"claude-code full", "claude-code", aiagent.AgentTypeClaudeCode, false},
		{"claudecode combined", "claudecode", aiagent.AgentTypeClaudeCode, false},
		{"CC uppercase", "CC", aiagent.AgentTypeClaudeCode, false},
		{"Claude-Code mixed case", "Claude-Code", aiagent.AgentTypeClaudeCode, false},

		// Valid OpenCode aliases
		{"oc alias", "oc", aiagent.AgentTypeOpenCode, false},
		{"opencode full", "opencode", aiagent.AgentTypeOpenCode, false},
		{"open-code with dash", "open-code", aiagent.AgentTypeOpenCode, false},
		{"OC uppercase", "OC", aiagent.AgentTypeOpenCode, false},

		// Codex: no shorthand, unlike cc/oc
		{"cx is not a valid alias", "cx", "", true},
		{"codex full", "codex", aiagent.AgentTypeCodex, false},
		{"CODEX uppercase", "CODEX", aiagent.AgentTypeCodex, false},

		// Whitespace handling
		{"cc with leading space", "  cc", aiagent.AgentTypeClaudeCode, false},
		{"cc with trailing space", "cc  ", aiagent.AgentTypeClaudeCode, false},

		// Invalid inputs
		{"empty string", "", "", true},
		{"invalid type", "invalid", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := aiagent.ParseAgentType(tt.input)

			if tt.expectError {
				if err == nil {
					t.Errorf("ParseAgentType(%q) expected error, got nil", tt.input)
				}
				if result != "" {
					t.Errorf("ParseAgentType(%q) error case should return empty AgentType, got %q", tt.input, result)
				}
			} else {
				if err != nil {
					t.Errorf("ParseAgentType(%q) unexpected error: %v", tt.input, err)
				}
				if result != tt.expected {
					t.Errorf("ParseAgentType(%q) = %q, want %q", tt.input, result, tt.expected)
				}
			}
		})
	}
}

func TestAgentTypeIsValid(t *testing.T) {
	tests := []struct {
		name      string
		agentType aiagent.AgentType
		valid     bool
	}{
		{"ClaudeCode valid", aiagent.AgentTypeClaudeCode, true},
		{"OpenCode valid", aiagent.AgentTypeOpenCode, true},
		{"Codex valid", aiagent.AgentTypeCodex, true},
		{"empty invalid", "", false},
		{"random string invalid", "random", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.agentType.IsValid()
			if result != tt.valid {
				t.Errorf("AgentType.IsValid(%q) = %v, want %v", tt.agentType, result, tt.valid)
			}
		})
	}
}

func TestListAgentInfo(t *testing.T) {
	info := aiagent.ListAgentInfo()

	if len(info) != 4 {
		t.Errorf("ListAgentInfo() returned %d items, want 4", len(info))
	}

	// Check Claude Code info
	var ccInfo *aiagent.AgentInfo
	for _, i := range info {
		if i.Type == aiagent.AgentTypeClaudeCode {
			ccInfo = &i
			break
		}
	}
	if ccInfo == nil {
		t.Fatal("Claude Code agent info not found")
	}
	if ccInfo.Name != "Claude Code" {
		t.Errorf("Claude Code name = %q, want 'Claude Code'", ccInfo.Name)
	}
	if len(ccInfo.ConfigFiles) != 2 {
		t.Errorf("Claude Code config files = %d, want 2", len(ccInfo.ConfigFiles))
	}

	// Check Codex info
	var cxInfo *aiagent.AgentInfo
	for _, i := range info {
		if i.Type == aiagent.AgentTypeCodex {
			cxInfo = &i
			break
		}
	}
	if cxInfo == nil {
		t.Fatal("Codex agent info not found")
	}
	if cxInfo.Scenario != "codex" {
		t.Errorf("Codex scenario = %q, want 'codex'", cxInfo.Scenario)
	}
	if len(cxInfo.ConfigFiles) != 2 {
		t.Errorf("Codex config files = %d, want 2", len(cxInfo.ConfigFiles))
	}
}
