package infer

import "github.com/hybridgroup/yzma/pkg/llama"

// Partial sequence removal requires a rewindable attention cache.
func supportsSequences(id string) bool {
	switch id {
	case QwenID, Qwen4BitID, Qwen3ID, SmolID:
		return true
	}
	return false
}

type llamaKV struct {
	lease  *reservation
	state  llama.Context
	tokens []llama.Token // only IDs successfully submitted to Decode
}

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
	n := 0
	for n < len(k.tokens) && n < len(prompt)-1 && k.tokens[n] == prompt[n] {
		n++
	}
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
