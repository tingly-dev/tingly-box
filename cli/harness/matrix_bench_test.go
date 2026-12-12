package main

import (
	"testing"

	"github.com/tingly-dev/tingly-box/internal/protocoltest"
)

func BenchmarkFilterResults(b *testing.B) {
	results := make([]protocoltest.TestResult, 4096)
	for i := range results {
		results[i].Streaming = i%2 == 0
	}
	for _, tc := range []struct {
		name string
		cmd  MatrixCmd
	}{
		{"unfiltered", MatrixCmd{}},
		{"streaming", MatrixCmd{Streaming: true}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = filterResults(results, &tc.cmd)
			}
		})
	}
}
