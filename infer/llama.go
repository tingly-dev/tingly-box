package infer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"

	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/townsendmerino/goinfer/decoder"
	"github.com/townsendmerino/goinfer/tokenizer"
)

// yzma stores process-wide function pointers. Pin one trusted library for
// the process lifetime. Each model and each inference context is freed separately.
var libraries struct {
	sync.Mutex
	path string
	err  error
}

func initLlama(dir string) error {
	if dir == "" {
		return errors.New("llama requires a trusted library directory")
	}
	path, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return errors.New("invalid llama library directory")
	}
	libraries.Lock()
	defer libraries.Unlock()
	if libraries.path != "" {
		if libraries.path != path {
			return errors.New("cannot switch llama libraries in a running process")
		}
		return libraries.err
	}
	libraries.path = path
	libraries.err = llama.Load(path)
	if libraries.err == nil {
		libraries.err = llama.Init()
	}
	return libraries.err
}

type llamaModel struct {
	steps *batcher[llama.Token]
	*chatModel
	account *deviceAccount
	offload bool
	model   llama.Model
	vocab   llama.Vocab
}

func loadLlama(path, id string, opts CPUOptions) (*endpoint, error) {
	opts.Backend = "llama"
	opts, err := opts.resolve(id)
	if err != nil {
		return nil, err
	}
	m := &llamaModel{}
	var encode func([]tokenizer.Segment, bool) ([]int, error)
	if id == SmolID {
		encode = m.encodeSmol
	}
	chat, err := prepareChat(path, id, opts.Context, encode)
	if err != nil {
		return nil, err
	}
	if id == InklingID && chat.template.Name() != "inkling2" {
		return nil, errors.New("expected Inkling 2 template")
	}
	if err := initLlama(opts.Library); err != nil {
		return nil, err
	}
	model, device, weights, err := loadLlamaWeights(path, opts)
	if err != nil {
		return nil, err
	}
	m.chatModel, m.model, m.vocab = chat, model, llama.ModelGetVocab(model)
	m.vocabSize = int(llama.VocabNTokens(m.vocab))
	if m.vocabSize <= 0 {
		llama.ModelFree(model)
		weights.release()
		return nil, errors.New("empty llama vocabulary")
	}
	if weights != nil {
		m.account = weights.account
	}
	m.offload = device != ""
	m.decode = m.decodeLlama
	if opts.Batch {
		if err := m.startBatch(opts.Parallel); err != nil {
			llama.ModelFree(model)
			weights.release()
			return nil, err
		}
	}
	var pool *sessionPool
	if opts.Sessions > 0 {
		pool = &sessionPool{limit: opts.Sessions, ttl: opts.SessionTTL, entries: make(map[string]*cacheEntry), create: func() cacheState { return &llamaKV{} }}
	}
	ep := newEndpoint(chat, opts, func() error {
		if m.steps != nil {
			m.steps.close()
		}
		if pool != nil {
			pool.close()
		}
		llama.ModelFree(model)
		weights.release()
		return nil
	})
	if m.steps != nil {
		ep.batchStats = m.steps.stats
	}
	ep.account = m.account
	ep.sessions = pool
	ep.gpuDevice, ep.gpuLayers, ep.quant = device, opts.GPULayers, "gguf"
	return ep, nil
}

func (m *llamaModel) decodeLlama(ctx context.Context, prompt []int, opt ChatOptions, params decoder.SamplingParams, yield func(int) error) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	ids := make([]llama.Token, len(prompt))
	for i, id := range prompt {
		if id < 0 || id >= m.vocabSize {
			return 0, fmt.Errorf("%w: invalid token", errBackend)
		}
		ids[i] = llama.Token(id)
	}
	kv, persistent := opt.session.(*llamaKV)
	var lane *decodeStep[llama.Token]
	cached := 0
	if m.steps != nil && !persistent {
		lane = m.steps.acquire()
		defer m.steps.release(lane)
	} else {
		if !persistent {
			kv = &llamaKV{}
			defer kv.dispose()
		}
		if kv.state == 0 {
			if err := m.initContext(kv, 1); err != nil {
				return 0, err
			}
		}
		var err error
		cached, err = kv.rewind(ids)
		if err != nil {
			return 0, fmt.Errorf("%w: reset KV: %v", errBackend, err)
		}
	}
	ids = ids[cached:]
	sampler := decoder.NewSampler(params)
	generated := make([]int, 0, opt.MaxTokens)
	for len(generated) < opt.MaxTokens {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		n := min(len(ids), 256)
		var logits []float32
		var err error
		if lane != nil {
			logits, err = m.steps.submit(ctx, lane, ids[:n])
			if err != nil {
				return 0, err
			}
		} else {
			state := kv.state
			var code int32
			code, err = llama.Decode(state, llama.BatchGetOne(ids[:n]))
			runtime.KeepAlive(ids)
			if err != nil || code != 0 {
				return 0, fmt.Errorf("%w: decode %d (%v)", errBackend, code, err)
			}
			if persistent {
				kv.tokens = append(kv.tokens, ids[:n]...)
			}
			if len(ids) == n {
				logits, err = llama.GetLogitsIth(state, -1, m.vocabSize)
			}
		}
		ids = ids[n:]
		if len(ids) > 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if err != nil || len(logits) == 0 {
			return 0, fmt.Errorf("%w: logits unavailable (%v)", errBackend, err)
		}
		if params.LogitProcessor != nil {
			params.LogitProcessor(generated, logits)
		}
		token, err := sampler.Sample(logits)
		if err != nil {
			return 0, fmt.Errorf("%w: %v", errBackend, err)
		}
		if slices.Contains(params.StopIDs, token) || llama.VocabIsEOG(m.vocab, llama.Token(token)) {
			break
		}
		if err := yield(token); err != nil {
			return 0, err
		}
		generated = append(generated, token)
		ids = []llama.Token{llama.Token(token)}
	}
	return cached, nil
}

// LoadQwen keeps the original single-prompt entry point for existing callers.
type Qwen struct{ *Runtime }

func LoadQwen(lib, path string) (*Qwen, error) {
	r, err := Open(path, CPUOptions{Backend: "llama", Library: lib})
	if err != nil {
		return nil, err
	}
	return &Qwen{r}, nil
}
func (q *Qwen) Generate(ctx context.Context, prompt string, limit int) (Result, error) {
	return q.Chat(ctx, []Message{{Role: "user", Content: prompt}}, ChatOptions{MaxTokens: limit}, nil)
}

// GoInfer declines the smollm pre-tokenizer. Use libllama's vocabulary and
// only interpret control markers in the trusted portions of the template.
func (m *llamaModel) encodeSmol(parts []tokenizer.Segment, addBOS bool) ([]int, error) {
	var ids []int
	for _, part := range parts {
		if part.Text == "" {
			continue
		}
		tokens := llama.Tokenize(m.vocab, part.Text, addBOS && len(ids) == 0, part.Special)
		if len(tokens) == 0 {
			return nil, errors.New("empty tokenization for nonempty segment")
		}
		for _, token := range tokens {
			ids = append(ids, int(token))
		}
	}
	return ids, nil
}

func (m *llamaModel) initContext(kv *llamaKV, n int) error {
	p := llama.ContextDefaultParams()
	p.Offload_kqv = 0
	p.OpOffload = 0
	if m.offload {
		p.Offload_kqv = 1
		p.OpOffload = 1
	}
	p.NSeqMax = uint32(n)
	p.NCtx = uint32(m.window * n)
	p.NBatch = uint32(n * min(m.window, 256))
	p.NUbatch = p.NBatch
	p.NThreads = int32(min(runtime.GOMAXPROCS(0), 8))
	p.NThreadsBatch = p.NThreads

	lease, err := m.account.contexts(n)
	if err != nil {
		return err
	}
	state, err := llama.InitFromModel(m.model, p)
	if err != nil {
		lease.release()
		return fmt.Errorf("%w: %v", errBackend, err)
	}
	if n > 1 && (llama.NSeqMax(state) < uint32(n) || llama.NCtxSeq(state) < uint32(m.window)) {
		llama.Free(state)
		lease.release()
		return fmt.Errorf("%w: insufficient context per sequence", errBackend)
	}
	kv.lease, kv.state = lease, state
	return nil
}
