package infer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRejectUnknownCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Qwen3-0.6B-Q8_0.gguf")
	if err := os.WriteFile(path, []byte("GGUF"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenCPU(path); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("expected digest rejection, got %v", err)
	}
}

func TestQwen3Checkpoint(t *testing.T) {
	path := os.Getenv("TINGLY_QWEN3")
	if path == "" {
		t.Skip("set TINGLY_QWEN3 to the official Q8_0 checkpoint")
	}
	m, err := OpenCPU(path)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.ID() != Qwen3ID {
		t.Fatal(m.ID())
	}
	messages := []Message{{Role: "user", Content: "只回答数字：1+1等于几？"}}
	for _, tc := range []struct {
		think bool
		limit int
	}{{false, 16}, {true, 2}, {true, 256}} {
		var text strings.Builder
		r, err := m.Chat(t.Context(), messages, ChatOptions{MaxTokens: tc.limit, EnableThinking: tc.think}, func(s string) error { text.WriteString(s); return nil })
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("thinking=%v prompt=%d completion=%d reason=%s visible bytes=%d", tc.think, r.PromptTokens, r.CompletionTokens, r.FinishReason, len(r.Text))
		if r.Text != text.String() || strings.Contains(r.Text, "think>") {
			t.Fatal("stream and final output differ or contain control tags")
		}
		if tc.limit == 2 {
			if r.FinishReason != "length" || r.Text != "" {
				t.Fatal("truncated reasoning should not produce visible output")
			}
		} else if !strings.Contains(r.Text, "2") || r.FinishReason != "stop" {
			t.Error("expected a complete answer containing 2")
		}
	}
}

func TestQwen35Checkpoint(t *testing.T) {
	path := os.Getenv("TINGLY_QWEN35")
	if path == "" {
		t.Skip("set TINGLY_QWEN35 to the Unsloth Q8_0 checkpoint")
	}
	m, err := OpenCPU(path)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.ID() != Qwen35ID {
		t.Fatal(m.ID())
	}
	for _, msg := range []string{"中国的首都是哪里？请简短回答。", "只回答数字：1+1等于几？", "中国的首都是哪里？请简短回答。"} {
		var text strings.Builder
		r, err := m.Chat(t.Context(), []Message{{Role: "user", Content: msg}}, ChatOptions{MaxTokens: 32}, func(s string) error { text.WriteString(s); return nil })
		if err != nil {
			t.Fatal(err)
		}
		expected := "北京"
		if strings.Contains(msg, "1+1") {
			expected = "2"
		}
		if !strings.Contains(r.Text, expected) || r.Text != text.String() || r.FinishReason != "stop" || strings.Contains(r.Text, "think>") {
			t.Errorf("expected %s in final reply, %d tokens, finish %s", expected, r.CompletionTokens, r.FinishReason)
		}
	}
}

func TestInklingCheckpoint(t *testing.T) {
	path := os.Getenv("TINGLY_INKLING")
	if path == "" {
		t.Skip("set TINGLY_INKLING to the Unsloth Inkling 2 Mini UD-IQ2_XXS GGUF")
	}
	m, err := OpenCPU(path)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.ID() != InklingID || m.window != 512 {
		t.Fatalf("unexpected Inkling settings %s %d", m.ID(), m.window)
	}
	var stream strings.Builder
	r, err := m.Chat(t.Context(), []Message{{Role: "user", Content: "What is 1+1? Answer with a single digit."}}, ChatOptions{MaxTokens: 12}, func(s string) error { stream.WriteString(s); return nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("prompt=%d completion=%d reason=%s visible=%q", r.PromptTokens, r.CompletionTokens, r.FinishReason, r.Text)
	if strings.TrimSpace(r.Text) != "2" || r.Text != stream.String() || r.FinishReason != "stop" {
		t.Fatal("invalid Inkling answer")
	}
}
