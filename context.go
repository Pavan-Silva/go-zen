package zen

import (
	"maps"
	"net/http"
	"sync"
)

// contextStore holds handler-scoped values. It is allocated only when a
// handler or middleware first calls Set.
type contextStore struct {
	mu     sync.RWMutex
	values map[string]any
}

// ctxState is shared by every Ctx copy for one request. It tracks response
// commitment and lazily holds the request-scoped value store.
type ctxState struct {
	committed     bool
	errorRendered bool
	storeOnce     sync.Once
	store         *contextStore
}

// Only the shared state is pooled. Ctx itself is a small value handle passed
// by value through the handler chain; pooling it would add Get/Put work and
// stale Response/Request references without removing an allocation on the
// normal path.
var ctxStatePool = sync.Pool{New: func() any { return new(ctxState) }}

func acquireCtxState() *ctxState {
	state := ctxStatePool.Get().(*ctxState)
	*state = ctxState{}
	return state
}

func releaseCtxState(state *ctxState) {
	if state != nil {
		ctxStatePool.Put(state)
	}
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

// valueStore returns the request-scoped store, creating it on first Set.
func (c *Ctx) valueStore(create bool) *contextStore {
	if c.state == nil {
		if !create {
			return nil
		}
		c.state = &ctxState{}
	}
	if c.state.store != nil {
		return c.state.store
	}
	if !create {
		return nil
	}
	c.state.storeOnce.Do(func() {
		c.state.store = &contextStore{values: make(map[string]any, 4)}
	})
	return c.state.store
}

// Set stores a request-scoped value visible to every Ctx copy and to the
// error handler.
func (c *Ctx) Set(key string, val any) {
	store := c.valueStore(true)
	store.mu.Lock()
	store.values[key] = val
	store.mu.Unlock()
}

// Get retrieves a value from the request-scoped store.
func (c *Ctx) Get(key string) (any, bool) {
	store := c.valueStore(false)
	if store == nil {
		return nil, false
	}

	store.mu.RLock()
	val, ok := store.values[key]
	store.mu.RUnlock()
	return val, ok
}

// Keys returns a copy of all key-value entries in the store.
func (c *Ctx) Keys() map[string]any {
	store := c.valueStore(false)
	if store == nil {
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
	if c.state == nil {
		return &cp
	}

	cpState := &ctxState{committed: c.state.committed, errorRendered: c.state.errorRendered}
	if store := c.state.store; store != nil {
		store.mu.RLock()
		values := make(map[string]any, len(store.values))
		maps.Copy(values, store.values)
		store.mu.RUnlock()
		cpState.store = &contextStore{values: values}
	}
	cp.state = cpState
	return &cp
}
