package zen

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// RouterGroup groups routes under a common prefix with optional shared middleware.
// An Engine embeds a root RouterGroup; Group creates child groups.
type RouterGroup struct {
	prefix     string
	engine     *Engine
	middleware []HandlerFunc
}

// Use appends middleware to the group. Middleware runs for every route registered on this group.
func (g *RouterGroup) Use(middleware ...HandlerFunc) {
	if g.engine == nil {
		g.middleware = append(g.middleware, middleware...)
		return
	}

	g.engine.mu.Lock()
	g.middleware = append(g.middleware, middleware...)
	if g.prefix == "" {
		// Root-group middleware also feeds the 404/405/TSR chains.
		g.engine.rebuildNoRouteChainsLocked()
	}
	g.engine.mu.Unlock()
}

// Group creates a child group with an additional path prefix and optional middleware.
// The child group inherits all parent middleware and appends the new middleware after it.
func (g *RouterGroup) Group(prefix string, middleware ...HandlerFunc) *RouterGroup {
	combined := slices.Concat(g.middleware, middleware)

	return &RouterGroup{
		prefix:     g.prefix + ensureLeadingSlash(prefix),
		engine:     g.engine,
		middleware: combined,
	}
}

// HandleRaw registers a raw http.Handler on the router using ServeMux syntax
// ("METHOD /path", {param}, {path...}). Legacy :param and *path segments are
// normalized as well. The group prefix is prepended to the path automatically.
//
// The raw handler can recover the current Ctx from the request with
// FromRequest (and must not retain it beyond the request lifetime).
func (g *RouterGroup) HandleRaw(pattern string, handler http.Handler) {
	method, path := splitPattern(pattern)
	g.registerRoute(method, g.prefix+path, []HandlerFunc{func(c *Ctx) error {
		handler.ServeHTTP(c.Response, c.Request)
		return nil
	}})
}

// Prefix returns the full path prefix of this group.
func (g *RouterGroup) Prefix() string { return g.prefix }

// GET registers a handler for the GET method.
// The final element in handlers is the main handler; preceding elements are middleware.
func (g *RouterGroup) GET(path string, handlers ...HandlerFunc) {
	g.registerRoute("GET", g.prefix+path, handlers)
}

// POST registers a handler for the POST method.
func (g *RouterGroup) POST(path string, handlers ...HandlerFunc) {
	g.registerRoute("POST", g.prefix+path, handlers)
}

// PUT registers a handler for the PUT method.
func (g *RouterGroup) PUT(path string, handlers ...HandlerFunc) {
	g.registerRoute("PUT", g.prefix+path, handlers)
}

// DELETE registers a handler for the DELETE method.
func (g *RouterGroup) DELETE(path string, handlers ...HandlerFunc) {
	g.registerRoute("DELETE", g.prefix+path, handlers)
}

// PATCH registers a handler for the PATCH method.
func (g *RouterGroup) PATCH(path string, handlers ...HandlerFunc) {
	g.registerRoute("PATCH", g.prefix+path, handlers)
}

// HEAD registers a handler for the HEAD method.
func (g *RouterGroup) HEAD(path string, handlers ...HandlerFunc) {
	g.registerRoute("HEAD", g.prefix+path, handlers)
}

// OPTIONS registers a handler for the OPTIONS method.
func (g *RouterGroup) OPTIONS(path string, handlers ...HandlerFunc) {
	g.registerRoute("OPTIONS", g.prefix+path, handlers)
}

// registerRoute registers a route with the given method, path, and handlers.
func (g *RouterGroup) registerRoute(method, fullPath string, handlers []HandlerFunc) {
	if method == "" {
		panic("zen: route registered without an HTTP method (use the \"METHOD /path\" pattern, e.g. \"GET /hello\")")
	}
	if len(handlers) == 0 {
		panic("zen: route registered with zero handlers")
	}

	handler := handlers[len(handlers)-1]
	routeMiddleware := handlers[:len(handlers)-1]

	g.engine.mu.Lock()
	chain := slices.Concat(g.middleware, routeMiddleware, []HandlerFunc{handler})
	compiled := compileChain(chain)
	g.engine.mu.Unlock()

	path := normalizeRoutePath(fullPath)
	pattern := method + " " + path
	e := g.engine
	e.router.Handle(pattern, &handlerAdapter{engine: e, chain: compiled})

	// A catch-all "/" hides ServeMux's native 405. Record each path's allowed
	// methods under a reserved method so the fallback can answer 405s itself
	// without a second routing table.
	e.fallbackMu.Lock()
	e.fallbackFor(path).addMethod(method)
	e.fallbackMu.Unlock()
}

// handlerAdapter adapts a compiled zen chain to http.Handler. It keeps the
// middleware chain and engine pointer in one value registered on ServeMux,
// avoiding a closure and request-context lookup on every request.
type handlerAdapter struct {
	engine *Engine
	chain  HandlerFunc
}

func (a *handlerAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.engine.serveWithCtx(w, r, a.chain)
}

// fallbackAdapter handles requests that ServeMux cannot dispatch directly.
// The root instance is registered on "/" and handles unmatched paths; path
// instances are registered under a reserved method and record allowed methods.
type fallbackAdapter struct {
	engine  *Engine
	root    bool
	mu      sync.RWMutex // guards methods and allow
	methods map[string]struct{}
	allow   string
}

// addMethod records a method for this path.
func (a *fallbackAdapter) addMethod(method string) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.methods == nil {
		a.methods = make(map[string]struct{}, 4)
	}
	a.methods[method] = struct{}{}

	methods := make([]string, 0, len(a.methods)+1)
	for m := range a.methods {
		methods = append(methods, m)
	}
	if _, ok := a.methods[http.MethodGet]; ok {
		methods = append(methods, http.MethodHead)
	}
	slices.Sort(methods)
	a.allow = strings.Join(methods, ", ")
}

// fallbackFor returns the reserved-method adapter for path, reusing ServeMux
// as the registry so the engine does not need a separate paths map.
// Callers must hold engine.fallbackMu.
func (e *Engine) fallbackFor(path string) *fallbackAdapter {
	if path == "/" {
		return e.rootFallback
	}

	pattern := fallbackMethod + " " + path
	h, matched := e.router.Handler(fallbackProbeRequest(path))
	if matched == pattern {
		if a, ok := h.(*fallbackAdapter); ok {
			return a
		}
	}

	a := &fallbackAdapter{engine: e}
	e.router.Handle(pattern, a)
	return a
}

// methodAllowed reports whether methods contains m, with HEAD falling back to
// GET the same way ServeMux does.
func methodAllowed(methods map[string]struct{}, m string) bool {
	if _, ok := methods[m]; ok {
		return true
	}
	_, ok := methods[http.MethodGet]
	return m == http.MethodHead && ok
}

// fallbackMethods returns the Allow header and method-mismatch decision for a
// request that reached the root fallback. It probes the reserved-method
// patterns for the request path and its trailing-slash variant, so subtree
// routes without a slash still report 405 instead of 404.
func (e *Engine) fallbackMethods(r *http.Request) (string, bool) {
	probe := func(u *url.URL) (string, bool) {
		req := &http.Request{Method: fallbackMethod, URL: u, Host: r.Host}
		h, pattern := e.router.Handler(req)
		if pattern == "" || pattern == "/" {
			return "", false
		}
		fb, ok := h.(*fallbackAdapter)
		if !ok {
			return "", false
		}
		fb.mu.RLock()
		defer fb.mu.RUnlock()
		if fb.allow == "" {
			return "", false
		}
		return fb.allow, !methodAllowed(fb.methods, r.Method)
	}

	if allow, mismatch := probe(r.URL); mismatch || allow != "" {
		return allow, mismatch
	}
	if alt := toggleTrailingSlash(r.URL.Path); alt != "" {
		altURL := *r.URL
		altURL.Path = alt
		altURL.RawPath = ""
		return probe(&altURL)
	}
	return "", false
}

func (a *fallbackAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e := a.engine

	// Reserved-method adapters are only reached by the fallback probe below.
	if !a.root {
		a.mu.RLock()
		allow := a.allow
		a.mu.RUnlock()
		e.mu.RLock()
		chain := e.noMethodChain
		e.mu.RUnlock()
		w.Header().Set("Allow", allow)
		e.serveWithCtx(w, r, chain)
		return
	}

	e.mu.RLock()
	noRouteChain, noMethodChain := e.noRouteChain, e.noMethodChain
	e.mu.RUnlock()

	// "/" hides ServeMux's native 405, so reconstruct the decision from the
	// allowed methods recorded for this path at registration time.
	var allow string
	methodMismatch := false
	if r.URL.Path == "/" {
		a.mu.RLock()
		allow = a.allow
		methodMismatch = allow != "" && !methodAllowed(a.methods, r.Method)
		a.mu.RUnlock()
	} else {
		allow, methodMismatch = e.fallbackMethods(r)
	}

	if methodMismatch {
		w.Header().Set("Allow", allow)
		e.serveWithCtx(w, r, noMethodChain)
		return
	}

	// ServeMux handles subtree and path-cleaning redirects itself. It only
	// redirects one way for leaf routes, so keep zen's other direction here.
	if alt := toggleTrailingSlash(r.URL.Path); alt != "" {
		altReq := new(http.Request)
		*altReq = *r
		urlCopy := *r.URL
		urlCopy.Path = alt
		urlCopy.RawPath = ""
		altReq.URL = &urlCopy
		if _, altPattern := e.router.Handler(altReq); altPattern != "" && altPattern != "/" {
			e.mu.RLock()
			chain := e.tsrChain
			e.mu.RUnlock()
			e.serveWithCtx(w, r, chain)
			return
		}
	}

	e.serveWithCtx(w, r, noRouteChain)
}

// compileChain builds a nested closure chain where each middleware forwards to
// the next via Ctx.Next. Errors from any layer propagate to Engine.ServeHTTP.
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

// splitPattern splits "METHOD /path" on the first space or tab.
func splitPattern(pattern string) (method, path string) {
	if idx := strings.IndexAny(pattern, " \t"); idx >= 0 {
		return pattern[:idx], strings.TrimLeft(pattern[idx+1:], " \t")
	}
	return "", pattern
}

// normalizeRoutePath converts legacy :name and *name wildcards to ServeMux
// wildcards and ensures a leading slash.
func normalizeRoutePath(path string) string {
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	parts := strings.Split(path, "/")
	for i, part := range parts {
		switch {
		case strings.HasPrefix(part, ":"):
			if name := part[1:]; name != "" {
				parts[i] = "{" + name + "}"
			}
		case strings.HasPrefix(part, "*"):
			if name := part[1:]; name != "" {
				parts[i] = "{" + name + "...}"
			}
		}
	}
	return strings.Join(parts, "/")
}

// ensureLeadingSlash adds a leading slash (if absent) and strips trailing
// slashes. An empty or "/" argument returns "" so the group keeps the
// parent prefix unchanged.
func ensureLeadingSlash(prefix string) string {
	prefix = strings.Trim(prefix, "/")
	if prefix == "" {
		return ""
	}
	return "/" + prefix
}
