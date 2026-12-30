package providercatalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/catalog"
)

func newEmbeddedHandler(t *testing.T) (*Handler, *catalog.ProviderCatalogManager) {
	t.Helper()
	tm := catalog.NewProviderCatalogManager(catalog.EmbeddedOnly())
	if err := tm.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	return NewHandler(tm), tm
}

func setupTestRouter(h *Handler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/provider-catalog", h.ListProviderCatalogs)
	return router
}

func get(t *testing.T, router *gin.Engine, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

// TestListProviderCatalogsIconsView pins the ?view=icons contract: the same
// envelope and id set as the full list, each entry reduced to the logo fields,
// and a body well under half the full size (the models array is what makes the
// full list expensive).
func TestListProviderCatalogsIconsView(t *testing.T) {
	h, tm := newEmbeddedHandler(t)
	router := setupTestRouter(h)

	full := get(t, router, "/provider-catalog")
	if full.Code != http.StatusOK {
		t.Fatalf("full view: expected 200, got %d: %s", full.Code, full.Body.String())
	}
	var fullResp ProviderCatalogResponse
	if err := json.Unmarshal(full.Body.Bytes(), &fullResp); err != nil {
		t.Fatalf("decode full response: %v", err)
	}
	if !strings.Contains(full.Body.String(), `"models"`) {
		t.Fatal("full view should carry the models array")
	}

	icons := get(t, router, "/provider-catalog?view=icons")
	if icons.Code != http.StatusOK {
		t.Fatalf("icons view: expected 200, got %d: %s", icons.Code, icons.Body.String())
	}
	var iconsResp ProviderCatalogIconsResponse
	if err := json.Unmarshal(icons.Body.Bytes(), &iconsResp); err != nil {
		t.Fatalf("decode icons response: %v", err)
	}
	if !iconsResp.Success {
		t.Fatal("icons view: success should be true")
	}
	if iconsResp.Version != fullResp.Version {
		t.Errorf("icons view version %q, full view %q: they must match", iconsResp.Version, fullResp.Version)
	}

	templates := tm.GetAllTemplates()
	if len(iconsResp.Data) != len(templates) {
		t.Fatalf("icons view has %d entries, catalog has %d", len(iconsResp.Data), len(templates))
	}
	if strings.Contains(icons.Body.String(), `"models"`) {
		t.Error("icons view must not carry the models array")
	}
	for id, template := range templates {
		icon, ok := iconsResp.Data[id]
		if !ok {
			t.Fatalf("icons view is missing template %q", id)
		}
		if icon.ID != template.ID {
			t.Errorf("%s: id %q, want %q", id, icon.ID, template.ID)
		}
		if icon.Icon != template.Icon {
			t.Errorf("%s: icon %q, want %q", id, icon.Icon, template.Icon)
		}
		if icon.AuthType != template.AuthType {
			t.Errorf("%s: auth_type %q, want %q", id, icon.AuthType, template.AuthType)
		}
		if icon.CanonicalDomain != template.CanonicalDomain {
			t.Errorf("%s: canonical_domain %q, want %q", id, icon.CanonicalDomain, template.CanonicalDomain)
		}
		if icon.BaseURLOpenAI != template.BaseURLOpenAI {
			t.Errorf("%s: base_url_openai %q, want %q", id, icon.BaseURLOpenAI, template.BaseURLOpenAI)
		}
		if icon.BaseURLAnthropic != template.BaseURLAnthropic {
			t.Errorf("%s: base_url_anthropic %q, want %q", id, icon.BaseURLAnthropic, template.BaseURLAnthropic)
		}
	}

	// The projection has to stay worth making: if it ever creeps past half the
	// full list, a field with a model-sized payload has leaked in.
	t.Logf("catalog JSON: full %d bytes, icons %d bytes (%.1f%%)",
		full.Body.Len(), icons.Body.Len(), 100*float64(icons.Body.Len())/float64(full.Body.Len()))
	if icons.Body.Len()*2 > full.Body.Len() {
		t.Errorf("icons view is %d bytes, more than half the full list's %d", icons.Body.Len(), full.Body.Len())
	}
}

// TestListProviderCatalogsDefaultIsFull guards the default shape: existing
// callers that pass no view keep getting whole entries.
func TestListProviderCatalogsDefaultIsFull(t *testing.T) {
	h, tm := newEmbeddedHandler(t)
	router := setupTestRouter(h)

	w := get(t, router, "/provider-catalog")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp ProviderCatalogResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	templates := tm.GetAllTemplates()
	if len(resp.Data) != len(templates) {
		t.Fatalf("got %d entries, catalog has %d", len(resp.Data), len(templates))
	}
	for id, template := range templates {
		got, ok := resp.Data[id]
		if !ok {
			t.Fatalf("response is missing template %q", id)
		}
		if len(got.Models) != len(template.Models) {
			t.Errorf("%s: %d models, want %d (default view must stay a full entry)", id, len(got.Models), len(template.Models))
		}
	}
}

// TestListProviderCatalogsUnknownView: a typo must not silently return the
// full (expensive) shape.
func TestListProviderCatalogsUnknownView(t *testing.T) {
	h, _ := newEmbeddedHandler(t)
	router := setupTestRouter(h)

	w := get(t, router, "/provider-catalog?view=icon")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for an unknown view, got %d: %s", w.Code, w.Body.String())
	}
	var resp ProviderCatalogResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Success {
		t.Error("unknown view: success should be false")
	}
	if !strings.Contains(resp.Message, providerCatalogViewIcons) {
		t.Errorf("message %q should name the supported view", resp.Message)
	}
}

// TestListProviderCatalogs_Revalidates pins the boot-read contract: both views
// carry an ETag, and a second read that echoes it costs a 304 with no body.
func TestListProviderCatalogs_Revalidates(t *testing.T) {
	h, _ := newEmbeddedHandler(t)
	router := setupTestRouter(h)

	for _, target := range []string{"/provider-catalog", "/provider-catalog?view=icons"} {
		t.Run(target, func(t *testing.T) {
			first := get(t, router, target)
			if first.Code != http.StatusOK {
				t.Fatalf("first read status = %d: %s", first.Code, first.Body.String())
			}
			tag := first.Header().Get("ETag")
			if tag == "" {
				t.Fatal("no ETag on the first read")
			}
			if first.Body.Len() == 0 {
				t.Fatal("first read carried no body")
			}

			req := httptest.NewRequest(http.MethodGet, target, nil)
			req.Header.Set("If-None-Match", tag)
			second := httptest.NewRecorder()
			router.ServeHTTP(second, req)
			if second.Code != http.StatusNotModified {
				t.Fatalf("revalidated read status = %d, want 304", second.Code)
			}
			if second.Body.Len() != 0 {
				t.Errorf("304 carried a body: %q", second.Body.String())
			}
		})
	}
}
