package server

import (
	"context"
	"os/exec"
	"sync"
	"time"

	"github.com/tingly-dev/tingly-box/internal/obs"
	"github.com/tingly-dev/tingly-box/internal/remotehost"
	credentialsmodule "github.com/tingly-dev/tingly-box/internal/server/module/credentials"
)

// credentialsModule builds the Credentials API. Schema generation only needs
// the routes, so it gets no stores.
func (s *Server) credentialsModule(schema bool) *credentialsmodule.Handler {
	if schema {
		return credentialsmodule.NewHandler(credentialsmodule.Deps{})
	}
	deps := credentialsmodule.Deps{
		Config: s.config,
		// s.remoteHosts is set further down apiModules, so read it per request.
		RemoteHosts: func() *remotehost.Manager {
			if !s.anyRemoteHostsEnabled() {
				return nil
			}
			return s.remoteHosts
		},
		GitHubSignedIn: ghSignedIn(),
	}
	if sm := s.config.StoreManager(); sm != nil {
		deps.APITokens = sm.APIToken()
		deps.BotSettings = sm.ImBotSettings()
	}
	if s.multiLogger != nil {
		action := s.multiLogger.WithSource(obs.LogSourceAction)
		deps.Audit = func(name string, details map[string]any, success bool, message string) {
			action.LogAction(name, details, success, message)
		}
	}
	return credentialsmodule.NewHandler(deps)
}

// ghSignedIn reports whether the gh CLI has a login, which is the GitHub
// credential Projects uses. The answer is cached for a minute so listing the
// Tools page doesn't spawn gh on every read; the token itself is discarded.
func ghSignedIn() func() bool {
	var (
		mu      sync.Mutex
		checked time.Time
		ok      bool
	)
	return func() bool {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(checked) < time.Minute {
			return ok
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "gh", "auth", "token").Output()
		ok = err == nil && len(out) > 0
		checked = time.Now()
		return ok
	}
}
