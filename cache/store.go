package cache

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// Entry is a cached HTTP response.
type Entry struct {
	Status int
	Header http.Header
	Body   []byte
}

// Store persists cached response entries. Implementations must be safe for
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

// MemoryStore is an in-memory Store. Its zero value is ready to use.
type MemoryStore struct {
	mu      sync.RWMutex
	entries map[string]memoryEntry
}

type memoryEntry struct {
	entry   Entry
	expires time.Time
}

var _ Store = (*MemoryStore)(nil)

// NewMemoryStore returns an empty in-memory cache store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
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
	if !e.expires.IsZero() && !now.Before(e.expires) {
		s.mu.Lock()
		// Recheck under write lock before deleting.
		if cur, ok := s.entries[key]; ok && !cur.expires.IsZero() && !now.Before(cur.expires) {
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

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = make(map[string]memoryEntry)
	}
	s.entries[key] = memoryEntry{
		entry:   cloneEntry(entry),
		expires: time.Now().Add(ttl),
	}
	return nil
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
