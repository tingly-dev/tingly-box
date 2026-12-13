package infer

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestInvalidChat(t *testing.T) {
	h := chatHandler(QwenID, 1, (&chatModel{id: QwenID, window: qwenContext}).Chat)
	for _, fields := range []string{
		`"messages":[]`,
		`"messages":[{"role":"assistant","content":"hi"}]`,
		`"messages":[{"role":"user","content":"hi"},{"role":"user","content":"hi"}]`,
		`"messages":[{"role":"user","content":"hi"}],"temperature":-1`,
		`"messages":[{"role":"user","content":"hi"}],"top_p":1.1`,
		`"messages":[{"role":"user","content":"hi"}],"max_tokens":0`,
		`"messages":[{"role":"user","content":"hi"}],"max_tokens":10,"max_completion_tokens":12`,
	} {
		body := `{"model":"` + QwenID + `","stream":true,` + fields + `}`
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		if w.Code != 400 || w.Header().Get("Content-Type") != "application/json" {
			t.Errorf("unexpected response %d %s", w.Code, w.Body)
		}
	}
}

func TestStreamAdmissionAndFailure(t *testing.T) {
	request := func() *http.Request {
		return httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"test","messages":[{"role":"user","content":"hi"}],"stream":true}`))
	}
	var h http.Handler
	h = chatHandler("test", 1, func(ctx context.Context, msg []Message, opt ChatOptions, emit func(string) error) (Result, error) {
		busy := httptest.NewRecorder()
		h.ServeHTTP(busy, request())
		if busy.Code != 429 {
			t.Fatalf("busy status %d", busy.Code)
		}
		if err := emit("partial"); err != nil {
			t.Fatal(err)
		}
		return Result{}, errBackend
	})
	for range 2 {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, request())
		if !w.Flushed || !strings.Contains(w.Body.String(), "server_error") || strings.Contains(w.Body.String(), "[DONE]") {
			t.Fatalf("unexpected stream %s", w.Body)
		}
	}
}

func TestCPUCheckpoint(t *testing.T) {
	path := os.Getenv("TINGLY_QWEN")
	if path == "" {
		t.Skip("set TINGLY_QWEN to the official Q8_0 checkpoint")
	}
	m, err := OpenCPU(path)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := t.Context()
	msgs := []Message{{Role: "user", Content: "中国的首都是哪里？请简短回答。"}}
	opt := ChatOptions{MaxTokens: 16}
	if _, err := m.Chat(ctx, msgs, ChatOptions{MaxTokens: 2047}, nil); err == nil {
		t.Fatal("ignored prompt budget")
	}
	disconnected := errors.New("disconnected")
	if _, err := m.Chat(ctx, msgs, opt, func(string) error { return disconnected }); !errors.Is(err, disconnected) {
		t.Fatalf("callback error: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	defer cancel()
	if _, err := m.Chat(canceled, msgs, opt, func(string) error { cancel(); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	var text strings.Builder
	r, err := m.Chat(ctx, msgs, opt, func(s string) error {
		if !utf8.ValidString(s) || strings.ContainsRune(s, '�') {
			t.Errorf("bad UTF-8 %q", s)
		}
		text.WriteString(s)
		return nil
	})
	if err != nil || !strings.Contains(r.Text, "北京") || r.Text != text.String() || r.FinishReason != "stop" || r.PromptTokens == 0 || r.CompletionTokens == 0 {
		t.Fatalf("reply %+v err=%v", r, err)
	}
	opt = ChatOptions{MaxTokens: 1, Temperature: 0.7, TopP: 0.9, Seed: 42}
	r, err = m.Chat(ctx, msgs, opt, nil)
	if err != nil || r.CompletionTokens != 1 || r.FinishReason != "length" {
		t.Fatalf("limited reply %+v err=%v", r, err)
	}
}

// BenchmarkCPUChat excludes loading and measures time to the first complete
// text fragment, which can take more than one token for byte-level vocabularies.
func BenchmarkCPUChat(b *testing.B) { benchmarkChat(b, CPUOptions{}) }

func BenchmarkQuant(b *testing.B) {
	for _, q := range []string{"w8a8", "w4a8", "w4a8-head4"} {
		b.Run(q, func(b *testing.B) { benchmarkChat(b, CPUOptions{Quant: q}) })
	}
}

func benchmarkChat(b *testing.B, opts CPUOptions) {
	path := os.Getenv("TINGLY_QWEN")
	if path == "" {
		b.Skip("set TINGLY_QWEN")
	}
	m, err := OpenCPUWithOptions(path, opts)
	if err != nil {
		b.Fatal(err)
	}
	defer m.Close()
	msgs := []Message{{Role: "user", Content: "Write a story about a little rabbit."}}
	opt := ChatOptions{MaxTokens: 48}
	var first, total time.Duration
	var count int
	b.ReportAllocs()
	for b.Loop() {
		start := time.Now()
		var delay time.Duration
		r, err := m.Chat(b.Context(), msgs, opt, func(string) error {
			if delay == 0 {
				delay = time.Since(start)
			}
			return nil
		})
		total += time.Since(start)
		if err != nil || delay == 0 || r.CompletionTokens == 0 {
			b.Fatalf("generation failed: %+v %v", r, err)
		}
		first += delay
		count += r.CompletionTokens
	}
	b.ReportMetric(float64(first.Microseconds())/1000/float64(b.N), "ms/first-text")
	b.ReportMetric(float64(count)/total.Seconds(), "output-tokens/s")
}

func TestQuantProfiles(t *testing.T) {
	if _, err := (CPUOptions{Quant: "int04"}).normalized(); err == nil {
		t.Fatal("invalid quant accepted")
	}
	path := os.Getenv("TINGLY_QWEN")
	if path == "" {
		t.Skip("set TINGLY_QWEN")
	}
	for _, q := range []string{"w8a8", "w4a8", "w4a8-head4"} {
		t.Run(q, func(t *testing.T) {
			m, err := OpenCPUWithOptions(path, CPUOptions{Quant: q})
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			want := "int4"
			if q == "w8a8" {
				want = "int8int8"
			}
			if m.model.Quant() != want || m.endpoint.quant != q || m.model.ResidentProjsInt4() != (want == "int4") {
				t.Fatalf("wrong profile %s / %s", m.model.Quant(), m.endpoint.quant)
			}
			for _, sample := range []struct{ ask, want string }{{"中国的首都是哪里？请简短回答。", "北京"}, {"What is the capital of France? Answer in English.", "Paris"}} {
				r, err := m.Chat(t.Context(), []Message{{Role: "user", Content: sample.ask}}, ChatOptions{MaxTokens: 24}, nil)
				if err != nil || !strings.Contains(r.Text, sample.want) {
					t.Errorf("%+v %v", r, err)
				}
			}
		})
	}
}
