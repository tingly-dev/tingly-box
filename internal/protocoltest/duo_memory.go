package protocoltest

// Memory phase of the duo environment. Both instances are observed
// SEPARATELY over their /api/v1/debug endpoints, so a retention slope
// attributes directly: tb2 slope → gateway/conversion path (the #1255
// class), tb1 slope → vmodel serving path. The parent process drives
// requests but is never measured — its own allocations cannot pollute the
// numbers the way a shared-heap setup would.

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	debugmodule "github.com/tingly-dev/tingly-box/internal/server/module/debug"
)

// DuoDefaultMaxSlopeKB is the default per-instance retention-slope failure
// threshold in KB/request — the single number shared by the CLI
// (`harness duo --max-slope-kb`) and the Go regression test, so tuning it is
// a one-place change. The #1255 leak measured 823 KB/request on the gateway
// instance; healthy builds measure ~0.5. 32 leaves generous headroom against
// GC noise while still catching any per-request pin of a request-body-sized
// buffer by orders of magnitude.
const DuoDefaultMaxSlopeKB = 32.0

// DuoMemoryConfig parameterizes RunMemoryPhase.
type DuoMemoryConfig struct {
	Route     *DuoRoute // conversion route to drive (default DuoDefaultRoute)
	BodyBytes int       // conversation size per request (default 2MB)
	Warmup    int       // warmup requests before the baseline (default 3)
	Batch     int       // requests per sequential batch, two batches are run (default 15)
	Workers   int       // concurrent workers in the burst phase (default 4)
	PerWorker int       // requests per worker in the burst phase (default 5)
	// ReadDelay throttles client-side SSE consumption (see slowReader),
	// building real TCP backpressure against tb2. 0 = read at full speed.
	ReadDelay  time.Duration
	ProfileDir string // write pprof heap profiles here ("" = skip)
	// SampleInterval is the timeline sampling period (default 250ms): live
	// heap and RSS of both instances, recorded for the whole phase.
	SampleInterval time.Duration
	Progress       func(format string, args ...any)
}

func (c *DuoMemoryConfig) withDefaults() {
	if c.Route == nil {
		r := DuoDefaultRoute
		c.Route = &r
	}
	if c.BodyBytes <= 0 {
		c.BodyBytes = 2 * 1024 * 1024
	}
	if c.Warmup <= 0 {
		c.Warmup = 3
	}
	if c.Batch <= 0 {
		c.Batch = 15
	}
	if c.Workers <= 0 {
		c.Workers = 4
	}
	if c.PerWorker <= 0 {
		c.PerWorker = 5
	}
	if c.SampleInterval <= 0 {
		c.SampleInterval = 250 * time.Millisecond
	}
	if c.Progress == nil {
		c.Progress = func(string, ...any) {}
	}
}

// DuoInstanceMemory is the memory outcome for ONE instance.
type DuoInstanceMemory struct {
	Instance           string  `json:"instance"` // "tb1" (vmodel upstream) or "tb2" (gateway)
	BaselineHeapMB     float64 `json:"baseline_heap_mb"`
	AfterBatch1MB      float64 `json:"after_batch1_delta_mb"`
	AfterBatch2MB      float64 `json:"after_batch2_delta_mb"`
	SlopeKBPerRequest  float64 `json:"retention_slope_kb_per_request"`
	ChurnMBPerRequest  float64 `json:"alloc_churn_mb_per_request"`
	PeakHeapMB         float64 `json:"concurrent_peak_heap_mb"`
	PostBurstDeltaMB   float64 `json:"post_burst_delta_mb"`
	BaselineRSSMB      float64 `json:"baseline_rss_mb"`
	PeakRSSMB          float64 `json:"peak_rss_mb"`
	FinalRSSMB         float64 `json:"final_rss_mb"`
	BaselineGoroutines int     `json:"baseline_goroutines"`
	FinalGoroutines    int     `json:"final_goroutines"`
	BaselineProfile    string  `json:"baseline_profile,omitempty"`
	FinalProfile       string  `json:"final_profile,omitempty"`
}

// DuoMemoryReport is the outcome across two (duo) or three (trio) instances.
type DuoMemoryReport struct {
	Route             string             `json:"route"`
	BodyBytes         int                `json:"body_bytes"`
	Batch             int                `json:"batch_requests"` // two sequential batches of this size are run
	ReadDelayMS       int                `json:"read_delay_ms"`  // client-side slow-reader pause (0 = full speed)
	ConcurrentWorkers int                `json:"concurrent_workers"`
	ConcurrentTotal   int                `json:"concurrent_requests"`
	TB1               DuoInstanceMemory  `json:"tb1"`
	TB2               DuoInstanceMemory  `json:"tb2"`
	TB3               *DuoInstanceMemory `json:"tb3,omitempty"`
	// Timeline is heap and RSS over the whole phase, both instances.
	Timeline []DuoMemSample `json:"timeline,omitempty"`
}

// DuoMemSample is one timeline point. Periodic samples read the live heap
// (in-flight requests included); checkpoint samples (PostGC) read the
// post-GC retained set — the retention signal. RSS is read from /proc by the
// parent (0 where /proc is unavailable); TB2ChildRSSMB sums tb2's child
// processes, e.g. the mcp-builtin subprocess of the Web Tool routes.
type DuoMemSample struct {
	TB3HeapMB     float64 `json:"tb3_heap_mb,omitempty"`
	TB3RSSMB      float64 `json:"tb3_rss_mb,omitempty"`
	ElapsedMS     int64   `json:"elapsed_ms"`
	Phase         string  `json:"phase"`
	Requests      int64   `json:"requests"`
	PostGC        bool    `json:"post_gc"`
	TB1HeapMB     float64 `json:"tb1_heap_mb"`
	TB2HeapMB     float64 `json:"tb2_heap_mb"`
	TB1RSSMB      float64 `json:"tb1_rss_mb"`
	TB2RSSMB      float64 `json:"tb2_rss_mb"`
	TB2ChildRSSMB float64 `json:"tb2_child_rss_mb"`
}

// TimelineCSV renders the timeline as CSV, one row per sample.
func (r *DuoMemoryReport) TimelineCSV() string {
	var sb strings.Builder
	header := "elapsed_s,phase,requests,post_gc,tb1_heap_mb,tb2_heap_mb,tb1_rss_mb,tb2_rss_mb,tb2_child_rss_mb"
	if r.TB3 != nil {
		header += ",tb3_heap_mb,tb3_rss_mb"
	}
	sb.WriteString(header + "\n")
	for _, s := range r.Timeline {
		fmt.Fprintf(&sb, "%.2f,%s,%d,%v,%.2f,%.2f,%.2f,%.2f,%.2f", float64(s.ElapsedMS)/1000, s.Phase, s.Requests, s.PostGC,
			s.TB1HeapMB, s.TB2HeapMB, s.TB1RSSMB, s.TB2RSSMB, s.TB2ChildRSSMB)
		if r.TB3 != nil {
			fmt.Fprintf(&sb, ",%.2f,%.2f", s.TB3HeapMB, s.TB3RSSMB)
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

// Instances returns all per-instance results, upstream first.
func (r *DuoMemoryReport) Instances() []*DuoInstanceMemory {
	instances := []*DuoInstanceMemory{&r.TB1, &r.TB2}
	if r.TB3 != nil {
		instances = append(instances, r.TB3)
	}
	return instances
}

// MaxSlopeKB returns the largest retention slope across all instances.
func (r *DuoMemoryReport) MaxSlopeKB() float64 {
	slope := max(r.TB1.SlopeKBPerRequest, r.TB2.SlopeKBPerRequest)
	if r.TB3 != nil {
		slope = max(slope, r.TB3.SlopeKBPerRequest)
	}
	return slope
}

// duoMemProbe accumulates the per-instance samples during a memory phase run.
type duoMemProbe struct {
	inst        *DuoInstance
	result      DuoInstanceMemory
	baseline    uint64
	after1      uint64
	totalAlloc0 uint64
	peak        uint64
	peakRSS     float64
}

// pid returns the instance's process id (0 when not running).
func (inst *DuoInstance) pid() int {
	if inst == nil || inst.cmd == nil || inst.cmd.Process == nil {
		return 0
	}
	return inst.cmd.Process.Pid
}

// procRSSMB reads a process's resident set size from /proc (0 if unknown).
func procRSSMB(pid int) float64 {
	if pid <= 0 {
		return 0
	}
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if rest, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			kb, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(rest), " kB"), 64)
			return kb / 1024
		}
	}
	return 0
}

// childRSSMB sums the RSS of a process's direct children (0 if unknown).
// /proc lists children per spawning thread, and Go forks from any thread, so
// every task's list is read.
func childRSSMB(pid int) float64 {
	if pid <= 0 {
		return 0
	}
	tasks, err := os.ReadDir(fmt.Sprintf("/proc/%d/task", pid))
	if err != nil {
		return 0
	}
	total := 0.0
	for _, task := range tasks {
		raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%s/children", pid, task.Name()))
		if err != nil {
			continue
		}
		for _, f := range strings.Fields(string(raw)) {
			if child, err := strconv.Atoi(f); err == nil {
				total += procRSSMB(child)
			}
		}
	}
	return total
}

// duoTimeline records DuoMemSamples for one memory phase.
type duoTimeline struct {
	start    time.Time
	requests atomic.Int64
	mu       sync.Mutex
	phase    string
	samples  []DuoMemSample
}

func (t *duoTimeline) setPhase(phase string) {
	t.mu.Lock()
	t.phase = phase
	t.mu.Unlock()
}

func (t *duoTimeline) currentPhase() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.phase
}

// record appends one sample; heap values are per probe (tb1, tb2).
func (t *duoTimeline) record(probes []*duoMemProbe, heap []uint64, postGC bool) {
	s := DuoMemSample{
		ElapsedMS:     time.Since(t.start).Milliseconds(),
		Requests:      t.requests.Load(),
		PostGC:        postGC,
		TB1HeapMB:     float64(heap[0]) / 1024 / 1024,
		TB2HeapMB:     float64(heap[1]) / 1024 / 1024,
		TB1RSSMB:      procRSSMB(probes[0].inst.pid()),
		TB2RSSMB:      procRSSMB(probes[1].inst.pid()),
		TB2ChildRSSMB: childRSSMB(probes[1].inst.pid()),
	}
	if len(probes) == 3 {
		s.TB3HeapMB = float64(heap[2]) / 1024 / 1024
		s.TB3RSSMB = procRSSMB(probes[2].inst.pid())
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	rssValues := []float64{s.TB1RSSMB, s.TB2RSSMB}
	if len(probes) == 3 {
		rssValues = append(rssValues, s.TB3RSSMB)
	}
	for i, rss := range rssValues {
		probes[i].peakRSS = max(probes[i].peakRSS, rss)
	}
	s.Phase = t.phase
	t.samples = append(t.samples, s)
}

// forEachProbe runs fn against both probes concurrently. The instances are
// independent processes, so their forced-GC pauses (the expensive part of a
// checkpoint) need not be paid back-to-back; the parent is never measured, so
// the extra goroutine is free.
func forEachProbe(probes []*duoMemProbe, fn func(p *duoMemProbe) error) error {
	errs := make([]error, len(probes))
	var wg sync.WaitGroup
	for i, p := range probes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = fn(p)
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// duoSettleDelay separates the two post-GC samples of a checkpoint; just past
// the debug endpoint's one-per-second forced-GC throttle.
const duoSettleDelay = 1100 * time.Millisecond

// settledMemStats is a checkpoint's post-GC sample: the lower heap of two
// forced-GC samples duoSettleDelay apart. The client has read the last
// response when a checkpoint starts, but the instance can still be finishing
// that request (handler teardown, the second upstream call of a Web Tool
// round), and on a loaded runner one request body is then still live at the
// first GC: ~0.7 MB with 512 KB bodies, i.e. ±90 KB/request on an 8-request
// batch, a false leak or a negative slope. That request is gone by the second
// sample, while a real pin is in both, so taking the lower one drops the
// transient without hiding a leak.
func settledMemStats(inst *DuoInstance) (*debugmodule.MemStatsResponse, error) {
	first, err := inst.MemStats(true)
	if err != nil {
		return nil, err
	}
	time.Sleep(duoSettleDelay)
	second, err := inst.MemStats(true)
	if err != nil {
		return nil, err
	}
	if second.HeapAllocBytes < first.HeapAllocBytes {
		return second, nil
	}
	return first, nil
}

// RunMemoryPhase measures allocation churn, post-GC retention slope, and
// concurrent-burst peak heap on one conversion route — separately for tb1
// and tb2 — and records both instances' heap and RSS over the whole phase
// (report.Timeline). A near-zero slope means no per-request leak on that
// instance (reference numbers live with duo_test.go's threshold).
func (env *DuoEnv) RunMemoryPhase(cfg DuoMemoryConfig) (*DuoMemoryReport, error) {
	cfg.withDefaults()
	route := *cfg.Route
	body := BuildConversationBody(route, cfg.BodyBytes, true)
	report := &DuoMemoryReport{
		Route:             route.Name,
		BodyBytes:         len(body),
		Batch:             cfg.Batch,
		ReadDelayMS:       int(cfg.ReadDelay / time.Millisecond),
		ConcurrentWorkers: cfg.Workers,
		ConcurrentTotal:   cfg.Workers * cfg.PerWorker,
	}
	probes := []*duoMemProbe{
		{inst: env.TB1, result: DuoInstanceMemory{Instance: env.TB1.Name}},
		{inst: env.TB2, result: DuoInstanceMemory{Instance: env.TB2.Name}},
	}
	if env.TB3 != nil {
		probes = append(probes, &duoMemProbe{inst: env.TB3, result: DuoInstanceMemory{Instance: env.TB3.Name}})
	}
	tl := &duoTimeline{start: time.Now(), phase: "warmup"}

	// The sampler runs for the whole phase: live heap (no GC) and RSS of both
	// instances every SampleInterval. ReadMemStats on the target is a
	// stop-the-world operation; 250ms still catches a burst peak without
	// perturbing the workload. The burst peak heap is read from these samples.
	stop := make(chan struct{})
	samplerDone := make(chan struct{})
	go func() {
		defer close(samplerDone)
		tick := time.NewTicker(cfg.SampleInterval)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				heap := make([]uint64, len(probes))
				for i, p := range probes {
					if m, err := p.inst.MemStats(false); err == nil {
						heap[i] = m.HeapAllocBytes
					}
				}
				if tl.currentPhase() == "burst" {
					for i, p := range probes {
						p.peak = max(p.peak, heap[i])
					}
				}
				tl.record(probes, heap, false)
			}
		}
	}()
	stopSampler := func() {
		select {
		case <-stop:
		default:
			close(stop)
			<-samplerDone
		}
	}
	defer stopSampler()

	drain := func() error {
		_, err := env.DrainStreaming(route, body, cfg.ReadDelay)
		if err == nil {
			tl.requests.Add(1)
		}
		return err
	}
	// checkpoint takes a post-GC sample of both instances, hands each to fn,
	// and records it on the timeline.
	checkpoint := func(phase string, fn func(p *duoMemProbe, m *debugmodule.MemStatsResponse, rss float64) error) error {
		tl.setPhase(phase)
		heap := make([]uint64, len(probes))
		err := forEachProbe(probes, func(p *duoMemProbe) error {
			m, err := settledMemStats(p.inst)
			if err != nil {
				return err
			}
			i := 0
			for probes[i] != p {
				i++
			}
			heap[i] = m.HeapAllocBytes
			return fn(p, m, procRSSMB(p.inst.pid()))
		})
		if err == nil {
			tl.record(probes, heap, true)
		}
		return err
	}
	cfg.Progress("route %s: warmup %d requests, body %.2f MB, read delay %s",
		route.Name, cfg.Warmup, float64(len(body))/1024/1024, cfg.ReadDelay)
	for i := 0; i < cfg.Warmup; i++ {
		if err := drain(); err != nil {
			return nil, fmt.Errorf("warmup request %d: %w", i, err)
		}
	}

	if err := checkpoint("baseline", func(p *duoMemProbe, m *debugmodule.MemStatsResponse, rss float64) error {
		p.baseline = m.HeapAllocBytes
		p.totalAlloc0 = m.TotalAllocBytes
		p.result.BaselineHeapMB = float64(m.HeapAllocBytes) / 1024 / 1024
		p.result.BaselineRSSMB = rss
		p.result.BaselineGoroutines = m.NumGoroutine
		if cfg.ProfileDir != "" {
			path, err := p.inst.WriteHeapProfile(cfg.ProfileDir,
				fmt.Sprintf("duo-%s-%s-baseline.pb.gz", route.Name, p.inst.Name))
			if err != nil {
				return err
			}
			p.result.BaselineProfile = path
		}
		return nil
	}); err != nil {
		return nil, err
	}

	runBatch := func(phase string) error {
		tl.setPhase(phase)
		for i := 0; i < cfg.Batch; i++ {
			if err := drain(); err != nil {
				return fmt.Errorf("sequential request: %w", err)
			}
		}
		return nil
	}
	cfg.Progress("route %s: sequential 2 batches × %d requests", route.Name, cfg.Batch)
	if err := runBatch("batch1"); err != nil {
		return nil, err
	}
	if err := checkpoint("after-batch1", func(p *duoMemProbe, m *debugmodule.MemStatsResponse, _ float64) error {
		p.after1 = m.HeapAllocBytes
		p.result.AfterBatch1MB = float64(int64(m.HeapAllocBytes)-int64(p.baseline)) / 1024 / 1024
		return nil
	}); err != nil {
		return nil, err
	}
	if err := runBatch("batch2"); err != nil {
		return nil, err
	}
	if err := checkpoint("after-batch2", func(p *duoMemProbe, m *debugmodule.MemStatsResponse, _ float64) error {
		p.result.AfterBatch2MB = float64(int64(m.HeapAllocBytes)-int64(p.baseline)) / 1024 / 1024
		p.result.SlopeKBPerRequest = (float64(m.HeapAllocBytes) - float64(p.after1)) / float64(cfg.Batch) / 1024
		p.result.ChurnMBPerRequest = float64(m.TotalAllocBytes-p.totalAlloc0) / float64(2*cfg.Batch) / 1024 / 1024
		return nil
	}); err != nil {
		return nil, err
	}

	// Concurrent burst; the sampler tracks each instance's live-heap peak.
	cfg.Progress("route %s: concurrent burst %d workers × %d requests", route.Name, cfg.Workers, cfg.PerWorker)
	tl.setPhase("burst")
	var wg sync.WaitGroup
	errCh := make(chan error, cfg.Workers)
	for g := 0; g < cfg.Workers; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < cfg.PerWorker; i++ {
				if err := drain(); err != nil {
					errCh <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	select {
	case err := <-errCh:
		return nil, fmt.Errorf("concurrent request: %w", err)
	default:
	}

	if err := checkpoint("idle", func(p *duoMemProbe, m *debugmodule.MemStatsResponse, rss float64) error {
		p.result.PostBurstDeltaMB = float64(int64(m.HeapAllocBytes)-int64(p.baseline)) / 1024 / 1024
		p.result.FinalRSSMB = rss
		p.result.FinalGoroutines = m.NumGoroutine
		if cfg.ProfileDir != "" {
			path, err := p.inst.WriteHeapProfile(cfg.ProfileDir,
				fmt.Sprintf("duo-%s-%s-final.pb.gz", route.Name, p.inst.Name))
			if err != nil {
				return err
			}
			p.result.FinalProfile = path
		}
		return nil
	}); err != nil {
		return nil, err
	}
	stopSampler()

	for _, p := range probes {
		p.result.PeakHeapMB = float64(p.peak) / 1024 / 1024
		p.result.PeakRSSMB = p.peakRSS
	}
	report.TB1 = probes[0].result
	report.TB2 = probes[1].result
	if len(probes) == 3 {
		report.TB3 = &probes[2].result
	}
	report.Timeline = tl.samples
	return report, nil
}
