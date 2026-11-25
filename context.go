package zen

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"sync"
)

type ctxStoreKey struct{}

// contextStore holds handler-scoped values. It is allocated only when a
// handler or middleware first calls Set.
type contextStore struct {
	mu     sync.RWMutex
	values map[string]any
}

// Ctx is the lightweight per-request value passed to handlers and middleware.
// It is intentionally a value type: copying it never allocates, and middleware
// can replace Response or Request before calling Next to alter downstream
// handling. Valid only for the lifetime of the request.
type Ctx struct {
	Response   http.ResponseWriter
	Request    *http.Request
	queryCache url.Values
	next       HandlerFunc
	engine     *Engine
}

// Next calls the next handler in the chain and returns its error. Repeated
// calls re-run the downstream chain from the same point.
func (c *Ctx) Next() error {
	next := c.next
	if next == nil {
		return nil
	}
	c.next = nil
	err := next(*c)
	c.next = next
	return err
}

// Set stores a value in the request-scoped store. The store is attached to the
// shared *http.Request, so it is visible to every Ctx copy in the chain —
// including the one used by the engine's ErrorHandler — without an allocation
// on requests that never call Set.
func (c *Ctx) Set(key string, val any) {
	if c.Request == nil {
		c.Request = &http.Request{}
	}
	store, ok := c.Request.Context().Value(ctxStoreKey{}).(*contextStore)
	if !ok {
		store = &contextStore{values: make(map[string]any, 4)}
		updated := c.Request.WithContext(context.WithValue(c.Request.Context(), ctxStoreKey{}, store))
		*c.Request = *updated
	}
	store.mu.Lock()
	store.values[key] = val
	store.mu.Unlock()
}

// Get retrieves a value from the request-scoped store.
func (c *Ctx) Get(key string) (any, bool) {
	if c.Request == nil {
		return nil, false
	}
	store, ok := c.Request.Context().Value(ctxStoreKey{}).(*contextStore)
	if !ok {
		return nil, false
	}
	store.mu.RLock()
	val, ok := store.values[key]
	store.mu.RUnlock()
	return val, ok
}

// Keys returns a copy of all key-value entries in the store.
func (c *Ctx) Keys() map[string]any {
	if c.Request == nil {
		return nil
	}
	store, ok := c.Request.Context().Value(ctxStoreKey{}).(*contextStore)
	if !ok {
		return nil
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	if len(store.values) == 0 {
		return nil
	}
	cp := make(map[string]any, len(store.values))
	maps.Copy(cp, store.values)
	return cp
}

// Copy returns a new Ctx holding a shallow copy of the store. Stored values are
// shared; the map itself is duplicated.
func (c *Ctx) Copy() *Ctx {
	cp := *c
	cp.queryCache = nil
	if c.Request == nil {
		return &cp
	}
	store, ok := c.Request.Context().Value(ctxStoreKey{}).(*contextStore)
	if ok {
		store.mu.RLock()
		values := make(map[string]any, len(store.values))
		maps.Copy(values, store.values)
		store.mu.RUnlock()
		cpStore := &contextStore{values: values}
		cp.Request = cp.Request.WithContext(context.WithValue(cp.Request.Context(), ctxStoreKey{}, cpStore))
	}
	return &cp
}
