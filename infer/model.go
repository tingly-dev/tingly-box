// Package infer runs the TinyStories 260K Llama checkpoint on CPU.
package infer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
)

const (
	ModelID  = "stories260K"
	dim      = 64
	hidden   = 172
	layers   = 5
	heads    = 8
	headSize = dim / heads
	kvHeads  = 4
	kvDim    = kvHeads * headSize
	vocab    = 512
	window   = 512
)

// Model is immutable after loading. Each generation owns its KV cache.
type Model struct {
	embedding, attNorm, q, k, v, out, ffNorm, gate, down, up, final []float32
	pieces                                                          [vocab]string
	scores                                                          [vocab]float32
	ids                                                             map[string]int
}

func checkedFile(path string, size int64, digest string) (*bytes.Reader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, size+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != size || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return nil, fmt.Errorf("%s: expected %s checkpoint assets (SHA-256 mismatch)", path, ModelID)
	}
	return bytes.NewReader(data), nil
}

// Load accepts only the pinned llama2.c v0 assets. The hashes fix the header,
// tensor layout, tied output weights and tokenizer together.
func Load(weights, tokenizer string) (*Model, error) {
	r, err := checkedFile(weights, 1056540, "b0a507e7ad0f626624f17112325e66691f9076d622e1d3274d103d00299f2696")
	if err != nil {
		return nil, err
	}
	t, err := checkedFile(tokenizer, 6227, "037cb335abb25d1fa9e8ecae30ed2a3a8ace9302862ebcdc05d51a6bbb10c312")
	if err != nil {
		return nil, err
	}
	var header [7]int32
	if err := binary.Read(r, binary.LittleEndian, &header); err != nil {
		return nil, err
	}
	// Ignore the legacy precomputed RoPE tables at the end of the file.
	data := make([]float32, r.Len()/4)
	if err := binary.Read(r, binary.LittleEndian, data); err != nil {
		return nil, err
	}
	take := func(n int) []float32 { a := data[:n:n]; data = data[n:]; return a }
	m := &Model{ids: make(map[string]int)}
	m.embedding = take(vocab * dim)
	m.attNorm = take(layers * dim)
	m.q = take(layers * dim * dim)
	m.k = take(layers * kvDim * dim)
	m.v = take(layers * kvDim * dim)
	m.out = take(layers * dim * dim)
	m.ffNorm = take(layers * dim)
	m.gate = take(layers * hidden * dim)
	m.down = take(layers * dim * hidden)
	m.up = take(layers * hidden * dim)
	m.final = take(dim)
	var maxLen uint32
	if err := binary.Read(t, binary.LittleEndian, &maxLen); err != nil {
		return nil, err
	}
	for i := range vocab {
		var n uint32
		if err := binary.Read(t, binary.LittleEndian, &m.scores[i]); err != nil {
			return nil, err
		}
		if err := binary.Read(t, binary.LittleEndian, &n); err != nil {
			return nil, err
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(t, b); err != nil {
			return nil, err
		}
		m.pieces[i] = string(b)
		m.ids[string(b)] = i
	}
	return m, nil
}

func (m *Model) encode(s string) []int {
	ids := []int{1}
	for _, r := range " " + s {
		if id, ok := m.ids[string(r)]; ok {
			ids = append(ids, id)
		} else {
			for _, b := range []byte(string(r)) {
				ids = append(ids, int(b)+3)
			}
		}
	}
	for {
		best, score := -1, float32(math.Inf(-1))
		for i := 1; i+1 < len(ids); i++ {
			id, ok := m.ids[m.pieces[ids[i]]+m.pieces[ids[i+1]]]
			if ok && m.scores[id] > score {
				best, score = i, m.scores[id]
			}
		}
		if best < 0 {
			return ids
		}
		ids[best] = m.ids[m.pieces[ids[best]]+m.pieces[ids[best+1]]]
		ids = append(ids[:best+1], ids[best+2:]...)
	}
}

type Result struct {
	ToolCalls                      []ToolCall
	Text                           string
	PromptTokens, CompletionTokens int
	CachedTokens, CacheWriteTokens int
	FinishReason                   string
}

// Generate performs greedy decoding. The context budget includes BOS.
func (m *Model) Generate(ctx context.Context, prompt string, limit int) (Result, error) {
	var result Result
	if prompt == "" || limit < 1 || limit >= window || len(prompt) > window*7 {
		return result, errors.New("invalid prompt or token budget")
	}
	ids := m.encode(prompt)
	if len(ids)+limit > window {
		return result, errors.New("prompt and generation exceed 512 tokens")
	}
	result.PromptTokens = len(ids)
	result.FinishReason = "length"
	cache := new(kvCache)
	var text strings.Builder
	for pos := 0; pos < len(ids); pos++ {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		x := m.forward(cache, ids[pos], pos)
		if pos+1 < len(ids) {
			continue
		}
		var logits [vocab]float32
		matvec(logits[:], m.embedding, x[:])
		next := 0
		for i, v := range logits {
			if v > logits[next] {
				next = i
			}
		}
		result.CompletionTokens++
		if next == 1 || next == 2 {
			result.FinishReason = "stop"
			break
		}
		if next >= 3 && next < 259 {
			text.WriteByte(byte(next - 3))
		} else {
			text.WriteString(m.pieces[next])
		}
		if result.CompletionTokens == limit {
			break
		}
		ids = append(ids, next)
	}
	result.Text = strings.ToValidUTF8(text.String(), "�")
	return result, nil
}
