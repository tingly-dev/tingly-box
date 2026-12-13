package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/tingly-dev/tingly-box/infer"
	"github.com/tingly-dev/tingly-box/infer/profile"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	weights := flag.String("model", "", "path to checkpoint (default stories260K.bin)")
	dir := flag.String("model-dir", "", "trusted directory of verified GGUF models")
	tokenizer := flag.String("tokenizer", "tok512.bin", "path to stories260K tokenizer")
	var defaultLib string
	var defaultLayers int
	if deviceProfile != "cpu" {
		defaultLib = os.Getenv("YZMA_LIB")
		defaultLayers = -1
	}
	lib := flag.String("lib", defaultLib, "trusted llama.cpp directory or auto for managed lib/")
	timeout := flag.Duration("timeout", 3*time.Minute, "request deadline including queue and inference")
	port := flag.Int("port", 18191, "loopback HTTP port")
	var opts infer.CPUOptions
	flag.IntVar(&opts.Policy.MaxOutputTokens, "max-output-tokens", 0, "reject requests over this output budget (0 uses model window)")
	flag.BoolVar(&opts.Policy.DisableTools, "disable-tools", false, "reject tools and tool history")
	flag.BoolVar(&opts.Policy.DisableThinking, "disable-thinking", false, "reject explicit thinking requests")
	flag.DurationVar(&opts.SessionTTL, "session-ttl", 0, "idle KV session lifetime (0 defaults to 5m)")
	checkLib := flag.Bool("check-lib", false, "check llama.cpp and selected device without loading weights")
	listGPUs := flag.Bool("list-gpus", false, "list local llama.cpp GPUs from -lib")
	budget := flag.Uint64("vram-mib", 0, "per-device reservation limit for llama offload (MiB)")
	contextCost := flag.Uint64("vram-context-mib", 0, "estimated KV and workspace MiB per sequence, required with -vram-mib")
	flag.IntVar(&opts.GPULayers, "gpu-layers", defaultLayers, "llama layers to offload: 0 CPU, -1 all, or a positive count")
	flag.StringVar(&opts.GPUDevice, "gpu-device", "", "exact llama device name from -list-gpus (default first GPU)")
	flag.StringVar(&opts.Backend, "backend", "cpu", "cpu, cuda, metal or llama")
	list := flag.Bool("list-backends", false, "list compiled backends and exit")
	flag.StringVar(&opts.Quant, "quant", "auto", "GoInfer quantization: auto, w8a8, w4a8, w4a8-head4")
	flag.IntVar(&opts.Sessions, "sessions", 0, "max idle and active KV sessions per model (0 disables)")
	flag.IntVar(&opts.Parallel, "parallel", 1, "concurrent requests per model (llama GPU concurrency requires -batch)")
	flag.IntVar(&opts.Queue, "queue", 0, "maximum waiting requests per model")
	flag.DurationVar(&opts.QueueTimeout, "queue-timeout", 10*time.Second, "maximum queue wait")
	flag.IntVar(&opts.Context, "context", 2048, "prompt and generation budget per request")
	flag.BoolVar(&opts.Batch, "batch", false, "coalesce concurrent decode steps on supported models")
	flag.Parse()
	var libErr error
	*lib, libErr = profile.Library(deviceProfile, *lib, *checkLib || *listGPUs || opts.GPULayers != 0 || opts.Backend == "llama")
	if libErr != nil {
		return libErr
	}
	if *listGPUs || *checkLib {
		devices, err := infer.LlamaGPUs(*lib)
		if err != nil {
			return err
		}
		if *checkLib {
			selected := "cpu"
			if deviceProfile != "cpu" {
				selected, err = profile.Device(deviceProfile, opts.GPUDevice, devices)
				if err != nil {
					return err
				}
			}
			fmt.Printf("Loaded llama.cpp from %s (profile %s, device %s)\n", *lib, deviceProfile, selected)
		}
		if len(devices) == 0 {
			fmt.Println("No local llama.cpp GPUs found")
		}
		for _, gpu := range devices {
			fmt.Printf("%s [%s] %s (free/total MiB: %d/%d)\n", gpu.Name, gpu.Backend, gpu.Description, gpu.FreeBytes>>20, gpu.TotalBytes>>20)
		}
		return nil
	}
	if *list {
		fmt.Println(strings.Join(append(infer.CompiledBackends(), "llama"), ", "))
		return nil
	}
	if *timeout < time.Second || *timeout > time.Hour {
		return errors.New("-timeout must be between 1s and 1h")
	}
	if opts.Parallel < 1 || opts.Context < 1 || opts.QueueTimeout <= 0 {
		return errors.New("-parallel, -context and -queue-timeout must be positive")
	}
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	server := http.Server{Addr: addr, ReadTimeout: 10 * time.Second, WriteTimeout: *timeout + 10*time.Second, IdleTimeout: 60 * time.Second}
	id := infer.ModelID
	if *dir != "" && *weights != "" {
		return errors.New("choose -model or -model-dir")
	}
	if *lib != "" {
		if opts.Backend != "cpu" && opts.Backend != "llama" {
			return errors.New("-lib requires llama backend")
		}
		opts.Backend = "llama"
		opts.Library = *lib
	}
	if deviceProfile != "cpu" && opts.GPULayers != 0 {
		if *lib == "" {
			return fmt.Errorf("%s profile requires -lib or YZMA_LIB with compatible llama.cpp libraries", deviceProfile)
		}
		devices, err := infer.LlamaGPUs(*lib)
		if err != nil {
			return err
		}
		opts.GPUDevice, err = profile.Device(deviceProfile, opts.GPUDevice, devices)
		if err != nil {
			return err
		}
	}
	if opts.Backend != "llama" && (opts.GPULayers != 0 || opts.GPUDevice != "") {
		return errors.New("GPU layer controls require -lib")
	}
	if *budget != 0 || *contextCost != 0 {
		if opts.GPULayers == 0 {
			return errors.New("VRAM budget requires -gpu-layers")
		}
		b, err := infer.NewVRAMBudget(*budget, *contextCost)
		if err != nil {
			return err
		}
		opts.VRAM = b
	}
	if *weights == "" {
		*weights = "stories260K.bin"
	}
	if *dir == "" && !strings.EqualFold(filepath.Ext(*weights), ".gguf") && (opts.Backend != "cpu" || opts.Quant != "auto") {
		return errors.New("selected backend or quantization requires GGUF")
	}
	if *dir != "" {
		models, err := infer.OpenDirectoryWithOptions(*dir, opts)
		if err != nil {
			return err
		}
		defer models.Close()
		if watchReload != nil {
			defer watchReload(models)()
		}
		id = strings.Join(models.IDs(), ", ")
		server.Handler = models
	} else if strings.EqualFold(filepath.Ext(*weights), ".gguf") {
		m, err := infer.Open(*weights, opts)
		if err != nil {
			return err
		}
		defer m.Close()
		id = m.ID()
		server.Handler = m.Handler()
	} else {
		if opts.Policy != (infer.Policy{}) || opts.SessionTTL != 0 || opts.Sessions != 0 {
			return errors.New("policy and sessions require GGUF")
		}
		m, err := infer.Load(*weights, *tokenizer)
		if err != nil {
			return err
		}
		server.Handler = m.Handler()
	}
	next := server.Handler
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), *timeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
	if key, ok := os.LookupEnv("TINGLY_INFER_API_KEY"); ok {
		if strings.TrimSpace(key) == "" {
			return errors.New("TINGLY_INFER_API_KEY is empty")
		}
		server.Handler = infer.RequireBearer(server.Handler, key)
	}
	log.Printf("tingly-infer serving %s at http://%s/v1", id, addr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stop()
		return server.Shutdown(context.Background())
	}
}

var watchReload func(*infer.Directory) func()
