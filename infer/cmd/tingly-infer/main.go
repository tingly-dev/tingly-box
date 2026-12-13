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
	lib := flag.String("lib", "", "use the comparison backend with this trusted llama.cpp directory (build with -tags gguf)")
	timeout := flag.Duration("timeout", 3*time.Minute, "request deadline including queue and inference")
	port := flag.Int("port", 18191, "loopback HTTP port")
	var opts infer.CPUOptions
	flag.StringVar(&opts.Backend, "backend", "cpu", "GoInfer backend: cpu, cuda or metal (strict)")
	list := flag.Bool("list-backends", false, "list compiled backends and exit")
	flag.StringVar(&opts.Quant, "quant", "auto", "GoInfer quantization: auto, w8a8, w4a8, w4a8-head4")
	flag.IntVar(&opts.Sessions, "sessions", 0, "max idle and active KV sessions per model (0 disables)")
	flag.IntVar(&opts.Parallel, "parallel", 1, "concurrent requests per model (GPU requires 1)")
	flag.IntVar(&opts.Queue, "queue", 0, "maximum waiting requests per model")
	flag.DurationVar(&opts.QueueTimeout, "queue-timeout", 10*time.Second, "maximum queue wait")
	flag.IntVar(&opts.Context, "context", 2048, "prompt and generation budget per request")
	flag.BoolVar(&opts.Batch, "batch", false, "coalesce concurrent CPU decode steps on supported models")
	flag.Parse()
	if *list {
		fmt.Println(strings.Join(infer.CompiledBackends(), ", "))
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
	if *dir != "" && (*weights != "" || *lib != "") {
		return errors.New("-model-dir cannot be combined with -model or -lib")
	}
	if *weights == "" {
		*weights = "stories260K.bin"
	}
	if (opts.Quant != "auto" || opts.Backend != "cpu") && (*lib != "" || (*dir == "" && !strings.EqualFold(filepath.Ext(*weights), ".gguf"))) {
		return errors.New("-quant and -backend require GoInfer GGUF")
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
	} else if *lib != "" {
		if openGGUF == nil {
			return errors.New("rebuild tingly-infer with -tags gguf")
		}
		backend, err := openGGUF(*lib, *weights)
		if err != nil {
			return err
		}
		defer backend.Close()
		id = backend.ID()
		server.Handler = backend.Handler()
	} else if strings.EqualFold(filepath.Ext(*weights), ".gguf") {
		m, err := infer.OpenCPUWithOptions(*weights, opts)
		if err != nil {
			return err
		}
		defer m.Close()
		id = m.ID()
		server.Handler = m.Handler()
	} else {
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

type nativeModel interface {
	ID() string
	Handler() http.Handler
	Close()
}

var openGGUF func(string, string) (nativeModel, error)

var watchReload func(*infer.Directory) func()
