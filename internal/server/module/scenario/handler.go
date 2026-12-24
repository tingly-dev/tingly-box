package scenario

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/internal/server/module/bind"
	"github.com/tingly-dev/tingly-box/internal/server/module/etag"

	"github.com/tingly-dev/tingly-box/internal/toolconfig"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// RemoteControlController defines the interface for controlling remote coder service
type RemoteControlController interface {
	StartRemoteCoder() error
	StopRemoteCoder()
	SyncRemoteCoderBots(ctx context.Context) error
}

// Handler handles scenario HTTP requests
type Handler struct {
	config    *config.Config
	rcControl RemoteControlController
	routes    RoutePreviewer // optional, see WithRoutePreview
}

// NewHandler creates a new scenario handler
func NewHandler(cfg *config.Config, rcControl RemoteControlController) *Handler {
	return &Handler{
		config:    cfg,
		rcControl: rcControl,
	}
}

// GetScenarios returns all scenario configurations
// GetScenarioDescriptors returns all registered scenario descriptors from the registry.
func (h *Handler) GetScenarioDescriptors(c *gin.Context) {
	descriptors := typ.RegisteredScenarioDescriptors()
	etag.JSON(c, http.StatusOK, gin.H{"success": true, "data": descriptors})
}

func (h *Handler) GetScenarios(c *gin.Context) {
	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	scenarios := h.config.GetScenarios()

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    scenarios,
	})
}

// GetScenarioConfig returns configuration for a specific scenario
func (h *Handler) GetScenarioConfig(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "Scenario parameter is required")
		return
	}

	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	config := h.config.GetScenarioConfig(scenario)
	if config == nil {
		apierr.Failure(c, http.StatusNotFound, "Scenario config not found")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    config,
	})
}

// SetScenarioConfig creates or updates scenario configuration
func (h *Handler) SetScenarioConfig(c *gin.Context) {
	var config typ.ScenarioConfig
	if !bind.JSON(c, &config, apierr.Failure) {
		return
	}

	if config.Scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "Scenario field is required")
		return
	}

	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	if err := h.config.SetScenarioConfig(config); err != nil {
		apierr.Failure(c, http.StatusInternalServerError, "Failed to save scenario config: "+err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Scenario config saved successfully",
		"data":    config,
	})
}

// GetScenarioFlag returns a specific flag value for a scenario
func (h *Handler) GetScenarioFlag(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "Scenario parameter is required")
		return
	}

	flag := c.Param("flag")
	if flag == "" {
		apierr.Failure(c, http.StatusBadRequest, "Flag parameter is required")
		return
	}

	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	value := h.config.GetScenarioFlag(scenario, flag)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"scenario": scenario,
			"flag":     flag,
			"value":    value,
		},
	})
}

// GetScenarioFlags returns every registered flag of one scenario in a single
// response. A page reads several at once (an agent's plugin strip reads four
// string flags, the experimental-features page three bools); one request
// replaces the fan-out, and the values come from the same getters the
// per-flag endpoints use, so the two can never disagree.
func (h *Handler) GetScenarioFlags(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "Scenario parameter is required")
		return
	}
	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	bools := make([]string, 0, 3+len(constant.KnownExtensionBoolFlags))
	bools = append(bools, constant.FlagUnified, constant.FlagSeparate, constant.FlagSkipUsage)
	for name := range constant.KnownExtensionBoolFlags {
		bools = append(bools, name)
	}
	flags := make(map[string]bool, len(bools))
	for _, name := range bools {
		flags[name] = h.config.GetScenarioFlag(scenario, name)
	}

	stringFlags := make(map[string]string, len(constant.KnownStringFlags))
	for _, name := range constant.KnownStringFlags {
		stringFlags[name] = h.config.GetScenarioStringFlag(scenario, name)
	}

	c.JSON(http.StatusOK, ScenarioFlagsResponse{
		Success: true,
		Data: ScenarioFlagsData{
			Scenario:    scenario,
			Flags:       flags,
			StringFlags: stringFlags,
		},
	})
}

// SetScenarioFlag sets a specific flag value for a scenario
func (h *Handler) SetScenarioFlag(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "Scenario parameter is required")
		return
	}

	flag := c.Param("flag")
	if flag == "" {
		apierr.Failure(c, http.StatusBadRequest, "Flag parameter is required")
		return
	}

	request := new(ScenarioFlagUpdateRequest)
	if err := c.ShouldBindJSON(&request); err != nil {
		logrus.Printf("[ERROR] SetScenarioFlag ShouldBindJSON failed: %v, scenario=%s, flag=%s", err, scenario, flag)
		apierr.Failure(c, http.StatusBadRequest, err.Error())
		return
	}

	logrus.Printf("[DEBUG] SetScenarioFlag success: scenario=%s, flag=%s, value=%v", scenario, flag, request.Value)

	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	if err := h.config.SetScenarioFlag(scenario, flag, request.Value); err != nil {
		apierr.Failure(c, http.StatusInternalServerError, "Failed to save scenario flag: "+err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Scenario flag saved successfully",
		"data": gin.H{
			"scenario": scenario,
			"flag":     flag,
			"value":    request.Value,
		},
	})
}

// GetScenarioStringFlag returns a specific string flag value for a scenario
func (h *Handler) GetScenarioStringFlag(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "Scenario parameter is required")
		return
	}

	flag := c.Param("flag")
	if flag == "" {
		apierr.Failure(c, http.StatusBadRequest, "Flag parameter is required")
		return
	}

	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	value := h.config.GetScenarioStringFlag(scenario, flag)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"scenario": scenario,
			"flag":     flag,
			"value":    value,
		},
	})
}

// SetScenarioStringFlag sets a specific string flag value for a scenario
func (h *Handler) SetScenarioStringFlag(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "Scenario parameter is required")
		return
	}

	flag := c.Param("flag")
	if flag == "" {
		apierr.Failure(c, http.StatusBadRequest, "Flag parameter is required")
		return
	}

	request := new(ScenarioStringFlagUpdateRequest)
	if err := c.ShouldBindJSON(&request); err != nil {
		logrus.Printf("[ERROR] SetScenarioStringFlag ShouldBindJSON failed: %v, scenario=%s, flag=%s", err, scenario, flag)
		apierr.Failure(c, http.StatusBadRequest, err.Error())
		return
	}

	logrus.Printf("[DEBUG] SetScenarioStringFlag: scenario=%s, flag=%s, value=%s", scenario, flag, request.Value)

	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	if err := h.config.SetScenarioStringFlag(scenario, flag, request.Value); err != nil {
		apierr.Failure(c, http.StatusInternalServerError, "Failed to save scenario flag: "+err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Scenario flag saved successfully",
		"data": gin.H{
			"scenario": scenario,
			"flag":     flag,
			"value":    request.Value,
		},
	})
}

// GetScenarioIntFlag returns a specific integer flag value for a scenario
func (h *Handler) GetScenarioIntFlag(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "Scenario parameter is required")
		return
	}

	flag := c.Param("flag")
	if flag == "" {
		apierr.Failure(c, http.StatusBadRequest, "Flag parameter is required")
		return
	}

	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	value := h.config.GetScenarioIntFlag(scenario, flag)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"scenario": scenario,
			"flag":     flag,
			"value":    value,
		},
	})
}

// SetScenarioIntFlag sets a specific integer flag value for a scenario
func (h *Handler) SetScenarioIntFlag(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "Scenario parameter is required")
		return
	}

	flag := c.Param("flag")
	if flag == "" {
		apierr.Failure(c, http.StatusBadRequest, "Flag parameter is required")
		return
	}

	request := new(ScenarioIntFlagUpdateRequest)
	if err := c.ShouldBindJSON(&request); err != nil {
		logrus.Printf("[ERROR] SetScenarioIntFlag ShouldBindJSON failed: %v, scenario=%s, flag=%s", err, scenario, flag)
		apierr.Failure(c, http.StatusBadRequest, err.Error())
		return
	}

	logrus.Printf("[DEBUG] SetScenarioIntFlag: scenario=%s, flag=%s, value=%d", scenario, flag, request.Value)

	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "Global config not available")
		return
	}

	if err := h.config.SetScenarioIntFlag(scenario, flag, request.Value); err != nil {
		apierr.Failure(c, http.StatusInternalServerError, "Failed to save scenario flag: "+err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Scenario flag saved successfully",
		"data": gin.H{
			"scenario": scenario,
			"flag":     flag,
			"value":    request.Value,
		},
	})
}

// GetProfiles returns all profiles for a base scenario
func (h *Handler) GetProfiles(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "scenario parameter is required")
		return
	}
	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "config not available")
		return
	}

	profiles := h.config.GetProfiles(scenario)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": profiles})
}

// CreateProfile creates a new profile for a base scenario
func (h *Handler) CreateProfile(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "scenario parameter is required")
		return
	}
	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "config not available")
		return
	}

	var req ProfileCreateRequest
	if !bind.JSON(c, &req, apierr.Failure) {
		return
	}
	if req.Name == "" {
		apierr.Failure(c, http.StatusBadRequest, "name is required")
		return
	}

	meta, err := h.config.CreateProfile(scenario, req.Name)
	if err != nil {
		apierr.Failure(c, http.StatusBadRequest, err.Error())
		return
	}

	h.materializeNewProfileSettings(c, scenario, meta)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": meta})
}

// materializeNewProfileSettings writes a new profile's Claude Code settings
// file so it is usable right away without manual configuration; a failure is
// only logged.
func (h *Handler) materializeNewProfileSettings(c *gin.Context, scenario typ.RuleScenario, meta typ.ProfileMeta) {
	profiledScenario := string(typ.ProfiledScenarioName(scenario, meta.ID))
	baseURL := h.config.LocalBaseURL()
	apiKey := h.config.GetModelToken()
	if _, err := toolconfig.MaterializeCCProfileSettings(h.config, baseURL, apiKey, profiledScenario, meta); err != nil {
		logrus.WithError(err).Warn("failed to create Claude Code settings for new profile")
	}
}

// DuplicateProfile copies a profile (":id" = "default" is the main
// configuration) into a new one; the source is untouched.
func (h *Handler) DuplicateProfile(c *gin.Context) {
	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "config not available")
		return
	}

	// The name is optional, so an empty body is fine.
	var req ProfileDuplicateRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		apierr.Failure(c, http.StatusBadRequest, err.Error())
		return
	}

	scenario := typ.RuleScenario(c.Param("scenario"))
	meta, err := h.config.DuplicateProfile(scenario, c.Param("id"), req.Name)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, config.ErrProfileNotFound) {
			status = http.StatusNotFound
		}
		apierr.Failure(c, status, err.Error())
		return
	}

	h.materializeNewProfileSettings(c, scenario, meta)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": meta})
}

// UpdateProfile updates a profile's name and/or mode
func (h *Handler) UpdateProfile(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "scenario parameter is required")
		return
	}
	profileID := c.Param("id")
	if profileID == "" {
		apierr.Failure(c, http.StatusBadRequest, "profile id is required")
		return
	}
	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "config not available")
		return
	}

	var req ProfileUpdateRequest
	if !bind.JSON(c, &req, apierr.Failure) {
		return
	}

	// If name is not provided, preserve existing profile name
	existing, ok := h.config.GetProfile(scenario, profileID)
	if !ok {
		apierr.Failure(c, http.StatusBadRequest, "profile not found")
		return
	}
	oldName := existing.Name
	if req.Name == "" {
		req.Name = existing.Name
	}

	if req.MCPProfile != nil && *req.MCPProfile != existing.MCPProfile {
		if err := h.config.ValidateMCPProfileChoice(*req.MCPProfile); err != nil {
			apierr.Failure(c, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := h.config.UpdateProfile(scenario, profileID, req.Name, req.Unified); err != nil {
		apierr.Failure(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.MCPProfile != nil && *req.MCPProfile != existing.MCPProfile {
		if err := h.config.SetProfileMCPProfile(scenario, profileID, *req.MCPProfile); err != nil {
			apierr.Failure(c, http.StatusInternalServerError, err.Error())
			return
		}
	}

	updated, _ := h.config.GetProfile(scenario, profileID)
	if req.Name != oldName {
		// Profile directories are derived from config, so materialize the new
		// canonical path first and only then remove the old generated artifacts.
		profiledScenario := string(typ.ProfiledScenarioName(scenario, profileID))
		baseURL := h.config.LocalBaseURL()
		apiKey := h.config.GetModelToken()
		if _, settingsErr := toolconfig.MaterializeCCProfileSettings(h.config, baseURL, apiKey, profiledScenario, updated); settingsErr != nil {
			logrus.WithError(settingsErr).Warn("failed to rebuild Claude Code settings after profile rename")
		} else if cleanupErr := toolconfig.RemoveRenamedCCProfileArtifacts(profileID, oldName, updated.Name); cleanupErr != nil {
			logrus.WithError(cleanupErr).Warn("failed to clean old Claude Code profile artifacts after rename")
		}
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "profile updated", "data": updated})
}

func (h *Handler) resolveProfileClaudeConfig(c *gin.Context) (typ.ProfileMeta, string, toolconfig.CCProfileSettingsResolution, bool) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario != typ.ScenarioClaudeCode {
		apierr.Failure(c, http.StatusBadRequest, "Claude Code profile configuration is only available for claude_code")
		return typ.ProfileMeta{}, "", toolconfig.CCProfileSettingsResolution{}, false
	}
	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "config not available")
		return typ.ProfileMeta{}, "", toolconfig.CCProfileSettingsResolution{}, false
	}
	profileID := c.Param("id")
	profile, ok := h.config.GetProfile(scenario, profileID)
	if !ok {
		apierr.Failure(c, http.StatusNotFound, "profile not found")
		return typ.ProfileMeta{}, "", toolconfig.CCProfileSettingsResolution{}, false
	}
	profiledScenario := string(typ.ProfiledScenarioName(scenario, profileID))
	baseURL := h.config.LocalBaseURL()
	resolved, err := toolconfig.ResolveCCProfileSettings(h.config, baseURL, h.config.GetModelToken(), profiledScenario, profile)
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return typ.ProfileMeta{}, "", toolconfig.CCProfileSettingsResolution{}, false
	}
	return profile, profiledScenario, resolved, true
}

func profileClaudeConfigResponse(profile typ.ProfileMeta, resolved toolconfig.CCProfileSettingsResolution) (ProfileClaudeConfigResponse, error) {
	settingsPath, settingsExists, err := toolconfig.InspectCCProfileSettings(profile.ID, profile.Name)
	if err != nil {
		return ProfileClaudeConfigResponse{}, err
	}
	return ProfileClaudeConfigResponse{
		Success: true,
		Data: ProfileClaudeConfigData{
			BasePreferences:      resolved.BasePreferences,
			Preferences:          resolved.EffectivePreferences,
			InheritedDefaultMode: resolved.InheritedDefaultMode,
			DefaultMode:          resolved.EffectiveDefaultMode,
			OverrideKeys:         resolved.OverrideKeys,
			HasOverrides:         resolved.HasOverrides,
			SettingsPath:         settingsPath,
			SettingsExists:       settingsExists,
		},
	}, nil
}

func (h *Handler) materializeAndRespondProfileClaudeConfig(
	c *gin.Context,
	profileID string,
	profiledScenario string,
	materializeErrorPrefix string,
) {
	updated, ok := h.config.GetProfile(typ.ScenarioClaudeCode, profileID)
	if !ok {
		apierr.Failure(c, http.StatusNotFound, "profile not found")
		return
	}
	baseURL := h.config.LocalBaseURL()
	if _, err := toolconfig.MaterializeCCProfileSettings(h.config, baseURL, h.config.GetModelToken(), profiledScenario, updated); err != nil {
		apierr.Failure(c, http.StatusInternalServerError, materializeErrorPrefix+err.Error())
		return
	}
	refreshed, err := toolconfig.ResolveCCProfileSettings(h.config, baseURL, h.config.GetModelToken(), profiledScenario, updated)
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	response, err := profileClaudeConfigResponse(updated, refreshed)
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, response)
}

// GetProfileClaudeConfig returns the profile's concrete effective values and
// its inherited base so the UI can explain and reset overrides accurately.
func (h *Handler) GetProfileClaudeConfig(c *gin.Context) {
	profile, _, resolved, ok := h.resolveProfileClaudeConfig(c)
	if !ok {
		return
	}
	response, err := profileClaudeConfigResponse(profile, resolved)
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	c.JSON(http.StatusOK, response)
}

// UpdateProfileClaudeConfig persists profile overrides and materializes them
// immediately. CLI launch uses the same resolver and will reproduce the file.
func (h *Handler) UpdateProfileClaudeConfig(c *gin.Context) {
	profile, profiledScenario, resolved, ok := h.resolveProfileClaudeConfig(c)
	if !ok {
		return
	}
	var req ProfileClaudeConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Preferences == nil {
		message := "preferences field is required"
		if err != nil {
			message = err.Error()
		}
		apierr.Failure(c, http.StatusBadRequest, message)
		return
	}
	var overrides *typ.ClaudeCodeProfileConfig
	var err error
	if req.OverrideKeys != nil {
		overrides, err = toolconfig.BuildCCProfileOverrides(*req.Preferences, req.DefaultMode, *req.OverrideKeys)
	} else {
		desiredDefaultMode := req.DefaultMode
		if desiredDefaultMode == "" {
			desiredDefaultMode = resolved.InheritedDefaultMode
		}
		if _, valid := toolconfig.NormalizeClaudeCodeDefaultMode(desiredDefaultMode); !valid {
			apierr.Failure(c, http.StatusBadRequest, "invalid defaultMode: "+desiredDefaultMode)
			return
		}
		overrides, err = toolconfig.DiffCCProfileConfig(resolved.BasePreferences, resolved.InheritedDefaultMode, *req.Preferences, desiredDefaultMode)
	}
	if err != nil {
		apierr.Failure(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.config.UpdateClaudeCodeProfileConfig(typ.ScenarioClaudeCode, profile.ID, overrides); err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	h.materializeAndRespondProfileClaudeConfig(c, profile.ID, profiledScenario,
		"profile preferences were saved but settings could not be generated: ")
}

// DeleteProfileClaudeConfig clears only the profile-specific delta, preserving
// the profile, its rules, and the main configuration it inherits.
func (h *Handler) DeleteProfileClaudeConfig(c *gin.Context) {
	profile, profiledScenario, _, ok := h.resolveProfileClaudeConfig(c)
	if !ok {
		return
	}
	if err := h.config.UpdateClaudeCodeProfileConfig(typ.ScenarioClaudeCode, profile.ID, nil); err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	h.materializeAndRespondProfileClaudeConfig(c, profile.ID, profiledScenario, "")
}

// DeleteProfile deletes a profile by ID
func (h *Handler) DeleteProfile(c *gin.Context) {
	scenario := typ.RuleScenario(c.Param("scenario"))
	if scenario == "" {
		apierr.Failure(c, http.StatusBadRequest, "scenario parameter is required")
		return
	}
	profileID := c.Param("id")
	if profileID == "" {
		apierr.Failure(c, http.StatusBadRequest, "profile id is required")
		return
	}
	if h.config == nil {
		apierr.Failure(c, http.StatusInternalServerError, "config not available")
		return
	}

	// Capture the name before deletion so the derived runtime artifacts can be
	// removed after their source-of-truth config is deleted.
	profileName := ""
	if existing, ok := h.config.GetProfile(scenario, profileID); ok {
		profileName = existing.Name
	}

	if err := h.config.DeleteProfile(scenario, profileID); err != nil {
		apierr.Failure(c, http.StatusBadRequest, err.Error())
		return
	}

	if cleanupErr := toolconfig.RemoveCCProfileArtifacts(profileID, profileName); cleanupErr != nil {
		logrus.WithError(cleanupErr).Warn("failed to clean Claude Code profile artifacts after delete")
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "profile deleted"})
}
