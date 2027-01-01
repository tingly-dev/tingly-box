package runtime

import (
	"maps"
	"os"
	"path/filepath"

	"github.com/sirupsen/logrus"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// RegisterBuiltinTools ensures built-in tools are registered in the MCP configuration.
// If webtools already exists, it updates the command path to use the current binary's absolute path.
func RegisterBuiltinTools(getConfig func() *typ.MCPRuntimeConfig, setConfig func(toolType string, config interface{}) error) error {
	cfg := getConfig()
	if cfg == nil {
		cfg = &typ.MCPRuntimeConfig{}
	}

	// Check if builtins already exist
	var existingWebtools *typ.MCPSourceConfig
	webtoolsIndex := -1
	for i, source := range cfg.Sources {
		if source.ID == mcptools.BuiltinWebtoolsSourceID {
			existingWebtools = &cfg.Sources[i]
			webtoolsIndex = i
		}
	}

	// Get the absolute path of the current executable
	currentExecPath, err := os.Executable()
	if err != nil {
		logrus.WithError(err).Error("mcp: failed to get current executable path")
		return err
	}
	currentExecPath, err = filepath.Abs(currentExecPath)
	if err != nil {
		logrus.WithError(err).Warn("mcp: failed to resolve absolute path, using original")
	}

	// Preserve user's environment variables (especially SERPER_API_KEY)
	preservedEnv := make(map[string]string)
	if existingWebtools != nil && existingWebtools.Env != nil {
		maps.Copy(preservedEnv, existingWebtools.Env)
	}

	// Search can inherit an available process key, but fetch needs no search key.
	// Remove the legacy default reference when it has no value; otherwise strict
	// source validation would block fetch and unrelated configuration saves.
	if value, exists := preservedEnv["SERPER_API_KEY"]; !exists || isSelfRef(value, "SERPER_API_KEY") {
		if os.Getenv("SERPER_API_KEY") != "" {
			preservedEnv["SERPER_API_KEY"] = "${SERPER_API_KEY}"
		} else {
			delete(preservedEnv, "SERPER_API_KEY")
		}
	}

	// Create webtools configuration
	visibility := typ.ToolVisibilityClient
	enabled := typ.BoolPtr(false)
	tools := mcptools.DefaultBuiltinWebtoolNames()
	if existingWebtools != nil {
		if existingWebtools.Enabled != nil {
			enabled = existingWebtools.Enabled
		}
		if existingWebtools.Visibility != "" {
			visibility = existingWebtools.Visibility
		}
		if len(existingWebtools.Tools) > 0 {
			tools = existingWebtools.Tools
		}
	}
	builtinWebtools := typ.MCPSourceConfig{
		ID:         mcptools.BuiltinWebtoolsSourceID,
		Name:       mcptools.BuiltinWebtoolsSourceName,
		Transport:  "stdio",
		Command:    currentExecPath,         // Use absolute path of current binary
		Args:       []string{"mcp-builtin"}, // Subcommand to start builtin server
		Enabled:    enabled,
		Visibility: visibility,
		Tools:      tools,
		Env:        preservedEnv, // Preserve user's environment variables
	}
	if existingWebtools != nil {
		if existingWebtools.Name != "" {
			builtinWebtools.Name = existingWebtools.Name
		}
		builtinWebtools.Usage = existingWebtools.Usage
		builtinWebtools.ToolPolicies = maps.Clone(existingWebtools.ToolPolicies)
	}

	// Update or append webtools configuration
	if webtoolsIndex >= 0 {
		cfg.Sources[webtoolsIndex] = builtinWebtools
		logrus.Info("mcp: updated builtin webtools configuration")
	} else {
		cfg.Sources = append(cfg.Sources, builtinWebtools)
		logrus.Info("mcp: registered builtin webtools configuration")
	}

	// Server replacements are a separate opt-in source. Do not copy MCP access
	// choices or credentials into it: each surface owns its own configuration.
	serverIndex := -1
	for i := range cfg.Sources {
		if cfg.Sources[i].ID == mcptools.ServerWebtoolsSourceID {
			serverIndex = i
			break
		}
	}
	server := typ.MCPSourceConfig{
		ID: mcptools.ServerWebtoolsSourceID, Name: mcptools.ServerWebtoolsSourceName,
		Enabled: typ.BoolPtr(false), Tools: mcptools.DefaultBuiltinWebtoolNames(),
		Env: map[string]string{}, ToolPolicies: map[string]typ.MCPToolPolicy{},
	}
	if serverIndex >= 0 {
		server = cfg.Sources[serverIndex]
	}
	// Only transport wiring is managed by the application; preserve every user
	// choice, including an explicitly empty allow list and disabled policies.
	server.Transport = "stdio"
	server.Command = currentExecPath
	server.Args = []string{"mcp-builtin"}
	server.Origin = "builtin"
	server.Visibility = typ.ToolVisibilityServer
	if server.Env == nil {
		server.Env = map[string]string{}
	}
	if server.ToolPolicies == nil {
		server.ToolPolicies = map[string]typ.MCPToolPolicy{}
	}
	for _, name := range mcptools.DefaultBuiltinWebtoolNames() {
		if _, exists := server.ToolPolicies[name]; !exists && serverIndex < 0 {
			server.ToolPolicies[name] = typ.MCPToolPolicy{Enabled: typ.BoolPtr(false)}
		}
	}
	if serverIndex >= 0 {
		cfg.Sources[serverIndex] = server
	} else {
		cfg.Sources = append(cfg.Sources, server)
	}

	cfg.Sources = registerBuiltinGitHub(cfg.Sources, currentExecPath)
	cfg.Sources = registerBuiltinImages(cfg.Sources)
	cfg.Sources = registerBuiltinAdvisor(cfg.Sources)

	if err := setConfig("mcp_runtime", cfg); err != nil {
		logrus.WithError(err).Error("mcp: failed to save builtin webtools configuration")
		return err
	}

	return nil
}

// registerBuiltinImages seeds the in-process Images source (.design/image-mcp.md).
// The user's switch, name and per-tool policies are kept as they are.
func registerBuiltinImages(sources []typ.MCPSourceConfig) []typ.MCPSourceConfig {
	return registerBuiltinInProcess(sources, mcptools.BuiltinImagesSourceID, mcptools.BuiltinImagesSourceName, false)
}

// registerBuiltinAdvisor seeds the in-process Advisor source
// (.design/advisor-mcp.md). Whatever an older version stored under the
// "advisor" id (the retired gateway Advisor had no transport and an "advisor"
// settings block) is replaced, because its switch meant something else.
func registerBuiltinAdvisor(sources []typ.MCPSourceConfig) []typ.MCPSourceConfig {
	return registerBuiltinInProcess(sources, mcptools.BuiltinAdvisorSourceID, mcptools.BuiltinAdvisorSourceName, true)
}

// registerBuiltinInProcess seeds an in-process built-in source, off by default
// because every call is a paid upstream request. Only the wiring is managed
// here and it is rewritten on every boot. With onlyAdoptInProcess, an existing
// record is kept only when it is already this built-in in-process source;
// otherwise it starts fresh: off, with no tool policies.
func registerBuiltinInProcess(sources []typ.MCPSourceConfig, id, name string, onlyAdoptInProcess bool) []typ.MCPSourceConfig {
	source := typ.MCPSourceConfig{ID: id, Name: name, Enabled: typ.BoolPtr(false)}
	index := -1
	for i := range sources {
		if sources[i].ID != id {
			continue
		}
		index = i
		if !onlyAdoptInProcess || (sources[i].Transport == mcptools.TransportInProcess && sources[i].Origin == "builtin") {
			source = sources[i]
		}
		break
	}
	source.Origin = "builtin"
	source.Transport = mcptools.TransportInProcess
	source.Visibility = typ.ToolVisibilityClient
	source.Command, source.Args, source.Endpoint = "", nil, ""
	if source.Name == "" {
		source.Name = name
	}
	if source.ToolPolicies == nil {
		source.ToolPolicies = map[string]typ.MCPToolPolicy{}
	}
	if index >= 0 {
		sources[index] = source
		return sources
	}
	logrus.WithField("source", id).Info("mcp: registered builtin in-process source")
	return append(sources, source)
}

// registerBuiltinGitHub seeds the built-in GitHub source (.design/github-mcp.md):
// `<this binary> mcp-github` over stdio, the official github-mcp-server's tool
// names served from the host's own gh. It wears the github preset, so the fixed
// subset and the profile's repository scope apply to it as to the hosted
// server, and it is off until the user turns it on. Only the wiring is managed
// here and rewritten on every boot; the user's switch, name, visibility, tool
// choices and Env (GH_TOKEN, GH_HOST) are kept as they are.
func registerBuiltinGitHub(sources []typ.MCPSourceConfig, execPath string) []typ.MCPSourceConfig {
	source := typ.MCPSourceConfig{
		ID: mcptools.BuiltinGitHubSourceID, Name: mcptools.BuiltinGitHubSourceName,
		Enabled: typ.BoolPtr(false), Visibility: typ.ToolVisibilityClient,
	}
	index := -1
	for i := range sources {
		if sources[i].ID == mcptools.BuiltinGitHubSourceID {
			index, source = i, sources[i]
			break
		}
	}
	source.Origin = "builtin"
	source.Transport = "stdio"
	source.Command = execPath
	source.Args = []string{"mcp-github"}
	source.Endpoint = ""
	source.Preset = mcptools.GitHubPreset
	if source.Name == "" {
		source.Name = mcptools.BuiltinGitHubSourceName
	}
	if source.Env == nil {
		source.Env = map[string]string{}
	}
	if source.ToolPolicies == nil {
		source.ToolPolicies = map[string]typ.MCPToolPolicy{}
	}
	if index >= 0 {
		sources[index] = source
		return sources
	}
	logrus.Info("mcp: registered builtin GitHub source")
	return append(sources, source)
}
