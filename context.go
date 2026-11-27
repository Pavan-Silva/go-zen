package zen

import (
	"maps"
	"net/http"
	"sync"
	"sync/atomic"
)

// storeInlineEntries is the number of keys stored without allocating a map.
// Handlers typically set one or two values (user, request ID), so an inline
// array avoids the map allocation on the common path. Larger stores fall back
// to a map to keep lookups O(1).
const storeInlineEntries = 4

type contextEntry struct {
	key string
	val any
}

// contextStore holds handler-scoped values. It is allocated only when a
// handler or middleware first calls Set.
type contextStore struct {
	mu       sync.RWMutex
	n        int
	entries  [storeInlineEntries]contextEntry
	overflow map[string]any
}

// set stores a value. The caller must hold mu for writing.
func (s *contextStore) set(key string, val any) {
	if s.overflow != nil {
		s.overflow[key] = val
		return
	}
	for i := range s.n {
		if s.entries[i].key == key {
			s.entries[i].val = val
			return
		}
	}
	if s.n < len(s.entries) {
		s.entries[s.n] = contextEntry{key: key, val: val}
		s.n++
		return
	}

	s.overflow = make(map[string]any, 2*len(s.entries))
	for i := range s.n {
		s.overflow[s.entries[i].key] = s.entries[i].val
	}
	// Drop references held by the inline array now that the map owns them.
	s.entries = [storeInlineEntries]contextEntry{}
	s.n = 0
	s.overflow[key] = val
}

// get returns a stored value. The caller must hold mu for reading.
func (s *contextStore) get(key string) (any, bool) {
	if s.overflow != nil {
		val, ok := s.overflow[key]
		return val, ok
	}
	for i := range s.n {
		if s.entries[i].key == key {
			return s.entries[i].val, true
		}
	}
	return nil, false
}

// clone copies the store, sharing the stored values but not the container.
func (s *contextStore) clone() *contextStore {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cp := &contextStore{}
	if s.overflow != nil {
		cp.overflow = make(map[string]any, len(s.overflow))
		maps.Copy(cp.overflow, s.overflow)
		return cp
	}
	cp.n = s.n
	copy(cp.entries[:], s.entries[:s.n])
	return cp
}

// ctxState is shared by every Ctx copy for one request. It tracks response
// commitment and lazily holds the request-scoped value store.
type ctxState struct {
	committed     bool
	errorRendered bool
	store         atomic.Pointer[contextStore]
}

// Only the shared state is pooled. Ctx itself is a small value handle passed
// by value through the handler chain; pooling it would add Get/Put work and
// stale Response/Request references without removing an allocation on the
// normal path.
var ctxStatePool = sync.Pool{New: func() any { return new(ctxState) }}

func acquireCtxState() *ctxState {
	return ctxStatePool.Get().(*ctxState)
}

func releaseCtxState(state *ctxState) {
	if state != nil {
		// Clear before pooling so the store and its values are not retained
		// between requests.
		*state = ctxState{}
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
	if store := c.state.store.Load(); store != nil {
		return store
	}
	if !create {
		return nil
	}
	store := &contextStore{}
	if c.state.store.CompareAndSwap(nil, store) {
		return store
	}
	return c.state.store.Load()
}

// Set stores a request-scoped value visible to every Ctx copy and to the
// error handler.
func (c *Ctx) Set(key string, val any) {
	store := c.valueStore(true)
	store.mu.Lock()
	store.set(key, val)
	store.mu.Unlock()
}

// Get retrieves a value from the request-scoped store.
func (c *Ctx) Get(key string) (any, bool) {
	store := c.valueStore(false)
	if store == nil {
		return nil, false
	}

	store.mu.RLock()
	val, ok := store.get(key)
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
	if store.overflow != nil {
		if len(store.overflow) == 0 {
			return nil
		}
		cp := make(map[string]any, len(store.overflow))
		maps.Copy(cp, store.overflow)
		return cp
	}
	if store.n == 0 {
		return nil
	}

	cp := make(map[string]any, store.n)
	for i := range store.n {
		cp[store.entries[i].key] = store.entries[i].val
	}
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
	if store := c.state.store.Load(); store != nil {
		cpState.store.Store(store.clone())
	}
	cp.state = cpState
	return &cp
}
