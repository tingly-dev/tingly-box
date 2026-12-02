package mcp

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/internal/config"
	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/webtools"
)

// The Web Tool settings API: one row per tool (source + the key that source
// needs + status), shared by the rule Plugins catalog, the agent Plugins panel
// and the Server Tools drawer. Keys are write-only here and masked in every
// MCP config response. See .design/rule-flag-servertool.md.

// maskedSecret stands in for a stored web-tool credential in config responses.
// Writing it back keeps the stored value.
const maskedSecret = "__set__"

const maxWebToolKeyLen = 512

var envRefRE = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*\}$`)

// WebToolStatus is one tool row.
type WebToolStatus struct {
	Name     string   `json:"name"`
	Backend  string   `json:"backend"`
	Backends []string `json:"backends"`
	// State is ready | needs_key | invalid_backend (webtools.KeyState).
	State string `json:"state"`
	// GlobalEnabled is the global Server Tools switch for this tool: what a
	// rule that selects nothing (and whose agent toggle is off) gets.
	GlobalEnabled bool `json:"global_enabled"`
}

// WebToolKey describes a stored key without revealing it.
type WebToolKey struct {
	Set  bool   `json:"set"`
	Hint string `json:"hint,omitempty"`
}

type WebToolSetup struct {
	Tools []WebToolStatus       `json:"tools"`
	Keys  map[string]WebToolKey `json:"keys"`
}

type WebToolSetupResponse struct {
	Success bool          `json:"success"`
	Setup   *WebToolSetup `json:"setup,omitempty"`
	Error   string        `json:"error,omitempty"`
}

// WebToolSetupRequest updates sources and keys. Omitted entries are unchanged;
// an empty key removes it.
type WebToolSetupRequest struct {
	Backends map[string]string `json:"backends,omitempty"`
	Keys     map[string]string `json:"keys,omitempty"`
}

// WebToolTestRequest runs one real call with the given (possibly unsaved)
// source and key; empty fields fall back to the saved ones. Nothing is stored.
type WebToolTestRequest struct {
	Tool    string `json:"tool"`
	Backend string `json:"backend,omitempty"`
	Key     string `json:"key,omitempty"`
}

type WebToolTestResponse struct {
	Success   bool   `json:"success"`
	ElapsedMs int64  `json:"elapsed_ms"`
	Error     string `json:"error,omitempty"`
}

func webToolNames() []string { return []string{webtools.ToolWebSearch, webtools.ToolWebFetch} }

func backendEnvKey(tool string) string {
	if tool == webtools.ToolWebFetch {
		return "WEB_FETCH_BACKEND"
	}
	return "WEB_SEARCH_BACKEND"
}

func findServerWebtools(cfg *typ.MCPRuntimeConfig) *typ.MCPSourceConfig {
	if cfg == nil {
		return nil
	}
	for i := range cfg.Sources {
		if cfg.Sources[i].ID == mcptools.ServerWebtoolsSourceID {
			return &cfg.Sources[i]
		}
	}
	return nil
}

func keyHint(v string) string {
	if len(v) < 12 {
		return ""
	}
	return v[:3] + "…" + v[len(v)-4:]
}

func buildWebToolSetup(source typ.MCPSourceConfig) *WebToolSetup {
	env := mcpruntime.ExpandedSourceEnv(source)
	out := &WebToolSetup{Keys: map[string]WebToolKey{}}
	for _, tool := range webToolNames() {
		status := WebToolStatus{Name: tool, Backends: webtools.Backends(tool), State: webtools.KeyState(env, tool)}
		if name, err := webtools.BackendName(env, tool); err == nil {
			status.Backend = name
		} else {
			status.Backend = strings.ToLower(strings.TrimSpace(env[backendEnvKey(tool)]))
		}
		enabled, usage := mcpruntime.EffectiveToolPolicy(source, tool)
		status.GlobalEnabled = enabled && usage.Gateway
		out.Tools = append(out.Tools, status)
	}
	for _, key := range webtools.SecretEnvKeys() {
		state := WebToolKey{Set: strings.TrimSpace(env[key]) != ""}
		// A ${VAR} reference is not the key itself: no hint for it.
		if raw := strings.TrimSpace(source.Env[key]); state.Set && !envRefRE.MatchString(raw) {
			state.Hint = keyHint(raw)
		}
		out.Keys[key] = state
	}
	return out
}

// maskConfig returns a copy of cfg safe to send to the UI: the Server web
// tools' stored credentials become maskedSecret (env references are kept).
func maskConfig(cfg *typ.MCPRuntimeConfig) *typ.MCPRuntimeConfig {
	if cfg == nil {
		return nil
	}
	out := *cfg
	out.Sources = slices.Clone(cfg.Sources)
	if source := findServerWebtools(&out); source != nil {
		source.Env = maps.Clone(source.Env)
		for _, key := range webtools.SecretEnvKeys() {
			if v := source.Env[key]; v != "" && !envRefRE.MatchString(v) {
				source.Env[key] = maskedSecret
			}
		}
	}
	return &out
}

// keepMaskedSecrets restores credentials a client echoed back as maskedSecret.
func keepMaskedSecrets(prev, next *typ.MCPRuntimeConfig) {
	source := findServerWebtools(next)
	if source == nil {
		return
	}
	var old map[string]string
	if p := findServerWebtools(prev); p != nil {
		old = p.Env
	}
	for _, key := range webtools.SecretEnvKeys() {
		if source.Env[key] != maskedSecret {
			continue
		}
		if v, ok := old[key]; ok {
			source.Env[key] = v
		} else {
			delete(source.Env, key)
		}
	}
}

func (h *Handler) currentMCPConfig() *typ.MCPRuntimeConfig {
	var cfg typ.MCPRuntimeConfig
	h.cfg.GetToolConfig(config.ToolTypeMCPRuntime, &cfg)
	typ.ApplyMCPRuntimeDefaults(&cfg)
	return &cfg
}

var errNoWebtools = errors.New("the Server web tools source is not registered")

// GetWebToolSetup returns the Web Tool rows and key states.
func (h *Handler) GetWebToolSetup(c *gin.Context) {
	if h.cfg == nil {
		c.JSON(http.StatusServiceUnavailable, WebToolSetupResponse{Error: "Global config unavailable"})
		return
	}
	source := findServerWebtools(h.currentMCPConfig())
	if source == nil {
		c.JSON(http.StatusNotFound, WebToolSetupResponse{Error: errNoWebtools.Error()})
		return
	}
	c.JSON(http.StatusOK, WebToolSetupResponse{Success: true, Setup: buildWebToolSetup(*source)})
}

// UpdateWebToolSetup sets the source per tool and the keys, shared by every rule.
func (h *Handler) UpdateWebToolSetup(c *gin.Context) {
	if h.cfg == nil {
		c.JSON(http.StatusServiceUnavailable, WebToolSetupResponse{Error: "Global config unavailable"})
		return
	}
	var req WebToolSetupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, WebToolSetupResponse{Error: err.Error()})
		return
	}
	var saved typ.MCPSourceConfig
	_, err := h.cfg.UpdateMCPRuntimeConfig(func(cfg *typ.MCPRuntimeConfig) error {
		source := findServerWebtools(cfg)
		if source == nil {
			return errNoWebtools
		}
		env := maps.Clone(source.Env)
		if env == nil {
			env = map[string]string{}
		}
		for tool, backend := range req.Backends {
			backend = strings.ToLower(strings.TrimSpace(backend))
			if !slices.Contains(webToolNames(), tool) {
				return invalid("unknown web tool %q", tool)
			}
			if !slices.Contains(webtools.Backends(tool), backend) {
				return invalid("%s cannot use source %q", tool, backend)
			}
			env[backendEnvKey(tool)] = backend
		}
		for key, value := range req.Keys {
			if !slices.Contains(webtools.SecretEnvKeys(), key) {
				return invalid("unknown web tool key %q", key)
			}
			value = strings.TrimSpace(value)
			switch {
			case value == "":
				delete(env, key)
			case len(value) > maxWebToolKeyLen || strings.ContainsAny(value, " \t\r\n"):
				return invalid("%s must be a single token of at most %d characters", key, maxWebToolKeyLen)
			default:
				env[key] = value
			}
		}
		source.Env = env
		saved = *source
		return nil
	})
	if err != nil {
		code := http.StatusInternalServerError
		var v *validationError
		if errors.As(err, &v) {
			code = http.StatusBadRequest
		} else if errors.Is(err, errNoWebtools) {
			code = http.StatusNotFound
		}
		c.JSON(code, WebToolSetupResponse{Error: err.Error()})
		return
	}
	h.configChanged(c)
	c.JSON(http.StatusOK, WebToolSetupResponse{Success: true, Setup: buildWebToolSetup(saved)})
}

// webToolTestCall is the backend call behind TestWebTool; tests replace it.
var webToolTestCall = webtools.Call

// TestWebTool runs one real call with the candidate source/key, without saving.
func (h *Handler) TestWebTool(c *gin.Context) {
	if h.cfg == nil {
		c.JSON(http.StatusServiceUnavailable, WebToolTestResponse{Error: "Global config unavailable"})
		return
	}
	var req WebToolTestRequest
	if err := c.ShouldBindJSON(&req); err != nil || !webtools.IsTool(req.Tool) {
		c.JSON(http.StatusBadRequest, WebToolTestResponse{Error: "tool must be mcp_web_search or mcp_web_fetch"})
		return
	}
	source := findServerWebtools(h.currentMCPConfig())
	if source == nil {
		c.JSON(http.StatusNotFound, WebToolTestResponse{Error: errNoWebtools.Error()})
		return
	}
	env := mcpruntime.ExpandedSourceEnv(*source)
	if backend := strings.ToLower(strings.TrimSpace(req.Backend)); backend != "" {
		if !slices.Contains(webtools.Backends(req.Tool), backend) {
			c.JSON(http.StatusBadRequest, WebToolTestResponse{Error: "unsupported source for this tool"})
			return
		}
		env[backendEnvKey(req.Tool)] = backend
	}
	key := strings.TrimSpace(req.Key)
	if key != "" {
		name, _ := webtools.BackendName(env, req.Tool)
		if keyEnv := webtools.KeyEnv(name); keyEnv != "" {
			env[keyEnv] = key
		}
	}
	args := map[string]any{"query": "Tingly Box", "count": 1}
	if req.Tool == webtools.ToolWebFetch {
		args = map[string]any{"url": "https://example.com"}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	start := time.Now()
	_, err := webToolTestCall(ctx, env, req.Tool, args)
	resp := WebToolTestResponse{ElapsedMs: time.Since(start).Milliseconds()}
	if err != nil {
		msg := err.Error()
		// Never echo a credential back, whatever the upstream error says.
		for _, k := range webtools.SecretEnvKeys() {
			if v := env[k]; v != "" {
				msg = strings.ReplaceAll(msg, v, "***")
			}
		}
		resp.Error = msg
		c.JSON(http.StatusOK, resp)
		return
	}
	resp.Success = true
	c.JSON(http.StatusOK, resp)
}
