package zen

import (
	"context"
	"maps"
	"net/http"
	"sync"
)

type ctxStoreKey struct{}

// contextStore holds handler-scoped values. It is allocated only when a
// handler or middleware first calls Set.
type contextStore struct {
	mu     sync.RWMutex
	values map[string]any
}

// ctxState is shared by every Ctx copy for one request. It tracks response
// commitment so an error returned after a response started cannot overwrite it.
type ctxState struct {
	committed     bool
	errorRendered bool
}

// HandlerFunc handles a request or acts as middleware; a returned error
// produces an error response.
type HandlerFunc func(Ctx) error

// Ctx is the per-request value passed to handlers and middleware. It is valid
// for the lifetime of the request; middleware may replace Response or Request
// before calling Next.
type Ctx struct {
	Response http.ResponseWriter
	Request  *http.Request
	next     HandlerFunc
	engine   *Engine
	state    *ctxState
}

// Fail renders err through the response writer currently installed on c.
// Middleware that replaces c.Response should call Fail before restoring it;
// otherwise the engine renders the error after the chain returns. Fail is a
// no-op when the response was already committed or an error was rendered.
func (c *Ctx) Fail(err error) error {
	if c == nil || err == nil {
		return nil
	}
	if c.state == nil {
		c.state = &ctxState{}
	}
	if c.state.committed || c.state.errorRendered {
		return nil
	}
	c.state.errorRendered = true
	if c.engine == nil {
		return err
	}
	c.engine.renderError(c, err)
	return nil
}

// markCommitted records that headers or body bytes have reached the writer.
func (c *Ctx) markCommitted() {
	if c == nil {
		return
	}
	if c.state == nil {
		c.state = &ctxState{}
	}
	c.state.committed = true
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

// Set stores a request-scoped value visible to every Ctx copy and to the
// error handler.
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
