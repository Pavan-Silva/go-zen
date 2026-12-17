package zen

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Pavan-Silva/go-zen/v2/internal/log"
	"github.com/Pavan-Silva/go-zen/v2/internal/system"
	"github.com/go-playground/validator/v10"
)

// Config holds server, lifecycle, request-size, and startup-output settings.
// Use DefaultConfig to obtain sensible defaults, then override fields as needed.
type Config struct {
	ReadTimeout         time.Duration
	WriteTimeout        time.Duration
	IdleTimeout         time.Duration
	ReadHeaderTimeout   time.Duration
	MaxHeaderBytes      int
	MaxRequestBodyBytes int64 // 0 leaves request bodies unlimited.
	ShutdownTimeout     time.Duration
	DisableBanner       bool // Suppress the startup banner; default false.
}

// DefaultConfig returns a Config with a 5s shutdown timeout.
func DefaultConfig() Config {
	return Config{ShutdownTimeout: 5 * time.Second}
}

// Engine is the application container. Configure routes, middleware,
// validators, and limits before serving requests.
type Engine struct {
	RouterGroup
	router             *http.ServeMux
	routes             []routeRegistration
	globalChain        HandlerFunc
	server             *http.Server
	shutdownTimeout    time.Duration
	disableBanner      bool
	maxRequestBody     int64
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
	ErrorHandler func(Ctx, error)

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
		router:             http.NewServeMux(),
		shutdownTimeout:    cfg.ShutdownTimeout,
		disableBanner:      cfg.DisableBanner,
		maxRequestBody:     cfg.MaxRequestBodyBytes,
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
	e.rebuildGlobalChain()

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

	if len(e.RouterGroup.middleware) == 0 {
		if e.maxRequestBody > 0 {
			if r.ContentLength > e.maxRequestBody {
				e.handleError(w, r, entityTooLargeError())
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, e.maxRequestBody)
			}
		}
		e.router.ServeHTTP(w, r)
		return
	}

	handler, _ := e.router.Handler(r)
	c := Ctx{Response: w, Request: r, engine: e, state: acquireCtxState(), fallback: handler}
	defer releaseCtxState(c.state)
	if route, ok := handler.(*handlerAdapter); ok {
		setPathParams(r, route.params)
		if err := route.chain(c); err != nil {
			_ = c.Fail(err)
		}
		return
	}
	if err := e.globalChain(c); err != nil {
		_ = c.Fail(err)
	}
}

func (e *Engine) checkRequestBody(c Ctx) error {
	if c.Request == nil {
		return c.Next()
	}
	if c.Request.ContentLength > e.maxRequestBody {
		return entityTooLargeError()
	}
	if c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(c.Response, c.Request.Body, e.maxRequestBody)
	}
	return c.Next()
}

func (e *Engine) serveFallback(c Ctx) error {
	c.fallback.ServeHTTP(c.Response, c.Request)
	return nil
}

func (e *Engine) rebuildGlobalChain() {
	chain := make([]HandlerFunc, 0, len(e.RouterGroup.middleware)+2)
	chain = append(chain, e.RouterGroup.middleware...)
	if e.maxRequestBody > 0 {
		chain = append(chain, e.checkRequestBody)
	}
	chain = append(chain, e.serveFallback)
	e.globalChain = compileChain(chain)
}

func (e *Engine) rebuildRouter() {
	router := http.NewServeMux()
	for _, route := range e.routes {
		router.Handle(route.pattern, e.newRouteAdapter(route))
	}
	e.router = router
}

// handleError writes a single consistent error response for errors returned by
// handlers or engine-level checks.
func (e *Engine) handleError(w http.ResponseWriter, r *http.Request, err error) {
	state := acquireCtxState()
	defer releaseCtxState(state)

	c := Ctx{Response: w, Request: r, engine: e, state: state}
	e.renderError(&c, err)
}

// renderError writes err using the response and request currently held by c.
// It is called through Ctx.Fail so middleware wrappers see the error response.
func (e *Engine) renderError(c *Ctx, err error) {
	if e.ErrorHandler != nil {
		e.ErrorHandler(*c, err)
		return
	}

	method, path := "", ""
	if c.Request != nil {
		method = c.Request.Method
		if c.Request.URL != nil {
			path = c.Request.URL.Path
		}
	}

	explicit, explicitError := errors.AsType[*HTTPError](err)
	httpErr := explicit
	if httpErr == nil {
		httpErr = NewHTTPError(http.StatusInternalServerError, err.Error())
	}
	if !explicitError && isBodyTooLarge(err) {
		httpErr = entityTooLargeError()
	}

	status, message, data := httpErr.Status, httpErr.Message, httpErr.Data
	invalidStatus := status < 400
	if invalidStatus {
		status = http.StatusInternalServerError
	}

	if status >= 500 && status < 600 {
		log.Error("HTTP handler error: method=%s path=%s error=%v", method, path, err)
		if !explicitError || invalidStatus {
			message = http.StatusText(http.StatusInternalServerError)
		}
	}

	problem := ProblemDetails{
		Type:     problemTypeDefault,
		Title:    titleForStatus(status),
		Status:   status,
		Detail:   message,
		Instance: path,
	}
	if explicitError && !invalidStatus {
		if httpErr.Type != "" {
			problem.Type = httpErr.Type
		}
		if httpErr.Title != "" {
			problem.Title = httpErr.Title
		}
		problem.Data = data
		problem.Errors = httpErr.Errors
	}

	if renderErr := c.writeProblem(problem); renderErr != nil {
		log.Error("HTTP error response failed: method=%s path=%s error=%v", method, path, renderErr)
		if c.state == nil || !c.state.committed {
			c.writeProblemFallback(problem)
		}
	}
}

// File serves a single file at the given path pattern via http.ServeFile.
func (e *Engine) File(pattern, filePath string) {
	e.GET(pattern, FromHTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filePath)
	})))
}

// Static serves static files from the given OS directory under the specified path prefix.
func (e *Engine) Static(prefix, root string) {
	e.staticFS(prefix, http.Dir(root))
}

// StaticFS serves static files from any fs.FS under the specified path prefix.
func (e *Engine) StaticFS(prefix string, filesystem fs.FS) {
	e.staticFS(prefix, http.FS(filesystem))
}

// Internal unified handler for asset serving mapping.
func (e *Engine) staticFS(prefix string, filesystem http.FileSystem) {
	prefix = strings.TrimSuffix(prefix, "/")
	if prefix == "" {
		prefix = "/"
	}

	fsHandler := http.StripPrefix(prefix, http.FileServer(filesystem))

	handler := FromHTTPHandler(fsHandler)
	// ServeMux routes HEAD requests to GET patterns (Go 1.22+), so no separate
	// HEAD registration is needed. Omitting them also keeps more specific GET
	// routes registered by the user unambiguous.
	// ServeMux's trailing "{any...}" also matches the bare prefix, so index
	// files at the root are served without a separate "/" registration.
	if prefix == "/" {
		e.GET("/{any...}", handler)
	} else {
		e.GET(prefix, handler)
		e.GET(prefix+"/{any...}", handler)
	}
}

// --- Engine validation config ---

// SetValidator sets a custom validator for request validation on this engine.
// Pass nil to disable validation entirely. Call before serving requests.
func (e *Engine) SetValidator(v Validator) {
	e.validator = v
}

// Validate runs struct validation on dest using the engine's configured validator.
// Returns nil if no validator is set.
func (e *Engine) Validate(dest any) error {
	if e.validator == nil {
		return nil
	}

	return e.validator.Validate(dest)
}

// DefaultValidator returns the underlying go-playground/validator/v10 instance
// when using the default built-in validator, or nil if the validator is custom
// or disabled.
// Use this to register custom validation tags:
//
//	e.DefaultValidator().RegisterValidation("is-even", func(fl validator.FieldLevel) bool {
//	    return fl.Field().Int()%2 == 0
//	})
func (e *Engine) DefaultValidator() *validator.Validate {
	if dv, ok := e.validator.(*defaultValidate); ok {
		return dv.inst
	}

	return nil
}

// Run starts the HTTP server and blocks until a shutdown signal is received.
// It returns startup listen errors; a graceful shutdown (including one
// triggered by an external Shutdown call) returns nil. Run is single-use after
// Shutdown: a server that has been shut down cannot listen again, so create a
// new Engine to restart.
func (e *Engine) Run() error {
	return e.runServer(e.server.ListenAndServe, false)
}

// RunTLS starts the HTTPS server with the given certificate and key files and
// blocks until a shutdown signal is received. It returns startup listen errors;
// a graceful shutdown returns nil. Like Run, RunTLS is single-use after Shutdown.
func (e *Engine) RunTLS(certFile, keyFile string) error {
	return e.runServer(func() error {
		return e.server.ListenAndServeTLS(certFile, keyFile)
	}, true)
}

// OnShutdown registers best-effort hooks that run when the engine shuts down:
// after the server stops accepting connections and in-flight requests have
// drained. Hooks run synchronously in registration order on the goroutine
// performing shutdown, and only when Shutdown returns nil. If Shutdown fails
// (for example, on a context deadline), hooks are skipped and never retried:
// callers must handle cleanup themselves. Register hooks before starting the
// server; hooks must not call Shutdown themselves.
func (e *Engine) OnShutdown(hooks ...func()) {
	e.shutdownHooks = append(e.shutdownHooks, hooks...)
}

// Shutdown gracefully stops the server without interrupting active requests.
// It blocks until connections are idle or ctx expires. The shutdown runs exactly
// once: later calls return the first call's error without running hooks again.
// OnShutdown hooks run only when the first call returns nil; a context timeout
// leaves the server in shutdown state, skips the hooks, and returns the error so
// the caller can decide how to handle it. A server that has been shut down
// cannot be restarted; create a new Engine instead.
func (e *Engine) Shutdown(ctx context.Context) error {
	e.shutdownOnce.Do(func() {
		e.shutdownErr = e.server.Shutdown(ctx)
		if e.shutdownErr == nil {
			for _, hook := range e.shutdownHooks {
				hook()
			}
		}
	})
	return e.shutdownErr
}

// Internal execution runner for handling system interrupts and process execution loops.
// It returns startup listen errors to the Run/RunTLS caller.
func (e *Engine) runServer(listen func() error, secure bool) error {
	if !e.disableBanner {
		fmt.Print(system.Banner(e.server.Addr, secure))
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- listen()
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)

	var listenErr error
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			listenErr = err
		}
	case <-quit:
	}

	// No-op when Shutdown was already called externally; the sync.Once also
	// guarantees shutdown (and its hooks) run at most once on startup failures
	// and signal-driven exits alike.
	e.shutdownWithTimeout()
	return listenErr
}

// shutdownWithTimeout applies the configured shutdown deadline when Run drives
// the shutdown; explicit Shutdown callers supply their own context.
func (e *Engine) shutdownWithTimeout() {
	ctx, cancel := context.WithTimeout(context.Background(), e.shutdownTimeout)
	defer cancel()

	if err := e.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("Server shutdown error: %v", err)
	}
}
