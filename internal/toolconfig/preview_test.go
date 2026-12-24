package toolconfig

import (
	"strings"
	"testing"
)

func TestGenerateOpenCodeScript_Windows(t *testing.T) {
	configBaseURL := "http://localhost:12580/tingly/opencode"
	apiKey := "test-api-key"
	modelsJSON := `{"tingly/cc-default":{"name":"tingly/cc-default"}}`

	script := generateOpenCodeScript(configBaseURL, apiKey, modelsJSON, "windows")

	if script == "" {
		t.Fatal("expected script to be non-empty")
	}

	// Check for Windows-specific markers
	if !strings.Contains(script, "# PowerShell") {
		t.Error("expected Windows script to contain PowerShell marker")
	}

	if !strings.Contains(script, "node -e @\"") {
		t.Error("expected Windows script to contain node -e @")
	}

	if !strings.Contains(script, configBaseURL) {
		t.Error("expected script to contain base URL")
	}

	if !strings.Contains(script, apiKey) {
		t.Error("expected script to contain API key")
	}
}

func TestGenerateOpenCodeScript_Unix(t *testing.T) {
	configBaseURL := "http://localhost:12580/tingly/opencode"
	apiKey := "test-api-key"
	modelsJSON := `{"tingly/cc-default":{"name":"tingly/cc-default"}}`

	script := generateOpenCodeScript(configBaseURL, apiKey, modelsJSON, "unix")

	if script == "" {
		t.Fatal("expected script to be non-empty")
	}

	// Check for Unix-specific markers
	if !strings.Contains(script, "# Bash") {
		t.Error("expected Unix script to contain Bash marker")
	}

	if !strings.Contains(script, "node -e '") {
		t.Error("expected Unix script to contain node -e '")
	}

	if !strings.Contains(script, configBaseURL) {
		t.Error("expected script to contain base URL")
	}

	if !strings.Contains(script, apiKey) {
		t.Error("expected script to contain API key")
	}
}
