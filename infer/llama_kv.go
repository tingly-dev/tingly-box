package infer

import "github.com/hybridgroup/yzma/pkg/llama"

type llamaKV struct {
	lease  *reservation
	state  llama.Context
	tokens []llama.Token // only IDs successfully submitted to Decode
}

func (k *llamaKV) retained() int       { return len(k.tokens) }
func (k *llamaKV) match(ids []int) int { return reusablePrefix(k.tokens, ids) }

func (k *llamaKV) dispose() {
	if k.state != 0 {
		llama.Free(k.state)
		k.state = 0
	}
	k.lease.release()
	k.tokens = nil
}

func (k *llamaKV) rewind(prompt []llama.Token) (int, error) {
	if len(k.tokens) == 0 {
		return 0, nil
	}
	// Always replay the final prompt token to obtain fresh logits.
	n := reusablePrefix(k.tokens, prompt)
	mem, err := llama.GetMemory(k.state)
	if err != nil {
		return 0, err
	}
	if n > 0 {
		ok, err := llama.MemorySeqRm(mem, 0, llama.Pos(n), -1)
		if err != nil {
			return 0, err
		}
		if ok {
			k.tokens = k.tokens[:n]
			return n, nil
		}
	}
	k.tokens = k.tokens[:0]
	return 0, llama.MemoryClear(mem, true)
}
