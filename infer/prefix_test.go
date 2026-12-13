package infer

import (
	"context"
	"errors"
	"os"
	"testing"
	"testing/synctest"
	"time"
)

func TestPrefixPolicy(t *testing.T) {
	for _, o := range []CPUOptions{
		{PrefixSlots: -1}, {PrefixSlots: 9}, {MinPrefixTokens: 1},
		{PrefixSlots: 1, MinPrefixTokens: 128, Context: 128},
		{PrefixSlots: 2, Sessions: 2, Context: 2048},
		{Backend: "metal", PrefixSlots: 1},
	} {
		if _, err := o.resolve(QwenID); err == nil {
			t.Fatal(o)
		}
	}
	for _, id := range []string{InklingID, Qwen35ID} {
		if _, err := (CPUOptions{PrefixSlots: 1}).resolve(id); !errors.Is(err, ErrUnsupported) {
			t.Fatal(err)
		}
	}
	o, err := (CPUOptions{PrefixSlots: 1, SessionTTL: time.Minute}).resolve(QwenID)
	if err != nil || o.MinPrefixTokens != 16 {
		t.Fatal(o, err)
	}
}

func TestPrefixSelection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ep := &endpoint{}
		r := &Runtime{ep: ep}
		ep.initCaches(CPUOptions{PrefixSlots: 2, MinPrefixTokens: 2, SessionTTL: time.Minute}, func() cacheState { return &llamaKV{} })
		defer ep.closeCaches()
		pool := ep.prefixes
		a, b := PrefixKey{"owner", "a"}, PrefixKey{"owner", "b"}
		ids := []int{1, 2, 3, 4}
		for _, key := range []PrefixKey{{}, {" ", "a"}} {
			if _, s := pool.takePrefix(key, ids); s != nil {
				t.Fatal("unscoped cache")
			}
		}
		if _, s := pool.takePrefix(a, ids[:2]); s != nil {
			t.Fatal("too short")
		}
		ka, sa := pool.takePrefix(a, ids)
		kb, sb := pool.takePrefix(b, ids)
		if _, s := pool.takePrefix(a, ids); s != nil {
			t.Fatal("all busy")
		}
		sa.(*llamaKV).tokens = append(sa.(*llamaKV).tokens, 1, 2, 9)
		sb.(*llamaKV).tokens = append(sb.(*llamaKV).tokens, 1, 2, 3)
		pool.release(ka, true)
		pool.release(kb, true)
		k, s := pool.takePrefix(a, ids)
		if s != sb {
			t.Fatal("session affinity overrode a longer match")
		}
		pool.release(k, true)
		// Re-establish b's affinity, then tie on the first two positions.
		k, _ = pool.takePrefix(b, ids)
		pool.release(k, true)
		k, s = pool.takePrefix(a, ids[:3])
		if s != sa {
			t.Fatal("lost session tie-break")
		}
		if err := r.ForgetPrefixes("owner"); err != nil {
			t.Fatal(err)
		}
		pool.release(k, true)
		if ep.status().PrefixCache.Entries != 0 {
			t.Fatal("in-flight invalidation failed")
		}
		k, _ = pool.takePrefix(a, ids)
		pool.release(k, true)
		time.Sleep(time.Minute + time.Second)
		if ep.status().PrefixCache.Entries != 0 {
			t.Fatal("TTL")
		}
	})
}

func TestPrefixCheckpoint(t *testing.T) {
	path := os.Getenv("TINGLY_QWEN")
	if path == "" {
		t.Skip("set TINGLY_QWEN")
	}
	for _, backend := range []string{"llama", "cpu"} {
		t.Run(backend, func(t *testing.T) {
			o := CPUOptions{Backend: backend, PrefixSlots: 2, Sessions: 1, Context: 512}
			if backend == "llama" {
				o.Library = os.Getenv("YZMA_LIB")
				if o.Library == "" {
					t.Skip("set YZMA_LIB")
				}
			}
			r, err := Open(path, o)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			opt := ChatOptions{MaxTokens: 5}
			ask := func(scope, id, text string) Result {
				opt.Prefix = PrefixKey{scope, id}
				res, err := r.Chat(t.Context(), []Message{{Role: "user", Content: text}}, opt, nil)
				if err != nil {
					t.Fatal(err)
				}
				return res
			}
			prompt := "Please give a short response to this question about geography: what is the capital of France?"
			cold := ask("alice", "agent", prompt)
			warm := ask("alice", "", prompt)
			other := ask("bob", "agent", prompt)
			if cold.CachedTokens != 0 || other.CachedTokens != 0 || warm.CachedTokens <= 0 || warm.Text != cold.Text {
				t.Fatal(cold, warm, other)
			}
			edit := prompt + " Answer in French."
			changed := ask("alice", "different", edit)
			ref := ask("", "agent", edit)
			if changed.CachedTokens <= 0 || ref.CachedTokens != 0 || changed.Text != ref.Text {
				t.Fatal(changed, ref)
			}
			for _, res := range []Result{cold, warm, other, changed} {
				if res.CachedTokens+res.CacheWriteTokens != res.PromptTokens {
					t.Fatal("cache accounting", res)
				}
			}
			if ref.CacheWriteTokens != 0 {
				t.Fatal("unscoped write", ref)
			}
			stats := r.Status().PrefixCache
			t.Logf("cold=%d warm=%d edited=%d other=%d", cold.CachedTokens, warm.CachedTokens, changed.CachedTokens, other.CachedTokens)
			if stats.WrittenTokens != uint64(cold.CacheWriteTokens+warm.CacheWriteTokens+other.CacheWriteTokens+changed.CacheWriteTokens) || stats.Hits != 2 || stats.ReusedTokens != uint64(warm.CachedTokens+changed.CachedTokens) {
				t.Fatal(stats)
			}
			opt.Prefix = PrefixKey{"alice", "agent"}
			msgs := []Message{{Role: "user", Content: edit}}
			explicit, key, err := r.ChatSession(t.Context(), "alice", "", msgs, opt, nil)
			if err != nil || explicit.CachedTokens != 0 {
				t.Fatal(explicit, err)
			}
			opt.onFirstToken = func() error { return context.Canceled }
			if _, err := r.Chat(t.Context(), msgs, opt, nil); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			opt.onFirstToken = nil
			if got := ask("alice", "agent", edit); got.CachedTokens != 0 {
				t.Fatal("canceled lease retained")
			}
			if err := r.ForgetPrefixes("alice"); err != nil {
				t.Fatal(err)
			}
			if got := ask("bob", "", prompt); got.CachedTokens == 0 {
				t.Fatal("unrelated scope evicted")
			}
			if err := r.ForgetSession("alice", key); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPrefixWrites(t *testing.T) {
	for _, tc := range []struct {
		keep, discard bool
		want          int
	}{{true, false, 2}, {false, false, 0}, {true, true, 0}} {
		ep := &endpoint{}
		ep.initCaches(CPUOptions{PrefixSlots: 1}, func() cacheState { return &llamaKV{} })
		p := ep.prefixes
		k, s := p.takePrefix(PrefixKey{Scope: "a"}, []int{1, 2, 3})
		kv := s.(*llamaKV)
		kv.tokens = append(kv.tokens, 1, 2, 3, 4, 5)
		p.entries[k].discard = tc.discard
		result := Result{PromptTokens: 3, CachedTokens: 1, CompletionTokens: 2}
		p.finish(k, tc.keep, &result)
		if result.CacheWriteTokens != tc.want || p.written != uint64(tc.want) {
			t.Fatal(tc, result, p.written)
		}
		ep.closeCaches()
	}
}
