package protocoltest

// duo_usage.go is the usage chain of the duo environment: N tingly-box
// processes in a row in front of a mock provider, the way users stack tb
// instances (#3017):
//
//	client ──Anthropic v1/beta──▶ hop1 ──link──▶ hop2 ──link──▶ … hopN ──provider──▶ mock
//
// hop1 is the client-facing tb (what a Claude Code user points at), hopN the
// one that talks to the "real provider". The link format (between tb hops)
// and the provider format are each one of OpenAI Chat, OpenAI Responses and
// Anthropic Messages. The mock reports cache reads AND cache writes
// (duo_usage_mock.go), so a hop that drops any part of usage — on the wire it
// emits downstream, or when parsing the one it receives — shows up as a
// mismatch between that hop's usage record and the mock's numbers.
//
// Every hop is a full duo child (duoRoleHop, booted through server.Start);
// the parent reads each hop's usage records over its management API, never
// its database.

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/appconfig"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/sse"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// duoUsageTargets are the protocols a link or the provider can speak; the
// names match DuoRoute.Target.
var duoUsageTargets = []string{"chat", "responses", "anthropic"}

// DuoUsageRoute is one path through the usage chain.
type DuoUsageRoute struct {
	// Beta selects the Anthropic beta client surface (?beta=true) over v1.
	Beta bool
	// Link is the format the hops speak to each other (unused with one hop).
	Link string
	// Provider is the format the last hop speaks to the mock provider.
	Provider string
}

// Name reads <client>-to-<link>-to-<provider>, e.g. "beta-to-chat-to-anthropic".
func (r DuoUsageRoute) Name() string {
	client := "v1"
	if r.Beta {
		client = "beta"
	}
	return client + "-to-" + r.Link + "-to-" + r.Provider
}

// model is the request model every hop routes for this link/provider pair.
func (r DuoUsageRoute) model() string { return duoUsageModel(r.Link, r.Provider) }

func duoUsageModel(link, provider string) string {
	return "duo-usage-" + link + "-to-" + provider
}

// AllDuoUsageRoutes lists every client × link × provider combination.
func AllDuoUsageRoutes() []DuoUsageRoute {
	var routes []DuoUsageRoute
	for _, beta := range []bool{true, false} {
		for _, link := range duoUsageTargets {
			for _, provider := range duoUsageTargets {
				routes = append(routes, DuoUsageRoute{Beta: beta, Link: link, Provider: provider})
			}
		}
	}
	return routes
}

// FindDuoUsageRoute resolves a route by name.
func FindDuoUsageRoute(name string) (DuoUsageRoute, bool) {
	for _, r := range AllDuoUsageRoutes() {
		if r.Name() == name {
			return r, true
		}
	}
	return DuoUsageRoute{}, false
}

// ─── Chain ───────────────────────────────────────────────────────────────────

// DuoChainConfig parameterizes NewDuoChain.
type DuoChainConfig struct {
	// Hops is the number of tb instances in the chain (default 2, minimum 1).
	Hops int
	// ChildLog, when non-nil, receives every hop's stdout/stderr live.
	ChildLog io.Writer
	// BootTimeout caps how long each hop may take to become healthy.
	BootTimeout time.Duration
}

// DuoChain holds the running hops (client-facing first) and the mock provider.
type DuoChain struct {
	Hops []*DuoInstance

	env  *DuoEnv // spawns and closes the children
	mock *duoUsageMock
}

// NewDuoChain boots the mock provider and then the hops back to front, each
// wired to the one after it. Callers must Close() the returned chain.
func NewDuoChain(cfg DuoChainConfig) (*DuoChain, error) {
	if cfg.Hops <= 0 {
		cfg.Hops = 2
	}
	envCfg := DuoEnvConfig{ChildLog: cfg.ChildLog, BootTimeout: cfg.BootTimeout}
	envCfg.withDefaults()
	chain := &DuoChain{
		env:  &DuoEnv{client: &http.Client{Timeout: 120 * time.Second}},
		mock: newDuoUsageMock(),
	}
	chain.Hops = make([]*DuoInstance, cfg.Hops)
	nextURL, nextToken, nextIsProvider := chain.mock.URL(), "sk-duo-mock-provider", true
	for i := cfg.Hops - 1; i >= 0; i-- {
		inst, err := chain.env.startInstance(duoInstanceSpec{
			Name:               fmt.Sprintf("hop%d", i+1),
			Role:               duoRoleHop,
			UpstreamURL:        nextURL,
			UpstreamToken:      nextToken,
			UpstreamIsProvider: nextIsProvider,
		}, envCfg)
		if err != nil {
			chain.Close()
			return nil, fmt.Errorf("boot hop%d: %w", i+1, err)
		}
		chain.Hops[i] = inst
		nextURL, nextToken, nextIsProvider = inst.BaseURL, inst.ModelToken, false
	}
	return chain, nil
}

// Close terminates every hop and the mock provider.
func (c *DuoChain) Close() {
	c.env.Close()
	c.mock.Close()
}

// seedDuoHop persists one hop's wiring: a provider per target protocol
// pointing at the next hop's /tingly endpoints (or the mock provider's /v1),
// and for every link/provider pair one rule per client scenario that
// forwards the pair's model over the link — or, on the last hop, to the
// provider in the pair's provider format.
func seedDuoHop(appCfg *appconfig.AppConfig, spec duoInstanceSpec) error {
	openaiBase, anthropicBase := spec.UpstreamURL+"/tingly/openai/v1", spec.UpstreamURL+"/tingly/anthropic"
	if spec.UpstreamIsProvider {
		openaiBase, anthropicBase = spec.UpstreamURL+"/v1", spec.UpstreamURL
	}
	providers := map[string]*typ.Provider{
		"chat":      {APIBase: openaiBase, APIStyle: protocol.APIStyleOpenAI, OpenAIEndpointMode: ai.EndpointModeChat},
		"responses": {APIBase: openaiBase, APIStyle: protocol.APIStyleOpenAI, OpenAIEndpointMode: ai.EndpointModeResponses},
		"anthropic": {APIBase: anthropicBase, APIStyle: protocol.APIStyleAnthropic}, // SDK appends /v1/messages
	}
	for target, p := range providers {
		p.UUID = "next-" + target
		p.Name = p.UUID
		p.Token = spec.UpstreamToken
		p.Enabled = true
		p.Timeout = int64(constant.DefaultRequestTimeout)
		if err := appCfg.AddProvider(p); err != nil {
			return fmt.Errorf("add provider %s: %w", p.Name, err)
		}
	}
	for _, link := range duoUsageTargets {
		for _, provider := range duoUsageTargets {
			target := link
			if spec.UpstreamIsProvider {
				target = provider
			}
			model := duoUsageModel(link, provider)
			for _, scenario := range []typ.RuleScenario{typ.ScenarioAnthropic, typ.ScenarioOpenAI} {
				rule := newHarnessRule(model+"-"+string(scenario), scenario, model, model,
					harnessService(providers[target].UUID, model))
				if err := appCfg.GetGlobalConfig().AddRequestConfig(rule); err != nil {
					return fmt.Errorf("add rule %s/%s: %w", scenario, model, err)
				}
			}
		}
	}
	return nil
}

// ─── Checks ──────────────────────────────────────────────────────────────────

// DuoUsage is one usage reading in tb's normalized accounting: InputTokens
// covers uncached + cache-written prompt tokens, CacheWrite is a subset of
// it, CacheRead is not.
type DuoUsage struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cache_read"`
	CacheWrite int `json:"cache_write"`
}

func (u DuoUsage) String() string {
	return fmt.Sprintf("input %d, output %d, cache read %d, cache write %d", u.Input, u.Output, u.CacheRead, u.CacheWrite)
}

// DuoUsageExpected is what every hop must record for one mock reply.
var DuoUsageExpected = DuoUsage{
	Input:      DuoUsageUncached + DuoUsageCacheWrite,
	Output:     DuoUsageOutput,
	CacheRead:  DuoUsageCacheRead,
	CacheWrite: DuoUsageCacheWrite,
}

// RunUsageChecks drives one streaming and one non-streaming request over the
// route and checks the usage the client got and every hop recorded against
// the mock provider's numbers. Requests must not run concurrently on one
// chain: each hop's record is matched as its newest one for the route.
func (c *DuoChain) RunUsageChecks(route DuoUsageRoute) []DuoCheck {
	var checks []DuoCheck
	add := func(name string, pass bool, detail string) {
		checks = append(checks, DuoCheck{Route: route.Name(), Name: name, Pass: pass, Detail: detail})
	}
	for _, streaming := range []bool{true, false} {
		c.usagePass(route, streaming, add)
	}
	return checks
}

func (c *DuoChain) usagePass(route DuoUsageRoute, streaming bool, add func(name string, pass bool, detail string)) {
	prefix := "nonstream"
	if streaming {
		prefix = "stream"
	}
	before := make([]uint, len(c.Hops))
	for i, hop := range c.Hops {
		rec, _, err := hop.latestUsageRecord(route.model())
		if err != nil {
			add(prefix+"/records", false, err.Error())
			return
		}
		before[i] = rec.ID
	}

	client, err := c.post(route, streaming)
	if err != nil {
		add(prefix+"/http", false, err.Error())
		return
	}
	want := DuoUsageExpected
	// The client speaks Anthropic: input_tokens excludes the cache write.
	clientWant := DuoUsage{Input: DuoUsageUncached, Output: DuoUsageOutput, CacheRead: DuoUsageCacheRead, CacheWrite: DuoUsageCacheWrite}
	add(prefix+"/client-usage", client == clientWant, fmt.Sprintf("got %s; want %s", client, clientWant))

	for i, hop := range c.Hops {
		rec, got, err := hop.waitUsageRecord(route.model(), before[i])
		if err != nil {
			add(prefix+"/"+hop.Name+"-usage", false, err.Error())
			continue
		}
		pass := got == want && rec.Streamed == streaming
		add(prefix+"/"+hop.Name+"-usage", pass, fmt.Sprintf("recorded %s (streamed %v); want %s", got, rec.Streamed, want))
	}
}

// post sends one small request to hop1 and returns the Anthropic usage the
// client got: message_start and message_delta merged for a stream.
func (c *DuoChain) post(route DuoUsageRoute, streaming bool) (DuoUsage, error) {
	body := fmt.Sprintf(`{"model":%q,"max_tokens":256,"stream":%v,"messages":[{"role":"user","content":[{"type":"text","text":"usage chain probe"}]}]}`,
		route.model(), streaming)
	path := "/tingly/anthropic/v1/messages"
	if route.Beta {
		path += "?beta=true"
	}
	req, err := http.NewRequest(http.MethodPost, c.Hops[0].BaseURL+path, bytes.NewReader([]byte(body)))
	if err != nil {
		return DuoUsage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Hops[0].ModelToken)
	resp, err := c.env.client.Do(req)
	if err != nil {
		return DuoUsage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return DuoUsage{}, fmt.Errorf("status %d: %s", resp.StatusCode, b)
	}
	if !streaming {
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return DuoUsage{}, err
		}
		return anthropicWireUsage(gjson.GetBytes(raw, "usage"), DuoUsage{}), nil
	}
	lines, _ := sse.ReadSSELines(resp.Body)
	var u DuoUsage
	for _, line := range lines {
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		ev := gjson.Parse(strings.TrimSpace(data))
		switch ev.Get("type").String() {
		case "message_start":
			u = anthropicWireUsage(ev.Get("message.usage"), u)
		case "message_delta":
			u = anthropicWireUsage(ev.Get("usage"), u)
		}
	}
	return u, nil
}

// anthropicWireUsage overlays the fields present in an Anthropic usage
// object onto u (a message_delta carries only what changed).
func anthropicWireUsage(v gjson.Result, u DuoUsage) DuoUsage {
	set := func(field string, dst *int) {
		if f := v.Get(field); f.Exists() {
			*dst = int(f.Int())
		}
	}
	set("input_tokens", &u.Input)
	set("output_tokens", &u.Output)
	set("cache_read_input_tokens", &u.CacheRead)
	set("cache_creation_input_tokens", &u.CacheWrite)
	return u
}

// duoUsageRecord is the part of a usage record the chain checks read.
type duoUsageRecord struct {
	ID               uint `json:"id"`
	InputTokens      int  `json:"input_tokens"`
	OutputTokens     int  `json:"output_tokens"`
	CacheReadTokens  int  `json:"cache_read_tokens"`
	CacheWriteTokens int  `json:"cache_write_tokens"`
	Streamed         bool `json:"streamed"`
}

// latestUsageRecord returns the instance's newest usage record for model
// (zero record when there is none).
func (inst *DuoInstance) latestUsageRecord(model string) (duoUsageRecord, DuoUsage, error) {
	var out struct {
		Data []duoUsageRecord `json:"data"`
	}
	q := url.Values{"model": {model}, "limit": {"1"}}
	if err := inst.getJSON("/api/v1/usage/records?"+q.Encode(), &out); err != nil {
		return duoUsageRecord{}, DuoUsage{}, fmt.Errorf("%s usage records: %w", inst.Name, err)
	}
	if len(out.Data) == 0 {
		return duoUsageRecord{}, DuoUsage{}, nil
	}
	r := out.Data[0]
	return r, DuoUsage{Input: r.InputTokens, Output: r.OutputTokens, CacheRead: r.CacheReadTokens, CacheWrite: r.CacheWriteTokens}, nil
}

// waitUsageRecord waits for a record newer than afterID: a stream's record
// is written as the stream finishes, which may trail the client's last read.
func (inst *DuoInstance) waitUsageRecord(model string, afterID uint) (duoUsageRecord, DuoUsage, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec, u, err := inst.latestUsageRecord(model)
		if err != nil {
			return rec, u, err
		}
		if rec.ID > afterID {
			return rec, u, nil
		}
		if time.Now().After(deadline) {
			return rec, u, fmt.Errorf("%s recorded no usage for %s", inst.Name, model)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
