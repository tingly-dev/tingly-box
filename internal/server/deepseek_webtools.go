package server

import (
	"net/url"
	"sort"

	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/webtools/deepseek"
)

func resolveDeepSeekProvider(providers []*typ.Provider) *typ.Provider {
	// Deterministic when more than one enabled DeepSeek credential exists.
	candidates := append([]*typ.Provider(nil), providers...)
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i] == nil {
			return false
		}
		if candidates[j] == nil {
			return true
		}
		return candidates[i].UUID < candidates[j].UUID
	})
	for _, p := range candidates {
		if p == nil || !p.Enabled || p.Token == "" || (p.AuthType != "" && p.AuthType != typ.AuthTypeAPIKey) {
			continue
		}
		base := p.APIBaseOpenAI
		if base == "" {
			base = p.APIBase
		}
		u, err := url.Parse(base)
		// Only first-party credentials, never a similarly named third-party vendor.
		if err == nil && u.Scheme == "https" && u.Hostname() == "api.deepseek.com" && u.User == nil {
			return p
		}
	}
	return nil
}

func (s *Server) newDeepSeekWebtools() *deepseek.Service {
	return &deepseek.Service{
		Resolve: func() *typ.Provider {
			if s.config == nil {
				return nil
			}
			return resolveDeepSeekProvider(s.config.ListProviders())
		},
		ResolveProvider: func(uuid string) *typ.Provider {
			if s.config == nil {
				return nil
			}
			p, err := s.config.GetProviderByUUID(uuid)
			if err != nil {
				return nil
			}
			// Apply the same first-party, enabled and API-key checks to an
			// explicit selection as to direct passthrough requests.
			return resolveDeepSeekProvider([]*typ.Provider{p})
		},
	}
}
