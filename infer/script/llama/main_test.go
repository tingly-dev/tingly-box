package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tingly-dev/tingly-box/infer/internal/llamapack"
)

func TestDownload(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "pack") }))
	defer s.Close()
	a := asset{"test", 4, fmt.Sprintf("%x", sha256.Sum256([]byte("pack")))}
	path := filepath.Join(t.TempDir(), "archive")
	if err := download(s.URL, path, a); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []asset{{"test", 3, a.sha256}, {"test", 5, a.sha256}, {"test", 4, "wrong"}} {
		if err := download(s.URL, path, bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestZIPAndReceipt(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "*.zip")
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(file)
	for _, name := range []string{"bin/llama.dll", "bin/ggml.dll", "bin/llama.exe"} {
		entry, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte("lib")); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	file.Close()
	dir := t.TempDir()
	if err := extract(file.Name(), dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "llama.exe")); !os.IsNotExist(err) {
		t.Fatal("unexpected executable")
	}
	const target = "windows-amd64-cpu"
	if err := llamapack.Seal(dir, target); err != nil {
		t.Fatal(err)
	}
	if err := llamapack.Verify(dir, target); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ggml.dll"), []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := llamapack.Verify(dir, target); err == nil {
		t.Fatal("accepted modified plugin")
	}
}

func TestTARLinks(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "*.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	w := tar.NewWriter(gz)
	for _, h := range []tar.Header{
		{Name: "pack/libllama.so", Typeflag: tar.TypeSymlink, Linkname: "libllama.so.1"},
		{Name: "pack/libllama.so.1", Typeflag: tar.TypeSymlink, Linkname: "libllama.so.1.2"},
		{Name: "pack/libllama.so.1.2", Typeflag: tar.TypeReg, Size: 0},
	} {
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	dir := t.TempDir()
	if err := extract(f.Name(), dir); err != nil {
		t.Fatal(err)
	}
	if err := llamapack.Seal(dir, "linux-amd64-cpu"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(dir, "../outside.so", strings.NewReader("")); err == nil {
		t.Fatal("accepted traversal")
	}
}

func TestTargets(t *testing.T) {
	for _, os := range []string{"linux", "darwin", "windows"} {
		profiles := []string{"cpu", "amd", "cuda"}
		if os == "darwin" {
			profiles = []string{"cpu", "metal"}
		}
		for _, arch := range []string{"amd64", "arm64"} {
			for _, profile := range profiles {
				key := os + "-" + arch + "-" + profile
				assets := packages[key]
				if len(assets) == 0 || profile == "cuda" && len(assets) != 2 {
					t.Fatal(key)
				}
				for _, a := range assets {
					if len(a.sha256) != 64 || a.size < 1 {
						t.Fatal(a)
					}
				}
			}
		}
	}
}
