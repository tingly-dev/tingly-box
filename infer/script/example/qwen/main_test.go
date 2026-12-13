package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadRejectsCorruptionAndOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "qwen.gguf")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("bad checkpoint")) }))
	defer server.Close()
	if err := download(path, server.URL); err == nil {
		t.Fatal("accepted bad checksum")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := download(path, server.URL); err == nil {
		t.Fatal("accepted existing path")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "existing" {
		t.Fatal(string(got), err)
	}
}
