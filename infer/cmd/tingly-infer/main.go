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
	port := flag.Int("port", 18191, "loopback HTTP port")
	var opts infer.CPUOptions
	flag.IntVar(&opts.Sessions, "sessions", 0, "max idle and active KV sessions per model (0 disables)")
	flag.IntVar(&opts.Parallel, "parallel", 1, "concurrent CPU requests per model")
	flag.IntVar(&opts.Queue, "queue", 0, "maximum waiting requests per CPU model")
	flag.DurationVar(&opts.QueueTimeout, "queue-timeout", 10*time.Second, "maximum queue wait")
	flag.IntVar(&opts.Context, "context", 2048, "prompt and generation budget per CPU request")
	flag.BoolVar(&opts.Batch, "batch", false, "coalesce concurrent CPU decode steps on supported models")
	flag.Parse()
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	server := http.Server{Addr: addr, ReadTimeout: 10 * time.Second, WriteTimeout: 3 * time.Minute, IdleTimeout: 60 * time.Second}
	id := infer.ModelID
	if *dir != "" && (*weights != "" || *lib != "") {
		return errors.New("-model-dir cannot be combined with -model or -lib")
	}
	if *weights == "" {
		*weights = "stories260K.bin"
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
