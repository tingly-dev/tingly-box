package server

import (
	"context"

	"github.com/tingly-dev/tingly-box/internal/mcp/advisortools"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// advisorScenario is the scenario whose rules name the models the Advisor can
// consult (.design/advisor-mcp.md).
const advisorScenario = typ.ScenarioOpenAI

// advisorMCPBackend serves the Advisor MCP source by dispatching each
// consultation to the gateway's own OpenAI chat route in process.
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
	return b.s.scenarioRuleModels(advisorScenario)
}

func (b advisorMCPBackend) Chat(ctx context.Context, body []byte) (int, []byte, error) {
	return b.s.serveInProcess(ctx, "/tingly/"+string(advisorScenario)+"/v1/chat/completions", "tingly-box-mcp-advisor", body)
}
