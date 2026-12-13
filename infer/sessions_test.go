package infer

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/townsendmerino/goinfer/decoder"
)

func TestSessionOwnershipAndExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &sessionPool{limit: 1, entries: map[string]*cacheEntry{}, create: func() cacheState { return nil }}
		defer p.close()
		key, _, err := p.take("new", "owner")
		if err != nil {
			t.Fatal(err)
		}
		check := func(id, auth string, want error) {
			t.Helper()
			if _, _, err := p.take(id, auth); !errors.Is(err, want) {
				t.Fatalf("got %v want %v", err, want)
			}
		}
		check(key, "other", ErrStale)
		check(key, "owner", errBusy)
		check("new", "owner", errBusy)
		p.release(key, true)
		check(key, "owner", nil)
		time.Sleep(sessionTTL + time.Second)
		check(key, "owner", errBusy)
		p.release(key, true)
		newer, _, err := p.take("new", "owner")
		if err != nil {
			t.Fatal(err)
		}
		check(key, "owner", ErrStale)
		p.release(newer, true)
		time.Sleep(sessionTTL + time.Second)
		synctest.Wait()
		if len(p.entries) != 0 {
			t.Fatal("idle session retained")
		}
		check(newer, "owner", ErrStale)
	})
}

func TestSessionCheckpoint(t *testing.T) {
	path := os.Getenv("TINGLY_QWEN")
	if path == "" {
		t.Skip("set TINGLY_QWEN")
	}
	m, err := OpenCPUWithOptions(path, CPUOptions{Sessions: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	h := m.Handler()
	call := func(key, auth string, code int) (string, string, int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"qwen2.5-0.5b-instruct","max_tokens":12,"messages":[{"role":"user","content":"中国的首都是哪里？请简短回答。"}]}`))
		req.Header.Set(sessionHeader, key)
		req.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("status %d %s", w.Code, w.Body)
		}
		if code != 200 {
			return "", "", 0
		}
		var result struct {
			Choices []struct{ Message Message }
			Usage   struct {
				Details struct {
					Cached int `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || len(result.Choices) != 1 {
			t.Fatal(w.Body)
		}
		return w.Header().Get(sessionHeader), result.Choices[0].Message.Content, result.Usage.Details.Cached
	}
	key, cold, n := call("new", "A", 200)
	if key == "" || n != 0 || !strings.Contains(cold, "北京") {
		t.Fatal("bad initial generation")
	}
	call(key, "B", 409)
	same, warm, n := call(key, "A", 200)
	if key != same || warm != cold || n < 1 {
		t.Fatalf("prefix reuse=%d cold=%q warm=%q", n, cold, warm)
	}
	t.Logf("reused %d tokens", n)
	if id, _, n := call("", "A", 200); id != "" || n != 0 {
		t.Fatal("unexpected implicit reuse")
	}
}

// TestPrefixProfile is deliberately opt-in. Run without other inference jobs.
// Times cover prompt rendering, encoding, prefill and one generated token.
func TestPrefixProfile(t *testing.T) {
	if os.Getenv("TINGLY_PROFILE") != "1" {
		t.Skip("enable with TINGLY_PROFILE=1")
	}
	m, err := OpenCPUWithOptions(os.Getenv("TINGLY_QWEN"), CPUOptions{Context: 4096, Sessions: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for _, words := range []int{96, 1024, 3000} {
		msg := []Message{{Role: "user", Content: strings.Repeat(" hello", words) + " Say hi."}}
		session := m.model.NewSession(128)
		measure := func(s *decoder.Session) (Result, time.Duration) {
			start := time.Now()
			r, err := m.Chat(t.Context(), msg, ChatOptions{MaxTokens: 1, session: goCache{s}}, nil)
			elapsed := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			return r, elapsed
		}
		ref, _ := measure(session)
		samples := 1
		if words == 96 {
			samples = 30
		}
		cold, warm := make([]time.Duration, samples), make([]time.Duration, samples)
		var reused int
		for i := range samples {
			a, x := measure(nil)
			b, y := measure(session)
			if a.Text != ref.Text || b.Text != ref.Text || b.CachedTokens < 1 {
				t.Fatal("prefix parity or reuse failed")
			}
			cold[i], warm[i], reused = x, y, b.CachedTokens
		}
		slices.Sort(cold)
		slices.Sort(warm)
		p95 := (95*samples+99)/100 - 1
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		if samples == 1 {
			t.Logf("tokens=%d cached=%d n=1 cold=%v warm=%v Go_heap=%d MiB", ref.PromptTokens, reused, cold[0], warm[0], mem.HeapAlloc>>20)
			continue
		}
		t.Logf("tokens=%d cached=%d n=%d cold_median=%v cold_p95=%v warm_median=%v warm_p95=%v Go_heap=%d MiB", ref.PromptTokens, reused, samples, cold[(samples-1)/2], cold[p95], warm[(samples-1)/2], warm[p95], mem.HeapAlloc>>20)
	}
}

// A recurrent model must restore more than attention KV when the user
// continues a conversation or replaces its last turn.
func TestQwen35SessionParity(t *testing.T) {
	path := os.Getenv("TINGLY_QWEN35")
	if path == "" {
		t.Skip("set TINGLY_QWEN35")
	}
	m, err := OpenCPUWithOptions(path, CPUOptions{Sessions: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	session := m.model.NewSession(128)
	first := Message{Role: "user", Content: "中国的首都是哪里？请简短回答。"}
	compare := func(history []Message, expectReuse bool) string {
		t.Helper()
		opt := ChatOptions{MaxTokens: 24}
		ref, err := m.Chat(t.Context(), history, opt, nil)
		if err != nil {
			t.Fatal(err)
		}
		opt.session = goCache{session}
		got, err := m.Chat(t.Context(), history, opt, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("prompt=%d reused=%d", got.PromptTokens, got.CachedTokens)
		if expectReuse && got.CachedTokens == 0 {
			t.Fatal("continuation did not reuse prefix")
		}
		if got.Text == "" || got.Text != ref.Text || got.CompletionTokens != ref.CompletionTokens || got.FinishReason != ref.FinishReason {
			t.Fatalf("session=%+v fresh=%+v", got, ref)
		}
		return got.Text
	}
	answer := Message{Role: "assistant", Content: compare([]Message{first}, false)}
	for i, question := range []string{"只回答数字：1+1等于几？", "只回答数字：3+4等于几？"} {
		compare([]Message{first, answer, {Role: "user", Content: question}}, i == 0)
	}
}
