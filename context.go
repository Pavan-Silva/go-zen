package zen

import (
	"maps"
	"net/http"
	"sync"
)

// --- Request-scoped state ---

// storeInlineEntries is the number of keys kept directly in Ctx before falling
// back to a map. Handlers typically set one or two values (user, request ID),
// so the common path needs no value-store allocation.
const storeInlineEntries = 4

// inlineMatchParams is the number of wildcard captures stored on Ctx before
// route matching falls back to a heap-allocated slice. One covers the common
// single-parameter route without changing Ctx's allocation size class.
const inlineMatchParams = 1

type contextEntry struct {
	key string
	val any
}

// set stores a value. The caller must hold mu for writing.
func (c *Ctx) set(key string, val any) {
	if c.values != nil {
		c.values[key] = val
		return
	}
	for i := range c.n {
		if c.entries[i].key == key {
			c.entries[i].val = val
			return
		}
	}
	if c.n < len(c.entries) {
		c.entries[c.n] = contextEntry{key: key, val: val}
		c.n++
		return
	}

	c.values = make(map[string]any, 2*len(c.entries))
	for i := range c.n {
		c.values[c.entries[i].key] = c.entries[i].val
	}
	// Drop references held by the inline array now that the map owns them.
	c.entries = [storeInlineEntries]contextEntry{}
	c.n = 0
	c.values[key] = val
}

// get returns a stored value. The caller must hold mu for reading.
func (c *Ctx) get(key string) (any, bool) {
	if c.values != nil {
		val, ok := c.values[key]
		return val, ok
	}
	for i := range c.n {
		if c.entries[i].key == key {
			return c.entries[i].val, true
		}
	}
	return nil, false
}

// keys returns a copy of the stored values. The caller must hold mu for reading.
func (c *Ctx) keys() map[string]any {
	if c.values != nil {
		if len(c.values) == 0 {
			return nil
		}
		cp := make(map[string]any, len(c.values))
		maps.Copy(cp, c.values)
		return cp
	}
	if c.n == 0 {
		return nil
	}
	cp := make(map[string]any, c.n)
	for i := range c.n {
		cp[c.entries[i].key] = c.entries[i].val
	}
	return cp
}

// ctxPool holds whole per-request contexts. A context is acquired in
// ServeHTTP, passed as a pointer through the chain, and cleared before reuse.
var ctxPool = sync.Pool{New: func() any { return new(Ctx) }}

func acquireCtx() *Ctx {
	return ctxPool.Get().(*Ctx)
}

func releaseCtx(c *Ctx) {
	if c == nil {
		return
	}
	c.Response = nil
	c.Request = nil
	c.next = nil
	c.engine = nil
	if n := len(c.match.params); n > 0 {
		if n > inlineMatchParams {
			n = inlineMatchParams
		}
		clear(c.matchParams[:n])
	}
	c.match = routeMatch{}
	c.committed = false
	c.errorRendered = false
	c.values = nil
	// Only active inline entries can hold references. Clearing the whole array
	// would add work to every request that never calls Set.
	clear(c.entries[:c.n])
	c.n = 0
	ctxPool.Put(c)
}

// --- Handler and context API ---

// HandlerFunc handles a request or acts as middleware. A returned error is
// passed to the engine or error handler unless a response is already committed
// or an error response was rendered.
type HandlerFunc func(*Ctx) error

// Ctx is the per-request context passed to handlers and middleware as a
// pointer and pooled by the engine. It owns the response, request, routing
// match, response flags, and value store directly, and is valid for the
// lifetime of the request. Middleware may replace Response or Request before
// calling Next, and those changes are visible through the same pointer.
// Set, Get, and Keys synchronize access to the value store, but the rest of Ctx
// is not safe for concurrent use: keep response helpers, Fail, Next, and
// middleware field changes on one goroutine.
type Ctx struct {
	Response http.ResponseWriter
	Request  *http.Request
	next     HandlerFunc
	engine   *Engine
	match    routeMatch

	// matchParams backs routeMatch.params for the common case of a small number
	// of wildcards, avoiding a per-request slice allocation on wildcard routes.
	matchParams [inlineMatchParams]string

	committed     bool
	errorRendered bool

	mu      sync.RWMutex
	n       int
	entries [storeInlineEntries]contextEntry
	values  map[string]any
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
	if c.committed || c.errorRendered {
		return nil
	}
	c.errorRendered = true
	c.engine.renderError(c, err)
	return nil
}

// markCommitted records that headers or body bytes have reached the writer.
func (c *Ctx) markCommitted() {
	if c == nil {
		return
	}
	c.committed = true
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

// compileChain builds a nested closure chain where each middleware forwards to
// the next via Ctx.Next. Errors propagate through middleware; wrappers that
// replace Response should call Ctx.Fail to render errors while still installed.
func compileChain(chain []HandlerFunc) HandlerFunc {
	finalHandler := chain[len(chain)-1]
	for i := len(chain) - 2; i >= 0; i-- {
		nextHandler := finalHandler
		currentMiddleware := chain[i]
		finalHandler = func(c *Ctx) error {
			c.next = nextHandler
			return currentMiddleware(c)
		}
	}
	return finalHandler
}

// --- Request-scoped values ---

// Set stores a request-scoped value visible to every Ctx handle for the request
// and to the error handler.
func (c *Ctx) Set(key string, val any) {
	c.mu.Lock()
	c.set(key, val)
	c.mu.Unlock()
}

// Get retrieves a value from the request-scoped store.
func (c *Ctx) Get(key string) (any, bool) {
	c.mu.RLock()
	val, ok := c.get(key)
	c.mu.RUnlock()
	return val, ok
}

// Keys returns a copy of all key-value entries in the store.
func (c *Ctx) Keys() map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.keys()
}

// Copy returns a fresh unpooled Ctx with the same response, request, routing
// match, flags, and a shallow copy of the store. Stored values are shared; the
// map itself is duplicated. The copy is independent of the pooled original, so
// its stored values and routing metadata remain usable after the original is
// released. Response, Request, and Next remain tied to the active request and
// must not be used after the handler returns.
func (c *Ctx) Copy() *Ctx {
	cp := &Ctx{
		Response:      c.Response,
		Request:       c.Request,
		next:          c.next,
		engine:        c.engine,
		match:         c.match,
		committed:     c.committed,
		errorRendered: c.errorRendered,
	}
	if len(c.match.params) > 0 {
		// Rebase match.params onto the copy's own buffer (or a new slice when
		// the original has more captures than inlineMatchParams).
		cp.match.params = append(cp.matchParams[:0], c.match.params...)
	} else {
		cp.match.params = nil
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.values != nil {
		cp.values = make(map[string]any, len(c.values))
		maps.Copy(cp.values, c.values)
		return cp
	}
	cp.n = c.n
	copy(cp.entries[:], c.entries[:c.n])
	return cp
}
