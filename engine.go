package zen

import (
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// Config holds server, lifecycle, request-size, client-address, and
// startup-output settings. Use DefaultConfig to obtain sensible defaults, then
// override fields as needed.
type Config struct {
	ReadTimeout         time.Duration
	WriteTimeout        time.Duration
	IdleTimeout         time.Duration
	ReadHeaderTimeout   time.Duration
	MaxHeaderBytes      int
	MaxRequestBodyBytes int64 // 0 leaves request bodies unlimited.
	ShutdownTimeout     time.Duration
	DisableBanner       bool // Suppress the startup banner; default false.
	// TrustedProxies lists IP addresses or CIDR ranges of reverse proxies you
	// control. Forwarding headers (X-Forwarded-For, X-Real-IP) are honored only
	// when the direct peer is within one of these ranges; empty trusts none.
	// Invalid entries panic in New.
	TrustedProxies []string
}

// DefaultConfig returns a Config with a 5s shutdown timeout.
func DefaultConfig() Config {
	return Config{ShutdownTimeout: 5 * time.Second}
}

// Engine is the application container. Configure routes, middleware,
// validators, and limits before serving requests.
type Engine struct {
	RouterGroup
	router             router
	globalChain        HandlerFunc
	server             *http.Server
	shutdownTimeout    time.Duration
	disableBanner      bool
	maxRequestBody     int64
	trustedProxies     []netip.Prefix
	validator          Validator
	JSONSerializer     JSONSerializer
	XMLSerializer      XMLSerializer
	JSONContentType    string // Default Content-Type for JSON responses.
	XMLContentType     string // Default Content-Type for XML responses.
	ProblemContentType string // Default Content-Type for problem details responses.
	MaxMultipartMemory int64

	// ErrorHandler, when set, handles errors returned by handlers and
	// engine-level errors (such as body-limit rejections). When nil, errors
	// are rendered through the configured JSON serializer and content type.
	// Configure before serving requests.
	ErrorHandler func(*Ctx, error)

	shutdownOnce  sync.Once
	shutdownErr   error
	shutdownHooks []func()
}

// New creates an Engine with the given listen address and optional custom Config.
func New(addr string, config ...Config) *Engine {
	if len(config) > 1 {
		panic("zen: New accepts at most one Config")
	}

	var cfg Config
	if len(config) > 0 {
		cfg = config[0]
	} else {
		cfg = DefaultConfig()
	}

	e := &Engine{
		shutdownTimeout:    cfg.ShutdownTimeout,
		disableBanner:      cfg.DisableBanner,
		maxRequestBody:     cfg.MaxRequestBodyBytes,
		trustedProxies:     parseTrustedProxies(cfg.TrustedProxies),
		JSONSerializer:     jsonSerializer{},
		XMLSerializer:      xmlSerializer{},
		JSONContentType:    contentTypeJSON,
		XMLContentType:     contentTypeXML,
		ProblemContentType: ContentTypeProblem,
		MaxMultipartMemory: defaultMultipartMemory,
	}

	e.validator = &defaultValidate{inst: newValidator()}

	if e.shutdownTimeout == 0 {
		e.shutdownTimeout = 5 * time.Second
	}

	e.RouterGroup = RouterGroup{prefix: "", engine: e, middleware: nil, root: true}

	e.server = &http.Server{
		Addr:              addr,
		Handler:           e,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		MaxHeaderBytes:    cfg.MaxHeaderBytes,
	}

	return e
}

// ServeHTTP implements http.Handler.
func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r == nil {
		e.handleError(w, nil, NewHTTPError(http.StatusBadRequest, "nil request"))
		return
	}

	c := acquireCtx()
	defer releaseCtx(c)
	c.Response = w
	c.Request = r
	c.engine = e
	e.installRequestBodyLimit(c)

	if e.globalChain == nil {
		// Bypass the global chain and dispatch with the context's own match.
		e.router.matchInto(r, &c.match, c.matchParams[:0])
		applyRouteMatchMetadata(r, &c.match)
		if err := e.dispatchMatched(c, &c.match); err != nil {
			_ = c.Fail(err)
		}
		return
	}

	e.router.matchInto(r, &c.match, c.matchParams[:0])
	applyRouteMatchMetadata(r, &c.match)
	if err := e.globalChain(c); err != nil {
		_ = c.Fail(err)
	}
}

// applyRouteMatchMetadata copies the routing match onto r. Matched routes set
// Request.Pattern and path values; redirects set or clear Request.Pattern;
// unmatched and method-not-allowed outcomes clear it; asterisk-form bad
// requests leave it untouched, matching ServeMux.
func applyRouteMatchMetadata(r *http.Request, m *routeMatch) {
	if r == nil {
		return
	}
	switch m.kind {
	case matchRoute:
		if m.route == nil {
			r.Pattern = ""
			return
		}
		r.Pattern = m.route.pattern
		for i, name := range m.route.wildcards {
			if i >= len(m.params) {
				break
			}
			r.SetPathValue(name, m.params[i])
		}
	case matchRedirect:
		r.Pattern = m.redirectPattern
	case matchNotFound, matchMethodNotAllowed:
		r.Pattern = ""
	case matchBadRequest:
		// ServeMux rejects asterisk-form requests before matching, so it
		// leaves Request.Pattern untouched.
	}
}

// dispatch runs the request stored on the shared Ctx state after root
// middleware has had a chance to wrap it.
func (e *Engine) dispatch(c *Ctx) error {
	return e.dispatchMatched(c, &c.match)
}

// dispatchMatched rejects declared oversized bodies, then runs the matched
// route chain or writes the router outcome. Streaming bodies were already
// wrapped by installRequestBodyLimit before the middleware chain ran.
func (e *Engine) dispatchMatched(c *Ctx, m *routeMatch) error {
	if e.declaredBodyTooLarge(c) {
		return entityTooLargeError()
	}
	if m.kind == matchRoute && m.route != nil && m.route.chain != nil {
		return m.route.chain(c)
	}
	return writeRouteOutcome(c, m)
}

// declaredBodyTooLarge reports whether the request declares a body over the
// configured limit.
func (e *Engine) declaredBodyTooLarge(c *Ctx) bool {
	return e.maxRequestBody > 0 && c.Request != nil && c.Request.ContentLength > e.maxRequestBody
}

// installRequestBodyLimit wraps the request body with http.MaxBytesReader
// before any middleware runs, so global middleware cannot read past the limit.
// A non-positive limit leaves request bodies unlimited.
func (e *Engine) installRequestBodyLimit(c *Ctx) {
	if e.maxRequestBody <= 0 || c.Request == nil || c.Request.Body == nil {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Response, c.Request.Body, e.maxRequestBody)
}

// checkRequestBodyLimit rejects requests that declare an oversized body and
// wraps the body for streaming reads.
func (e *Engine) checkRequestBodyLimit(c *Ctx) error {
	if e.declaredBodyTooLarge(c) {
		return entityTooLargeError()
	}
	e.installRequestBodyLimit(c)
	return nil
}

// writeRouteOutcome writes ServeMux-compatible responses for requests that did
// not select a route and marks the response committed so errors are not
// rendered over the outcome.
func writeRouteOutcome(c *Ctx, m *routeMatch) error {
	switch m.kind {
	case matchMethodNotAllowed:
		c.Response.Header().Set("Allow", m.allow)
		http.Error(c.Response, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
	case matchRedirect:
		http.Redirect(c.Response, c.Request, m.redirectURL, http.StatusTemporaryRedirect)
	case matchBadRequest:
		if c.Request != nil && c.Request.ProtoAtLeast(1, 1) {
			c.Response.Header().Set("Connection", "close")
		}
		c.Response.WriteHeader(http.StatusBadRequest)
	default:
		http.NotFound(c.Response, c.Request)
	}
	c.markCommitted()
	return nil
}

// rebuildGlobalChain compiles root middleware around dispatch. It leaves the
// chain nil when no root middleware is registered.
func (e *Engine) rebuildGlobalChain() {
	if len(e.RouterGroup.middleware) == 0 {
		e.globalChain = nil
		return
	}
	chain := make([]HandlerFunc, 0, len(e.RouterGroup.middleware)+1)
	chain = append(chain, e.RouterGroup.middleware...)
	chain = append(chain, e.dispatch)
	e.globalChain = compileChain(chain)
}
