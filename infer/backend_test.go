package infer

import (
	"os"
	"strings"
	"testing"
)

func TestStrictBackend(t *testing.T) {
	for _, o := range []CPUOptions{{Backend: "gpu"}, {Backend: "cuda", Parallel: 2}, {Backend: "metal", Quant: "w8a8"}, {Backend: "cuda", Sessions: 1}} {
		o, err := o.normalized()
		if err == nil && o.validateDevice(QwenID) == nil {
			t.Fatalf("accepted %+v", o)
		}
	}
	for _, tc := range []struct {
		actual   string
		resident bool
		capacity int
		ok       bool
	}{
		{"cpu", false, 0, false}, {"cuda", false, 2048, false}, {"cuda", true, 1024, false}, {"cuda", true, 2048, true},
	} {
		err := checkDevice("cuda", 2048, tc.actual, tc.resident, tc.capacity)
		if (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestDeviceCheckpoint(t *testing.T) {
	device := os.Getenv("TINGLY_GPU")
	if device == "" {
		t.Skip("set TINGLY_GPU and TINGLY_QWEN on a GPU host")
	}
	if device != "metal" && device != "cuda" {
		t.Fatal("expected cuda or metal")
	}
	m, err := OpenCPUWithOptions(os.Getenv("TINGLY_QWEN"), CPUOptions{Backend: device})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if !m.endpoint.resident || m.endpoint.backend != device || !m.model.ResidentProjsInt4() {
		t.Fatal(m.model.BackendReport())
	}
	t.Log(m.model.BackendReport())
	r, err := m.Chat(t.Context(), []Message{{Role: "user", Content: "中国的首都是哪里？请简短回答。"}}, ChatOptions{MaxTokens: 24}, nil)
	if err != nil || !strings.Contains(r.Text, "北京") {
		t.Fatalf("%+v %v", r, err)
	}
}

func BenchmarkGPU(b *testing.B) {
	device := os.Getenv("TINGLY_GPU")
	if device == "" {
		b.Skip("set TINGLY_GPU and TINGLY_QWEN")
	}
	if device != "cuda" && device != "metal" || os.Getenv("TINGLY_QWEN") == "" {
		b.Fatal("expected cuda or metal and TINGLY_QWEN")
	}
	benchmarkChat(b, CPUOptions{Backend: device, Quant: "w4a8"})
}
