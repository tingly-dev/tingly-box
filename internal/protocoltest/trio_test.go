package protocoltest

import (
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTrioRouteCatalog(t *testing.T) {
	routes := allTrioRoutesWithSlow()
	if len(routes) != 36 {
		t.Fatalf("got %d routes", len(routes))
	}
	seen := map[string]bool{}
	for _, r := range routes {
		if seen[r.Name] {
			t.Fatal("duplicate", r.Name)
		}
		seen[r.Name] = true
		got, ok := FindTrioRoute(r.Name)
		if !ok || got != r {
			t.Fatalf("cannot resolve %+v", r)
		}
		if r.SlowVariant().Link != r.Link {
			t.Fatal("slow variant dropped link")
		}
	}
	if _, ok := FindTrioRoute("beta-to-chat"); ok {
		t.Fatal("duo route accepted as trio")
	}
}

func TestTrioMemoryReportIncludesClient(t *testing.T) {
	report := &DuoMemoryReport{TB1: DuoInstanceMemory{SlopeKBPerRequest: 1}, TB2: DuoInstanceMemory{SlopeKBPerRequest: 2}, TB3: &DuoInstanceMemory{SlopeKBPerRequest: 100}, Timeline: []DuoMemSample{{TB3HeapMB: 3, TB3RSSMB: 4}}}
	if len(report.Instances()) != 3 || report.MaxSlopeKB() != 100 {
		t.Fatal("client leak ignored")
	}
	rows, err := csv.NewReader(strings.NewReader(report.TimelineCSV())).ReadAll()
	if err != nil || len(rows) != 2 || len(rows[0]) != 11 || rows[1][9] != "3.00" || rows[1][10] != "4.00" {
		t.Fatalf("CSV %v: %v", rows, err)
	}
	report.TB3 = nil
	rows, err = csv.NewReader(strings.NewReader(report.TimelineCSV())).ReadAll()
	if err != nil || len(rows[0]) != 9 {
		t.Fatalf("duo CSV changed: %v %v", rows, err)
	}
}

func TestTrioFunctionalAndLoad(t *testing.T) {
	if testing.Short() {
		t.Skip("three-process integration")
	}
	env, err := NewTrioEnv(DuoEnvConfig{Upstream: DuoUpstreamConfig{Stream: DuoStreamShape{SizeKB: 64, Delay: 20 * time.Millisecond}}})
	if err != nil {
		t.Fatal(err)
	}
	defer env.Close()
	if env.TB1.pid() == env.TB2.pid() || env.TB2.pid() == env.TB3.pid() || len(env.instances) != 3 {
		t.Fatal("expected three independent servers")
	}
	for _, r := range allTrioRoutesWithSlow() {
		t.Run(r.Name, func(t *testing.T) {
			for _, c := range env.RunFunctionalChecks(r, 64*1024) {
				if !c.Pass {
					t.Errorf("%s: %s", c.Name, c.Detail)
				}
			}
		})
	}
	route := AllTrioRoutes()[0]
	// Accounting is indexed by the selected upstream model: client forwards
	// the route model, while mid maps it to the terminal vmodel. Compare IDs
	// around a fresh request so earlier routes cannot satisfy this check.
	hops := []*DuoInstance{env.TB3, env.TB2}
	models := []string{route.RequestModel(), duoTargetVModel(route)}
	before := make([]uint, len(hops))
	for i, hop := range hops {
		record, _, err := hop.latestUsageRecord(models[i])
		if err != nil {
			t.Fatal(err)
		}
		before[i] = record.ID
	}
	for _, check := range env.RunFunctionalChecks(route, 64*1024) {
		if !check.Pass {
			t.Fatalf("fresh request %s: %s", check.Name, check.Detail)
		}
	}
	for i, hop := range hops {
		if _, usage, err := hop.waitUsageRecord(models[i], before[i]); err != nil || usage.Output <= 0 {
			t.Fatalf("%s was bypassed: %v %v", hop.Name, usage, err)
		}
	}
	for round := 1; round <= 2; round++ {
		report, err := env.RunTrioLoad(route, 64*1024, 2, 2, round, 0)
		if err != nil {
			t.Fatal(err)
		}
		if report.Failures != 0 || report.Requests != 4 || report.RequestsPerSecond <= 0 || report.P95MS <= 0 {
			t.Fatalf("load: %+v", report)
		}
	}
	// An unavailable intermediate must fail validation instead of being counted
	// as successful throughput. Stop only the client to avoid gateway retries.
	if err := env.TB3.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	<-env.TB3.done
	report, err := env.RunTrioLoad(route, 1024, 1, 1, 3, 0)
	if err != nil || report.Failures != 1 || report.RequestsPerSecond != 0 {
		t.Fatalf("failed request counted as success: %+v %v", report, err)
	}
}

func TestTrioMemoryRegression(t *testing.T) {
	if testing.Short() {
		t.Skip("three-process memory regression")
	}
	env, err := NewTrioEnv(DuoEnvConfig{Upstream: DuoUpstreamConfig{Stream: DuoStreamShape{SizeKB: 64, Delay: 20 * time.Millisecond}}})
	if err != nil {
		t.Fatal(err)
	}
	defer env.Close()
	route, _ := FindTrioRoute("beta-to-chat-to-chat-slow")
	report, err := env.RunMemoryPhase(DuoMemoryConfig{Route: &route, BodyBytes: 512 * 1024, Batch: 8, Workers: 2, PerWorker: 2, ReadDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if report.TB3 == nil || len(report.Instances()) != 3 {
		t.Fatal("client TB not observed")
	}
	assertDuoSlopes(t, report)
	found := false
	for _, s := range report.Timeline {
		if s.PostGC && s.TB3HeapMB > 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("client TB timeline missing")
	}
}

func TestTrioLoadRejectsBrokenStreams(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"http-error", 503, "unavailable"},
		{"truncated-stream", 200, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			env := &DuoEnv{TB2: &DuoInstance{BaseURL: srv.URL}, client: srv.Client()}
			report, err := env.RunTrioLoad(AllTrioRoutes()[0], 1024, 2, 2, 1, 0)
			if err != nil || report.Failures != 4 || report.RequestsPerSecond != 0 || report.P95MS != 0 {
				t.Fatalf("invalid responses passed: %+v %v", report, err)
			}
		})
	}
}
