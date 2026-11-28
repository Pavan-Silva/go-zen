package ratelimit

import (
	"context"
	"sync"
)

// State is the persisted state of one token bucket. LastRefill is Unix
// nanoseconds; zero means the bucket has not been initialized.
type State struct {
	Tokens     int64 `json:"tokens"`
	LastRefill int64 `json:"last_refill"`
}

// Store persists token bucket state. CompareAndSwap must be atomic: it writes
// next only when the stored state still equals old, and reports whether the
// write happened. A missing key is represented by the zero State.
type Store interface {
	Load(ctx context.Context, key string) (State, error)
	CompareAndSwap(ctx context.Context, key string, old, next State) (bool, error)
}

// MemoryStore is an in-memory Store. Its zero value is ready to use.
type MemoryStore struct {
	mu     sync.Mutex
	states map[string]State
}

var _ Store = (*MemoryStore)(nil)

// NewMemoryStore returns an empty in-memory token bucket store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
}

// Load returns the state stored for key, or the zero State when key is absent.
func (s *MemoryStore) Load(ctx context.Context, key string) (State, error) {
	if err := ctx.Err(); err != nil {
		return State{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.states[key], nil
}

// CompareAndSwap stores next when the current state for key equals old.
func (s *MemoryStore) CompareAndSwap(ctx context.Context, key string, old, next State) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	current := s.states[key]
	if current != old {
		return false, nil
	}
	if s.states == nil {
		s.states = make(map[string]State)
	}
	s.states[key] = next
	return true, nil
}
