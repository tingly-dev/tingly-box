//go:build gguf

package infer

import (
	"os"
	"strings"
	"testing"
)

func TestQwen(t *testing.T) {
	path := os.Getenv("TINGLY_QWEN")
	if path == "" {
		t.Skip("set TINGLY_QWEN and YZMA_LIB")
	}
	q, err := LoadQwen(os.Getenv("YZMA_LIB"), path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	r, err := q.Generate(t.Context(), "只回答数字：一加一等于几？", 16)
	t.Logf("%+v", r)
	if err != nil || !strings.Contains(r.Text, "2") {
		t.Fatalf("unexpected answer %+v: %v", r, err)
	}
}
