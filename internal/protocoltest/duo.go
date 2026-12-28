package protocoltest

// Duo is the two-instance end-to-end verification environment born from the
// #1255 OOM investigation:
//
//	client ──(Anthropic v1/beta, streaming, large conversation)──▶ tb2 gateway
//	   tb2 ──(converted provider request over real HTTP)──────────▶ tb1 /virtual/...
//	   tb1 ──(vmodel SSE stream)───────────────────────────────────▶ tb2 ──▶ client
//
// tb1 and tb2 are SEPARATE PROCESSES, each a full production server booted
// through server.Start (background refreshers, config watcher, production
// http.Server timeouts) — the parent re-executes its own binary via the
// typed duoInstanceSpec contract in duo_spec.go. Because each instance has its
// own Go runtime, memory is observed PER INSTANCE over the production
// /api/v1/debug/{memstats,pprof/heap} endpoints: a leak attributes directly
// to tb2 (gateway/conversion path) or tb1 (vmodel serving path) instead of
// disappearing into a shared heap.
//
// Every anthropic-source conversion route the production vmodel endpoint can
// back is wired (see AllDuoRoutes): {v1, beta} × {anthropic passthrough,
// OpenAI Chat, OpenAI Responses}, plus {v1, beta} Anthropic-provider routes
// with a Web Tool (Server Tool) round (see duo_webtool.go). Each conversion
// route also has a "-slow" backpressure variant where tb1 streams a large response slowly (see DuoSlowOpenAIModel)
// and the client can read slowly (DuoMemoryConfig.ReadDelay), exercising the
// buffering/pinning behaviour that instant mock responses hide. The Google
// target is not covered — the vmodel surface deliberately skips it for now.
//
// Two verification phases are provided:
//
//   - RunFunctionalChecks: protocol correctness through a conversion route
//     (streaming SSE shape + assembled content + usage; non-streaming body).
//   - RunMemoryPhase: per-instance allocation churn, post-GC retention slope
//     across request batches (a leak shows up as a positive slope; transient
//     spikes do not), concurrent-burst peak heap, goroutine counts, and
//     optional pprof heap profiles fetched from each instance.
//
// Consumed by `harness duo` (cli/harness) and by duo_test.go as functional +
// memory regression tests.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tingly-dev/tingly-box/internal/server"
	debugmodule "github.com/tingly-dev/tingly-box/internal/server/module/debug"
)

// DuoRoute is one anthropic-source conversion route through tb2.
type DuoRoute struct {
	// Name identifies the route in flags, check names, and reports,
	// e.g. "beta-to-chat", "v1-to-responses", "beta-to-chat-slow".
	Name string
	// Beta selects the Anthropic beta source surface (?beta=true) over v1.
	Beta bool
	// Target is the provider protocol tb2 converts to: "chat", "responses",
	// or "anthropic" (passthrough).
	Target string
	// Link is the client TB → mid TB protocol in trio routes.
	Link string
	// Slow selects the backpressure variant: tb1 answers with the slow/large
	// duo stream vmodel instead of the tiny instant builtin.
	Slow bool
	// Web selects the Web Tool variant: the tb2 rule carries the web_tool
	// flag and tb1 answers the injected tool with a tool_use, so each client
	// request runs a Server Tool round and two upstream calls. Web routes have
	// no slow variant.
	Web bool
}

// RequestModel returns the tb2 request model wired for this route.
func (r DuoRoute) RequestModel() string { return "duo-e2e-" + r.Name }

// SlowVariant returns the backpressure variant of the route.
func (r DuoRoute) SlowVariant() DuoRoute {
	if r.Slow || r.Web {
		return r
	}
	return DuoRoute{Name: r.Name + "-slow", Beta: r.Beta, Target: r.Target, Link: r.Link, Slow: true}
}

// AllDuoRoutes lists every fast anthropic-source route the production vmodel
// endpoint can back — {v1, beta} × {anthropic, openai chat, openai responses}
// — followed by the Web Tool routes over the Anthropic provider.
func AllDuoRoutes() []DuoRoute {
	var routes []DuoRoute
	for _, src := range []struct {
		prefix string
		beta   bool
	}{{"beta", true}, {"v1", false}} {
		for _, target := range []string{"chat", "responses", "anthropic"} {
			routes = append(routes, DuoRoute{Name: src.prefix + "-to-" + target, Beta: src.beta, Target: target})
		}
	}
	for _, beta := range []bool{true, false} {
		prefix := "v1"
		if beta {
			prefix = "beta"
		}
		routes = append(routes, DuoRoute{Name: prefix + "-to-anthropic-web", Beta: beta, Target: "anthropic", Web: true})
	}
	return routes
}

// allDuoRoutesWithSlow returns the fast routes plus their slow variants —
// the full rule set seeded on tb2.
func allDuoRoutesWithSlow() []DuoRoute {
	fast := AllDuoRoutes()
	all := make([]DuoRoute, 0, 2*len(fast))
	all = append(all, fast...)
	for _, r := range fast {
		if !r.Web {
			all = append(all, r.SlowVariant())
		}
	}
	return all
}

// FindDuoRoute resolves a route by name, including "-slow" variants.
func FindDuoRoute(name string) (DuoRoute, bool) {
	for _, r := range allDuoRoutesWithSlow() {
		if r.Name == name {
			return r, true
		}
	}
	return DuoRoute{}, false
}

// DuoDefaultRoute is the memory-phase default: the Claude Code hot path
// (Anthropic beta client → OpenAI Chat provider) where #1255 was reported.
var DuoDefaultRoute = DuoRoute{Name: "beta-to-chat", Beta: true, Target: "chat"}

// duoTargetVModel maps a route to the tb1 vmodel that serves it.
func duoTargetVModel(route DuoRoute) string {
	switch {
	case route.Web:
		return DuoWebToolModel
	case route.Slow && route.Target == "anthropic":
		return DuoSlowAnthropicModel
	case route.Slow:
		return DuoSlowOpenAIModel
	case route.Target == "anthropic":
		return "virtual-claude-3" // anthropic registry
	default:
		return "virtual-gpt-4" // openai registry (chat + responses surfaces)
	}
}

// ─── Instances ────────────────────────────────────────────────────────────────

// DuoInstance is one child tingly-box process.
type DuoInstance struct {
	Name       string
	ConfigDir  string
	Port       int
	BaseURL    string
	UserToken  string
	ModelToken string

	cmd     *exec.Cmd
	out     *tailBuffer
	done    chan struct{}
	exitErr error
	hc      *http.Client
}

// OutputTail returns the last captured child stdout/stderr output.
func (inst *DuoInstance) OutputTail() string { return inst.out.String() }

// exited reports whether the child process has terminated.
func (inst *DuoInstance) exited() bool {
	select {
	case <-inst.done:
		return true
	default:
		return false
	}
}

// MemStats fetches a runtime memory snapshot from the instance's debug
// endpoint. With gc=true the instance forces a full GC first, so
// HeapAllocBytes is its post-GC retained set; the endpoint throttles forced
// GCs, so a throttled sample is retried until the GC actually ran.
func (inst *DuoInstance) MemStats(gc bool) (*debugmodule.MemStatsResponse, error) {
	const gcRetries = 3
	for attempt := 0; ; attempt++ {
		m, err := inst.memStatsOnce(gc)
		if err != nil {
			return nil, err
		}
		if !gc || m.GCForced || attempt >= gcRetries {
			return m, nil
		}
		time.Sleep(1100 * time.Millisecond) // just past the endpoint's forced-GC throttle window
	}
}

func (inst *DuoInstance) memStatsOnce(gc bool) (*debugmodule.MemStatsResponse, error) {
	path := "/api/v1/debug/memstats"
	if gc {
		path += "?gc=true"
	}
	var m debugmodule.MemStatsResponse
	if err := inst.getJSON(path, &m); err != nil {
		return nil, fmt.Errorf("%s memstats: %w", inst.Name, err)
	}
	return &m, nil
}

// getJSON performs an authenticated management-API GET against the instance
// and decodes the JSON response into out.
func (inst *DuoInstance) getJSON(path string, out any) error {
	req, err := http.NewRequest(http.MethodGet, inst.BaseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+inst.UserToken)
	resp, err := inst.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("GET %s: status %d: %s", path, resp.StatusCode, b)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// WriteHeapProfile fetches a post-GC pprof heap profile from the instance
// and writes it under dir, returning the file path. The endpoint throttles
// profile serialization, so a 429 is retried past the throttle window.
func (inst *DuoInstance) WriteHeapProfile(dir, name string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, inst.BaseURL+"/api/v1/debug/pprof/heap?gc=true", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+inst.UserToken)
	var resp *http.Response
	for attempt := 0; ; attempt++ {
		resp, err = inst.hc.Do(req)
		if err != nil {
			return "", fmt.Errorf("%s heap profile: %w", inst.Name, err)
		}
		if resp.StatusCode != http.StatusTooManyRequests || attempt >= 3 {
			break
		}
		resp.Body.Close()
		time.Sleep(1100 * time.Millisecond) // just past the endpoint's profile throttle window
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return "", fmt.Errorf("%s heap profile: status %d: %s", inst.Name, resp.StatusCode, b)
	}
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(f, resp.Body); err != nil {
		return "", err
	}
	return path, nil
}

// ─── Environment ──────────────────────────────────────────────────────────────

// DuoEnvConfig parameterizes NewDuoEnv. Role-specific knobs live in the
// Upstream / Gateway sections — mirroring the child-side spec's role split —
// so an instance-specific parameter has a structural home instead of a
// name-prefixed field; top-level fields apply to the environment as a whole.
type DuoEnvConfig struct {
	// Upstream configures tb1, the vmodel upstream.
	Upstream DuoUpstreamConfig
	// Gateway configures tb2, the gateway under test.
	Gateway DuoGatewayConfig
	// ChildLog, when non-nil, receives both children's stdout/stderr live
	// (in addition to the per-instance tail buffer used for diagnostics).
	ChildLog io.Writer
	// BootTimeout caps how long each instance may take to become healthy
	// (default 90s — first boot may attempt a provider-template fetch).
	BootTimeout time.Duration
}

// DuoUpstreamConfig is the tb1 section of DuoEnvConfig.
type DuoUpstreamConfig struct {
	// Stream shapes tb1's slow backpressure vmodels (see DuoStreamShape).
	// Defaults: 256 KB over ~1 s of wall time (Delay 500ms, applied twice).
	Stream DuoStreamShape
}

// DuoGatewayConfig is the tb2 section of DuoEnvConfig.
type DuoGatewayConfig struct {
	// HTTPTimeouts overrides tb2's real http.Server timeouts — the server's
	// own packaged type (server.WithHTTPTimeouts), all four deadlines
	// configurable; zero fields keep Start()'s defaults. Lets a test arm a
	// short WriteTimeout and prove ClearServerIOTimeouts still lets a slower
	// stream complete under the full two-process production stack (#1384) —
	// not just the isolated middleware unit test.
	HTTPTimeouts server.HTTPTimeouts
}

func (c *DuoEnvConfig) withDefaults() {
	if c.Upstream.Stream.SizeKB <= 0 {
		c.Upstream.Stream.SizeKB = 256
	}
	if c.Upstream.Stream.Delay <= 0 {
		c.Upstream.Stream.Delay = 500 * time.Millisecond
	}
	if c.BootTimeout <= 0 {
		c.BootTimeout = 90 * time.Second
	}
}

// DuoEnv holds the two running child instances and the wiring between them.
type DuoEnv struct {
	TB1 *DuoInstance // upstream: serves /virtual vmodel endpoints
	TB2 *DuoInstance // gateway under test: converts + proxies to tb1
	TB3 *DuoInstance // optional client gateway in a trio: TB3 → TB2 → TB1

	client    *http.Client
	dirs      []string
	instances []*DuoInstance // every spawned child, in boot order
	web       *duoWebFixture
	contentMu sync.Mutex
	contents  map[string]string
}

// NewDuoEnv boots tb1 (vmodel upstream) and tb2 (gateway under test) as two
// full server processes and wires one tb2 rule per route in
// allDuoRoutesWithSlow to tb1's virtual endpoints. Callers must Close() the
// returned env.
func NewDuoEnv(cfg DuoEnvConfig) (*DuoEnv, error) {
	cfg.withDefaults()
	env := &DuoEnv{client: &http.Client{Timeout: 120 * time.Second}, web: newDuoWebFixture()}

	tb1, err := env.startInstance(duoInstanceSpec{
		Name:   "tb1",
		Role:   duoRoleUpstream,
		Stream: cfg.Upstream.Stream,
	}, cfg)
	if err != nil {
		env.Close()
		return nil, fmt.Errorf("boot tb1: %w", err)
	}
	env.TB1 = tb1

	tb2, err := env.startInstance(duoInstanceSpec{
		Name:          "tb2",
		Role:          duoRoleGateway,
		UpstreamURL:   tb1.BaseURL,
		UpstreamToken: tb1.ModelToken,
		WebFixtureURL: env.web.URL(),
		HTTPTimeouts:  cfg.Gateway.HTTPTimeouts,
	}, cfg)
	if err != nil {
		env.Close()
		return nil, fmt.Errorf("boot tb2: %w", err)
	}
	env.TB2 = tb2
	return env, nil
}

// startInstance spawns one child instance (re-executing this binary under
// the duo spec contract), waits for it to become healthy, and reads its
// tokens from the child's config.json. The caller fills the role-specific
// spec fields; config dir and port are allocated here.
func (env *DuoEnv) startInstance(spec duoInstanceSpec, cfg DuoEnvConfig) (*DuoInstance, error) {
	// The config dir sits one level down: the child keeps embedded Projects'
	// data beside it ("<config dir>-project"), and Close removes both.
	root, err := os.MkdirTemp("", "duo-"+spec.Name+"-*")
	if err != nil {
		return nil, err
	}
	env.dirs = append(env.dirs, root)
	dir := filepath.Join(root, "config")
	if err := os.Mkdir(dir, 0o755); err != nil {
		return nil, err
	}
	spec.ConfigDir = dir

	spec.Port, err = pickFreePort()
	if err != nil {
		return nil, err
	}

	// Fail fast on a malformed spec here, in-process — a child boot failure
	// would surface the same error, but only after a spawn and as a tail dump.
	if err := spec.validate(); err != nil {
		return nil, err
	}
	specEnv, err := spec.encode()
	if err != nil {
		return nil, err
	}

	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}

	inst := &DuoInstance{
		Name:      spec.Name,
		ConfigDir: dir,
		Port:      spec.Port,
		BaseURL:   fmt.Sprintf("http://127.0.0.1:%d", spec.Port),
		out:       newTailBuffer(64 * 1024),
		done:      make(chan struct{}),
		hc:        &http.Client{Timeout: 60 * time.Second},
	}

	// An isolated HOME keeps the child (and the subprocesses it spawns, e.g.
	// mcp-builtin) off the developer's real ~/.tingly-box and other dotfiles.
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}

	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), specEnv, "HOME="+home)
	var sink io.Writer = inst.out
	if cfg.ChildLog != nil {
		sink = io.MultiWriter(inst.out, cfg.ChildLog)
	}
	cmd.Stdout = sink
	cmd.Stderr = sink
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("spawn %s: %w", spec.Name, err)
	}
	inst.cmd = cmd
	env.instances = append(env.instances, inst)
	go func() {
		inst.exitErr = cmd.Wait()
		close(inst.done)
	}()

	if err := inst.waitReady(cfg.BootTimeout); err != nil {
		return inst, fmt.Errorf("%s not ready: %w\n--- %s output tail ---\n%s", spec.Name, err, spec.Name, inst.OutputTail())
	}
	if err := inst.readTokens(); err != nil {
		return inst, fmt.Errorf("%s tokens: %w", spec.Name, err)
	}
	return inst, nil
}

// waitReady polls the unauthenticated health endpoint until the instance
// answers 200 or the deadline passes.
func (inst *DuoInstance) waitReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	url := inst.BaseURL + "/api/v1/info/health"
	for time.Now().Before(deadline) {
		if inst.exited() {
			return fmt.Errorf("process exited during boot: %v", inst.exitErr)
		}
		resp, err := inst.hc.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("health check timed out after %s", timeout)
}

// readTokens reads the child-generated user/model tokens from its
// config.json (written before the server starts listening).
func (inst *DuoInstance) readTokens() error {
	raw, err := os.ReadFile(filepath.Join(inst.ConfigDir, "config.json"))
	if err != nil {
		return err
	}
	var c struct {
		UserToken  string `json:"user_token"`
		ModelToken string `json:"model_token"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return err
	}
	if c.UserToken == "" || c.ModelToken == "" {
		return fmt.Errorf("config.json missing tokens")
	}
	inst.UserToken = c.UserToken
	inst.ModelToken = c.ModelToken
	return nil
}

// Close terminates every spawned instance and removes their config dirs.
func (env *DuoEnv) Close() {
	for _, inst := range env.instances {
		if inst.cmd == nil || inst.cmd.Process == nil {
			continue
		}
		if !inst.exited() {
			_ = inst.cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-inst.done:
			case <-time.After(5 * time.Second):
				_ = inst.cmd.Process.Kill()
				select {
				case <-inst.done:
				case <-time.After(5 * time.Second):
				}
			}
		}
	}
	for _, d := range env.dirs {
		os.RemoveAll(d)
	}
	if env.web != nil {
		env.web.Close()
	}
}

// WebToolCalls returns how many web-tool backend calls reached the parent's
// fixture — one per completed Web Tool round.
func (env *DuoEnv) WebToolCalls() int64 { return env.web.Calls() }

// pickFreePort reserves an ephemeral localhost port and releases it for the
// child to bind. (Small race window; boot failure surfaces via waitReady.)
func pickFreePort() (int, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// tailBuffer is a concurrency-safe writer that keeps the last max bytes.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func newTailBuffer(max int) *tailBuffer { return &tailBuffer{max: max} }

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// ─── Request driving ─────────────────────────────────────────────────────────

// BuildConversationBody builds a Claude-Code-shaped Anthropic request of
// approximately totalBytes for the given route: alternating user/assistant
// text messages, so the gateway parses and converts a realistically large
// agentic context. The shape is valid for both the v1 and beta surfaces.
func BuildConversationBody(route DuoRoute, totalBytes int, streaming bool) []byte {
	const msgBytes = 40 * 1024
	msgs := totalBytes / msgBytes
	if msgs < 1 {
		msgs = 1
	}
	if route.Web && msgs%2 == 0 {
		msgs++ // end on a user turn, so tb1 answers it with the tool_use
	}
	fb, _ := json.Marshal(duoFiller(msgBytes))

	var sb strings.Builder
	fmt.Fprintf(&sb, `{"model":%q,"max_tokens":1024,"stream":%v,"messages":[`, route.RequestModel(), streaming)
	for i := 0; i < msgs; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		fmt.Fprintf(&sb, `{"role":%q,"content":[{"type":"text","text":%s}]}`, role, string(fb))
	}
	sb.WriteString(`]`)
	if route.Web {
		// Claude Code declares the native web tool; the rule's web_tool flag
		// replaces it with the gateway-owned Server Tool.
		sb.WriteString(`,"tools":[{"type":"web_search_20250305","name":"web_search"}]`)
	}
	sb.WriteString(`}`)
	return []byte(sb.String())
}

// duoFiller returns n bytes of benign filler text — the one padding idiom
// shared by conversation bodies, stream chunks, and routing scenarios.
func duoFiller(n int) string {
	const text = "The quick brown fox jumps over the lazy dog. "
	return strings.Repeat(text, n/len(text)+1)[:n]
}

// post sends one request through tb2's anthropic endpoint for the route's
// source surface (v1 or beta).
func (env *DuoEnv) post(route DuoRoute, body []byte) (*http.Response, error) {
	path := "/tingly/anthropic/v1/messages"
	if route.Beta {
		path += "?beta=true"
	}
	gateway := env.TB2
	if env.TB3 != nil {
		gateway = env.TB3
	}
	req, err := http.NewRequest(http.MethodPost, gateway.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+gateway.ModelToken)
	return env.client.Do(req)
}

// slowReader throttles SSE consumption to simulate a slow client: each Read
// is capped to a small window and followed by a pause, so TCP backpressure
// builds up against the gateway the way a slow real consumer causes it to.
type slowReader struct {
	r     io.Reader
	delay time.Duration
}

func (s *slowReader) Read(p []byte) (int, error) {
	const window = 8 * 1024
	if len(p) > window {
		p = p[:window]
	}
	n, err := s.r.Read(p)
	if n > 0 && s.delay > 0 {
		time.Sleep(s.delay)
	}
	return n, err
}

// DrainStreaming drives one streaming request over the route and fully
// drains the SSE body, returning the number of `event:` lines seen.
// A non-zero readDelay reads the body slowly (see slowReader).
func (env *DuoEnv) DrainStreaming(route DuoRoute, body []byte, readDelay time.Duration) (int, error) {
	expected, err := env.expectedDuoContent(route, true)
	if err != nil {
		return 0, err
	}
	resp, err := env.post(route, body)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return 0, fmt.Errorf("status %d: %s", resp.StatusCode, b)
	}
	var r io.Reader = resp.Body
	if readDelay > 0 {
		r = &slowReader{r: resp.Body, delay: readDelay}
	}
	result, events, err := readDuoStream(r)
	if err != nil {
		return 0, err
	}
	if err := validateDuoStream(result, expected); err != nil {
		return events, err
	}
	return events, nil
}
