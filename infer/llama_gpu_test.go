package infer

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestLlamaOffloadOptions(t *testing.T) {
	for _, o := range []CPUOptions{
		{Backend: "cpu", GPULayers: -1}, {Backend: "cuda", GPUDevice: "CUDA0"},
		{Backend: "llama", GPULayers: -2}, {Backend: "llama", GPULayers: 65536},
		{Backend: "llama", GPUDevice: "CUDA0"}, {Backend: "llama", GPULayers: 4, Parallel: 2},
	} {
		if _, err := o.normalized(); err == nil {
			t.Fatal(o)
		}
	}
	devices := []LlamaGPU{{Name: "CUDA0", handle: 11}, {Name: "CUDA1", handle: 12}}
	if gpu, err := selectGPU(devices, ""); err != nil || gpu.Name != "CUDA0" {
		t.Fatal(gpu, err)
	}
	if _, err := selectGPU(nil, ""); err == nil {
		t.Fatal("accepted missing GPU")
	}
	if _, err := selectGPU(devices, "CUDA2"); err == nil {
		t.Fatal("silently changed GPU")
	}
	gpu, err := selectGPU(devices, "CUDA1")
	if err != nil || gpu.handle != 12 {
		t.Fatal(gpu, err)
	}
	for _, count := range []int{7, -1} {
		p := llama.ModelParams{MainGpu: 4, SplitMode: llama.SplitModeLayer}
		list, err := configureGPU(&p, gpu.handle, count)
		if err != nil || len(list) != 2 || list[0] != 12 || list[1] != 0 || p.Devices == 0 || p.MainGpu != 0 || p.SplitMode != llama.SplitModeNone {
			t.Fatal(list, p, err)
		}
		if count == 7 && p.NGpuLayers != 7 || count == -1 && p.NGpuLayers != 65535 {
			t.Fatal(p.NGpuLayers)
		}
	}
}

// Run without a GPU to exercise rejection, or explicitly name a device to
// require an actual model load and generation. Check llama loader logs for placement.
func TestLlamaGPUCheckpoint(t *testing.T) {
	lib, path := os.Getenv("YZMA_LIB"), os.Getenv("TINGLY_QWEN")
	if lib == "" || path == "" {
		t.Skip("set YZMA_LIB and TINGLY_QWEN")
	}
	devices, err := LlamaGPUs(lib)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("devices", devices)
	opts := CPUOptions{Backend: "llama", Library: lib, GPULayers: -1, GPUDevice: "__not_a_device__"}
	if r, err := Open(path, opts); err == nil {
		r.Close()
		t.Fatal("GPU request fell back to CPU")
	} else if !strings.Contains(err.Error(), "no matching local llama GPU") {
		t.Fatal(err)
	}
	opts.GPUDevice = os.Getenv("TINGLY_INFER_GPU_DEVICE")
	if opts.GPUDevice == "" {
		t.Log("rejection verified, no GPU inference requested")
		return
	}
	r, err := Open(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if name, n := r.GPUOffload(); name != opts.GPUDevice || n != -1 {
		t.Fatal(name, n)
	}
	res, err := r.Chat(t.Context(), []Message{{Role: "user", Content: "只回答数字：一加一等于几？"}}, ChatOptions{MaxTokens: 16}, nil)
	if err != nil || !strings.Contains(res.Text, "2") {
		t.Fatal(res, err)
	}
	t.Log(res)
}

// BenchmarkLlamaChat compares request latency including context allocation,
// without model loading. The first visible text may span multiple tokens.
func BenchmarkLlamaChat(b *testing.B) {
	lib, path := os.Getenv("YZMA_LIB"), os.Getenv("TINGLY_QWEN")
	if lib == "" || path == "" {
		b.Skip("set YZMA_LIB and TINGLY_QWEN")
	}
	run := func(b *testing.B, device string, layers int) {
		r, err := Open(path, CPUOptions{Backend: "llama", Library: lib, GPUDevice: device, GPULayers: layers})
		if err != nil {
			b.Fatal(err)
		}
		defer r.Close()
		msgs := []Message{{Role: "user", Content: "Write a short story about a bird flying over the sea."}}
		opt := ChatOptions{MaxTokens: 48}
		var first, total time.Duration
		var generated int
		for b.Loop() {
			start := time.Now()
			seen := false
			res, err := r.Chat(b.Context(), msgs, opt, func(text string) error {
				if !seen {
					first += time.Since(start)
					seen = true
				}
				return nil
			})
			total += time.Since(start)
			if err != nil || !seen {
				b.Fatal(res, err)
			}
			generated += res.CompletionTokens
		}
		b.ReportMetric(float64(first)/float64(time.Millisecond)/float64(b.N), "ms/first-text")
		b.ReportMetric(float64(generated)/total.Seconds(), "output-tok/s")
	}
	b.Run("cpu", func(b *testing.B) { run(b, "", 0) })
	if d := os.Getenv("TINGLY_INFER_GPU_DEVICE"); d != "" {
		b.Run("gpu", func(b *testing.B) { run(b, d, -1) })
	}
}
