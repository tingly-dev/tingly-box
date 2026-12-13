package usecase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// LocalInference selects one loopback worker and one OpenAI alias.
// Backend and Quant optionally pin what must be running at connection time.
type LocalInference struct {
	Port                         int
	Model, Alias, Backend, Quant string
}

type InferStatus struct {
	Backend  string `json:"backend"`
	Quant    string `json:"quant"`
	Resident bool   `json:"resident"`
}

func (s LocalInference) origin() string { return fmt.Sprintf("http://127.0.0.1:%d", s.Port) }

func (s LocalInference) probe(ctx context.Context, key string) (InferStatus, error) {
	var zero InferStatus
	transport := &http.Transport{DisableKeepAlives: true}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	call := func(method, path string, body io.Reader, auth bool, out any) error {
		req, err := http.NewRequestWithContext(ctx, method, s.origin()+path, body)
		if err != nil {
			return err
		}
		if auth {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if !auth {
			if resp.StatusCode != http.StatusUnauthorized {
				return errors.New("worker must require TINGLY_INFER_API_KEY")
			}
			return nil
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("worker %s returned HTTP %d", path, resp.StatusCode)
		}
		return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
	}
	if err := call("GET", "/healthz", nil, false, nil); err != nil {
		return zero, err
	}
	var health struct {
		Status string
		Models map[string]InferStatus
	}
	if err := call("GET", "/healthz", nil, true, &health); err != nil {
		return zero, err
	}
	info, ok := health.Models[s.Model]
	if health.Status != "ready" || !ok || info.Quant == "" {
		return zero, errors.New("requested inference model is not ready")
	}
	switch info.Backend {
	case "cpu", "llama":
	case "cuda", "metal":
		if !info.Resident {
			return zero, errors.New("GPU model is not resident")
		}
	default:
		return zero, errors.New("unrecognized inference backend")
	}
	if (s.Backend != "" && info.Backend != s.Backend) || (s.Quant != "" && info.Quant != s.Quant) {
		return zero, fmt.Errorf("worker reports backend %q and quant %q", info.Backend, info.Quant)
	}
	// Require a real generation before any persistent mutation.
	payload, err := json.Marshal(map[string]any{"model": s.Model, "max_tokens": 1, "messages": []map[string]string{{"role": "user", "content": "Reply with OK."}}})
	if err != nil {
		return zero, err
	}
	var reply struct {
		Model   string
		Choices []struct {
			Finish string `json:"finish_reason"`
		}
		Usage struct {
			Count int `json:"completion_tokens"`
		}
	}
	if err := call("POST", "/v1/chat/completions", bytes.NewReader(payload), true, &reply); err != nil {
		return zero, err
	}
	if reply.Model != s.Model || len(reply.Choices) != 1 || reply.Choices[0].Finish == "" || reply.Usage.Count != 1 {
		return zero, errors.New("worker failed one-token generation check")
	}
	return info, nil
}

// Connect probes before publishing and never replaces an existing route.
func (s LocalInference) Connect(ctx context.Context, cfg *config.Config, key string) (InferStatus, error) {
	var zero InferStatus
	if s.Port < 1 || s.Port > 65535 || strings.TrimSpace(s.Model) == "" || strings.TrimSpace(s.Alias) == "" || strings.ContainsAny(s.Alias, "*?") || strings.TrimSpace(key) == "" {
		return zero, errors.New("expected a valid port, model, literal alias and TINGLY_INFER_API_KEY")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	info, err := s.probe(ctx, key)
	if err != nil {
		return zero, err
	}
	base := s.origin() + "/v1"
	name := fmt.Sprintf("tingly-infer-%d", s.Port)
	return info, s.register(cfg, base, name, key, typ.ScenarioOpenAI)
}

// RegisterNative publishes both scenarios only after the CLI has probed the
// local model. No paths or credentials are taken from request metadata.
func (s LocalInference) RegisterNative(cfg *config.Config) error {
	if strings.TrimSpace(s.Model) == "" || strings.TrimSpace(s.Alias) == "" || strings.ContainsAny(s.Alias, "*?") {
		return errors.New("expected a model and literal alias")
	}
	return s.register(cfg, typ.NativeInferBase, "tingly-infer-native", "local", typ.ScenarioOpenAI, typ.ScenarioAnthropic)
}

func (s LocalInference) register(cfg *config.Config, base, name, key string, scenarios ...typ.RuleScenario) error {
	var id string
	providers, err := cfg.GetProviderStore().List()
	if err != nil {
		return err
	}
	for _, p := range providers {
		if !strings.EqualFold(p.Name, name) {
			continue
		}
		if id != "" || p.APIBase != base || p.APIStyle != protocol.APIStyleOpenAI || p.Token != key || !p.Enabled || p.ProxyURL != "" || p.AuthType != typ.AuthTypeAPIKey {
			return fmt.Errorf("conflicting provider %q", name)
		}
		id = p.UUID
	}
	var missing []typ.RuleScenario
	for _, scenario := range scenarios {
		r := cfg.GetRuleByRequestModelAndScenario(s.Alias, scenario)
		if r == nil {
			missing = append(missing, scenario)
			continue
		}
		if id != "" && r.Active && len(r.Services) == 1 {
			service := r.Services[0]
			if service != nil && service.Active && service.Provider == id && service.Model == s.Model {
				continue
			}
		}
		return fmt.Errorf("alias %q already in use for %s", s.Alias, scenario)
	}
	created := id == ""
	if created {
		p := &typ.Provider{Name: name, APIBase: base, APIStyle: protocol.APIStyleOpenAI, Token: key, AuthType: typ.AuthTypeAPIKey, Enabled: true, Timeout: 180}
		if err := cfg.AddProvider(p); err != nil {
			return err
		}
		id = p.UUID
	}
	var added []string
	for _, scenario := range missing {
		result, err := NewRuleUseCase(cfg).Create(CreateRuleRequest{Scenario: scenario, RequestModel: s.Alias, Services: []*loadbalance.Service{{Provider: id, Model: s.Model, Weight: 1, Active: true}}})
		if err != nil {
			for _, uuid := range added {
				err = errors.Join(err, cfg.DeleteRule(uuid))
			}
			if created {
				err = errors.Join(err, cfg.DeleteProvider(id))
			}
			return err
		}
		added = append(added, result.Rule.UUID)
	}
	return nil
}
