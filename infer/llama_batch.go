package infer

import (
	"fmt"

	"github.com/hybridgroup/yzma/pkg/llama"
)

type llamaSteps struct {
	kv    llamaKV
	batch llama.Batch
	vocab int
	fatal error
}

func (m *llamaModel) startBatch(n int) error {
	e := &llamaSteps{vocab: m.vocabSize}
	if err := m.initContext(&e.kv, n); err != nil {
		return err
	}
	e.batch = llama.BatchInit(int32(n*min(m.window, 256)), 0, 1)
	m.steps = newBatcher[llama.Token](n, e)
	return nil
}

func (e *llamaSteps) close() {
	llama.BatchFree(e.batch)
	e.kv.dispose()
}

func (e *llamaSteps) execute(steps []*decodeStep[llama.Token]) error {
	if e.fatal != nil {
		return e.fatal
	}
	if err := e.decode(steps); err != nil {
		// A failed native call can leave other lanes in an unknown state.
		e.fatal = fmt.Errorf("%w: shared decode: %v", errBackend, err)
	}
	return e.fatal
}

func (e *llamaSteps) decode(steps []*decodeStep[llama.Token]) error {
	e.batch.Clear()
	state := e.kv.state
	rows := make([]*decodeStep[llama.Token], 0, len(steps))
	for _, s := range steps {
		seq := llama.SeqId(s.lane)
		if len(s.tokens) == 0 {
			mem, err := llama.GetMemory(state)
			if err != nil {
				return err
			}
			ok, err := llama.MemorySeqRm(mem, seq, 0, -1)
			if err != nil || !ok {
				return fmt.Errorf("clear sequence %d (%v)", seq, err)
			}
			continue
		}
		for j, id := range s.tokens {
			if err := e.batch.Add(id, llama.Pos(s.pos+j), []llama.SeqId{seq}, j == len(s.tokens)-1); err != nil {
				return err
			}
		}
		rows = append(rows, s)
	}
	if len(rows) == 0 {
		return nil
	}
	code, err := llama.Decode(state, e.batch)
	if err != nil || code != 0 {
		return fmt.Errorf("decode %d (%v)", code, err)
	}
	for i, s := range rows {
		// Negative indices address compact output rows, not token positions.
		logits, err := llama.GetLogitsIth(state, int32(i-len(rows)), e.vocab)
		if err != nil || len(logits) != e.vocab {
			return fmt.Errorf("row %d unavailable (%v)", i, err)
		}
		s.logits = append(s.logits[:0], logits...)
	}
	return nil
}
