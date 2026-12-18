package zen

import (
	"maps"
	"net/http"
	"sync"
)

// --- Request-scoped state ---

// storeInlineEntries is the number of keys kept directly in ctxState before
// falling back to a map. Handlers typically set one or two values (user,
// request ID), so the common path needs no value-store allocation.
const storeInlineEntries = 4

type contextEntry struct {
	key string
	val any
}

// ctxState is shared by every Ctx copy for one request. It tracks response
// commitment and holds the request-scoped value store inline.
type ctxState struct {
	committed     bool
	errorRendered bool
	match         routeMatch

	mu      sync.RWMutex
	n       int
	entries [storeInlineEntries]contextEntry
	values  map[string]any
}

// set stores a value. The caller must hold mu for writing.
func (s *ctxState) set(key string, val any) {
	if s.values != nil {
		s.values[key] = val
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

	s.values = make(map[string]any, 2*len(s.entries))
	for i := range s.n {
		s.values[s.entries[i].key] = s.entries[i].val
	}
	// Drop references held by the inline array now that the map owns them.
	s.entries = [storeInlineEntries]contextEntry{}
	s.n = 0
	s.values[key] = val
}

// get returns a stored value. The caller must hold mu for reading.
func (s *ctxState) get(key string) (any, bool) {
	if s.values != nil {
		val, ok := s.values[key]
		return val, ok
	}
	for i := range s.n {
		if s.entries[i].key == key {
			return s.entries[i].val, true
		}
	}
	return nil, false
}

// keys returns a copy of the stored values. The caller must hold mu for reading.
func (s *ctxState) keys() map[string]any {
	if s.values != nil {
		if len(s.values) == 0 {
			return nil
		}
		cp := make(map[string]any, len(s.values))
		maps.Copy(cp, s.values)
		return cp
	}
	if s.n == 0 {
		return nil
	}
	cp := make(map[string]any, s.n)
	for i := range s.n {
		cp[s.entries[i].key] = s.entries[i].val
	}
	return cp
}

// clone copies the state's store into a new state, sharing stored values.
func (s *ctxState) clone() *ctxState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cp := &ctxState{committed: s.committed, errorRendered: s.errorRendered, match: s.match}
	if s.values != nil {
		cp.values = make(map[string]any, len(s.values))
		maps.Copy(cp.values, s.values)
		return cp
	}
	cp.n = s.n
	copy(cp.entries[:], s.entries[:s.n])
	return cp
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
	if state == nil {
		return
	}
	state.committed = false
	state.errorRendered = false
	state.match = routeMatch{}
	state.values = nil
	// Only active inline entries can hold references. Clearing the whole array
	// would add work to every request that never calls Set.
	clear(state.entries[:state.n])
	state.n = 0
	ctxStatePool.Put(state)
}

// --- Handler and context API ---

// HandlerFunc handles a request or acts as middleware. A returned error is
// passed to the engine or error handler unless a response is already committed
// or an error response was rendered.
type HandlerFunc func(Ctx) error

// Ctx is the per-request value passed to handlers and middleware. It is valid
// for the lifetime of the request; middleware may replace Response or Request
// before calling Next. Set, Get, and Keys synchronize access to the shared
// value store, but the rest of Ctx is not safe for concurrent use: keep
// response helpers, Fail, Next, and middleware field changes on one goroutine.
type Ctx struct {
	Response http.ResponseWriter
	Request  *http.Request
	next     HandlerFunc
	engine   *Engine
	state    *ctxState
}

// --- Response and handler flow ---

// Fail renders err through the response writer currently installed on c.
// Middleware that replaces c.Response should call Fail before restoring it;
// otherwise the engine renders the error after the chain returns. Fail is a
// no-op when the response was already committed or an error was rendered.
func (c *Ctx) Fail(err error) error {
	if c == nil || err == nil {
		return nil
	}
	if c.engine == nil {
		return err
	}
	if c.state == nil {
		c.state = &ctxState{}
	}
	if c.state.committed || c.state.errorRendered {
		return nil
	}
	c.state.errorRendered = true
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

// compileChain builds a nested closure chain where each middleware forwards to
// the next via Ctx.Next. Errors propagate through middleware; wrappers that
// replace Response should call Ctx.Fail to render errors while still installed.
func compileChain(chain []HandlerFunc) HandlerFunc {
	finalHandler := chain[len(chain)-1]
	for i := len(chain) - 2; i >= 0; i-- {
		nextHandler := finalHandler
		currentMiddleware := chain[i]
		finalHandler = func(c Ctx) error {
			c.next = nextHandler
			return currentMiddleware(c)
		}
	}
	return finalHandler
}

// --- Request-scoped values ---

// Set stores a request-scoped value visible to every Ctx copy and to the
// error handler.
func (c *Ctx) Set(key string, val any) {
	if c.state == nil {
		c.state = &ctxState{}
	}
	c.state.mu.Lock()
	c.state.set(key, val)
	c.state.mu.Unlock()
}

// Get retrieves a value from the request-scoped store.
func (c *Ctx) Get(key string) (any, bool) {
	if c.state == nil {
		return nil, false
	}
	c.state.mu.RLock()
	val, ok := c.state.get(key)
	c.state.mu.RUnlock()
	return val, ok
}

// Keys returns a copy of all key-value entries in the store.
func (c *Ctx) Keys() map[string]any {
	if c.state == nil {
		return nil
	}
	c.state.mu.RLock()
	defer c.state.mu.RUnlock()
	return c.state.keys()
}

// Copy returns a new Ctx holding a shallow copy of the store. Stored values are
// shared; the map itself is duplicated.
func (c *Ctx) Copy() *Ctx {
	cp := *c
	if c.state == nil {
		return &cp
	}
	cp.state = c.state.clone()
	return &cp
}
