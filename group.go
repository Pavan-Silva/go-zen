package zen

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Installer registers a bundle of routes on a router group. Install it before
// serving requests.
type Installer interface {
	Install(*RouterGroup)
}

type routeRegistration struct {
	pattern    string
	middleware []HandlerFunc
	handlers   []HandlerFunc
}

// RouterGroup groups routes under a common prefix with optional shared middleware.
// An Engine embeds a root RouterGroup; Group creates child groups.
type RouterGroup struct {
	prefix     string
	engine     *Engine
	middleware []HandlerFunc
	root       bool
}

// Use appends middleware to the group. Root middleware wraps request dispatch,
// including unmatched paths, method mismatches, and body-limit errors.
// Child-group middleware applies to routes registered on that group.
// Configure middleware before serving requests.
func (g *RouterGroup) Use(middleware ...HandlerFunc) {
	g.middleware = append(g.middleware, middleware...)
	if g.root {
		g.engine.rebuildRouter()
		g.engine.rebuildGlobalChain()
	}
}

// Install registers route bundles on the group. Call before serving requests.
func (g *RouterGroup) Install(installers ...Installer) {
	for _, installer := range installers {
		if installer != nil {
			installer.Install(g)
		}
	}
}

// Group creates a child group with an additional path prefix and optional middleware.
// Child groups inherit parent group middleware; app-level middleware continues to wrap requests.
func (g *RouterGroup) Group(prefix string, middleware ...HandlerFunc) *RouterGroup {
	parentMiddleware := g.middleware
	if g.root {
		parentMiddleware = nil
	}
	combined := slices.Concat(parentMiddleware, middleware)

	return &RouterGroup{
		prefix:     g.prefix + ensureLeadingSlash(prefix),
		engine:     g.engine,
		middleware: combined,
	}
}

// FromHTTPHandler adapts an http.Handler to a zen HandlerFunc. It writes to
// the current response writer and request without replacing them.
func FromHTTPHandler(handler http.Handler) HandlerFunc {
	return func(c Ctx) error {
		handler.ServeHTTP(c.Response, c.Request)
		return nil
	}
}

// Prefix returns the full path prefix of this group.
func (g *RouterGroup) Prefix() string { return g.prefix }

// Handle registers handlers for an arbitrary HTTP method (for example "TRACE"
// or "PROPFIND"). The final element in handlers is the main handler; preceding
// elements are middleware.
func (g *RouterGroup) Handle(method, pattern string, handlers ...HandlerFunc) {
	g.registerRoute(method, g.prefix+pattern, handlers)
}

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
		panic("zen: route registered without an HTTP method (use Handle(\"GET\", \"/hello\"))")
	}
	if len(handlers) == 0 {
		panic("zen: route registered with zero handlers")
	}

	middleware := g.middleware
	if g.root {
		middleware = nil
	}

	path := fullPath
	if path == "" {
		path = "/"
	} else if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	pattern := method + " " + path
	e := g.engine
	registration := routeRegistration{
		pattern:    pattern,
		middleware: slices.Clone(middleware),
		handlers:   slices.Clone(handlers),
	}
	e.router.Handle(pattern, e.newRouteAdapter(registration))
	e.routes = append(e.routes, registration)
}

// handlerAdapter adapts a compiled chain to http.Handler.
type handlerAdapter struct {
	engine *Engine
	chain  HandlerFunc
	params []pathParam
}

func (a *handlerAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	state := acquireCtxState()
	defer releaseCtxState(state)

	c := Ctx{Response: w, Request: r, engine: a.engine, state: state}
	if err := a.chain(c); err != nil {
		_ = c.Fail(err)
	}
}

func (e *Engine) newRouteAdapter(route routeRegistration) *handlerAdapter {
	chain := make([]HandlerFunc, 0, len(e.RouterGroup.middleware)+len(route.middleware)+len(route.handlers)+1)
	chain = append(chain, e.RouterGroup.middleware...)
	if len(e.RouterGroup.middleware) > 0 && e.maxRequestBody > 0 {
		chain = append(chain, e.checkRequestBody)
	}
	chain = append(chain, route.middleware...)
	chain = append(chain, route.handlers...)

	return &handlerAdapter{
		engine: e,
		chain:  compileChain(chain),
		params: compilePathParams(route.pattern),
	}
}

type pathParam struct {
	name    string
	segment int
	multi   bool
}

func compilePathParams(pattern string) []pathParam {
	_, path, _ := strings.Cut(pattern, " ")
	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")
	var params []pathParam
	for i, segment := range segments {
		if !strings.HasPrefix(segment, "{") || !strings.HasSuffix(segment, "}") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(segment, "{"), "}")
		if name == "$" {
			continue
		}
		multi := strings.HasSuffix(name, "...")
		name = strings.TrimSuffix(name, "...")
		params = append(params, pathParam{name: name, segment: i, multi: multi})
	}
	return params
}

func setPathParams(r *http.Request, params []pathParam) {
	if r == nil || r.URL == nil || len(params) == 0 {
		return
	}
	segments := strings.Split(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/")
	for _, param := range params {
		if param.segment >= len(segments) {
			continue
		}
		value := segments[param.segment]
		if param.multi {
			value = strings.Join(segments[param.segment:], "/")
		}
		if decoded, err := url.PathUnescape(value); err == nil {
			value = decoded
		}
		r.SetPathValue(param.name, value)
	}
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
