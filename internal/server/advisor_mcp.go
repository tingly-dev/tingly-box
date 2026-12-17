package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sort"

	"github.com/tingly-dev/tingly-box/internal/mcp/advisortools"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// advisorScenario is the scenario whose rules name the models the Advisor can
// consult (.design/advisor-mcp.md).
const advisorScenario = typ.ScenarioOpenAI

// advisorMCPBackend serves the Advisor MCP source by dispatching each
// consultation to the gateway's own OpenAI chat route in process, so rule
// routing, load balancing, vendor adapters and usage tracking are the HTTP
// route's, unchanged. The request carries the model token and never leaves
// the process.
type advisorMCPBackend struct {
	s *Server
}

var _ advisortools.Backend = advisorMCPBackend{}

// registerAdvisorMCP binds the Advisor tool to the configured "advisor" source.
func (s *Server) registerAdvisorMCP() {
	if s.mcpRuntime == nil {
		return
	}
	s.mcpRuntime.RegisterInProcessSource(mcptools.BuiltinAdvisorSourceID, advisortools.New(advisorMCPBackend{s: s}))
}

func (b advisorMCPBackend) Models() []advisortools.Model {
	cfg := b.s.config
	if cfg == nil {
		return nil
	}
	var out []advisortools.Model
	for _, rule := range cfg.GetRequestConfigs() {
		if !rule.Active || rule.GetScenario() != advisorScenario || rule.RequestModel == "" {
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
		out = append(out, advisortools.Model{Name: rule.RequestModel, Providers: providers})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (b advisorMCPBackend) Chat(ctx context.Context, body []byte) (int, []byte, error) {
	route := "/tingly/" + string(advisorScenario) + "/v1/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, route, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.RemoteAddr = "127.0.0.1:0"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+b.s.config.GetModelToken())
	req.Header.Set("User-Agent", "tingly-box-mcp-advisor")
	rec := httptest.NewRecorder()
	b.s.engine.ServeHTTP(rec, req)
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	return rec.Code, rec.Body.Bytes(), nil
}
