package protocoltest

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/sse"
)

// TrioLoadReport describes one round of concurrent, fully validated streams.
// Latencies include successful requests only. FirstByte is wire TTFB, which
// can precede the first content token; it is deliberately not called TTFT.
type TrioLoadReport struct {
	BodyBytes         int      `json:"body_bytes"`
	ReadDelayMS       int64    `json:"read_delay_ms"`
	Route             string   `json:"route"`
	Round             int      `json:"round"`
	Requests          int      `json:"requests"`
	Failures          int      `json:"failures"`
	Workers           int      `json:"workers"`
	ElapsedMS         float64  `json:"elapsed_ms"`
	RequestsPerSecond float64  `json:"successful_requests_per_second"`
	P50MS             float64  `json:"p50_ms"`
	P95MS             float64  `json:"p95_ms"`
	P99MS             float64  `json:"p99_ms"`
	FirstByteP95MS    float64  `json:"first_byte_p95_ms"`
	Errors            []string `json:"errors,omitempty"`
}

// RunTrioLoad uses a closed workload: each worker starts its next request
// after fully reading and checking the previous response, with no retry.
func (env *DuoEnv) RunTrioLoad(route DuoRoute, bodyBytes, workers, perWorker, round int, readDelay time.Duration) (*TrioLoadReport, error) {
	if workers < 1 || perWorker < 1 || workers > math.MaxInt/perWorker {
		return nil, fmt.Errorf("invalid load worker/request counts")
	}
	body := BuildConversationBody(route, bodyBytes, true)
	report := &TrioLoadReport{BodyBytes: len(body), ReadDelayMS: readDelay.Milliseconds(), Route: route.Name, Round: round, Requests: workers * perWorker, Workers: workers}
	var mu sync.Mutex
	var elapsed, firstBytes []float64
	start := time.Now()
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for range perWorker {
				latency, firstByte, err := env.trioLoadRequest(route, body, readDelay)
				mu.Lock()
				if err != nil {
					report.Failures++
					if len(report.Errors) < 5 {
						report.Errors = append(report.Errors, err.Error())
					}
				} else {
					elapsed = append(elapsed, latency)
					firstBytes = append(firstBytes, firstByte)
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	duration := time.Since(start)
	report.ElapsedMS = float64(duration) / float64(time.Millisecond)
	report.RequestsPerSecond = float64(report.Requests-report.Failures) / duration.Seconds()
	sort.Float64s(elapsed)
	sort.Float64s(firstBytes)
	report.P50MS = trioPercentile(elapsed, .50)
	report.P95MS = trioPercentile(elapsed, .95)
	report.P99MS = trioPercentile(elapsed, .99)
	report.FirstByteP95MS = trioPercentile(firstBytes, .95)
	return report, nil
}

func trioPercentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[int(math.Ceil(float64(len(sorted))*p))-1]
}

func (env *DuoEnv) trioLoadRequest(route DuoRoute, body []byte, readDelay time.Duration) (float64, float64, error) {
	start := time.Now()
	resp, err := env.post(route, body)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var first [1]byte
	if _, err = io.ReadFull(resp.Body, first[:]); err != nil {
		return 0, 0, err
	}
	firstByte := float64(time.Since(start)) / float64(time.Millisecond)
	var reader io.Reader = io.MultiReader(bytes.NewReader(first[:]), resp.Body)
	if readDelay > 0 {
		reader = &slowReader{r: reader, delay: readDelay}
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		return 0, 0, err
	}
	latency := float64(time.Since(start)) / float64(time.Millisecond)
	result := &RoundTripResult{IsStreaming: true, HTTPStatus: resp.StatusCode}
	result.StreamEvents, result.RawBody = sse.ReadSSELines(bytes.NewReader(raw))
	fillFromParsedResult(result, assembleFromEvents(result.StreamEvents, protocol.APIStyleAnthropic))
	for _, assertion := range duoStreamingAssertions() {
		if err := assertion.Check(result); err != nil {
			return 0, 0, fmt.Errorf("%s: %w", assertion.Name, err)
		}
	}
	return latency, firstByte, nil
}
