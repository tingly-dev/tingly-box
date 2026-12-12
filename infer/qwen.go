//go:build gguf

package infer

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"

	"github.com/hybridgroup/yzma/pkg/llama"
)

const QwenID = "qwen2.5-0.5b-instruct"
const qwenContext = 2048

// Qwen owns one process-wide llama.cpp runtime. Close after draining requests.
type Qwen struct {
	model llama.Model
	vocab llama.Vocab
}

func LoadQwen(lib, path string) (*Qwen, error) {
	if lib == "" {
		return nil, errors.New("provide a trusted llama.cpp directory with -lib")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != "ca59ca7f13d0e15a8cfa77bd17e65d24f6844b554a7b6c12e07a5f89ff76844e" {
		return nil, errors.New("expected official Qwen2.5-0.5B-Instruct Q8_0 GGUF")
	}
	if err := llama.Load(lib); err != nil {
		return nil, err
	}
	if err := llama.Init(); err != nil {
		return nil, err
	}
	params := llama.ModelDefaultParams()
	params.NGpuLayers = 0
	model, err := llama.ModelLoadFromFile(path, params)
	if err != nil {
		llama.Close()
		return nil, err
	}
	return &Qwen{model, llama.ModelGetVocab(model)}, nil
}

func (q *Qwen) Close() {
	llama.ModelFree(q.model)
	llama.Close()
}

func (q *Qwen) Handler() http.Handler { return handler(QwenID, 1, q.Generate) }

func (q *Qwen) Generate(ctx context.Context, prompt string, limit int) (Result, error) {
	var result Result
	if limit < 1 || limit >= qwenContext || prompt == "" || len(prompt) > 32768 {
		return result, errors.New("invalid prompt or token budget")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	// Parse control tokens only in trusted ChatML boundaries.
	ids := llama.Tokenize(q.vocab, "<|im_start|>system\nYou are Qwen, created by Alibaba Cloud. You are a helpful assistant.<|im_end|>\n<|im_start|>user\n", false, true)
	ids = append(ids, llama.Tokenize(q.vocab, prompt, false, false)...)
	ids = append(ids, llama.Tokenize(q.vocab, "<|im_end|>\n<|im_start|>assistant\n", false, true)...)
	if len(ids)+limit > qwenContext {
		return result, errors.New("prompt and generation exceed 2048 tokens")
	}
	result.PromptTokens = len(ids)
	result.FinishReason = "length"
	p := llama.ContextDefaultParams()
	p.NCtx = qwenContext
	p.NBatch = 256
	p.NUbatch = 256
	p.NThreads = int32(min(runtime.GOMAXPROCS(0), 8))
	p.NThreadsBatch = p.NThreads
	state, err := llama.InitFromModel(q.model, p)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", errBackend, err)
	}
	defer llama.Free(state)
	sampler := llama.SamplerInitGreedy()
	defer llama.SamplerFree(sampler)
	generated := make([]llama.Token, 0, limit)
	for result.CompletionTokens < limit {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		n := min(len(ids), int(p.NBatch))
		code, err := llama.Decode(state, llama.BatchGetOne(ids[:n]))
		runtime.KeepAlive(ids)
		if err != nil || code != 0 {
			return Result{}, fmt.Errorf("%w: decode %d (%v)", errBackend, code, err)
		}
		ids = ids[n:]
		if len(ids) > 0 {
			continue
		}
		token := llama.SamplerSample(sampler, state, -1)
		result.CompletionTokens++
		if llama.VocabIsEOG(q.vocab, token) {
			result.FinishReason = "stop"
			break
		}
		generated = append(generated, token)
		ids = generated[len(generated)-1:]
	}
	if len(generated) > 0 {
		result.Text = strings.ToValidUTF8(llama.Detokenize(q.vocab, generated, true, false), "�")
	}
	return result, nil
}
func (q *Qwen) ID() string { return QwenID }
