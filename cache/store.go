package cache

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// Entry is a cached value. HTTP response middleware fills Status, Header, and
// Body; service-level callers commonly use Body only.
type Entry struct {
	Status int
	Header http.Header
	Body   []byte
}

// Store persists cached entries. Implementations must be safe for
// concurrent use. A missing or expired key is reported as found=false with a
// nil error.
//
// Implementations should treat Entry.Body and Entry.Header as read-only and
// must not retain them after returning; callers pass cloned values.
type Store interface {
	Get(ctx context.Context, key string) (Entry, bool, error)
	Set(ctx context.Context, key string, entry Entry, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
}

// MemoryStoreConfig configures an in-memory cache store.
// The zero value uses defaults (no max-entry limit, 1 minute cleanup interval).
type MemoryStoreConfig struct {
	// MaxEntries limits the number of entries stored. Zero means no limit.
	// When the limit is reached, expired entries are removed first; if still
	// over the limit, one arbitrary entry is evicted.
	MaxEntries int
	// CleanupInterval controls how often expired entries are swept.
	// Default: 1 minute. A negative value disables background cleanup.
	CleanupInterval time.Duration
}

// MemoryStore is an in-memory Store. Its zero value is ready to use.
type MemoryStore struct {
	mu      sync.RWMutex
	entries map[string]memoryEntry
	stop    chan struct{}
	done    chan struct{}
	max     int
}

type memoryEntry struct {
	entry   Entry
	expires time.Time
}

var _ Store = (*MemoryStore)(nil)

// NewMemoryStore returns an empty in-memory cache store.
func NewMemoryStore(config ...MemoryStoreConfig) *MemoryStore {
	if len(config) > 1 {
		panic("cache: NewMemoryStore accepts at most one MemoryStoreConfig")
	}
	cfg := MemoryStoreConfig{}
	if len(config) > 0 {
		cfg = config[0]
	}
	interval := cfg.CleanupInterval
	if interval == 0 {
		interval = time.Minute
	}
	s := &MemoryStore{max: cfg.MaxEntries}
	if interval > 0 {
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
	stop := s.stop
	done := s.done
	if stop == nil {
		s.mu.Unlock()
		return
	}
	select {
	case <-stop:
		s.mu.Unlock()
		return
	default:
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
		case <-ticker.C:
			s.deleteExpired(time.Now())
		case <-stop:
			return
		}
	}
}

func (s *MemoryStore) deleteExpired(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, e := range s.entries {
		if isExpired(e, now) {
			delete(s.entries, key)
		}
	}
}

// Get returns the cached entry for key. Expired entries are treated as missing.
func (s *MemoryStore) Get(ctx context.Context, key string) (Entry, bool, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, false, err
	}

	now := time.Now()
	s.mu.RLock()
	e, ok := s.entries[key]
	s.mu.RUnlock()
	if !ok {
		return Entry{}, false, nil
	}
	if isExpired(e, now) {
		s.mu.Lock()
		// Recheck under write lock before deleting.
		if cur, ok := s.entries[key]; ok && isExpired(cur, now) {
			delete(s.entries, key)
		}
		s.mu.Unlock()
		return Entry{}, false, nil
	}
	return cloneEntry(e.entry), true, nil
}

// Set stores entry for key until ttl elapses. A non-positive ttl deletes the key.
func (s *MemoryStore) Set(ctx context.Context, key string, entry Entry, ttl time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if ttl <= 0 {
		return s.Delete(ctx, key)
	}

	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = make(map[string]memoryEntry)
	}
	// Replace existing key without triggering eviction.
	if _, exists := s.entries[key]; !exists && s.max > 0 && len(s.entries) >= s.max {
		s.evictLocked(now)
		if s.max > 0 && len(s.entries) >= s.max {
			// Still full (no expired entries) - evict one arbitrary entry.
			for k := range s.entries {
				delete(s.entries, k)
				break
			}
		}
	}
	s.entries[key] = memoryEntry{
		entry:   cloneEntry(entry),
		expires: now.Add(ttl),
	}
	return nil
}

func (s *MemoryStore) evictLocked(now time.Time) {
	for key, e := range s.entries {
		if isExpired(e, now) {
			delete(s.entries, key)
		}
	}
}

// Delete removes key from the store. Deleting a missing key is not an error.
func (s *MemoryStore) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.entries, key)
	return nil
}

func isExpired(e memoryEntry, now time.Time) bool {
	return !e.expires.IsZero() && !now.Before(e.expires)
}

func cloneEntry(e Entry) Entry {
	out := Entry{
		Status: e.Status,
		Body:   append([]byte(nil), e.Body...),
	}
	if len(e.Header) > 0 {
		out.Header = e.Header.Clone()
	}
	return out
}
