package guardrails

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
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
	"gopkg.in/yaml.v3"

	guardrailsruntime "github.com/tingly-dev/tingly-box/internal/guardrails"
	"github.com/tingly-dev/tingly-box/internal/guardrails/configsource"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	guardrailsevaluate "github.com/tingly-dev/tingly-box/internal/guardrails/evaluate"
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

type guardrailsRegistryIndex struct {
	Policies []guardrailsRegistryPolicy `json:"policies" yaml:"policies"`
}

// guardrailsRegistryPolicy is one entry of the registry index.
// guardrailsRegistryEntry is its API form, with the same fields and tags.
type guardrailsRegistryPolicy struct {
	ID     string `json:"id" yaml:"id"`
	Name   string `json:"name,omitempty" yaml:"name,omitempty"`
	Reason string `json:"reason,omitempty" yaml:"reason,omitempty"`
	Path   string `json:"path" yaml:"path"`
}

// guardrailsRegistryCache is the on-disk cache of the registry index.
type guardrailsRegistryCache struct {
	URL      string                     `json:"url"`
	Policies []guardrailsRegistryPolicy `json:"policies"`
}

func guardrailsRegistryEntries(policies []guardrailsRegistryPolicy) []guardrailsRegistryEntry {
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

// Leave the remote registry unset until the dedicated policy repository is
// ready. The API will surface this as an unavailable registry instead of
// coupling guardrails downloads to the main code repository.
const GuardrailsRegistryGitHubURL = "https://raw.githubusercontent.com/tingly-dev/tingly-guardrails-registry/main/index.yaml"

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
	if strings.TrimSpace(GuardrailsRegistryGitHubURL) == "" {
		apierr.Failure(c, http.StatusServiceUnavailable, "guardrails registry source is not configured")
		return
	}

	if h.deps.Config == nil || h.deps.Config.ConfigDir == "" {
		apierr.Failure(c, 500, "config directory not set")
		return
	}

	forceRefresh := c.Query("refresh") == "1" || strings.EqualFold(c.Query("refresh"), "true")
	index, err := loadGuardrailsRegistryIndex(c.Request.Context(), config.RegistryCachePath(h.deps.Config.ConfigDir), GuardrailsRegistryGitHubURL, forceRefresh)
	if err != nil {
		apierr.Failure(c, http.StatusBadGateway, err.Error())
		return
	}

	c.JSON(http.StatusOK, guardrailsRegistryResponse{
		URL:      GuardrailsRegistryGitHubURL,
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
	if strings.TrimSpace(GuardrailsRegistryGitHubURL) == "" {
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

	index, err := loadGuardrailsRegistryIndex(installCtx, config.RegistryCachePath(h.deps.Config.ConfigDir), GuardrailsRegistryGitHubURL, false)
	if err != nil {
		installLog.WithError(err).Warn("Guardrails registry install failed loading registry index")
		apierr.Failure(c, guardrailsFetchStatus(err), err.Error())
		return
	}

	var entry *guardrailsRegistryPolicy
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

	fragmentData, fragmentCfg, err := downloadGuardrailsRegistryFragment(installCtx, GuardrailsRegistryGitHubURL, *entry)
	if err != nil {
		installLog.WithError(err).Warn("Guardrails registry install failed downloading fragment")
		apierr.Failure(c, guardrailsFetchStatus(err), err.Error())
		return
	}
	fragmentCfg, err = selectGuardrailsRegistryPolicyFragment(fragmentCfg, policyID)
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
		RegistryURL: GuardrailsRegistryGitHubURL,
		Path:        targetPath,
		PolicyID:    policyID,
	})
}

func selectGuardrailsRegistryPolicyFragment(cfg guardrailscore.Config, policyID string) (guardrailscore.Config, error) {
	filtered := guardrailscore.Config{}
	for _, policy := range cfg.Policies {
		if policy.ID == policyID {
			filtered.Policies = append(filtered.Policies, policy)
		}
	}
	if len(filtered.Policies) == 0 {
		return guardrailscore.Config{}, fmt.Errorf("registry fragment does not contain policy %q", policyID)
	}
	if len(filtered.Policies) > 1 {
		return guardrailscore.Config{}, fmt.Errorf("registry fragment contains duplicate policy id %q", policyID)
	}
	return filtered, nil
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

func fetchGuardrailsRegistry(ctx context.Context, registryURL string) (guardrailsRegistryIndex, error) {
	var index guardrailsRegistryIndex
	data, err := fetchGuardrailsURL(ctx, registryURL)
	if err != nil {
		return index, err
	}
	if err := yaml.Unmarshal(data, &index); err != nil {
		if err := json.Unmarshal(data, &index); err != nil {
			return index, fmt.Errorf("decode registry: %w", err)
		}
	}
	return index, nil
}

func readGuardrailsRegistryCache(path string) (guardrailsRegistryCache, error) {
	var cached guardrailsRegistryCache
	data, err := os.ReadFile(path)
	if err != nil {
		return cached, err
	}
	if err := json.Unmarshal(data, &cached); err != nil {
		return cached, err
	}
	return cached, nil
}

func writeGuardrailsRegistryCache(path string, resp guardrailsRegistryCache) error {
	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(path, data)
}

// loadGuardrailsRegistryIndex returns the cached registry index, fetching and
// caching it when there is no cache or forceRefresh is set.
func loadGuardrailsRegistryIndex(ctx context.Context, cachePath, registryURL string, forceRefresh bool) (guardrailsRegistryIndex, error) {
	var index guardrailsRegistryIndex
	if !forceRefresh {
		cached, err := readGuardrailsRegistryCache(cachePath)
		if err == nil {
			return guardrailsRegistryIndex{Policies: cached.Policies}, nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			logrus.WithError(err).Warn("guardrails registry: failed to read cache")
		}
	}

	fetched, err := fetchGuardrailsRegistry(ctx, registryURL)
	if err != nil {
		return index, err
	}

	cache := guardrailsRegistryCache{
		URL:      registryURL,
		Policies: fetched.Policies,
	}
	if err := writeGuardrailsRegistryCache(cachePath, cache); err != nil {
		logrus.WithError(err).Warn("guardrails registry: failed to write cache")
	}
	return fetched, nil
}

func downloadGuardrailsRegistryFragment(ctx context.Context, registryURL string, entry guardrailsRegistryPolicy) ([]byte, guardrailscore.Config, error) {
	var cfg guardrailscore.Config

	targetURL, err := resolveGuardrailsRegistryURL(registryURL, entry.Path)
	if err != nil {
		return nil, cfg, err
	}
	data, err := fetchGuardrailsURL(ctx, targetURL)
	if err != nil {
		return nil, cfg, err
	}
	cfg, err = configsource.DecodeFile(data)
	if err != nil {
		return nil, cfg, err
	}
	if err := guardrailsruntime.ValidateImportedFragment(cfg); err != nil {
		return nil, cfg, err
	}
	return data, cfg, nil
}

func resolveGuardrailsRegistryURL(registryURL, pathValue string) (string, error) {
	baseURL, err := url.Parse(strings.TrimSpace(registryURL))
	if err != nil {
		return "", fmt.Errorf("parse registry url: %w", err)
	}
	refURL, err := url.Parse(strings.TrimSpace(pathValue))
	if err != nil {
		return "", fmt.Errorf("parse registry path: %w", err)
	}
	return baseURL.ResolveReference(refURL).String(), nil
}

func fetchGuardrailsURL(ctx context.Context, rawURL string) ([]byte, error) {
	candidates := guardrailsURLCandidates(rawURL)
	var lastErr error
	for i, candidate := range candidates {
		attempts, baseTimeout, timeoutStep := guardrailsFetchPlan(i, len(candidates))
		data, err := fetchGuardrailsURLWithRetries(ctx, candidate, attempts, baseTimeout, timeoutStep)
		if err == nil {
			if i > 0 {
				logrus.WithFields(logrus.Fields{
					"source_url": rawURL,
					"used_url":   candidate,
				}).Info("guardrails download succeeded via fallback source")
			}
			return data, nil
		}
		lastErr = err
		if i < len(candidates)-1 {
			logrus.WithError(err).WithFields(logrus.Fields{
				"failed_url":   candidate,
				"fallback_url": candidates[i+1],
				"attempts":     attempts,
				"base_timeout": baseTimeout.String(),
			}).Warn("guardrails download failed, trying fallback source")
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("fetch %s: unknown error", rawURL)
}

func guardrailsFetchPlan(candidateIndex, candidateCount int) (attempts int, baseTimeout, timeoutStep time.Duration) {
	// When a fallback source is available, fail fast on the primary source so
	// we do not consume the whole request budget before trying the mirror.
	if candidateCount > 1 && candidateIndex == 0 {
		return 1, 12 * time.Second, 0
	}
	// Fallback sources still get retries, but keep total budget bounded.
	return 2, 20 * time.Second, 15 * time.Second
}

func fetchGuardrailsURLWithRetries(ctx context.Context, rawURL string, maxAttempts int, baseTimeout, timeoutStep time.Duration) ([]byte, error) {
	if maxAttempts <= 0 {
		maxAttempts = 1
	}

	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(attempt) * 750 * time.Millisecond
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}

		timeout := baseTimeout + (time.Duration(attempt) * timeoutStep)
		attemptCtx, cancel := context.WithTimeout(ctx, timeout)

		req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, rawURL, nil)
		if err != nil {
			cancel()
			return nil, fmt.Errorf("create request: %w", err)
		}

		client := &http.Client{Timeout: timeout}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			lastErr = fmt.Errorf("fetch %s: %w", rawURL, err)
			if !shouldRetryGuardrailsFetch(err, 0) || attempt == maxAttempts-1 {
				return nil, lastErr
			}
			continue
		}

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			cancel()
			lastErr = fmt.Errorf("fetch %s: status %d: %s", rawURL, resp.StatusCode, strings.TrimSpace(string(body)))
			if !shouldRetryGuardrailsFetch(nil, resp.StatusCode) || attempt == maxAttempts-1 {
				return nil, lastErr
			}
			continue
		}

		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()
		if err != nil {
			lastErr = fmt.Errorf("read %s: %w", rawURL, err)
			if !shouldRetryGuardrailsFetch(err, 0) || attempt == maxAttempts-1 {
				return nil, lastErr
			}
			continue
		}

		return data, nil
	}

	return nil, lastErr
}

func guardrailsURLCandidates(rawURL string) []string {
	candidates := []string{rawURL}
	if fallback := guardrailsRawGitHubFallback(rawURL); fallback != "" && fallback != rawURL {
		candidates = append(candidates, fallback)
	}
	return candidates
}

func guardrailsRawGitHubFallback(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	if parsed.Scheme != "https" || parsed.Host != "raw.githubusercontent.com" {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	if len(parts) < 4 {
		return ""
	}
	owner := parts[0]
	repo := parts[1]
	branch := parts[2]
	filePath := strings.Join(parts[3:], "/")
	if owner == "" || repo == "" || branch == "" || filePath == "" {
		return ""
	}
	return fmt.Sprintf("https://cdn.jsdelivr.net/gh/%s/%s@%s/%s", owner, repo, branch, filePath)
}

func guardrailsFetchStatus(err error) int {
	if err == nil {
		return http.StatusBadGateway
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return http.StatusGatewayTimeout
	}
	return http.StatusBadGateway
}

func shouldRetryGuardrailsFetch(err error, statusCode int) bool {
	if statusCode != 0 {
		return statusCode == http.StatusRequestTimeout ||
			statusCode == http.StatusTooManyRequests ||
			statusCode == http.StatusBadGateway ||
			statusCode == http.StatusServiceUnavailable ||
			statusCode == http.StatusGatewayTimeout
	}

	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}

	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() || netErr.Temporary() {
			return true
		}
	}

	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "tls handshake timeout") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "temporary") ||
		strings.Contains(msg, "connection reset by peer") ||
		strings.Contains(msg, "unexpected eof")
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
