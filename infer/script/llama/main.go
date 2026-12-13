// Install the pinned llama.cpp release without executing target binaries.
package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/tingly-dev/tingly-box/infer/internal/llamapack"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("use task llama:fetch")
	}
	target := os.Args[1]
	if err := install(target); err != nil {
		log.Fatal(err)
	}
	fmt.Println("llama.cpp ready:", llamapack.Dir(target))
}

func install(target string) error {
	assets, ok := packages[target]
	if !ok {
		return fmt.Errorf("no pinned library for %q", target)
	}
	dir := llamapack.Dir(target)
	if _, err := os.Lstat(dir); err == nil {
		return llamapack.Verify(dir, target)
	} else if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	stage := filepath.Join(tmp, "runtime")
	if err := os.Mkdir(stage, 0755); err != nil {
		return err
	}
	for _, a := range assets {
		archive := filepath.Join(tmp, a.name)
		fmt.Printf("Downloading %s (%d MiB)\n", a.name, a.size>>20)
		url := "https://github.com/ggml-org/llama.cpp/releases/download/" + llamapack.Version + "/" + a.name
		if err := download(url, archive, a); err != nil {
			return err
		}
		if err := extract(archive, stage); err != nil {
			return fmt.Errorf("%s: %w", a.name, err)
		}
	}
	if err := llamapack.Seal(stage, target); err != nil {
		return err
	}
	return os.Rename(stage, dir)
}

func download(url, path string, a asset) error {
	client := http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", a.name, resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, a.size+1))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if n != a.size || fmt.Sprintf("%x", h.Sum(nil)) != a.sha256 {
		return fmt.Errorf("%s: size or SHA-256 mismatch", a.name)
	}
	return closeErr
}
