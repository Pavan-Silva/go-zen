package zen

import (
	"context"
	"net/http"
	"strings"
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
	g.middleware = append(g.middleware, middleware...)
	if g.engine != nil && g.prefix == "" {
		// Root-group middleware also feeds the 404/405/TSR chains.
		g.engine.rebuildNoRouteChains()
	}
}

// Group creates a child group with an additional path prefix and optional middleware.
// The child group inherits all parent middleware and appends the new middleware after it.
func (g *RouterGroup) Group(prefix string, middleware ...HandlerFunc) *RouterGroup {
	combined := make([]HandlerFunc, 0, len(g.middleware)+len(middleware))
	combined = append(combined, g.middleware...)
	combined = append(combined, middleware...)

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
		req := c.Request.WithContext(context.WithValue(c.Request.Context(), zenCtxKey{}, c))
		handler.ServeHTTP(c.Response, req)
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

	chain := make([]HandlerFunc, 0, len(g.middleware)+len(routeMiddleware)+1)
	chain = append(chain, g.middleware...)
	chain = append(chain, routeMiddleware...)
	chain = append(chain, handler)

	path := normalizeRoutePath(fullPath)
	if _, exists := g.engine.mirrorPaths[path]; !exists {
		g.engine.mirror.Handle(path, http.NotFoundHandler())
		g.engine.mirrorPaths[path] = struct{}{}
	}

	pattern := method + " " + path
	g.engine.router.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state, _ := r.Context().Value(requestStateKey{}).(*requestState)
		if state == nil || state.c == nil {
			c := &Ctx{}
			c.reset(w, r, g.engine)
			_ = compileChain(chain)(c)
			return
		}
		c := state.c
		c.reset(w, r, g.engine)
		*state.err = compileChain(chain)(c)
	}))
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
