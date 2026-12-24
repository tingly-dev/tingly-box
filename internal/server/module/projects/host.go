// Package projects mounts Projects (the projects/ module, see
// .design/projects.md) in Tingly Box: a Host that points its Claude Code
// sessions at the gateway, and the routes behind the "projects" feature flag.
package projects

import (
	"context"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/toolconfig"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/server/module/statusline"
	"github.com/tingly-dev/tingly-box/internal/tbclient"
	"github.com/tingly-dev/tingly-box/internal/typ"
	projectsapp "github.com/tingly-dev/tingly-box/projects"
	"github.com/tingly-dev/tingly-box/remote/agent"
)

// Host gives Projects model access through Tingly Box's own gateway. The
// coordinator and the threads are Claude Code sessions on the claude_code
// scenario, so its routing rules, usage records and quotas cover Projects
// too, and the model names Projects offers are the ones that scenario routes.
type Host struct {
	cfg *config.Config
	cc  *tbclient.TBClientImpl
	// routes resolves each listed model to the real model behind it via the
	// status line's own PreviewRoute; nil leaves the list as the bare ids.
	routes *statusline.Handler
	// out carries Projects messages to IM chats; see hostchannel.go.
	out agent.Outbox
	// profiles answers Projects' profile API (profiles.go).
	profiles ProfileServices
}

var _ projectsapp.Host = (*Host)(nil)
var _ projectsapp.CommandSource = (*Host)(nil)

func NewHost(cfg *config.Config) *Host {
	return &Host{cfg: cfg, cc: tbclient.NewTBClient(cfg)}
}

// WithRoutePreview names the status line's route preview, so the model list
// can show what each id resolves to. Same wiring as the scenario module's
// tier listing (server_webui_api.go).
func (h *Host) WithRoutePreview(routes *statusline.Handler) *Host {
	h.routes = routes
	return h
}

// Models lists the request models the claude_code scenario has active rules
// for, the default tier first. Each entry also carries what the status line
// would route it to, so an alias can be shown with the real model it stands
// for.
func (h *Host) Models(context.Context) ([]projectsapp.Model, error) {
	def := h.cc.ClaudeCodeDefaultModel()
	out := []projectsapp.Model{{ID: def, DisplayName: def}}
	seen := map[string]bool{def: true}
	for _, rule := range h.cfg.GetRequestConfigs() {
		m := strings.TrimSpace(rule.RequestModel)
		if !rule.Active || rule.GetScenario() != typ.ScenarioClaudeCode || m == "" || seen[m] {
			continue
		}
		seen[m] = true
		name := m
		if d := strings.TrimSpace(rule.Description); d != "" {
			name = d
		}
		out = append(out, projectsapp.Model{ID: m, DisplayName: name})
	}
	if h.routes != nil {
		for i := range out {
			if route := h.routes.PreviewRoute(string(typ.ScenarioClaudeCode), out[i].ID); route != nil {
				out[i].ProviderModel = route.Model
				out[i].ProviderName = route.ProviderName
			}
		}
	}
	return out, nil
}

// ThreadEnv points the coordinator's and each thread's Claude Code at the
// gateway the same way @cc does, through the shared agent config resolver.
func (h *Host) ThreadEnv(ctx context.Context) ([]string, string) {
	resolved, err := toolconfig.ResolveAgentConfig(h.cfg, toolconfig.AgentConfigRequest{
		Preset:       toolconfig.AgentConfigDefault,
		ScenarioPath: string(typ.ScenarioClaudeCode),
		BaseURL:      h.baseURL(),
		APIKey:       h.cfg.GetModelToken(),
	})
	if err != nil {
		return nil, ""
	}
	return resolved.EnvList(), resolved.DefaultModel
}

// CustomCommands returns the user's config-defined composer commands
// ("custom_commands" in config.json). They are the global fallback; a project's
// own .agents/skills (and its Claude Code files) override them by name.
// Projects validates names against its built-ins and computes whether each
// takes arguments.
func (h *Host) CustomCommands(context.Context) ([]projectsapp.CustomCommand, error) {
	cmds := h.cfg.GetCustomCommands()
	out := make([]projectsapp.CustomCommand, 0, len(cmds))
	for _, c := range cmds {
		out = append(out, projectsapp.CustomCommand{Name: c.Name, Description: c.Description, Prompt: c.Prompt})
	}
	return out, nil
}
