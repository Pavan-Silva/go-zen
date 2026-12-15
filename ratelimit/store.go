package ratelimit

import (
	"context"
	"sync"
	"time"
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

// MemoryStoreConfig configures an in-memory token bucket store.
// The zero value uses defaults (no max-entry limit, no TTL eviction).
type MemoryStoreConfig struct {
	// MaxEntries limits the number of keys stored. Zero means no limit.
	// When the limit is reached and a new key is being created, expired
	// entries are removed first; if still over the limit, one arbitrary
	// existing key is evicted.
	MaxEntries int
	// TTL evicts entries that have not been updated for the duration.
	// Zero disables TTL eviction.
	TTL time.Duration
	// CleanupInterval controls how often expired entries are swept when TTL > 0.
	// Default: 1 minute. A negative value disables background cleanup.
	CleanupInterval time.Duration
}

// MemoryStore is an in-memory Store. Its zero value is ready to use.
// TTL timestamps are tracked separately so stores without a TTL keep the
// original single-map layout.
type MemoryStore struct {
	mu     sync.Mutex
	states map[string]State
	seen   map[string]time.Time // non-nil only when TTL > 0
	max    int
	ttl    time.Duration
	stop   chan struct{}
	done   chan struct{}
}

var _ Store = (*MemoryStore)(nil)

// NewMemoryStore returns an empty in-memory token bucket store.
func NewMemoryStore(config ...MemoryStoreConfig) *MemoryStore {
	if len(config) > 1 {
		panic("ratelimit: NewMemoryStore accepts at most one MemoryStoreConfig")
	}
	cfg := MemoryStoreConfig{}
	if len(config) > 0 {
		cfg = config[0]
	}
	interval := cfg.CleanupInterval
	if interval == 0 {
		interval = time.Minute
	}
	s := &MemoryStore{max: cfg.MaxEntries, ttl: cfg.TTL}
	if cfg.TTL > 0 {
		s.seen = make(map[string]time.Time)
	}
	if cfg.TTL > 0 && interval > 0 {
		s.stop = make(chan struct{})
		s.done = make(chan struct{})
		go s.janitor(interval, s.stop)
	}
	return s
}

// Close stops the background cleanup goroutine, if any.
// It is safe to call on a nil or zero-value store and safe to call multiple times.
func (s *MemoryStore) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	stop, done := s.stop, s.done
	if stop != nil {
		close(stop)
		s.stop = nil
	}
	s.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (s *MemoryStore) janitor(interval time.Duration, stop <-chan struct{}) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	defer close(s.done)
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			s.deleteExpired(time.Now())
		}
	}
}

func (s *MemoryStore) deleteExpired(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteExpiredLocked(now)
}

func (s *MemoryStore) deleteExpiredLocked(now time.Time) {
	for key := range s.states {
		if s.isExpired(key, now) {
			delete(s.states, key)
			delete(s.seen, key)
		}
	}
}

func (s *MemoryStore) isExpired(key string, now time.Time) bool {
	if s.ttl <= 0 {
		return false
	}
	seen, ok := s.seen[key]
	return ok && !seen.IsZero() && now.Sub(seen) >= s.ttl
}

// Load returns the state stored for key, or the zero State when key is absent.
func (s *MemoryStore) Load(ctx context.Context, key string) (State, error) {
	if err := ctx.Err(); err != nil {
		return State{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.states[key]
	if !ok {
		return State{}, nil
	}
	if s.ttl > 0 && s.isExpired(key, time.Now()) {
		delete(s.states, key)
		delete(s.seen, key)
		return State{}, nil
	}
	return state, nil
}

// CompareAndSwap stores next when the current state for key equals old.
func (s *MemoryStore) CompareAndSwap(ctx context.Context, key string, old, next State) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}

	var now time.Time
	if s.ttl > 0 {
		now = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	current, exists := s.states[key]
	if exists {
		if s.isExpired(key, now) {
			delete(s.states, key)
			delete(s.seen, key)
			exists = false
		} else if current != old {
			return false, nil
		}
	} else if old != (State{}) {
		return false, nil
	}
	if s.states == nil {
		s.states = make(map[string]State)
	}
	if !exists && s.max > 0 && len(s.states) >= s.max {
		s.deleteExpiredLocked(now)
		if len(s.states) >= s.max {
			for k := range s.states {
				delete(s.states, k)
				delete(s.seen, k)
				break
			}
		}
	}
	s.states[key] = next
	if s.seen != nil {
		s.seen[key] = now
	}
	return true, nil
}
