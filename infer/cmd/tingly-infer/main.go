package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/infer"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	weights := flag.String("model", "stories260K.bin", "path to checkpoint")
	tokenizer := flag.String("tokenizer", "tok512.bin", "path to stories260K tokenizer")
	lib := flag.String("lib", "", "use the comparison backend with this trusted llama.cpp directory (build with -tags gguf)")
	port := flag.Int("port", 18191, "loopback HTTP port")
	flag.Parse()
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	server := http.Server{Addr: addr, ReadTimeout: 10 * time.Second, WriteTimeout: 3 * time.Minute, IdleTimeout: 60 * time.Second}
	id := infer.ModelID
	if *lib != "" {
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
		m, err := infer.OpenCPU(*weights)
		if err != nil {
			return err
		}
		defer m.Close()
		id = infer.QwenID
		server.Handler = m.Handler()
	} else {
		m, err := infer.Load(*weights, *tokenizer)
		if err != nil {
			return err
		}
		server.Handler = m.Handler()
	}
	log.Printf("tingly-infer serving %s at http://%s/v1", id, addr)
	err := server.ListenAndServe()
	return err
}

type nativeModel interface {
	ID() string
	Handler() http.Handler
	Close()
}

var openGGUF func(string, string) (nativeModel, error)
