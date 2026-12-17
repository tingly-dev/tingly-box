package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/imagestore"
	"github.com/tingly-dev/tingly-box/internal/mcp/imagetools"
	"github.com/tingly-dev/tingly-box/internal/mcp/inproctools"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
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

func (b imageMCPBackend) Models() []imagetools.Model {
	return b.s.scenarioRuleModels(typ.ScenarioImageGen)
}

func (b imageMCPBackend) Do(ctx context.Context, op imagetools.Operation, body []byte) (int, []byte, *imagestore.SavedSink, error) {
	route := "/tingly/" + string(typ.ScenarioImageGen) + "/v1/images/generations"
	if op == imagetools.OpEdit {
		route = strings.TrimSuffix(route, "generations") + "edits"
	}
	ctx, sink := imagestore.WithSavedSink(ctx, "mcp")
	status, resp, err := b.s.serveInProcess(ctx, route, "tingly-box-mcp-images", body)
	return status, resp, sink, err
}

// scenarioRuleModels lists the request models of a scenario's active rules
// that have an active, known provider: what an in-process built-in MCP tool
// (Images, Advisor) offers an agent.
func (s *Server) scenarioRuleModels(scenario typ.RuleScenario) []inproctools.RuleModel {
	cfg := s.config
	if cfg == nil {
		return nil
	}
	var out []inproctools.RuleModel
	for _, rule := range cfg.GetRequestConfigs() {
		if !rule.Active || rule.GetScenario() != scenario || rule.RequestModel == "" {
			continue
		}
		var providers []string
		seen := map[string]bool{}
		for _, svc := range rule.GetServices() {
			if svc == nil || !svc.Active {
				continue
			}
			provider, err := cfg.GetProviderByUUID(svc.Provider)
			if err != nil || provider == nil {
				continue
			}
			if !seen[provider.Name] {
				seen[provider.Name] = true
				providers = append(providers, provider.Name)
			}
		}
		if len(providers) == 0 {
			continue
		}
		out = append(out, inproctools.RuleModel{Name: rule.RequestModel, Providers: providers})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// serveInProcess sends one JSON POST to a gateway route through the engine,
// as a loopback client with the model token, so routing, adapters and usage
// tracking are the HTTP route's. The request never leaves the process.
func (s *Server) serveInProcess(ctx context.Context, route, userAgent string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, route, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.RemoteAddr = "127.0.0.1:0"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.config.GetModelToken())
	req.Header.Set("User-Agent", userAgent)
	rec := httptest.NewRecorder()
	s.engine.ServeHTTP(rec, req)
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	return rec.Code, rec.Body.Bytes(), nil
}
