// Package webtools is the single home for the builtin web-tool backends
// (DeepSeek, Serper, Keenable, DuckDuckGo, Jina): backend selection, readiness, tool schemas and
// text rendering. It is the web-tool analog of internal/vision/visionproxy — a
// self-contained package with one entry point (Call), consumed by the stdio MCP
// server (internal/mcp/builtin_server) and the MCP runtime. It imports only
// internal/client, internal/typ and its own backend subpackages, never
// internal/mcp, so every layer can depend on it without a cycle.
package webtools

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/webtools/deepseek"
	"github.com/tingly-dev/tingly-box/internal/webtools/duckduckgo"
	"github.com/tingly-dev/tingly-box/internal/webtools/jina"
	"github.com/tingly-dev/tingly-box/internal/webtools/keenable"
	"github.com/tingly-dev/tingly-box/internal/webtools/serper"
	"github.com/tingly-dev/tingly-box/internal/webtools/webproxy"
)

// Tool names (canonical, defined in internal/constant). internal/mcp/tools
// re-exports the same values.
const (
	ToolWebSearch = constant.WebSearchToolName
	ToolWebFetch  = constant.WebFetchToolName
)

// Backend names.
const (
	BackendDeepSeek   = "deepseek"
	BackendSerper     = "serper"
	BackendKeenable   = "keenable"
	BackendDuckDuckGo = "duckduckgo"
	BackendJina       = "jina"
)

// envKeys is the web-tool connection's env contract. Search and Fetch share one
// DeepSeek token (the same DeepSeek account). EnvFromOS reads exactly these, so
// the stdio MCP server (configured purely through its env) and the hosted
// runtime resolve backends the same way.
var envKeys = []string{
	"SERPER_API_KEY",
	"KEENABLE_API_KEY",
	"JINA_API_KEY",
	"DEEPSEEK_API_KEY",
	"DEEPSEEK_BASE_URL",
	"WEB_SEARCH_BACKEND",
	"WEB_FETCH_BACKEND",
}

// EnvFromOS collects the web-tool env contract (including the proxy keys, see
// webproxy) from the process environment.
func EnvFromOS() map[string]string {
	env := make(map[string]string, len(envKeys))
	for _, key := range append(envKeys, webproxy.EnvKeys()...) {
		env[key] = os.Getenv(key)
	}
	return env
}

// Backend is one web-tool provider. Serper serves only Search and Jina only
// Fetch; their unused method returns an error (selection never routes to them
// for the other tool).
type Backend interface {
	Name() string
	Search(ctx context.Context, args map[string]any) (string, error)
	Fetch(ctx context.Context, args map[string]any) (string, error)
}

// IsTool reports whether name is one of the builtin web tools.
func IsTool(name string) bool {
	return name == ToolWebSearch || name == ToolWebFetch
}

// BackendName resolves which backend serves tool under env, without building
// it. This is the one selection rule shared by discovery, readiness and
// execution: unset (or obsolete "auto") and an explicit DeepSeek both select
// DeepSeek for both tools; the legacy explicit Serper/Jina choices are honored,
// and an explicit Keenable or DuckDuckGo choice selects it for search.
// A missing DeepSeek token is deliberately NOT an error here — the tool stays
// selectable and the call fails with an actionable "enter a token" error on use
// (see .design/arch/web-server-tools-arch.md); gating it would drop the tool
// from injection instead.
func BackendName(env map[string]string, tool string) (string, error) {
	key, legacy := "WEB_SEARCH_BACKEND", BackendSerper
	if tool == ToolWebFetch {
		key, legacy = "WEB_FETCH_BACKEND", BackendJina
	}
	backend := strings.ToLower(strings.TrimSpace(env[key]))
	switch backend {
	case "", "auto", BackendDeepSeek:
		return BackendDeepSeek, nil
	case legacy:
		return backend, nil
	case BackendKeenable, BackendDuckDuckGo:
		// Opt-in search backends: only an explicit choice selects it.
		if tool == ToolWebSearch {
			return backend, nil
		}
	}
	return "", fmt.Errorf("invalid %s: %s", key, backend)
}

// Ready reports whether tool can serve given env. DeepSeek — the default — is
// deliberately not a readiness gate (a missing token fails with an actionable
// error on use, keeping the tool injectable); Serper and Keenable need their
// keys; DuckDuckGo needs none and Jina's key is optional.
func Ready(env map[string]string, tool string) bool {
	name, err := BackendName(env, tool)
	if err != nil {
		return false
	}
	switch name {
	case BackendDeepSeek:
		return true
	case BackendSerper:
		return env["SERPER_API_KEY"] != ""
	case BackendKeenable:
		return env["KEENABLE_API_KEY"] != ""
	case BackendDuckDuckGo, BackendJina:
		return true
	}
	return false
}

// Display states of a web tool's configuration (KeyState).
const (
	StateReady          = "ready"
	StateNeedsKey       = "needs_key"
	StateInvalidBackend = "invalid_backend"
)

// SecretEnvKeys are the env keys holding credentials. They are write-only in
// the settings API and masked wherever the source config is returned.
func SecretEnvKeys() []string {
	return []string{"DEEPSEEK_API_KEY", "SERPER_API_KEY", "KEENABLE_API_KEY", "JINA_API_KEY"}
}

// Backends lists the backends tool can be served by, default first.
func Backends(tool string) []string {
	if tool == ToolWebFetch {
		return []string{BackendDeepSeek, BackendJina}
	}
	return []string{BackendDeepSeek, BackendSerper, BackendKeenable, BackendDuckDuckGo}
}

// KeyEnv names the env key backend takes, or "" when it takes none. Whether
// the key is required is KeyOptional.
func KeyEnv(backend string) string {
	switch backend {
	case BackendDeepSeek:
		return "DEEPSEEK_API_KEY"
	case BackendSerper:
		return "SERPER_API_KEY"
	case BackendKeenable:
		return "KEENABLE_API_KEY"
	case BackendJina:
		return "JINA_API_KEY"
	}
	return ""
}

// KeyOptional reports whether backend works without its key (Jina Reader is
// anonymous without one, only rate-limited harder).
func KeyOptional(backend string) bool { return backend == BackendJina }

// KeyState is the honest display state of tool under env: unlike Ready, a
// DeepSeek backend without a token is "needs_key". Ready stays the injection
// gate; KeyState is only for telling the user what is missing.
func KeyState(env map[string]string, tool string) string {
	name, err := BackendName(env, tool)
	if err != nil {
		return StateInvalidBackend
	}
	if key := KeyEnv(name); key != "" && !KeyOptional(name) && strings.TrimSpace(env[key]) == "" {
		return StateNeedsKey
	}
	return StateReady
}

// Resolve builds the backend env selects for tool, sending its requests
// through the proxy env selects (webproxy). A proxy that is chosen but unusable
// is an error rather than a silent direct connection.
func Resolve(env map[string]string, tool string) (Backend, error) {
	name, err := BackendName(env, tool)
	if err != nil {
		return nil, err
	}
	transport, err := webproxy.Transport(env)
	if err != nil {
		return nil, err
	}
	switch name {
	case BackendDeepSeek:
		s := deepseek.FromEnv(env)
		s.Transport = transport
		return s, nil
	case BackendSerper:
		b := serper.New(env["SERPER_API_KEY"])
		b.Transport = transport
		return b, nil
	case BackendKeenable:
		b := keenable.New(env["KEENABLE_API_KEY"])
		b.Transport = transport
		return b, nil
	case BackendDuckDuckGo:
		return &duckduckgo.Backend{Transport: transport}, nil
	case BackendJina:
		b := jina.New(env["JINA_API_KEY"])
		b.Transport = transport
		return b, nil
	}
	return nil, fmt.Errorf("unknown web backend %q", name)
}

// Call selects a backend for tool and executes it. It never sends an
// empty-token request: an unavailable DeepSeek backend returns its actionable
// error instead.
func Call(ctx context.Context, env map[string]string, tool string, args map[string]any) (string, error) {
	backend, err := Resolve(env, tool)
	if err != nil {
		return "", err
	}
	switch tool {
	case ToolWebSearch:
		return backend.Search(ctx, args)
	case ToolWebFetch:
		return backend.Fetch(ctx, args)
	}
	return "", fmt.Errorf("unknown web tool %q", tool)
}

// ToolDefinition is a backend-neutral tool schema. internal/mcp builds MCP
// tools from it; discovery only needs name/description/schema.
type ToolDefinition struct {
	Name        string
	Description string
	InputSchema map[string]any
}

// Definitions returns the static web-tool schemas. Being static lets disabled
// Server Tools stay discoverable without a process or credentials.
func Definitions() []ToolDefinition {
	return []ToolDefinition{
		{
			Name:        ToolWebSearch,
			Description: "Search web pages and return relevant results and summaries.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"count":        map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "description": "Number of results (DeepSeek, default 10)."},
					"need_content": map[string]any{"type": "boolean", "description": "Include full page content instead of summaries (DeepSeek)."},
					"ori_question": map[string]any{"type": "string", "description": "Optional original question sent explicitly to DeepSeek."},
					"query": map[string]any{
						"type":        "string",
						"description": "Search query.",
					},
					"allowed_domains": map[string]any{
						"type":        "array",
						"items":       map[string]string{"type": "string"},
						"description": "Optional domain allow list.",
					},
					"blocked_domains": map[string]any{
						"type":        "array",
						"items":       map[string]string{"type": "string"},
						"description": "Optional domain block list.",
					},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:        ToolWebFetch,
			Description: "Fetch a URL and return its content as Markdown.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url": map[string]any{
						"type":        "string",
						"description": "Target URL.",
					},
					"prompt": map[string]any{
						"type":        "string",
						"description": "Extraction instruction for content focus.",
					},
				},
				"required": []string{"url"},
			},
		},
	}
}
