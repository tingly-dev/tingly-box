package guardrails

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/server/module/apierr"
	"github.com/tingly-dev/tingly-box/internal/server/module/bind"

	guardrailsruntime "github.com/tingly-dev/tingly-box/internal/guardrails"
	"github.com/tingly-dev/tingly-box/internal/guardrails/configsource"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	guardrailsevaluate "github.com/tingly-dev/tingly-box/internal/guardrails/evaluate"
	"github.com/tingly-dev/tingly-box/internal/guardrails/registry"
	guardrailsutils "github.com/tingly-dev/tingly-box/internal/guardrails/utils"
)

// Guardrails handler endpoints are grouped here so the admin/config surface is
// easy to scan in one place. Runtime evaluation and request/response mutation
// flows stay in their own files.

// Runtime is the narrow slice of the root server's guardrails
// runtime state (internal/server/guardrails_runtime_adapter.go) that the admin
// surface needs: the current runtime snapshot, the ability to swap it after
// a config edit, and the small set of gating/derived helpers. Declared as an
// interface — rather than depending on *server.Server — to avoid an import
// cycle, since the root server imports this module.
type Runtime interface {
	CurrentGuardrailsRuntime() *guardrailsruntime.Guardrails
	SetGuardrailsRuntime(runtime *guardrailsruntime.Guardrails, context string)
	GetGuardrailsSupportedScenarios() []string
}

// Deps declares exactly what the guardrails admin handlers need
// from the host server.
type Deps struct {
	Config  *config.Config
	Runtime Runtime

	// GuardrailsConfigMu serializes config/policy/group file edits. It is the
	// SAME mutex instance as root server's Server.guardrailsConfigMu (passed
	// in by pointer) so admin edits and any other root-side writer are
	// mutually exclusive.
	GuardrailsConfigMu *sync.Mutex
}

// Handler is the aggregate handler for the guardrails admin surface
// (config editor, policy/group CRUD, registry install, history).
type Handler struct {
	deps Deps
}

// NewHandler constructs the guardrails admin handler.
func NewHandler(deps Deps) *Handler {
	return &Handler{deps: deps}
}

// Config/builtin handler payloads.
type guardrailsConfigResponse struct {
	Path               string                `json:"path"`
	Exists             bool                  `json:"exists"`
	Content            string                `json:"content"`
	Config             guardrailscore.Config `json:"config"`
	Imports            []guardrailsImportRef `json:"imports,omitempty"`
	SupportedScenarios []string              `json:"supported_scenarios"`
}

type guardrailsConfigUpdateRequest struct {
	Content string `json:"content" binding:"required"`
}

type guardrailsConfigUpdateResponse struct {
	Success   bool   `json:"success"`
	Path      string `json:"path"`
	RuleCount int    `json:"rule_count"`
}

type guardrailsImportRef struct {
	Path        string   `json:"path"`
	Name        string   `json:"name"`
	PolicyIDs   []string `json:"policy_ids,omitempty"`
	PolicyCount int      `json:"policy_count"`
}

type guardrailsReloadResponse struct {
	Success   bool   `json:"success"`
	Path      string `json:"path"`
	RuleCount int    `json:"rule_count"`
}

type guardrailsBuiltinsResponse struct {
	Policies []guardrailscore.Policy `json:"policies"`
}

type guardrailsRegistryEntry struct {
	ID     string `json:"id" yaml:"id"`
	Name   string `json:"name,omitempty" yaml:"name,omitempty"`
	Reason string `json:"reason,omitempty" yaml:"reason,omitempty"`
	Path   string `json:"path" yaml:"path"`
}

type guardrailsRegistryResponse struct {
	URL      string                    `json:"url"`
	Policies []guardrailsRegistryEntry `json:"policies"`
}

type guardrailsRegistryInstallRequest struct {
	ID string `json:"id" binding:"required"`
}

type guardrailsRegistryInstallResponse struct {
	Success     bool   `json:"success"`
	RegistryURL string `json:"registry_url"`
	Path        string `json:"path"`
	PolicyID    string `json:"policy_id"`
}

type guardrailsFragmentImportRequest struct {
	Content  string `json:"content" binding:"required"`
	FileName string `json:"file_name,omitempty"`
}

type guardrailsFragmentImportResponse struct {
	Success   bool     `json:"success"`
	Path      string   `json:"path"`
	PolicyIDs []string `json:"policy_ids"`
}

type guardrailsFragmentExportRequest struct {
	Paths []string `json:"paths" binding:"required"`
}

type guardrailsFragmentExportFile struct {
	Path      string   `json:"path"`
	Name      string   `json:"name"`
	Content   string   `json:"content"`
	PolicyIDs []string `json:"policy_ids,omitempty"`
}

type guardrailsFragmentExportResponse struct {
	Success bool                           `json:"success"`
	Files   []guardrailsFragmentExportFile `json:"files"`
}

func guardrailsRegistryEntries(policies []registry.Entry) []guardrailsRegistryEntry {
	if policies == nil {
		return nil
	}
	out := make([]guardrailsRegistryEntry, len(policies))
	for i, p := range policies {
		out[i] = guardrailsRegistryEntry(p)
	}
	return out
}

// Policy/group editor payloads.
type guardrailsPolicyUpdateRequest struct {
	ID      *string                     `json:"id,omitempty"`
	Name    *string                     `json:"name,omitempty"`
	Groups  *[]string                   `json:"groups,omitempty"`
	Kind    *string                     `json:"kind,omitempty"`
	Enabled *bool                       `json:"enabled,omitempty"`
	Scope   *guardrailscore.Scope       `json:"scope,omitempty"`
	Match   *guardrailscore.PolicyMatch `json:"match,omitempty"`
	Verdict *string                     `json:"verdict,omitempty"`
	Reason  *string                     `json:"reason,omitempty"`
}

type guardrailsPolicyCreateRequest struct {
	ID      string                     `json:"id" binding:"required"`
	Name    string                     `json:"name,omitempty"`
	Groups  []string                   `json:"groups,omitempty"`
	Kind    string                     `json:"kind" binding:"required"`
	Enabled *bool                      `json:"enabled,omitempty"`
	Scope   guardrailscore.Scope       `json:"scope,omitempty"`
	Match   guardrailscore.PolicyMatch `json:"match"`
	Verdict string                     `json:"verdict,omitempty"`
	Reason  string                     `json:"reason,omitempty"`
}

type guardrailsPolicyUpdateResponse struct {
	Success  bool   `json:"success"`
	Path     string `json:"path"`
	PolicyID string `json:"policy_id"`
}

type guardrailsGroupUpdateRequest struct {
	ID       *string `json:"id,omitempty"`
	Name     *string `json:"name,omitempty"`
	Enabled  *bool   `json:"enabled,omitempty"`
	Severity *string `json:"severity,omitempty"`
}

type guardrailsGroupCreateRequest struct {
	ID       string `json:"id" binding:"required"`
	Name     string `json:"name,omitempty"`
	Enabled  *bool  `json:"enabled,omitempty"`
	Severity string `json:"severity,omitempty"`
}

type guardrailsGroupUpdateResponse struct {
	Success bool   `json:"success"`
	Path    string `json:"path"`
	GroupID string `json:"group_id"`
}

type guardrailsHistoryResponse struct {
	Success bool                    `json:"success"`
	Data    []guardrailsutils.Entry `json:"data"`
}

type guardrailsSuccessResponse struct {
	Success bool `json:"success"`
}

func guardrailsImportRefs(rootPath string, rootCfg guardrailscore.Config, imported map[string]guardrailscore.Config) []guardrailsImportRef {
	refs := make([]guardrailsImportRef, 0, len(rootCfg.Imports))
	for _, importPath := range rootCfg.Imports {
		if strings.TrimSpace(importPath) == "" {
			continue
		}
		resolved := configsource.ResolveImportPath(rootPath, importPath)
		childCfg, ok := imported[resolved]
		if !ok {
			continue
		}
		policyIDs := make([]string, 0, len(childCfg.Policies))
		for _, policy := range childCfg.Policies {
			if strings.TrimSpace(policy.ID) == "" {
				continue
			}
			policyIDs = append(policyIDs, policy.ID)
		}
		refs = append(refs, guardrailsImportRef{
			Path:        importPath,
			Name:        filepath.Base(resolved),
			PolicyIDs:   policyIDs,
			PolicyCount: len(policyIDs),
		})
	}
	return refs
}

// Guardrails config/storage path helpers (guardrailspath.Dir,
// guardrailspath.FindConfig, etc.) live in internal/server/guardrailspath
// since both this admin surface and the AI Model API's runtime evaluation
// need them, and webui cannot import root server without an import cycle.

// Guardrails Builtins And Config Handlers

// GetGuardrailsBuiltins returns curated builtin policies for the Guardrails UI.
func (h *Handler) GetGuardrailsBuiltins(c *gin.Context) {
	policies, err := guardrailsruntime.LoadBuiltinPolicies()
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	c.JSON(200, guardrailsBuiltinsResponse{Policies: policies})
}

// GetGuardrailsRegistry lists downloadable policies from a remote registry.
func (h *Handler) GetGuardrailsRegistry(c *gin.Context) {
	if strings.TrimSpace(registry.IndexURL) == "" {
		apierr.Failure(c, http.StatusServiceUnavailable, "guardrails registry source is not configured")
		return
	}

	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	forceRefresh := c.Query("refresh") == "1" || strings.EqualFold(c.Query("refresh"), "true")
	index, err := registry.LoadIndex(c.Request.Context(), config.RegistryCachePath(h.deps.Config.ConfigDir), registry.IndexURL, forceRefresh)
	if err != nil {
		apierr.Failure(c, http.StatusBadGateway, err.Error())
		return
	}

	c.JSON(http.StatusOK, guardrailsRegistryResponse{
		URL:      registry.IndexURL,
		Policies: guardrailsRegistryEntries(index.Policies),
	})
}

// GetGuardrailsConfig returns the current guardrails config file content and parsed config.
func (h *Handler) GetGuardrailsConfig(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	path, err := config.FindConfig(h.deps.Config.ConfigDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "no guardrails config") {
			defaultPath := config.ConfigPath(h.deps.Config.ConfigDir)
			c.JSON(200, guardrailsConfigResponse{
				Path:               defaultPath,
				Exists:             false,
				Content:            "",
				Config:             guardrailscore.Config{},
				Imports:            nil,
				SupportedScenarios: h.deps.Runtime.GetGuardrailsSupportedScenarios(),
			})
			return
		}
		apierr.Failure(c, 500, err.Error())
		return
	}

	data, err := os.ReadFile(path)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	rootCfg, importedCfgs, fullCfg, err := configsource.Load(path)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	c.JSON(200, guardrailsConfigResponse{
		Path:               path,
		Exists:             true,
		Content:            string(data),
		Config:             guardrailsevaluate.StorageConfig(fullCfg),
		Imports:            guardrailsImportRefs(path, rootCfg, importedCfgs),
		SupportedScenarios: h.deps.Runtime.GetGuardrailsSupportedScenarios(),
	})
}

// UpdateGuardrailsConfig saves a new guardrails config and reloads the engine.
func (h *Handler) UpdateGuardrailsConfig(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	var req guardrailsConfigUpdateRequest
	if !bind.JSON(c, &req, apierr.Failure) {
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		apierr.Failure(c, 400, "content is empty")
		return
	}

	cfg, err := configsource.Decode([]byte(req.Content))
	if err != nil {
		apierr.Failure(c, 400, err.Error())
		return
	}

	h.deps.GuardrailsConfigMu.Lock()
	defer h.deps.GuardrailsConfigMu.Unlock()

	path, err := config.EnsurePath(h.deps.Config.ConfigDir)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	if err := h.persistGuardrailsConfigAndReload(path, cfg, []byte(req.Content), "guardrails config update"); err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	logrus.Infof("Guardrails config updated: %s", path)

	c.JSON(200, guardrailsConfigUpdateResponse{
		Success:   true,
		Path:      path,
		RuleCount: configsource.CountPolicies(cfg),
	})
}

// ImportGuardrailsFragment appends one or more policies from a fragment file
// into guardrails/custom/import.yaml and ensures the root config imports it.
func (h *Handler) ImportGuardrailsFragment(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	var req guardrailsFragmentImportRequest
	if !bind.JSON(c, &req, apierr.Failure) {
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		apierr.Failure(c, 400, "content is empty")
		return
	}

	fragmentCfg, err := configsource.DecodeFile([]byte(req.Content))
	if err != nil {
		apierr.Failure(c, 400, err.Error())
		return
	}
	if err := guardrailsruntime.ValidateImportedFragment(fragmentCfg); err != nil {
		apierr.Failure(c, 400, err.Error())
		return
	}
	if len(fragmentCfg.Policies) == 0 {
		apierr.Failure(c, 400, "imported fragment does not contain any policies")
		return
	}

	h.deps.GuardrailsConfigMu.Lock()
	defer h.deps.GuardrailsConfigMu.Unlock()

	path, err := config.EnsurePath(h.deps.Config.ConfigDir)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	rootCfg := guardrailscore.Config{}
	importedCfgs := map[string]guardrailscore.Config{}
	fullCfg := guardrailscore.Config{}
	if _, err := os.Stat(path); err == nil {
		rootCfg, importedCfgs, fullCfg, err = configsource.Load(path)
		if err != nil {
			apierr.Failure(c, 400, err.Error())
			return
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		apierr.Failure(c, 500, err.Error())
		return
	}

	if err := configsource.ValidateNewPolicyIDs(fragmentCfg, fullCfg); err != nil {
		apierr.Failure(c, 409, err.Error())
		return
	}

	rootGroupUpdated := false
	if configsource.UsesGroup(fragmentCfg.Policies, configsource.DefaultGroup.ID) {
		rootGroupUpdated = configsource.EnsureDefaultGroup(&rootCfg)
	}
	if !configsource.GroupsExist(rootCfg.Groups, configsource.CollectGroups(fragmentCfg.Policies)) {
		apierr.Failure(c, 400, "imported fragment references unknown policy groups")
		return
	}

	targetPath := filepath.Join(config.CustomDir(h.deps.Config.ConfigDir), "import.yaml")
	rootUpdated := configsource.EnsureImport(&rootCfg, path, targetPath)
	targetCfg := importedCfgs[targetPath]
	targetCfg.Policies = append(targetCfg.Policies, fragmentCfg.Policies...)
	importedCfgs[targetPath] = targetCfg
	mergedCfg := configsource.MergeImports(rootCfg, importedCfgs, path)

	targetData, err := configsource.MarshalFragment(targetCfg)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	writes := []guardrailsFileWrite{{Path: targetPath, Data: targetData}}
	if rootUpdated || rootGroupUpdated {
		rootData, err := config.MarshalConfig(rootCfg)
		if err != nil {
			apierr.Failure(c, 500, err.Error())
			return
		}
		writes = append(writes, guardrailsFileWrite{Path: path, Data: rootData})
	}
	if err := h.persistGuardrailsFilesAndReload(mergedCfg, writes, "guardrails fragment import"); err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	c.JSON(200, guardrailsFragmentImportResponse{
		Success:   true,
		Path:      targetPath,
		PolicyIDs: configsource.PolicyIDs(fragmentCfg),
	})
}

// ExportGuardrailsFragments returns the raw imported fragment files selected by
// the user so the UI can download one or more source files directly.
func (h *Handler) ExportGuardrailsFragments(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	var req guardrailsFragmentExportRequest
	if !bind.JSON(c, &req, apierr.Failure) {
		return
	}
	if len(req.Paths) == 0 {
		apierr.Failure(c, 400, "at least one import path is required")
		return
	}

	h.deps.GuardrailsConfigMu.Lock()
	defer h.deps.GuardrailsConfigMu.Unlock()

	path, err := config.FindConfig(h.deps.Config.ConfigDir)
	if err != nil {
		apierr.Failure(c, 404, err.Error())
		return
	}

	rootCfg, importedCfgs, _, err := configsource.Load(path)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	allowed := make(map[string]string, len(rootCfg.Imports))
	for _, importPath := range rootCfg.Imports {
		if strings.TrimSpace(importPath) == "" {
			continue
		}
		allowed[importPath] = configsource.ResolveImportPath(path, importPath)
	}

	files := make([]guardrailsFragmentExportFile, 0, len(req.Paths))
	seen := make(map[string]struct{}, len(req.Paths))
	for _, importPath := range req.Paths {
		importPath = strings.TrimSpace(importPath)
		if importPath == "" {
			continue
		}
		if _, ok := seen[importPath]; ok {
			continue
		}
		seen[importPath] = struct{}{}

		resolved, ok := allowed[importPath]
		if !ok {
			apierr.Failure(c, 404, fmt.Sprintf("import %q not found", importPath))
			return
		}
		data, err := os.ReadFile(resolved)
		if err != nil {
			apierr.Failure(c, 500, err.Error())
			return
		}
		childCfg := importedCfgs[resolved]
		files = append(files, guardrailsFragmentExportFile{
			Path:      importPath,
			Name:      filepath.Base(resolved),
			Content:   string(data),
			PolicyIDs: configsource.PolicyIDs(childCfg),
		})
	}
	if len(files) == 0 {
		apierr.Failure(c, 400, "no imports selected")
		return
	}

	c.JSON(200, guardrailsFragmentExportResponse{
		Success: true,
		Files:   files,
	})
}

// ReloadGuardrailsConfig reloads guardrails from disk and rebuilds the runtime.
func (h *Handler) ReloadGuardrailsConfig(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	path, err := config.FindConfig(h.deps.Config.ConfigDir)
	if err != nil {
		apierr.Failure(c, 404, err.Error())
		return
	}

	cfg, err := guardrailsruntime.LoadConfig(path)
	if err != nil {
		apierr.Failure(c, 400, err.Error())
		return
	}

	if err := h.rebuildGuardrailsRuntime(cfg, "guardrails config reload"); err != nil {
		apierr.Failure(c, 400, err.Error())
		return
	}
	logrus.Infof("Guardrails config reloaded: %s", path)

	c.JSON(200, guardrailsReloadResponse{
		Success:   true,
		Path:      path,
		RuleCount: configsource.CountPolicies(cfg),
	})
}

// InstallGuardrailsRegistryPolicy downloads a remote policy fragment into
// guardrails/remote and wires it into root imports.
func (h *Handler) InstallGuardrailsRegistryPolicy(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, http.StatusInternalServerError, "config directory not set")
		return
	}
	if strings.TrimSpace(registry.IndexURL) == "" {
		apierr.Failure(c, http.StatusServiceUnavailable, "guardrails registry source is not configured")
		return
	}

	var req guardrailsRegistryInstallRequest
	if !bind.JSON(c, &req, apierr.Failure) {
		return
	}

	policyID := strings.TrimSpace(req.ID)
	if policyID == "" {
		apierr.Failure(c, http.StatusBadRequest, "id is required")
		return
	}
	installLog := logrus.WithField("policy_id", policyID)
	installLog.Info("Guardrails registry install started")

	installCtx, cancel := context.WithTimeout(c.Request.Context(), 75*time.Second)
	defer cancel()

	index, err := registry.LoadIndex(installCtx, config.RegistryCachePath(h.deps.Config.ConfigDir), registry.IndexURL, false)
	if err != nil {
		installLog.WithError(err).Warn("Guardrails registry install failed loading registry index")
		apierr.Failure(c, registry.FetchStatus(err), err.Error())
		return
	}

	var entry *registry.Entry
	for i := range index.Policies {
		if index.Policies[i].ID == policyID {
			entry = &index.Policies[i]
			break
		}
	}
	if entry == nil {
		apierr.Failure(c, http.StatusNotFound, "policy not found in registry")
		return
	}
	if strings.TrimSpace(entry.Path) == "" {
		apierr.Failure(c, http.StatusBadRequest, "registry policy is missing path")
		return
	}
	installLog.WithField("entry_path", entry.Path).Info("Guardrails registry downloading policy fragment")

	fragmentData, fragmentCfg, err := registry.DownloadFragment(installCtx, registry.IndexURL, *entry)
	if err != nil {
		installLog.WithError(err).Warn("Guardrails registry install failed downloading fragment")
		apierr.Failure(c, registry.FetchStatus(err), err.Error())
		return
	}
	fragmentCfg, err = registry.SelectPolicy(fragmentCfg, policyID)
	if err != nil {
		apierr.Failure(c, http.StatusBadRequest, err.Error())
		return
	}
	fragmentData, err = configsource.MarshalFragment(fragmentCfg)
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}

	h.deps.GuardrailsConfigMu.Lock()
	defer h.deps.GuardrailsConfigMu.Unlock()

	path, err := config.EnsurePath(h.deps.Config.ConfigDir)
	if err != nil {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}

	rootCfg := guardrailscore.Config{}
	importedCfgs := map[string]guardrailscore.Config{}
	fullCfg := guardrailscore.Config{}
	if _, err := os.Stat(path); err == nil {
		rootCfg, importedCfgs, fullCfg, err = configsource.Load(path)
		if err != nil {
			apierr.Failure(c, http.StatusBadRequest, err.Error())
			return
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}

	for _, policy := range fullCfg.Policies {
		if policy.ID == policyID {
			apierr.Failure(c, http.StatusConflict, "policy already exists")
			return
		}
	}

	rootGroupUpdated := false
	if configsource.UsesGroup(fragmentCfg.Policies, configsource.DefaultGroup.ID) {
		rootGroupUpdated = configsource.EnsureDefaultGroup(&rootCfg)
	}
	if !configsource.GroupsExist(rootCfg.Groups, configsource.CollectGroups(fragmentCfg.Policies)) {
		apierr.Failure(c, http.StatusBadRequest, "registry policy references unknown policy groups")
		return
	}

	targetPath := filepath.Join(config.RemoteDir(h.deps.Config.ConfigDir), policyID+".yaml")
	installLog.WithField("target_path", targetPath).Info("Guardrails registry writing installed policy")
	rootUpdated := configsource.EnsureImport(&rootCfg, path, targetPath)
	importedCfgs[targetPath] = fragmentCfg
	mergedCfg := configsource.MergeImports(rootCfg, importedCfgs, path)

	writes := []guardrailsFileWrite{{Path: targetPath, Data: fragmentData}}
	if rootUpdated || rootGroupUpdated {
		rootData, err := config.MarshalConfig(rootCfg)
		if err != nil {
			apierr.Failure(c, http.StatusInternalServerError, err.Error())
			return
		}
		writes = append(writes, guardrailsFileWrite{Path: path, Data: rootData})
	}
	if err := h.persistGuardrailsFilesAndReload(mergedCfg, writes, "guardrails registry install"); err != nil {
		installLog.WithError(err).Warn("Guardrails registry install failed persisting files")
		apierr.Failure(c, http.StatusInternalServerError, err.Error())
		return
	}
	installLog.Info("Guardrails registry install completed")

	c.JSON(http.StatusOK, guardrailsRegistryInstallResponse{
		Success:     true,
		RegistryURL: registry.IndexURL,
		Path:        targetPath,
		PolicyID:    policyID,
	})
}

// Guardrails Policy Handlers

// UpdateGuardrailsPolicy updates a single policy and reloads the engine.
func (h *Handler) UpdateGuardrailsPolicy(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	policyID := c.Param("id")
	if strings.TrimSpace(policyID) == "" {
		apierr.Failure(c, 400, "policy id is required")
		return
	}

	var req guardrailsPolicyUpdateRequest
	if !bind.JSON(c, &req, apierr.Failure) {
		return
	}

	h.deps.GuardrailsConfigMu.Lock()
	defer h.deps.GuardrailsConfigMu.Unlock()

	path, err := config.EnsurePath(h.deps.Config.ConfigDir)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	rootCfg, importedCfgs, fullCfg, err := configsource.Load(path)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	if !guardrailsevaluate.IsPolicyConfig(fullCfg) {
		apierr.Failure(c, 400, "policy editor APIs require a policy config")
		return
	}

	sourcePath, err := configsource.FindPolicySource(path, rootCfg, importedCfgs, policyID)
	if err != nil {
		apierr.Failure(c, 404, "policy not found")
		return
	}

	sourceCfg := rootCfg
	if sourcePath != path {
		sourceCfg = importedCfgs[sourcePath]
	}

	found := false
	supportedScenarios := h.deps.Runtime.GetGuardrailsSupportedScenarios()
	for i := range sourceCfg.Policies {
		if sourceCfg.Policies[i].ID != policyID {
			continue
		}
		if req.ID != nil && strings.TrimSpace(*req.ID) != "" && *req.ID != policyID {
			for _, existing := range fullCfg.Policies {
				if existing.ID == *req.ID && existing.ID != policyID {
					apierr.Failure(c, 409, "policy already exists")
					return
				}
			}
			sourceCfg.Policies[i].ID = *req.ID
		}
		if req.Name != nil {
			sourceCfg.Policies[i].Name = *req.Name
		}
		if req.Groups != nil {
			nextGroups := configsource.NormalizeGroups(*req.Groups)
			if !configsource.GroupsExist(fullCfg.Groups, nextGroups) {
				apierr.Failure(c, 400, "one or more policy groups do not exist")
				return
			}
			sourceCfg.Policies[i].Groups = nextGroups
		}
		if req.Kind != nil && strings.TrimSpace(*req.Kind) != "" {
			sourceCfg.Policies[i].Kind = guardrailscore.PolicyKind(*req.Kind)
		}
		if req.Enabled != nil {
			sourceCfg.Policies[i].Enabled = *req.Enabled
		}
		if req.Scope != nil {
			sourceCfg.Policies[i].Scope = configsource.NormalizeScope(*req.Scope, supportedScenarios)
		}
		if req.Match != nil {
			sourceCfg.Policies[i].Match = *req.Match
		}
		if req.Verdict != nil {
			sourceCfg.Policies[i].Verdict = guardrailscore.Verdict(*req.Verdict)
		}
		if req.Reason != nil {
			sourceCfg.Policies[i].Reason = *req.Reason
		}
		found = true
		policyID = sourceCfg.Policies[i].ID
		break
	}
	if !found {
		apierr.Failure(c, 404, "policy not found")
		return
	}

	if sourcePath == path {
		rootCfg = sourceCfg
	} else {
		importedCfgs[sourcePath] = sourceCfg
	}
	mergedCfg := configsource.MergeImports(rootCfg, importedCfgs, path)

	updated, err := configsource.MarshalFragment(sourceCfg)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	if sourcePath == path {
		updated, err = config.MarshalConfig(sourceCfg)
		if err != nil {
			apierr.Failure(c, 500, err.Error())
			return
		}
	}
	if err := h.persistGuardrailsFilesAndReload(mergedCfg, []guardrailsFileWrite{{Path: sourcePath, Data: updated}}, "guardrails policy update"); err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	logrus.Infof("Guardrails policy updated: %s", policyID)

	c.JSON(200, guardrailsPolicyUpdateResponse{
		Success:  true,
		Path:     sourcePath,
		PolicyID: policyID,
	})
}

// CreateGuardrailsPolicy creates a new policy and reloads the engine.
func (h *Handler) CreateGuardrailsPolicy(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	var req guardrailsPolicyCreateRequest
	if !bind.JSON(c, &req, apierr.Failure) {
		return
	}
	if strings.TrimSpace(req.ID) == "" || strings.TrimSpace(req.Kind) == "" {
		apierr.Failure(c, 400, "id and kind are required")
		return
	}

	h.deps.GuardrailsConfigMu.Lock()
	defer h.deps.GuardrailsConfigMu.Unlock()

	path, err := config.EnsurePath(h.deps.Config.ConfigDir)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	rootCfg := guardrailscore.Config{}
	importedCfgs := map[string]guardrailscore.Config{}
	fullCfg := guardrailscore.Config{}
	if _, err := os.Stat(path); err == nil {
		rootCfg, importedCfgs, fullCfg, err = configsource.Load(path)
		if err != nil {
			apierr.Failure(c, 400, err.Error())
			return
		}
		if !guardrailsevaluate.IsPolicyConfig(fullCfg) {
			apierr.Failure(c, 400, "policy editor APIs require a policy config")
			return
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		apierr.Failure(c, 500, err.Error())
		return
	}

	for _, policy := range fullCfg.Policies {
		if policy.ID == req.ID {
			apierr.Failure(c, 409, "policy already exists")
			return
		}
	}
	policyGroups := configsource.NormalizeGroups(req.Groups)
	if !configsource.GroupsExist(fullCfg.Groups, policyGroups) {
		apierr.Failure(c, 400, "one or more policy groups do not exist")
		return
	}

	newPolicy := guardrailscore.Policy{
		ID:      req.ID,
		Name:    req.Name,
		Groups:  policyGroups,
		Kind:    guardrailscore.PolicyKind(req.Kind),
		Enabled: req.Enabled != nil && *req.Enabled,
		Scope:   configsource.NormalizeScope(req.Scope, h.deps.Runtime.GetGuardrailsSupportedScenarios()),
		Match:   req.Match,
		Verdict: guardrailscore.Verdict(req.Verdict),
		Reason:  req.Reason,
	}

	builtinIDs, err := configsource.BuiltinPolicyIDs()
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	targetPath := filepath.Join(config.CustomDir(h.deps.Config.ConfigDir), "policies.yaml")
	if _, isBuiltin := builtinIDs[newPolicy.ID]; isBuiltin {
		targetPath = filepath.Join(config.BuiltinDir(h.deps.Config.ConfigDir), newPolicy.ID+".yaml")
	}
	rootUpdated := configsource.EnsureImport(&rootCfg, path, targetPath)
	targetCfg := importedCfgs[targetPath]
	targetCfg.Policies = append(targetCfg.Policies, newPolicy)

	importedCfgs[targetPath] = targetCfg
	mergedCfg := configsource.MergeImports(rootCfg, importedCfgs, path)

	targetData, err := configsource.MarshalFragment(targetCfg)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	writes := []guardrailsFileWrite{{Path: targetPath, Data: targetData}}
	if rootUpdated {
		rootData, err := config.MarshalConfig(rootCfg)
		if err != nil {
			apierr.Failure(c, 500, err.Error())
			return
		}
		writes = append(writes, guardrailsFileWrite{Path: path, Data: rootData})
	}
	if err := h.persistGuardrailsFilesAndReload(mergedCfg, writes, "guardrails policy create"); err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	logrus.Infof("Guardrails policy created: %s", req.ID)

	c.JSON(200, guardrailsPolicyUpdateResponse{
		Success:  true,
		Path:     targetPath,
		PolicyID: req.ID,
	})
}

// DeleteGuardrailsPolicy deletes a policy and reloads the engine.
func (h *Handler) DeleteGuardrailsPolicy(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	policyID := c.Param("id")
	if strings.TrimSpace(policyID) == "" {
		apierr.Failure(c, 400, "policy id is required")
		return
	}

	h.deps.GuardrailsConfigMu.Lock()
	defer h.deps.GuardrailsConfigMu.Unlock()

	path, err := config.EnsurePath(h.deps.Config.ConfigDir)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	rootCfg, importedCfgs, fullCfg, err := configsource.Load(path)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	if !guardrailsevaluate.IsPolicyConfig(fullCfg) {
		apierr.Failure(c, 400, "policy editor APIs require a policy config")
		return
	}

	sourcePath, err := configsource.FindPolicySource(path, rootCfg, importedCfgs, policyID)
	if err != nil {
		apierr.Failure(c, 404, "policy not found")
		return
	}

	sourceCfg := rootCfg
	if sourcePath != path {
		sourceCfg = importedCfgs[sourcePath]
	}

	nextPolicies := make([]guardrailscore.Policy, 0, len(sourceCfg.Policies))
	found := false
	for _, policy := range sourceCfg.Policies {
		if policy.ID == policyID {
			found = true
			continue
		}
		nextPolicies = append(nextPolicies, policy)
	}
	if !found {
		apierr.Failure(c, 404, "policy not found")
		return
	}
	sourceCfg.Policies = nextPolicies

	if sourcePath == path {
		rootCfg = sourceCfg
	} else {
		importedCfgs[sourcePath] = sourceCfg
	}
	mergedCfg := configsource.MergeImports(rootCfg, importedCfgs, path)

	updated, err := configsource.MarshalFragment(sourceCfg)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	if sourcePath == path {
		updated, err = config.MarshalConfig(sourceCfg)
		if err != nil {
			apierr.Failure(c, 500, err.Error())
			return
		}
	}
	if err := h.persistGuardrailsFilesAndReload(mergedCfg, []guardrailsFileWrite{{Path: sourcePath, Data: updated}}, "guardrails policy delete"); err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	logrus.Infof("Guardrails policy deleted: %s", policyID)

	c.JSON(200, guardrailsPolicyUpdateResponse{
		Success:  true,
		Path:     sourcePath,
		PolicyID: policyID,
	})
}

// Guardrails Group Handlers

// UpdateGuardrailsGroup updates a single group and reloads the engine.
func (h *Handler) UpdateGuardrailsGroup(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	groupID := c.Param("id")
	if strings.TrimSpace(groupID) == "" {
		apierr.Failure(c, 400, "group id is required")
		return
	}

	var req guardrailsGroupUpdateRequest
	if !bind.JSON(c, &req, apierr.Failure) {
		return
	}

	h.deps.GuardrailsConfigMu.Lock()
	defer h.deps.GuardrailsConfigMu.Unlock()

	path, err := config.EnsurePath(h.deps.Config.ConfigDir)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	rootCfg, importedCfgs, fullCfg, err := configsource.Load(path)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	if !guardrailsevaluate.IsPolicyConfig(fullCfg) {
		apierr.Failure(c, 400, "group editor APIs require a policy config")
		return
	}

	found := false
	renamed := false
	originalGroupID := groupID
	for i := range rootCfg.Groups {
		if rootCfg.Groups[i].ID != groupID {
			continue
		}
		if req.ID != nil && strings.TrimSpace(*req.ID) != "" && *req.ID != groupID {
			for _, existing := range rootCfg.Groups {
				if existing.ID == *req.ID {
					apierr.Failure(c, 409, "group already exists")
					return
				}
			}
			rootCfg.Groups[i].ID = *req.ID
			renamed = true
		}
		if req.Name != nil {
			rootCfg.Groups[i].Name = *req.Name
		}
		if req.Enabled != nil {
			rootCfg.Groups[i].Enabled = *req.Enabled
		}
		if req.Severity != nil {
			rootCfg.Groups[i].Severity = *req.Severity
		}
		groupID = rootCfg.Groups[i].ID
		found = true
		break
	}
	if !found {
		apierr.Failure(c, 404, "group not found")
		return
	}

	writes := make([]guardrailsFileWrite, 0, len(importedCfgs)+1)
	if renamed {
		configsource.RenameGroupRefs(rootCfg.Policies, originalGroupID, groupID)
		for _, importPath := range rootCfg.Imports {
			resolved := configsource.ResolveImportPath(path, importPath)
			childCfg, ok := importedCfgs[resolved]
			if !ok {
				continue
			}
			if !configsource.RenameGroupRefs(childCfg.Policies, originalGroupID, groupID) {
				continue
			}
			importedCfgs[resolved] = childCfg
			childData, err := configsource.MarshalFragment(childCfg)
			if err != nil {
				apierr.Failure(c, 500, err.Error())
				return
			}
			writes = append(writes, guardrailsFileWrite{Path: resolved, Data: childData})
		}
	}

	mergedCfg := configsource.MergeImports(rootCfg, importedCfgs, path)
	updated, err := config.MarshalConfig(rootCfg)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	writes = append(writes, guardrailsFileWrite{Path: path, Data: updated})
	if err := h.persistGuardrailsFilesAndReload(mergedCfg, writes, "guardrails group update"); err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	logrus.Infof("Guardrails group updated: %s", groupID)

	c.JSON(200, guardrailsGroupUpdateResponse{
		Success: true,
		Path:    path,
		GroupID: groupID,
	})
}

// CreateGuardrailsGroup creates a new group and reloads the engine.
func (h *Handler) CreateGuardrailsGroup(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	var req guardrailsGroupCreateRequest
	if !bind.JSON(c, &req, apierr.Failure) {
		return
	}
	if strings.TrimSpace(req.ID) == "" {
		apierr.Failure(c, 400, "id is required")
		return
	}

	h.deps.GuardrailsConfigMu.Lock()
	defer h.deps.GuardrailsConfigMu.Unlock()

	path, err := config.EnsurePath(h.deps.Config.ConfigDir)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	rootCfg := guardrailscore.Config{}
	importedCfgs := map[string]guardrailscore.Config{}
	fullCfg := guardrailscore.Config{}
	if _, err := os.Stat(path); err == nil {
		rootCfg, importedCfgs, fullCfg, err = configsource.Load(path)
		if err != nil {
			apierr.Failure(c, 400, err.Error())
			return
		}
		if !guardrailsevaluate.IsPolicyConfig(fullCfg) {
			apierr.Failure(c, 400, "group editor APIs require a policy config")
			return
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		apierr.Failure(c, 500, err.Error())
		return
	}

	for _, group := range rootCfg.Groups {
		if group.ID == req.ID {
			apierr.Failure(c, 409, "group already exists")
			return
		}
	}

	rootCfg.Groups = append(rootCfg.Groups, guardrailscore.PolicyGroup{
		ID:       req.ID,
		Name:     req.Name,
		Enabled:  req.Enabled != nil && *req.Enabled,
		Severity: req.Severity,
	})

	mergedCfg := configsource.MergeImports(rootCfg, importedCfgs, path)
	updated, err := config.MarshalConfig(rootCfg)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	if err := h.persistGuardrailsFilesAndReload(mergedCfg, []guardrailsFileWrite{{Path: path, Data: updated}}, "guardrails group create"); err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	logrus.Infof("Guardrails group created: %s", req.ID)

	c.JSON(200, guardrailsGroupUpdateResponse{
		Success: true,
		Path:    path,
		GroupID: req.ID,
	})
}

// DeleteGuardrailsGroup deletes a group and reloads the engine.
func (h *Handler) DeleteGuardrailsGroup(c *gin.Context) {
	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	groupID := c.Param("id")
	if strings.TrimSpace(groupID) == "" {
		apierr.Failure(c, 400, "group id is required")
		return
	}
	if groupID == guardrailscore.DefaultPolicyGroupID {
		apierr.Failure(c, 400, "default group cannot be deleted")
		return
	}

	h.deps.GuardrailsConfigMu.Lock()
	defer h.deps.GuardrailsConfigMu.Unlock()

	path, err := config.EnsurePath(h.deps.Config.ConfigDir)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}

	rootCfg, importedCfgs, fullCfg, err := configsource.Load(path)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	if !guardrailsevaluate.IsPolicyConfig(fullCfg) {
		apierr.Failure(c, 400, "group editor APIs require a policy config")
		return
	}

	for _, policy := range fullCfg.Policies {
		for _, policyGroupID := range configsource.NormalizeGroups(policy.Groups) {
			if policyGroupID == groupID {
				apierr.Failure(c, 400, "group is still referenced by one or more policies")
				return
			}
		}
	}

	nextGroups := make([]guardrailscore.PolicyGroup, 0, len(rootCfg.Groups))
	found := false
	for _, group := range rootCfg.Groups {
		if group.ID == groupID {
			found = true
			continue
		}
		nextGroups = append(nextGroups, group)
	}
	if !found {
		apierr.Failure(c, 404, "group not found")
		return
	}
	rootCfg.Groups = nextGroups

	mergedCfg := configsource.MergeImports(rootCfg, importedCfgs, path)
	updated, err := config.MarshalConfig(rootCfg)
	if err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	if err := h.persistGuardrailsFilesAndReload(mergedCfg, []guardrailsFileWrite{{Path: path, Data: updated}}, "guardrails group delete"); err != nil {
		apierr.Failure(c, 500, err.Error())
		return
	}
	logrus.Infof("Guardrails group deleted: %s", groupID)

	c.JSON(200, guardrailsGroupUpdateResponse{
		Success: true,
		Path:    path,
		GroupID: groupID,
	})
}

// Guardrails History Handlers

// GetGuardrailsHistory returns the most recent guardrails history rows.
func (h *Handler) GetGuardrailsHistory(c *gin.Context) {
	runtime := h.deps.Runtime.CurrentGuardrailsRuntime()
	history := (*guardrailsutils.Store)(nil)
	if runtime != nil {
		history = runtime.HistoryStore()
	}
	if history == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"data":    []guardrailsutils.Entry{},
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    history.List(200),
	})
}

// ClearGuardrailsHistory deletes all persisted guardrails history rows.
func (h *Handler) ClearGuardrailsHistory(c *gin.Context) {
	runtime := h.deps.Runtime.CurrentGuardrailsRuntime()
	if runtime != nil && runtime.HistoryStore() != nil {
		runtime.HistoryStore().Clear()
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
	})
}

type guardrailsFileWrite struct {
	Path string
	Data []byte
}

// Build a replacement runtime before writing updated config so invalid changes
// never leave disk and memory out of sync.
func (h *Handler) rebuildGuardrailsRuntime(cfg guardrailscore.Config, context string) error {
	policy, err := guardrailsevaluate.BuildPolicyEngine(cfg, guardrailsevaluate.Dependencies{})
	if err != nil {
		return err
	}
	h.deps.Runtime.SetGuardrailsRuntime(&guardrailsruntime.Guardrails{Policy: policy}, context)
	return nil
}

func (h *Handler) persistGuardrailsConfigAndReload(path string, cfg guardrailscore.Config, data []byte, context string) error {
	policy, err := buildGuardrailsPolicyEngineForConfigData(path, cfg, data)
	if err != nil {
		return err
	}
	if err := config.WriteFileAtomic(path, data); err != nil {
		return err
	}
	h.deps.Runtime.SetGuardrailsRuntime(&guardrailsruntime.Guardrails{Policy: policy}, context)
	return nil
}

func buildGuardrailsPolicyEngineForConfigData(path string, cfg guardrailscore.Config, data []byte) (*guardrailsevaluate.PolicyEngine, error) {
	if len(cfg.Imports) == 0 {
		return guardrailsevaluate.BuildPolicyEngine(cfg, guardrailsevaluate.Dependencies{})
	}

	dir := filepath.Dir(path)
	pattern := "guardrails-config-*" + filepath.Ext(path)
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}

	resolvedCfg, err := guardrailsruntime.LoadConfig(tmpPath)
	if err != nil {
		return nil, err
	}
	return guardrailsevaluate.BuildPolicyEngine(resolvedCfg, guardrailsevaluate.Dependencies{})
}

func (h *Handler) persistGuardrailsFilesAndReload(mergedCfg guardrailscore.Config, writes []guardrailsFileWrite, context string) error {
	policy, err := guardrailsevaluate.BuildPolicyEngine(mergedCfg, guardrailsevaluate.Dependencies{})
	if err != nil {
		return err
	}
	for _, write := range writes {
		if err := config.WriteFileAtomic(write.Path, write.Data); err != nil {
			return err
		}
	}
	h.deps.Runtime.SetGuardrailsRuntime(&guardrailsruntime.Guardrails{Policy: policy}, context)
	return nil
}
