package tools

import (
	"fmt"
	"strings"
)

// WebBackend selects each operation independently. Unset (or obsolete "auto")
// settings default to DeepSeek for both tools, whether or not a DeepSeek token
// is configured. Explicit Serper/Jina values are honored; an explicit DeepSeek
// without a configured token is an error.
func WebBackend(env map[string]string, tool string, deepSeekAvailable bool) (string, error) {
	key, legacy := "WEB_SEARCH_BACKEND", "serper"
	if tool == BuiltinWebFetchToolName {
		key, legacy = "WEB_FETCH_BACKEND", "jina"
	}
	backend := strings.ToLower(strings.TrimSpace(env[key]))
	switch backend {
	case "", "auto":
		return "deepseek", nil
	case "deepseek":
		if !deepSeekAvailable {
			return backend, fmt.Errorf("DeepSeek is selected but no token is configured; enter a DeepSeek token in the web tool settings")
		}
		return backend, nil
	case legacy:
		return backend, nil
	default:
		return "", fmt.Errorf("invalid %s: %s", key, backend)
	}
}
