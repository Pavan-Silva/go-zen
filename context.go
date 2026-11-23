package zen

import (
	"maps"
	"net/http"
	"net/url"
	"sync"
)

// zenCtxKey is used for storing Ctx inside standard request context instances.
type zenCtxKey struct{}

// requestStateKey carries per-request framework state through ServeMux.
type requestStateKey struct{}

type requestState struct {
	c   *Ctx
	err *error
}

// Ctx is the per-request context container for zen handlers and middleware components.
// Valid ONLY for the explicit lifetime of the request—never preserve references beyond handler returns.
type Ctx struct {
	Response   http.ResponseWriter
	Request    *http.Request
	store      map[string]any
	mu         sync.RWMutex
	next       HandlerFunc
	engine     *Engine
	queryCache url.Values
}

// reset reinitializes Ctx for the given request and response.
func (c *Ctx) reset(w http.ResponseWriter, r *http.Request, e *Engine) {
	c.Response = w
	c.Request = r
	c.engine = e
	c.next = nil
	c.queryCache = nil
	c.mu.Lock()
	if c.store != nil {
		clear(c.store)
	}
	c.mu.Unlock()
}

// Next calls the next handler in the chain and returns its error. Repeated
// calls re-run the downstream chain from the same point.
func (c *Ctx) Next() error {
	next := c.next
	if next == nil {
		return nil
	}
	c.next = nil
	err := next(c)
	c.next = next
	return err
}

// Set stores a value in the context. The internal map is allocated on first use.
func (c *Ctx) Set(key string, val any) {
	c.mu.Lock()
	if c.store == nil {
		c.store = make(map[string]any, 4)
	}
	c.store[key] = val
	c.mu.Unlock()
}

// Get retrieves a value from the context store.
func (c *Ctx) Get(key string) (any, bool) {
	c.mu.RLock()
	if c.store == nil {
		c.mu.RUnlock()
		return nil, false
	}
	val, ok := c.store[key]
	c.mu.RUnlock()
	return val, ok
}

// Keys returns a copy of all key-value entries in the store.
func (c *Ctx) Keys() map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.store) == 0 {
		return nil
	}
	cp := make(map[string]any, len(c.store))
	maps.Copy(cp, c.store)
	return cp
}

// Copy returns a new Ctx holding a copy of the store. The map itself is
// duplicated, but stored values are shared (shallow copy).
func (c *Ctx) Copy() *Ctx {
	cp := &Ctx{
		Response: c.Response,
		Request:  c.Request,
		engine:   c.engine,
	}
	c.mu.RLock()
	if len(c.store) > 0 {
		cp.store = make(map[string]any, len(c.store))
		maps.Copy(cp.store, c.store)
	}
	c.mu.RUnlock()
	return cp
}

// FromRequest extracts a Ctx from an http.Request.
func FromRequest(r *http.Request) (*Ctx, bool) {
	c, ok := r.Context().Value(zenCtxKey{}).(*Ctx)
	return c, ok
}
