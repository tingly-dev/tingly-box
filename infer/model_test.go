package infer

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCorruptModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.bin")
	if err := os.WriteFile(path, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, path); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestGroupedAttention(t *testing.T) {
	cache := new(kvCache)
	for i := range kvDim {
		cache.values[0][0][i] = float32(i)
		cache.values[0][1][i] = float32(i + 2)
	}
	var q, out [dim]float32
	cache.attention(out[:], q[:], 0, 1)
	for i, v := range out {
		if want := float32(i/(2*headSize)*headSize + i%headSize + 1); v != want {
			t.Fatalf("out[%d]=%g, want %g", i, v, want)
		}
	}
}

func TestRejectRequests(t *testing.T) {
	h := new(Model).Handler()
	for _, body := range []string{
		`{}`, `{"model":"unknown"}`, `{"model":"stories260K","messages":[]}`,
		`{"model":"stories260K","messages":[{"role":"user","content":"hi"}],"stream":true}`,
		`{"model":"stories260K","messages":[{"role":"user","content":"hi"}],"max_tokens":512}`,
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		if w.Code/100 != 4 || !json.Valid(w.Body.Bytes()) {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
}

func loadStories(t testing.TB) *Model {
	t.Helper()
	dir := os.Getenv("TINGLY_INFER_ASSETS")
	if dir == "" {
		t.Skip("set TINGLY_INFER_ASSETS to run the checkpoint test")
	}
	m, err := Load(filepath.Join(dir, "stories260K.bin"), filepath.Join(dir, "tok512.bin"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStories(t *testing.T) {
	m := loadStories(t)
	// Reference: float64 full-sequence causal attention in NumPy, without KV caching.
	ids := m.encode("Once upon a time")
	if !slices.Equal(ids, []int{1, 403, 407, 261, 378}) {
		t.Fatalf("encoded IDs %v", ids)
	}
	cache := new(kvCache)
	var state [dim]float32
	for pos, id := range ids {
		state = m.forward(cache, id, pos)
	}
	var logits [vocab]float32
	matvec(logits[:], m.embedding, state[:])
	for id, want := range map[int]float64{323: 9.134243, 353: 9.587290, 322: 9.709651, 383: 14.281259, 432: 17.799398} {
		if diff := math.Abs(float64(logits[id]) - want); math.IsNaN(diff) || diff > 1e-3 {
			t.Errorf("logit %d = %g, want %g", id, logits[id], want)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.Generate(ctx, "hello", 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := m.Generate(t.Context(), "Once upon a time", 508); err == nil {
		t.Fatal("accepted excessive context")
	}
	h := m.Handler()
	for range 2 {
		t.Run("generate", func(t *testing.T) {
			t.Parallel()
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"stories260K","messages":[{"role":"user","content":"Once upon a time"}],"max_tokens":48}`)))
			var res struct {
				Choices []struct{ Message struct{ Content string } }
				Usage   struct {
					Total int `json:"total_tokens"`
				}
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.Choices) != 1 || !strings.HasPrefix(res.Choices[0].Message.Content, ", there was a little girl named Lily.") || res.Usage.Total != 53 {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
		})
	}
}

func BenchmarkStories(b *testing.B) {
	m := loadStories(b)
	for _, tc := range []struct {
		name  string
		limit int
	}{{"first_token", 1}, {"48_tokens", 48}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := m.Generate(b.Context(), "Once upon a time", tc.limit); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
