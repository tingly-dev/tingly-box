package agent

import (
	"fmt"
	"strings"
)

// ParseAgentType normalizes case and surrounding whitespace. Claude Code also
// accepts cc, claude and claudecode. OpenCode also accepts oc and open-code.
func ParseAgentType(input string) (AgentType, error) {
	if input == "" {
		return "", fmt.Errorf("agent type cannot be empty")
	}

	normalized := strings.ToLower(strings.TrimSpace(input))

	switch normalized {
	case "cc", "claude", "claude-code", "claudecode":
		return AgentTypeClaudeCode, nil
	case "oc", "opencode", "open-code":
		return AgentTypeOpenCode, nil
	case "codex":
		return AgentTypeCodex, nil
	case "dsh":
		return AgentTypeDsh, nil
	default:
		return "", fmt.Errorf("unknown agent type: %s (supported: cc/claude-code, oc/opencode, codex, dsh)", input)
	}
}
