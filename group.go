package zen

import (
	"net/http"
	"slices"
	"strings"
)

// Installer registers a bundle of routes on a router group. Install it before
// serving requests.
type Installer interface {
	Install(*RouterGroup)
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
// the current response writer and request without replacing them, and marks
// the response committed because the adapted handler owns all response writes.
func FromHTTPHandler(handler http.Handler) HandlerFunc {
	return func(c *Ctx) error {
		defer c.markCommitted()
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
	g.registerRoute(method, pattern, handlers)
}

// GET registers a handler for the GET method.
// The final element in handlers is the main handler; preceding elements are middleware.
func (g *RouterGroup) GET(path string, handlers ...HandlerFunc) {
	g.registerRoute("GET", path, handlers)
}

// POST registers a handler for the POST method.
func (g *RouterGroup) POST(path string, handlers ...HandlerFunc) {
	g.registerRoute("POST", path, handlers)
}

// PUT registers a handler for the PUT method.
func (g *RouterGroup) PUT(path string, handlers ...HandlerFunc) {
	g.registerRoute("PUT", path, handlers)
}

// DELETE registers a handler for the DELETE method.
func (g *RouterGroup) DELETE(path string, handlers ...HandlerFunc) {
	g.registerRoute("DELETE", path, handlers)
}

// PATCH registers a handler for the PATCH method.
func (g *RouterGroup) PATCH(path string, handlers ...HandlerFunc) {
	g.registerRoute("PATCH", path, handlers)
}

// HEAD registers a handler for the HEAD method.
func (g *RouterGroup) HEAD(path string, handlers ...HandlerFunc) {
	g.registerRoute("HEAD", path, handlers)
}

// OPTIONS registers a handler for the OPTIONS method.
func (g *RouterGroup) OPTIONS(path string, handlers ...HandlerFunc) {
	g.registerRoute("OPTIONS", path, handlers)
}

// joinRoutePath joins a group prefix and route path with exactly one slash
// boundary while preserving trailing slashes on the route path.
func joinRoutePath(prefix, path string) string {
	if path == "" {
		if prefix == "" {
			return "/"
		}
		return prefix
	}
	if strings.HasPrefix(path, "/") {
		return prefix + path
	}
	if prefix == "" {
		return "/" + path
	}
	return prefix + "/" + path
}

// registerRoute registers a route with the given method, path, and handlers.
func (g *RouterGroup) registerRoute(method, routePath string, handlers []HandlerFunc) {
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

	path := joinRoutePath(g.prefix, routePath)
	pattern := method + " " + path
	chain := make([]HandlerFunc, 0, len(middleware)+len(handlers))
	chain = append(chain, middleware...)
	chain = append(chain, handlers...)
	g.engine.router.addPattern(pattern, &routeEntry{chain: compileChain(chain)})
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
