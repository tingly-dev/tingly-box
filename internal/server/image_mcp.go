package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sort"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/imagestore"
	"github.com/tingly-dev/tingly-box/internal/mcp/imagetools"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/vision/imagegen"
)

// imageMCPBackend serves the Images MCP source (.design/image-mcp.md) by
// dispatching each call to the gateway's own image route in process, so rule
// routing, load balancing, vendor adapters, usage tracking and saving are the
// HTTP route's, unchanged. The request carries the model token and never
// leaves the process.
type imageMCPBackend struct {
	s *Server
}

var _ imagetools.Backend = imageMCPBackend{}

// registerImageMCP binds the Images tools to the configured "images" source.
func (s *Server) registerImageMCP() {
	if s.mcpRuntime == nil {
		return
	}
	s.mcpRuntime.RegisterInProcessSource(mcptools.BuiltinImagesSourceID, imagetools.New(imageMCPBackend{s: s}))
}

func (b imageMCPBackend) Models(op imagetools.Operation) []imagetools.Model {
	cfg := b.s.config
	if cfg == nil {
		return nil
	}
	var out []imagetools.Model
	for _, rule := range cfg.GetRequestConfigs() {
		if !rule.Active || rule.GetScenario() != typ.ScenarioImageGen || rule.RequestModel == "" {
			continue
		}
		var providers []string
		canEdit := false
		seen := map[string]bool{}
		for _, svc := range rule.GetServices() {
			if svc == nil || !svc.Active {
				continue
			}
			provider, err := cfg.GetProviderByUUID(svc.Provider)
			if err != nil || provider == nil {
				continue
			}
			if !providerRefusesEdit(provider) {
				canEdit = true
			}
			if !seen[provider.Name] {
				seen[provider.Name] = true
				providers = append(providers, provider.Name)
			}
		}
		if len(providers) == 0 || op == imagetools.OpEdit && !canEdit {
			continue
		}
		out = append(out, imagetools.Model{Name: rule.RequestModel, Providers: providers})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// providerRefusesEdit reports the vendors whose client has no image-edit
// surface and always refuses one (image-edit.md §2).
func providerRefusesEdit(p *typ.Provider) bool {
	if p.IsOAuth() && p.OAuthDetail != nil {
		switch p.OAuthDetail.GetIssuer() {
		case ai.IssuerKimiCode, ai.IssuerKimiCodeIntl:
			return true
		}
	}
	return imagegen.DetectVendor(p) == imagegen.VendorMinimax
}

func (b imageMCPBackend) Do(ctx context.Context, op imagetools.Operation, body []byte) (int, []byte, *imagestore.SavedSink, error) {
	route := "/tingly/" + string(typ.ScenarioImageGen) + "/v1/images/generations"
	if op == imagetools.OpEdit {
		route = "/tingly/" + string(typ.ScenarioImageGen) + "/v1/images/edits"
	}
	ctx, sink := imagestore.WithSavedSink(ctx, "mcp")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, route, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, err
	}
	req.RemoteAddr = "127.0.0.1:0"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+b.s.config.GetModelToken())
	req.Header.Set("User-Agent", "tingly-box-mcp-images")
	rec := httptest.NewRecorder()
	b.s.engine.ServeHTTP(rec, req)
	if err := ctx.Err(); err != nil {
		return 0, nil, sink, err
	}
	return rec.Code, rec.Body.Bytes(), sink, nil
}
