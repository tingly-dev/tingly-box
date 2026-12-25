package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/internal/protocoltest"
)

// TrioCmd validates the common client TB → mid TB → upstream TB deployment.
type TrioCmd struct {
	Routes      string  `kong:"default='all',help='Functional routes: all or <v1|beta>-to-<link>-to-<upstream>; protocols: chat, responses, anthropic; optional -slow suffix'"`
	MemRoutes   string  `kong:"default='beta-to-chat-to-chat,beta-to-chat-to-chat-slow',help='Memory routes (comma-separated, or all)'"`
	LoadRoutes  string  `kong:"default='beta-to-chat-to-chat',help='Performance/stability routes (comma-separated, or all)'"`
	BodyMB      float64 `kong:"name='body-mb',default='2',help='Conversation size per request in MB'"`
	Batch       int     `kong:"default='15',help='Requests per memory batch (two sequential batches)'"`
	Workers     int     `kong:"default='4',help='Concurrent workers for load and memory bursts'"`
	PerWorker   int     `kong:"default='5',help='Requests per worker per load round and memory burst'"`
	Rounds      int     `kong:"default='3',help='Load rounds on the same running instances for stability'"`
	MaxSlopeKB  float64 `kong:"name='max-slope-kb',help='Maximum post-GC retained KB/request on any instance (default: shared regression threshold, 32)'"`
	MaxP95MS    float64 `kong:"name='max-p95-ms',help='Optional per-round p95 latency limit in ms (0: report only)'"`
	StreamKB    int     `kong:"name='stream-kb',default='256',help='Slow upstream response size in KB'"`
	StreamMS    int     `kong:"name='stream-ms',default='500',help='Slow upstream delay in ms (stream wall time roughly 2x)'"`
	ReadDelayMS int     `kong:"name='read-delay-ms',default='15',help='Client read pause in ms on -slow routes'"`
	SkipFunc    bool    `kong:"help='Skip functional checks'"`
	SkipMemory  bool    `kong:"help='Skip per-instance memory checks'"`
	SkipLoad    bool    `kong:"help='Skip performance/stability rounds'"`
	ProfileDir  string  `kong:"help='Directory for per-instance post-GC heap profiles'"`
	TimelineDir string  `kong:"help='Directory for three-instance heap/RSS timelines'"`
	JSON        bool    `kong:"name='json',help='Emit JSON report'"`
	Verbose     bool    `kong:"short='v',help='Relay child process logs'"`
}

type trioResult struct {
	MaxP95MS    float64                         `json:"max_p95_ms"`
	MaxSlopeKB  float64                         `json:"max_slope_kb"`
	ClientURL   string                          `json:"client_url"`
	MidURL      string                          `json:"mid_url"`
	UpstreamURL string                          `json:"upstream_url"`
	Functional  []protocoltest.DuoCheck         `json:"functional,omitempty"`
	Load        []*protocoltest.TrioLoadReport  `json:"load,omitempty"`
	Memory      []*protocoltest.DuoMemoryReport `json:"memory,omitempty"`
	Pass        bool                            `json:"pass"`
}

func resolveTrioRoutes(spec string) ([]protocoltest.DuoRoute, error) {
	if strings.TrimSpace(spec) == "all" {
		return protocoltest.AllTrioRoutes(), nil
	}
	var routes []protocoltest.DuoRoute
	for _, name := range strings.Split(spec, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		r, ok := protocoltest.FindTrioRoute(name)
		if !ok {
			return nil, fmt.Errorf("unknown trio route %q (want <v1|beta>-to-<chat|responses|anthropic>-to-<chat|responses|anthropic>[-slow])", name)
		}
		routes = append(routes, r)
	}
	if len(routes) == 0 {
		return nil, fmt.Errorf("no trio routes selected")
	}
	return routes, nil
}

func (cmd *TrioCmd) Run() error {
	if cmd.SkipFunc && cmd.SkipMemory && cmd.SkipLoad {
		return fmt.Errorf("cannot skip every trio phase")
	}
	if math.IsNaN(cmd.BodyMB) || math.IsInf(cmd.BodyMB, 0) || cmd.BodyMB <= 0 || cmd.BodyMB*1024*1024 >= float64(math.MaxInt) {
		return fmt.Errorf("--body-mb must be finite, positive and fit in memory size")
	}
	for _, v := range []float64{cmd.MaxSlopeKB, cmd.MaxP95MS} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return fmt.Errorf("thresholds must be finite and non-negative")
		}
	}
	if cmd.MaxSlopeKB == 0 {
		cmd.MaxSlopeKB = protocoltest.DuoDefaultMaxSlopeKB
	}
	if (!cmd.SkipMemory || !cmd.SkipLoad) && (cmd.Workers < 1 || cmd.PerWorker < 1 || cmd.Workers > math.MaxInt/cmd.PerWorker) {
		return fmt.Errorf("invalid --workers/--per-worker")
	}
	if !cmd.SkipMemory && cmd.Batch < 1 {
		return fmt.Errorf("--batch must be positive")
	}
	if !cmd.SkipLoad && cmd.Rounds < 1 {
		return fmt.Errorf("--rounds must be positive")
	}
	if cmd.StreamKB < 0 || cmd.StreamMS < 0 || cmd.ReadDelayMS < 0 {
		return fmt.Errorf("stream size and delays must be non-negative")
	}
	funcRoutes, err := resolveTrioRoutes(cmd.Routes)
	if err != nil {
		return err
	}
	memRoutes, err := resolveTrioRoutes(cmd.MemRoutes)
	if err != nil {
		return err
	}
	loadRoutes, err := resolveTrioRoutes(cmd.LoadRoutes)
	if err != nil {
		return err
	}
	for _, dir := range []string{cmd.ProfileDir, cmd.TimelineDir} {
		if dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return err
			}
		}
	}
	cfg := protocoltest.DuoEnvConfig{Upstream: protocoltest.DuoUpstreamConfig{Stream: protocoltest.DuoStreamShape{SizeKB: cmd.StreamKB, Delay: time.Duration(cmd.StreamMS) * time.Millisecond}}}
	if cmd.Verbose {
		cfg.ChildLog = os.Stderr
	}
	if !cmd.JSON {
		fmt.Println("trio: booting client TB → mid TB → upstream TB as independent server processes...")
	}
	env, err := protocoltest.NewTrioEnv(cfg)
	if err != nil {
		return err
	}
	defer env.Close()
	result := trioResult{MaxP95MS: cmd.MaxP95MS, MaxSlopeKB: cmd.MaxSlopeKB, ClientURL: env.TB3.BaseURL, MidURL: env.TB2.BaseURL, UpstreamURL: env.TB1.BaseURL, Pass: true}
	bodyBytes := int(cmd.BodyMB * 1024 * 1024)
	if !cmd.SkipFunc {
		for _, r := range funcRoutes {
			checks := env.RunFunctionalChecks(r, bodyBytes)
			result.Functional = append(result.Functional, checks...)
			for _, c := range checks {
				if !c.Pass {
					result.Pass = false
				}
			}
			if !cmd.JSON {
				printCheckBlock(r.Name, checks, cmd.Verbose)
			}
		}
	}
	delay := func(r protocoltest.DuoRoute) time.Duration {
		if r.Slow {
			return time.Duration(cmd.ReadDelayMS) * time.Millisecond
		}
		return 0
	}
	if !cmd.SkipLoad {
		for _, r := range loadRoutes {
			// Warm the connection pools and conversion paths before measuring.
			checks := env.RunFunctionalChecks(r, bodyBytes)
			for _, c := range checks {
				if !c.Pass {
					return fmt.Errorf("load warmup %s/%s: %s", r.Name, c.Name, c.Detail)
				}
			}
			for round := 1; round <= cmd.Rounds; round++ {
				report, err := env.RunTrioLoad(r, bodyBytes, cmd.Workers, cmd.PerWorker, round, delay(r))
				if err != nil {
					return err
				}
				result.Load = append(result.Load, report)
				if report.Failures > 0 || (cmd.MaxP95MS > 0 && report.P95MS > cmd.MaxP95MS) {
					result.Pass = false
				}
				if !cmd.JSON {
					fmt.Printf("  %s round %d: %d/%d successful, %.2f req/s, p50/p95/p99 %.1f/%.1f/%.1f ms, TTFB p95 %.1f ms\n", r.Name, round, report.Requests-report.Failures, report.Requests, report.RequestsPerSecond, report.P50MS, report.P95MS, report.P99MS, report.FirstByteP95MS)
					for _, e := range report.Errors {
						fmt.Printf("    %s\n", e)
					}
				}
			}
		}
	}
	if !cmd.SkipMemory {
		for i := range memRoutes {
			r := memRoutes[i]
			report, err := env.RunMemoryPhase(protocoltest.DuoMemoryConfig{Route: &r, BodyBytes: bodyBytes, Batch: cmd.Batch, Workers: cmd.Workers, PerWorker: cmd.PerWorker, ReadDelay: delay(r), ProfileDir: cmd.ProfileDir, Progress: func(format string, args ...any) {
				if !cmd.JSON {
					fmt.Printf("  ▸ "+format+"\n", args...)
				}
			}})
			if err != nil {
				return fmt.Errorf("memory %s: %w", r.Name, err)
			}
			result.Memory = append(result.Memory, report)
			if report.MaxSlopeKB() > cmd.MaxSlopeKB {
				result.Pass = false
			}
			if cmd.TimelineDir != "" {
				if err := os.WriteFile(filepath.Join(cmd.TimelineDir, "trio-"+r.Name+"-timeline.csv"), []byte(report.TimelineCSV()), 0644); err != nil {
					return err
				}
			}
			if !cmd.JSON {
				for _, im := range report.Instances() {
					fmt.Printf("  %s / %s: slope %.1f KB/req (limit %.1f), churn %.2f MB/req, peak heap %.2f MB, RSS %.0f→%.0f→%.0f MB, goroutines %d→%d\n", r.Name, im.Instance, im.SlopeKBPerRequest, cmd.MaxSlopeKB, im.ChurnMBPerRequest, im.PeakHeapMB, im.BaselineRSSMB, im.PeakRSSMB, im.FinalRSSMB, im.BaselineGoroutines, im.FinalGoroutines)
				}
			}
		}
	}
	return emitDuoOutcome(cmd.JSON, result, result.Pass, "trio")
}
