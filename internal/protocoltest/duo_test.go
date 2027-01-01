package protocoltest

// Regression tests over the Duo two-process environment — topology and
// route matrix are documented on the engine in duo.go. TestDuoFunctional
// covers every route; TestDuoWriteTimeoutSurvivesClearedDeadline proves the
// #1384 WriteTimeout fix under a real per-process http.Server, not just the
// isolated middleware unit test.
//
// The memory-retention and backpressure regressions (#1255, #2899) are not
// `go test` tests: `harness duo --skip-func --skip-usage` and
// `harness trio --skip-func --skip-load` own them, run on a schedule by
// .github/workflows/memory.yml.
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
