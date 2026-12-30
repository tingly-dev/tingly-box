package providercatalog

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/catalog"
	"github.com/tingly-dev/tingly-box/internal/server/module/etag"
)

// providerCatalogViewIcons is the ?view value for the slim projection: each
// entry keeps only the fields a provider logo is drawn from.
const providerCatalogViewIcons = "icons"

// Handler handles provider catalog HTTP requests
type Handler struct {
	catalogManager *catalog.ProviderCatalogManager
}

// NewHandler creates a new provider catalog handler
func NewHandler(catalogManager *catalog.ProviderCatalogManager) *Handler {
	return &Handler{
		catalogManager: catalogManager,
	}
}

// ListProviderCatalogs returns all provider templates
func (h *Handler) ListProviderCatalogs(c *gin.Context) {
	if h.catalogManager == nil {
		c.JSON(http.StatusInternalServerError, ProviderCatalogResponse{
			Success: false,
			Message: "Template manager not initialized",
		})
		return
	}

	switch view := c.Query("view"); view {
	case "":
		// Full entries: the default shape every existing caller gets.
	case providerCatalogViewIcons:
		h.listProviderCatalogIcons(c)
		return
	default:
		c.JSON(http.StatusBadRequest, ProviderCatalogResponse{
			Success: false,
			Message: fmt.Sprintf("unknown view %q; supported views: %s", view, providerCatalogViewIcons),
		})
		return
	}

	templates := h.catalogManager.GetAllTemplates()
	version := h.catalogManager.GetVersion()

	etag.JSON(c, http.StatusOK, ProviderCatalogResponse{
		Success: true,
		Data:    templates,
		Version: version,
	})
}

// listProviderCatalogIcons serves ?view=icons: the same envelope as the full
// list, but each entry carries only the logo fields. Icon-only pages
// (dashboard tables, quota history, agent/team pages) read the catalog solely
// to map a provider's API host to a logo, and the full list is mostly the
// models array they never touch.
func (h *Handler) listProviderCatalogIcons(c *gin.Context) {
	templates := h.catalogManager.GetAllTemplates()
	icons := make(map[string]*ProviderCatalogIcon, len(templates))
	for id, template := range templates {
		icons[id] = &ProviderCatalogIcon{
			ID:               template.ID,
			Icon:             template.Icon,
			AuthType:         template.AuthType,
			CanonicalDomain:  template.CanonicalDomain,
			BaseURLOpenAI:    template.BaseURLOpenAI,
			BaseURLAnthropic: template.BaseURLAnthropic,
		}
	}

	// Same revalidation as the full list: a logo-only page that reloads sends
	// its ETag back and gets a 304 instead of the projection.
	etag.JSON(c, http.StatusOK, ProviderCatalogIconsResponse{
		Success: true,
		Data:    icons,
		Version: h.catalogManager.GetVersion(),
	})
}

// GetProviderCatalog returns a single provider template by ID
func (h *Handler) GetProviderCatalog(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		c.JSON(http.StatusBadRequest, ProviderCatalogResponse{
			Success: false,
			Message: "Template ID is required",
		})
		return
	}

	if h.catalogManager == nil {
		c.JSON(http.StatusInternalServerError, ProviderCatalogResponse{
			Success: false,
			Message: "Template manager not initialized",
		})
		return
	}

	template, err := h.catalogManager.GetTemplate(id)
	if err != nil {
		c.JSON(http.StatusNotFound, ProviderCatalogResponse{
			Success: false,
			Message: err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, SingleProviderCatalogResponse{
		Success: true,
		Data:    template,
	})
}

// RefreshProviderCatalogs fetches the latest templates from GitHub
func (h *Handler) RefreshProviderCatalogs(c *gin.Context) {
	if h.catalogManager == nil {
		c.JSON(http.StatusInternalServerError, ProviderCatalogResponse{
			Success: false,
			Message: "Template manager not initialized",
		})
		return
	}

	registry, err := h.catalogManager.FetchTemplates(context.Background())
	if err != nil {
		c.JSON(http.StatusInternalServerError, ProviderCatalogResponse{
			Success: false,
			Message: "Failed to refresh templates from GitHub: " + err.Error(),
		})
		return
	}

	// Serve the manager's merged view, not registry.Providers: the fetched
	// registry is pure remote content and may lack embedded-only templates.
	c.JSON(http.StatusOK, ProviderCatalogResponse{
		Success: true,
		Data:    h.catalogManager.GetAllTemplates(),
		Version: registry.Version,
		Message: "Templates refreshed successfully",
	})
}

// GetProviderCatalogVersion returns the current template registry version
func (h *Handler) GetProviderCatalogVersion(c *gin.Context) {
	if h.catalogManager == nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Template manager not initialized",
		})
		return
	}

	version := h.catalogManager.GetVersion()

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"version": version,
	})
}
