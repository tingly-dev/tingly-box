package protocoltest

// Regression tests over the Duo two-process environment — topology and
// route matrix are documented on the engine in duo.go. TestDuoFunctional
// covers every route; TestDuoMemoryRegression guards the #1255 class of leak
// per instance (numbers with the threshold below); TestDuoBackpressure runs
// the slow-stream + slow-reader variant; TestDuoWriteTimeoutSurvivesClearedDeadline
// proves the #1384 WriteTimeout fix under a real per-process http.Server, not
// just the isolated middleware unit test. Heap profiles are written when
// OOM_PROFILE_DIR is set:
//
//	OOM_PROFILE_DIR=/tmp go test ./internal/protocoltest/ -run TestDuo -v
//
// TestMain re-executes this test binary as the duo child servers (see
// MaybeRunDuoServe), so each tb runs as a real, separately-observable
// process booted through server.Start.

import (
	"os"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/internal/server"
)

func TestMain(m *testing.M) {
	MaybeRunWebtoolsFixture()
	MaybeRunDuoServe()
	os.Exit(m.Run())
}

// The threshold is DuoDefaultMaxSlopeKB (shared with the CLI), applied to
// each instance separately: tb2 guards the gateway/conversion path, tb1 the
// vmodel serving path.
func assertDuoSlopes(t *testing.T, report *DuoMemoryReport) {
	t.Helper()
	for _, im := range report.Instances() {
		t.Logf("%s | route %s | baseline %.2f MB | slope %.1f KB/request | churn %.2f MB/request | burst peak %.2f MB (post-GC %+.2f MB) | goroutines %d→%d",
			im.Instance, report.Route, im.BaselineHeapMB, im.SlopeKBPerRequest,
			im.ChurnMBPerRequest, im.PeakHeapMB, im.PostBurstDeltaMB,
			im.BaselineGoroutines, im.FinalGoroutines)
		if im.BaselineProfile != "" {
			t.Logf("%s profiles: %s %s", im.Instance, im.BaselineProfile, im.FinalProfile)
		}
		if im.SlopeKBPerRequest > DuoDefaultMaxSlopeKB {
			t.Errorf("%s post-GC retention slope %.1f KB/request exceeds %.0f KB/request — a per-request memory pin (see #1255)",
				im.Instance, im.SlopeKBPerRequest, DuoDefaultMaxSlopeKB)
		}
	}
}

func TestDuoFunctional(t *testing.T) {
	if testing.Short() {
		t.Skip("duo e2e is not a -short test")
	}
	env, err := NewDuoEnv(DuoEnvConfig{})
	if err != nil {
		t.Fatalf("boot duo env: %v", err)
	}
	defer env.Close()

	for _, route := range AllDuoRoutes() {
		t.Run(route.Name, func(t *testing.T) {
			checks := env.RunFunctionalChecks(route, 256*1024)
			if len(checks) == 0 {
				t.Fatal("no functional checks ran")
			}
			for _, c := range checks {
				if !c.Pass {
					t.Errorf("check %s failed: %s", c.Name, c.Detail)
				} else {
					t.Logf("check %s ok %s", c.Name, c.Detail)
				}
			}
		})
	}
}

func TestDuoMemoryRegression(t *testing.T) {
	if testing.Short() {
		t.Skip("duo e2e is not a -short test")
	}
	env, err := NewDuoEnv(DuoEnvConfig{})
	if err != nil {
		t.Fatalf("boot duo env: %v", err)
	}
	defer env.Close()

	report, err := env.RunMemoryPhase(DuoMemoryConfig{
		ProfileDir: os.Getenv("OOM_PROFILE_DIR"),
		Progress:   t.Logf,
	})
	if err != nil {
		t.Fatalf("memory phase: %v", err)
	}
	assertDuoSlopes(t, report)
}

// TestDuoAnthropicMemoryRegression guards the #2899 class: a store kept past
// the request (the OTel SpanStore) holding strings that alias the request
// body the Anthropic SDK upstream parsed. The plain route pins one body per
// request, the Web Tool route one per upstream call (two per request), and
// neither touches the OpenAI routes TestDuoMemoryRegression drives.
func TestDuoAnthropicMemoryRegression(t *testing.T) {
	if testing.Short() {
		t.Skip("duo e2e is not a -short test")
	}
	env, err := NewDuoEnv(DuoEnvConfig{})
	if err != nil {
		t.Fatalf("boot duo env: %v", err)
	}
	defer env.Close()

	for _, name := range []string{"v1-to-anthropic", "v1-to-anthropic-web"} {
		t.Run(name, func(t *testing.T) {
			route, _ := FindDuoRoute(name)
			webCalls := env.WebToolCalls()
			report, err := env.RunMemoryPhase(DuoMemoryConfig{
				Route:      &route,
				BodyBytes:  512 * 1024,
				Batch:      8,
				Workers:    3,
				PerWorker:  3,
				ProfileDir: os.Getenv("OOM_PROFILE_DIR"),
				Progress:   t.Logf,
			})
			if err != nil {
				t.Fatalf("memory phase: %v", err)
			}
			if route.Web && env.WebToolCalls() == webCalls {
				t.Fatal("no Web Tool round reached the backend fixture")
			}
			assertDuoSlopes(t, report)
		})
	}
}

// TestDuoRouting drives every built-in smart-routing scenario end-to-end:
// rules created through tb2's production rule API, decisions asserted at
// wire level (which tb1 service-identity vmodel answered) and via the
// /api/v1/requests smart_routing trace join.
func TestDuoRouting(t *testing.T) {
	if testing.Short() {
		t.Skip("duo e2e is not a -short test")
	}
	env, err := NewDuoEnv(DuoEnvConfig{})
	if err != nil {
		t.Fatalf("boot duo env: %v", err)
	}
	defer env.Close()

	for _, sc := range BuiltinRoutingScenarios() {
		t.Run(sc.Name, func(t *testing.T) {
			checks := env.RunRoutingScenario(sc)
			if len(checks) == 0 {
				t.Fatal("no checks ran")
			}
			for _, c := range checks {
				if !c.Pass {
					t.Errorf("check %s failed: %s", c.Name, c.Detail)
				} else {
					t.Logf("check %s ok %s", c.Name, c.Detail)
				}
			}
		})
	}
}

// TestDuoBackpressure runs the slow-stream + slow-reader variant of the
// Claude Code hot path: tb1 streams a large response slowly while the client
// reads slowly, so buffering under real TCP backpressure is on the measured
// path. Parameters are kept small to bound test wall time.
func TestDuoBackpressure(t *testing.T) {
	if testing.Short() {
		t.Skip("duo e2e is not a -short test")
	}
	env, err := NewDuoEnv(DuoEnvConfig{
		Upstream: DuoUpstreamConfig{Stream: DuoStreamShape{SizeKB: 64, Delay: 150 * time.Millisecond}},
	})
	if err != nil {
		t.Fatalf("boot duo env: %v", err)
	}
	defer env.Close()

	route := DuoDefaultRoute.SlowVariant()
	report, err := env.RunMemoryPhase(DuoMemoryConfig{
		Route:      &route,
		BodyBytes:  512 * 1024,
		Batch:      6,
		Workers:    3,
		PerWorker:  3,
		ReadDelay:  10 * time.Millisecond,
		ProfileDir: os.Getenv("OOM_PROFILE_DIR"),
		Progress:   t.Logf,
	})
	if err != nil {
		t.Fatalf("memory phase: %v", err)
	}
	assertDuoSlopes(t, report)
}

// TestDuoWriteTimeoutSurvivesClearedDeadline is the full-stack regression
// proof for #1384: tb2 boots with a real, short http.Server.WriteTimeout
// (server.WithHTTPTimeouts, not Start()'s 10-minute default), and the slow
// route's total stream time is set to comfortably outlive it. Without
// ClearServerIOTimeouts this would truncate the SSE stream mid-flight — with
// it, the request must complete normally through the real two-process
// production stack (both tb1's and tb2's actual http.Server, not the
// synthetic gin.Engine in middleware/io_timeout_test.go).
func TestDuoWriteTimeoutSurvivesClearedDeadline(t *testing.T) {
	if testing.Short() {
		t.Skip("duo e2e is not a -short test")
	}
	env, err := NewDuoEnv(DuoEnvConfig{
		Upstream: DuoUpstreamConfig{Stream: DuoStreamShape{SizeKB: 64, Delay: 600 * time.Millisecond}},
		Gateway:  DuoGatewayConfig{HTTPTimeouts: server.HTTPTimeouts{WriteTimeout: 300 * time.Millisecond}},
	})
	if err != nil {
		t.Fatalf("boot duo env: %v", err)
	}
	defer env.Close()

	route := DuoDefaultRoute.SlowVariant()
	checks := env.RunFunctionalChecks(route, 64*1024)
	if len(checks) == 0 {
		t.Fatal("no functional checks ran")
	}
	for _, c := range checks {
		if !c.Pass {
			t.Errorf("check %s failed: %s (tb2's real WriteTimeout was not cleared — stream truncated)", c.Name, c.Detail)
		}
	}
}

// TestDuoUsageChain guards #3017: usage, cache reads and writes included,
// must survive every hop of a tb chain in every link/provider format.
func TestDuoUsageChain(t *testing.T) {
	if testing.Short() {
		t.Skip("duo e2e is not a -short test")
	}
	chain, err := NewDuoChain(DuoChainConfig{Hops: 3})
	if err != nil {
		t.Fatalf("boot duo chain: %v", err)
	}
	defer chain.Close()

	for _, route := range AllDuoUsageRoutes() {
		t.Run(route.Name(), func(t *testing.T) {
			for _, c := range chain.RunUsageChecks(route) {
				if !c.Pass {
					t.Errorf("check %s failed: %s", c.Name, c.Detail)
				}
			}
		})
	}
}
