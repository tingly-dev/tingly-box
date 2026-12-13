package infer

import (
	"fmt"
	"sync"
)

// VRAMBudget is a shared admission ledger, in MiB per device. Pass the same
// pointer to independent runtimes to account for their combined reservations.
type VRAMBudget struct {
	mu             sync.Mutex
	limit, context uint64
	used           map[string]uint64
}

func NewVRAMBudget(limitMiB, contextMiB uint64) (*VRAMBudget, error) {
	if contextMiB == 0 || contextMiB >= limitMiB || limitMiB > 1<<40 {
		return nil, fmt.Errorf("VRAM budget requires 0 < context MiB < limit MiB <= 2^40")
	}
	return &VRAMBudget{limit: limitMiB, context: contextMiB, used: make(map[string]uint64)}, nil
}

type VRAMStatus struct {
	Limit    uint64 `json:"limit_mib"`
	Reserved uint64 `json:"reserved_mib"`
	Context  uint64 `json:"context_mib"`
}

type deviceAccount struct {
	budget    *VRAMBudget
	name      string
	freeBytes func() uint64
}

func (a *deviceAccount) status() *VRAMStatus {
	if a == nil {
		return nil
	}
	b := a.budget
	b.mu.Lock()
	defer b.mu.Unlock()
	return &VRAMStatus{Limit: b.limit, Reserved: b.used[a.name], Context: b.context}
}

type reservation struct {
	account *deviceAccount
	amount  uint64
}

// Minimum headroom is checked but not charged until actually leased.
func (a *deviceAccount) reserve(amount, headroom uint64) (*reservation, error) {
	b := a.budget
	b.mu.Lock()
	defer b.mu.Unlock()
	available := min(b.limit-b.used[a.name], a.freeBytes()>>20)
	if amount > available || headroom > available-amount {
		return nil, fmt.Errorf("%w: %s VRAM requires %d MiB plus %d MiB headroom, %d MiB available", ErrBusy, a.name, amount, headroom, available)
	}
	b.used[a.name] += amount
	return &reservation{a, amount}, nil
}

func (a *deviceAccount) contexts(n int) (*reservation, error) {
	if a == nil {
		return nil, nil
	}
	return a.reserve(uint64(n)*a.budget.context, 0)
}

func (r *reservation) release() {
	if r == nil {
		return
	}
	b := r.account.budget
	b.mu.Lock()
	defer b.mu.Unlock()
	b.used[r.account.name] -= r.amount
	r.amount = 0
}
