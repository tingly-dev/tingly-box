package engine

import (
	"context"

	"github.com/tingly-dev/tingly-box/agentboot"
)

// Release closes id's resident process so something else (a terminal) can
// take the Claude session over: two processes writing one session file
// corrupt it. A running turn, background task or unfinished turn callback is
// refused with ErrBusy rather than killed. The session is claimed while the
// process closes and its event reader drains, preventing a concurrent Start.
func (e *Engine) Release(id string) error {
	done := make(chan struct{})
	e.mu.Lock()
	if _, busy := e.runs[id]; busy || e.restarting[id] || len(e.live[id]) > 0 || e.settling[id] > 0 {
		e.mu.Unlock()
		return ErrBusy
	}
	e.runs[id] = &run{cancel: func() {}, done: done}
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.releaseRun(id)
		e.mu.Unlock()
		close(done)
	}()
	if e.pool == nil {
		return nil
	}
	e.mu.Lock()
	resident := e.residents[id]
	e.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), agentboot.SessionCloseTimeout)
	defer cancel()
	if err := e.pool.CloseAndRemove(ctx, id); err != nil {
		return err
	}
	if resident != nil {
		select {
		case <-resident.c.Done():
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	e.mu.Lock()
	delete(e.launch, id)
	e.mu.Unlock()
	return nil
}

// Restart stops the current turn and closes its process. The next Start
// launches a fresh process and can resume the same conversation.
func (e *Engine) Restart(id string) error {
	e.mu.Lock()
	if e.restarting[id] {
		e.mu.Unlock()
		return ErrBusy
	}
	e.restarting[id] = true
	r, res := e.runs[id], e.residents[id]
	if r != nil {
		r.stopped.Store(true)
		r.cancel()
	}
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.restarting, id)
		e.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), agentboot.SessionCloseTimeout)
	defer cancel()
	wait := func(done <-chan struct{}) error {
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if res != nil {
		res.cancel()
		// Close can terminate the process even when the agent is blocked
		// reading or writing a control message and cannot take an interrupt.
		if err := res.c.Session().Close(ctx); err != nil {
			return err
		}
		if err := wait(res.c.Done()); err != nil {
			return err
		}
	}
	if r != nil {
		if err := wait(r.done); err != nil {
			return err
		}
	}
	e.mu.Lock()
	ending := e.settled[id]
	e.mu.Unlock()
	if ending != nil {
		if err := wait(ending); err != nil {
			return err
		}
	}
	if e.pool != nil {
		e.pool.Remove(id)
	}
	e.mu.Lock()
	delete(e.launch, id)
	e.mu.Unlock()
	return nil
}

// Evict closes and forgets id's resident process, if any. A no-op without
// a pool or when the session only ever ran one-shot turns.
func (e *Engine) Evict(id string) {
	if e.pool == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), agentboot.SessionCloseTimeout)
	defer cancel()
	_ = e.pool.CloseAndRemove(ctx, id)
	e.mu.Lock()
	delete(e.launch, id)
	e.mu.Unlock()
}

// Shutdown stops every in-flight turn and closes every resident process,
// so none outlives the host holding its Claude session file open.
func (e *Engine) Shutdown(ctx context.Context) {
	e.shutdownOnce.Do(func() { close(e.stopKeepAlive) })
	e.mu.Lock()
	for _, r := range e.runs {
		r.cancel()
	}
	e.mu.Unlock()
	if e.pool != nil {
		e.pool.Shutdown(ctx)
	}
}

// RenderSessionConfig renders c as the config file the engine's agent reads
// (agentboot.ConfigRenderer); the host writes it and names it in the launch.
func (e *Engine) RenderSessionConfig(c agentboot.SessionConfig) ([]byte, error) {
	if e.agent == nil {
		return nil, agentboot.ErrConfigUnsupported
	}
	return e.agent.RenderSessionConfig("", c)
}
