package configapply

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/tbclient"
	"github.com/tingly-dev/tingly-box/internal/toolconfig"
)

// Handler handles config apply HTTP requests
type Handler struct {
	config *config.Config
	// changed runs after an apply rewrites what agents launch with, so a
	// running session can follow it. Optional.
	changed func()
}

// NewHandler creates a new configapply handler. The configs it writes point
// at the server's listen address (config.LocalBaseURL).
func NewHandler(cfg *config.Config) *Handler {
	return &Handler{config: cfg}
}

// OnAgentConfigChanged sets what runs after an apply or restore writes the
// agent configuration (the main Claude Code settings). A host embedding agent
// sessions passes a callback that refreshes their live configuration.
func (h *Handler) OnAgentConfigChanged(fn func()) { h.changed = fn }

// agentConfigChanged reports a successful write of the agent configuration.
func (h *Handler) agentConfigChanged() {
	if h.changed != nil {
		h.changed()
	}
}

// GetClaudeConfig reads the values previously applied to the user's main
// Claude Code settings so reopening the editor restores durable state.
func (h *Handler) GetClaudeConfig(c *gin.Context) {
	snapshot, err := toolconfig.ReadMainClaudeCodeSettings()
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	prefs, err := toolconfig.ClaudeCodePrefsFromEnv(snapshot.Env)
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	defaultMode, ok := toolconfig.NormalizeClaudeCodeDefaultMode(snapshot.DefaultMode)
	if !ok {
		defaultMode = toolconfig.DefaultClaudeCodeDefaultMode
	}
	c.JSON(http.StatusOK, ClaudeConfigResponse{
		Success:               true,
		Exists:                snapshot.Exists,
		Preferences:           prefs,
		DefaultMode:           defaultMode,
		InstallStatusLine:     snapshot.StatusLine,
		ShowThinkingSummaries: toolconfig.NormalizeClaudeCodeShowThinkingSummaries(snapshot.ShowThinkingSummaries),
		CoAuthoredBy:          toolconfig.NormalizeClaudeCodeCoAuthoredBy(snapshot.CoAuthoredBy),
		SkipWebFetchPreflight: snapshot.SkipWebFetchPreflight,
	})
}

// PreviewClaudeConfig is what the Claude Code dialog shows: the preferences
// it edits and the env an apply of them writes, both through the rules (model
// slots, 1M window), so the page holds no copy of those rules.
func (h *Handler) PreviewClaudeConfig(c *gin.Context) {
	var req PreviewClaudeConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		apierr.Failure(c, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}
	baseURL, err := manualBaseURL(h.config, req.BaseURL)
	if err != nil {
		apierr.Failure(c, http.StatusBadRequest, err.Error())
		return
	}
	var prefs toolconfig.ClaudeCodePrefs
	switch {
	case req.Defaults:
		prefs = toolconfig.DefaultClaudeCodePrefs()
	case req.Preferences != nil:
		prefs = *req.Preferences
	default:
		applied, _, err := toolconfig.AppliedMainClaudeCodeApply()
		if err != nil {
			apierr.Failure(c, http.StatusInternalServerError, err.Error())
			return
		}
		prefs = applied.Prefs
	}
	out, env, err := toolconfig.PreviewMainClaudeCode(h.config, prefs, baseURL)
	if err != nil {
		apierr.Failure(c, http.StatusBadRequest, "Invalid preferences: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, ClaudeConfigPreviewResponse{Success: true, Preferences: out, Env: env})
}

// GetClaudeCodeEnv returns the gateway-routing environment variables for the
// Claude Code CLI (ANTHROPIC_BASE_URL, model tiers, etc.) as KEY=VALUE strings.
func (h *Handler) GetClaudeCodeEnv(c *gin.Context) {
	if h.config == nil {
		c.JSON(http.StatusInternalServerError, ClaudeCodeEnvResponse{Success: false})
		return
	}
	client := tbclient.NewTBClient(h.config)
	env, err := client.GetClaudeCodeEnv(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, ClaudeCodeEnvResponse{Success: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, ClaudeCodeEnvResponse{Success: true, Env: env})
}

// GetCodexConfig reads the values previously applied to the user's
// ~/.codex/config.toml so reopening the editor restores durable state.
// Routing/auth fields are not returned (see CodexConfigResponse).
func (h *Handler) GetCodexConfig(c *gin.Context) {
	prefs, writeCatalog, exists, err := toolconfig.ReadCodexConfig()
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	if prefs == nil {
		prefs = toolconfig.DefaultCodexPrefs()
	}
	respectProxy, err := toolconfig.ReadCodexRespectSystemProxy()
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, CodexConfigResponse{
		Success:            true,
		Exists:             exists,
		Preferences:        *prefs,
		WriteCatalog:       writeCatalog,
		RespectSystemProxy: respectProxy,
	})
}

// HTTPTransportConfigUpdate represents the update request for HTTP transport settings
type HTTPTransportConfigUpdate struct {
	RespectEnvProxy *bool   `json:"respect_env_proxy"` // nil = no change
	GlobalProxyURL  *string `json:"global_proxy_url"`  // nil = no change; "" = clear
}

// GetConfig returns the current system configuration
// Only returns settings that are safe to expose to the UI
func (h *Handler) GetConfig(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	response := gin.H{
		"success": true,
		"data": gin.H{
			"http_transport": gin.H{
				"respect_env_proxy": cfg.HTTPTransport.RespectEnvProxy,
				"global_proxy_url":  cfg.HTTPTransport.GlobalProxyURL,
			},
		},
	}
	c.JSON(http.StatusOK, response)
}

// UpdateConfig updates the system configuration
// Only allows updating specific safe fields
func (h *Handler) UpdateConfig(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	var req struct {
		HTTPTransport HTTPTransportConfigUpdate `json:"http_transport"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Failure(c, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}

	// Update respect_env_proxy if provided
	if req.HTTPTransport.RespectEnvProxy != nil {
		cfg.HTTPTransport.RespectEnvProxy = req.HTTPTransport.RespectEnvProxy
	}

	// Update global_proxy_url if provided (pointer allows distinguishing "not sent" from "clear")
	if req.HTTPTransport.GlobalProxyURL != nil {
		cfg.HTTPTransport.GlobalProxyURL = *req.HTTPTransport.GlobalProxyURL
	}

	// Save the configuration
	if err := cfg.Save(); err != nil {
		apierr.Failure(c, http.StatusInternalServerError, "Failed to save configuration: "+err.Error())
		return
	}

	// Apply the new transport configuration
	cfg.ApplyHTTPTransportConfig()

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"http_transport": gin.H{
				"respect_env_proxy": cfg.HTTPTransport.RespectEnvProxy,
				"global_proxy_url":  cfg.HTTPTransport.GlobalProxyURL,
			},
		},
	})
}

// ApplyClaudeConfig generates and applies Claude Code configuration from system state
func (h *Handler) ApplyClaudeConfig(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, toolconfig.ApplyResult{
			Success: false,
			Message: "Global config not available",
		})
		return
	}

	var req ApplyClaudeConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, toolconfig.ApplyResult{
			Success: false,
			Message: "Invalid request body: " + err.Error(),
		})
		return
	}
	var applyReq toolconfig.MainClaudeCodeApply
	if req.Reapply {
		// One-click Apply and a rule's 1M toggle: what the file holds, the
		// way the CLI re-applies it.
		applied, _, err := toolconfig.AppliedMainClaudeCodeApply()
		if err != nil {
			c.JSON(http.StatusInternalServerError, toolconfig.ApplyResult{Success: false, Message: "Read Claude Code settings: " + err.Error()})
			return
		}
		applied.InstallStatusLine = applied.InstallStatusLine || req.InstallStatusLine
		applyReq = applied
	} else {
		if req.Preferences == nil {
			c.JSON(http.StatusBadRequest, toolconfig.ApplyResult{
				Success: false,
				Message: "preferences field is required",
			})
			return
		}
		defaultMode, ok := toolconfig.NormalizeClaudeCodeDefaultMode(req.DefaultMode)
		if !ok {
			c.JSON(http.StatusBadRequest, toolconfig.ApplyResult{
				Success: false,
				Message: "Invalid defaultMode: " + req.DefaultMode,
			})
			return
		}
		applyReq = toolconfig.MainClaudeCodeApply{
			Prefs:                 *req.Preferences,
			DefaultMode:           defaultMode,
			ShowThinkingSummaries: req.ShowThinkingSummaries,
			CoAuthoredBy:          req.CoAuthoredBy,
			SkipWebFetchPreflight: req.SkipWebFetchPreflight,
			InstallStatusLine:     req.InstallStatusLine,
		}
	}

	// The same apply as the CLI's: the rules' model slots and 1M window, the
	// server's listen address, merged into the user's settings.
	result, err := toolconfig.ApplyMainClaudeCodeSettings(cfg, cfg.LocalBaseURL(), applyReq)
	if err != nil {
		c.JSON(http.StatusInternalServerError, toolconfig.ApplyResult{
			Success: false,
			Message: "Internal error: " + err.Error(),
		})
		return
	}
	if !result.Settings.Success {
		c.JSON(http.StatusInternalServerError, result.Settings)
		return
	}

	backupPaths := []string{}
	for _, path := range []string{result.Settings.BackupPath, result.Onboarding.BackupPath} {
		if path != "" {
			backupPaths = append(backupPaths, path)
		}
	}
	createdFiles := []string{}
	updatedFiles := []string{}
	for _, f := range []struct {
		name    string
		created bool
	}{{"~/.claude/settings.json", result.Settings.Created}, {"~/.claude.json", result.Onboarding.Created}} {
		if f.created {
			createdFiles = append(createdFiles, f.name)
		} else {
			updatedFiles = append(updatedFiles, f.name)
		}
	}
	if result.StatusLinePath != "" {
		createdFiles = append(createdFiles, result.StatusLinePath)
	}

	h.agentConfigChanged()
	c.JSON(http.StatusOK, ApplyConfigResponse{
		Success:          result.Settings.Success && result.Onboarding.Success,
		SettingsResult:   result.Settings,
		OnboardingResult: result.Onboarding,
		CreatedFiles:     createdFiles,
		UpdatedFiles:     updatedFiles,
		BackupPaths:      backupPaths,
	})
}

// ApplyOpenCodeConfig generates and applies OpenCode configuration from system state
func (h *Handler) ApplyOpenCodeConfigFromState(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, toolconfig.ApplyResult{
			Success: false,
			Message: "Global config not available",
		})
		return
	}

	// The same apply as the CLI's `agent apply opencode`.
	result, err := toolconfig.ApplyOpenCode(cfg, cfg.LocalBaseURL())
	if err != nil {
		c.JSON(http.StatusInternalServerError, toolconfig.ApplyResult{
			Success: false,
			Message: "Internal error: " + err.Error(),
		})
		return
	}

	// Build response
	response := ApplyOpenCodeConfigResponse{
		ApplyResult: *result,
	}

	c.JSON(http.StatusOK, response)
}

// RestoreClaudeConfig rolls back Claude Code config files to their most
// recent backup. Mirrors the CLI 'agent restore claude-code' flow.
func (h *Handler) RestoreClaudeConfig(c *gin.Context) {
	h.restoreAgent(c, toolconfig.AgentTypeClaudeCode)
}

// RestoreOpenCodeConfig rolls back OpenCode config files to their most
// recent backup. Mirrors the CLI 'agent restore opencode' flow.
func (h *Handler) RestoreOpenCodeConfig(c *gin.Context) {
	h.restoreAgent(c, toolconfig.AgentTypeOpenCode)
}

// restoreAgent runs the shared restore flow for the given agent type and
// writes the appropriate JSON response.
func (h *Handler) restoreAgent(c *gin.Context, agentType toolconfig.AgentType) {
	if h.config == nil {
		c.JSON(http.StatusInternalServerError, RestoreConfigResponse{
			Success: false,
			Message: "Global config not available",
		})
		return
	}

	apply := toolconfig.NewAgentApply(h.config, h.config.LocalBaseURL())

	result, err := apply.RestoreAgent(&toolconfig.RestoreAgentRequest{
		AgentType: agentType,
		Yes:       true,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, RestoreConfigResponse{
			Success:   false,
			AgentType: string(agentType),
			Message:   "Restore failed: " + err.Error(),
		})
		return
	}

	resp := RestoreConfigResponse{
		Success:           result.Success,
		AgentType:         string(result.AgentType),
		RestoredFiles:     result.RestoredFiles,
		PreRestoreBackups: result.PreRestoreBackups,
		Failures:          result.Failures,
		Message:           result.Message,
	}
	if !result.Success {
		// Still return 200 so the structured payload reaches the client; the
		// "success" field and Failures already convey the error state.
		c.JSON(http.StatusOK, resp)
		return
	}
	if agentType == toolconfig.AgentTypeClaudeCode {
		// Restoring the main settings also changes what agent sessions launch
		// with; let a running one follow it.
		h.agentConfigChanged()
	}
	c.JSON(http.StatusOK, resp)
}

// GetOpenCodeConfigPreview generates OpenCode configuration preview from system state
// This endpoint returns the config JSON for display purposes without applying it
func (h *Handler) GetOpenCodeConfigPreview(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, OpenCodeConfigPreviewResponse{
			Success: false,
			Message: "Global config not available",
		})
		return
	}

	baseURL, err := manualBaseURL(cfg, c.Query("baseUrl"))
	if err != nil {
		c.JSON(http.StatusBadRequest, OpenCodeConfigPreviewResponse{Success: false, Message: err.Error()})
		return
	}
	configBaseURL := baseURL + "/tingly/opencode"

	// Use the model token from config (tingly-box- prefixed JWT)
	apiKey := h.config.GetModelToken()

	// The config ApplyOpenCode writes, pointed at the manual address.
	configPayload, models := toolconfig.OpenCodeConfig(cfg, baseURL)

	configJSON, err := json.MarshalIndent(configPayload, "", "  ")
	if err != nil {
		c.JSON(http.StatusInternalServerError, OpenCodeConfigPreviewResponse{
			Success: false,
			Message: "Failed to generate config JSON: " + err.Error(),
		})
		return
	}

	// Marshal models to JSON for the script
	modelsJSON, err := json.Marshal(models)
	if err != nil {
		c.JSON(http.StatusInternalServerError, OpenCodeConfigPreviewResponse{
			Success: false,
			Message: "Failed to marshal models: " + err.Error(),
		})
		return
	}

	// Generate Windows script
	scriptWindows := generateOpenCodeScript(configBaseURL, apiKey, string(modelsJSON), "windows")

	// Generate Unix script
	scriptUnix := generateOpenCodeScript(configBaseURL, apiKey, string(modelsJSON), "unix")

	c.JSON(http.StatusOK, OpenCodeConfigPreviewResponse{
		Success:    true,
		ConfigJSON: string(configJSON),
		ScriptWin:  scriptWindows,
		ScriptUnix: scriptUnix,
	})
}

// generateOpenCodeScript generates a setup script for OpenCode configuration
// modelsJSON is a JSON string of the models map
func generateOpenCodeScript(configBaseURL, apiKey, modelsJSON, platform string) string {
	nodeCode := fmt.Sprintf(`const fs = require("fs");
const path = require("path");
const os = require("os");

const homeDir = os.homedir();
const configDir = path.join(homeDir, ".config", "opencode");
const configPath = path.join(configDir, "opencode.json");

// Create config directory if it doesn't exist
if (!fs.existsSync(configDir)) {
    fs.mkdirSync(configDir, { recursive: true });
}

const models = %s;

const newProvider = {
    "tingly-box": {
        "name": "tingly-box",
        "npm": "@ai-sdk/anthropic",
        "options": {
            "baseURL": "%s",
            "apiKey": "%s"
        },
        "models": models
    }
};

let existingConfig = {};
if (fs.existsSync(configPath)) {
    const content = fs.readFileSync(configPath, "utf-8");
    existingConfig = JSON.parse(content);
}

// Merge providers
const newConfig = {
    ...existingConfig,
    "$schema": existingConfig["$schema"] || "https://opencode.ai/config.json",
    "provider": {
        ...(existingConfig.provider || {}),
        ...newProvider
    }
};

fs.writeFileSync(configPath, JSON.stringify(newConfig, null, 2));
console.log("OpenCode config written to", configPath);`, modelsJSON, configBaseURL, apiKey)

	if platform == "windows" {
		return "# PowerShell - Run in PowerShell\nnode -e @\"\n" + nodeCode + "\n\"@"
	}
	// Unix - escape single quotes
	escapedCode := strings.ReplaceAll(nodeCode, "'", "'\\''")
	return "# Bash - Run in terminal\nnode -e '" + escapedCode + "'"
}

// ApplyCodexConfigFromState applies the Codex CLI configuration derived from
// the active Codex scenario rules. Mirrors the OpenCode endpoint: it does NOT
// touch routing rules — those are managed via the rules UI.
func (h *Handler) ApplyCodexConfigFromState(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, toolconfig.ApplyResult{
			Success: false,
			Message: "Global config not available",
		})
		return
	}

	// preferences is optional; an absent/empty body falls back to defaults.
	var req ApplyCodexConfigRequest
	_ = c.ShouldBindJSON(&req)

	authMode := toolconfig.CodexAuthMode(req.AuthMode)
	// ChatGPT mode requires a stored Codex OAuth provider; hybrid mode can use
	// one (materialized into auth.json) but also works without (auth.json left
	// untouched so an existing `codex login` survives).
	var chatgptTokens *toolconfig.CodexChatGPTTokens
	needsTokens := authMode == toolconfig.CodexAuthChatGPT ||
		(authMode == toolconfig.CodexAuthHybrid && req.OAuthProviderUUID != "")
	if needsTokens {
		tokens, err := h.loadCodexChatGPTTokens(req.OAuthProviderUUID)
		if err != nil {
			c.JSON(http.StatusBadRequest, ApplyCodexConfigResponse{
				Success: false,
				Message: err.Error(),
			})
			return
		}
		chatgptTokens = tokens
	}

	// The same apply as the CLI's `agent apply codex`.
	result, err := toolconfig.ApplyCodex(cfg, cfg.LocalBaseURL(), toolconfig.CodexApply{
		Prefs:              req.Preferences,
		WriteCatalog:       req.WriteCatalog == nil || *req.WriteCatalog,
		AuthMode:           authMode,
		ChatGPTTokens:      chatgptTokens,
		RespectSystemProxy: req.RespectSystemProxy,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApplyCodexConfigResponse{
			Success: false,
			Message: "Internal error: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, ApplyCodexConfigResponse{
		Success:        result.Config.Success && result.Auth.Success,
		ConfigResult:   result.Config,
		AuthResult:     result.Auth,
		CatalogWritten: result.CatalogWritten,
		Models:         result.Models,
	})
}

// loadCodexChatGPTTokens pulls the OAuth credentials of the Codex provider
// identified by uuid out of config storage and shapes them for the native
// auth.json writer. We rely on the provider record (not oauth.Manager) because
// configapply already has the global config in hand and providers are the
// canonical persistence target for OAuth tokens.
func (h *Handler) loadCodexChatGPTTokens(uuid string) (*toolconfig.CodexChatGPTTokens, error) {
	if uuid == "" {
		return nil, fmt.Errorf("oauthProviderUuid is required for chatgpt auth mode")
	}
	provider, err := h.config.GetProviderByUUID(uuid)
	if err != nil {
		return nil, fmt.Errorf("oauth provider not found: %w", err)
	}
	if !provider.IsCodexProvider() || provider.OAuthDetail == nil {
		return nil, fmt.Errorf("provider %q is not a Codex OAuth provider", provider.Name)
	}
	return &toolconfig.CodexChatGPTTokens{
		AccessToken:  provider.OAuthDetail.AccessToken,
		RefreshToken: provider.OAuthDetail.RefreshToken,
		IDToken:      provider.OAuthDetail.GetExtraFieldString("id_token"),
		AccountID:    provider.OAuthDetail.GetExtraFieldString("account_id"),
	}, nil
}

// GetCodexConfigPreview returns the TOML/JSON that ApplyCodexConfigFromState
// would write to a fresh file. The real apply still merges into any existing
// ~/.codex/config.toml; this preview just shows the managed slice.
func (h *Handler) GetCodexConfigPreview(c *gin.Context) {
	cfg := h.config
	if cfg == nil {
		c.JSON(http.StatusInternalServerError, CodexConfigPreviewResponse{
			Success: false,
			Message: "Global config not available",
		})
		return
	}

	// preferences is optional; an absent/empty body falls back to defaults.
	var req PreviewCodexConfigRequest
	// An absent body is fine; a malformed one would silently drop baseUrl.
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, CodexConfigPreviewResponse{Success: false, Message: "Invalid request body: " + err.Error()})
		return
	}
	baseURL, err := manualBaseURL(cfg, req.BaseURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, CodexConfigPreviewResponse{Success: false, Message: err.Error()})
		return
	}
	// The same inputs ApplyCodex writes.
	models, contextWindows, prefs := toolconfig.CodexRuleInputs(cfg, req.Preferences)

	codexBaseURL := baseURL + "/tingly/codex"
	apiKey := h.config.GetModelToken()

	writeCatalog := req.WriteCatalog == nil || *req.WriteCatalog

	// Hybrid mode embeds the gateway token in the provider stanza; other modes
	// keep it in auth.json, so config.toml carries no bearer token.
	configBearerToken := ""
	if toolconfig.CodexAuthMode(req.AuthMode) == toolconfig.CodexAuthHybrid {
		configBearerToken = apiKey
	}
	tomlBytes, err := toolconfig.RenderCodexConfigTOML(codexBaseURL, models, prefs, writeCatalog, configBearerToken, req.RespectSystemProxy != nil && *req.RespectSystemProxy)
	if err != nil {
		c.JSON(http.StatusInternalServerError, CodexConfigPreviewResponse{
			Success: false,
			Message: "Failed to render config: " + err.Error(),
		})
		return
	}

	// In hybrid mode auth.json keeps the native ChatGPT login (or is left
	// untouched), so there is no OPENAI_API_KEY to preview here — the UI shows
	// an explanatory note instead of a token.
	authJSON := ""
	if toolconfig.CodexAuthMode(req.AuthMode) != toolconfig.CodexAuthHybrid {
		authBytes, err := json.MarshalIndent(map[string]string{"OPENAI_API_KEY": apiKey}, "", "  ")
		if err != nil {
			c.JSON(http.StatusInternalServerError, CodexConfigPreviewResponse{
				Success: false,
				Message: "Failed to render auth: " + err.Error(),
			})
			return
		}
		authJSON = string(authBytes)
	}

	resp := CodexConfigPreviewResponse{
		Success:    true,
		ConfigToml: string(tomlBytes),
		AuthJson:   authJSON,
		Models:     models,
	}
	if writeCatalog && len(models) > 0 {
		catalogBytes, err := toolconfig.RenderCodexModelCatalogWithPrefs(models, contextWindows, prefs)
		if err == nil {
			resp.CatalogJson = string(catalogBytes)
		}
	}
	c.JSON(http.StatusOK, resp)
}

// RestoreCodexConfig rolls back Codex config files to their most recent backup.
func (h *Handler) RestoreCodexConfig(c *gin.Context) {
	h.restoreAgent(c, toolconfig.AgentTypeCodex)
}
