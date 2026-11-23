package zen

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Pavan-Silva/go-zen/v2/internal/log"
	"github.com/Pavan-Silva/go-zen/v2/internal/system"
	"github.com/go-playground/validator/v10"
)

// Config holds server-level timeout and header size settings.
// Use DefaultConfig to obtain sensible defaults, then override fields as needed.
type Config struct {
	ReadTimeout         time.Duration
	WriteTimeout        time.Duration
	IdleTimeout         time.Duration
	ReadHeaderTimeout   time.Duration
	MaxHeaderBytes      int
	MaxRequestBodyBytes int64 // 0 leaves request bodies unlimited.
	ShutdownTimeout     time.Duration
}

// DefaultConfig returns a Config with standard timeout and buffer values.
// Timeouts and MaxHeaderBytes default to 0 to bypass the Go standard library's
// tracking loops, matching raw net/http performance baselines.
func DefaultConfig() Config {
	return Config{ShutdownTimeout: 5 * time.Second}
}

// Engine is the top-level application container. It embeds a root RouterGroup
// and owns an http.ServeMux and the http.Server.
type Engine struct {
	RouterGroup
	router             *http.ServeMux
	mirror             *http.ServeMux
	mirrorPaths        map[string]struct{}
	mu                 sync.RWMutex // guards mutable config: chains, overrides, validator, mirrorPaths
	pool               sync.Pool
	writerPool         sync.Pool
	probePool          sync.Pool
	server             *http.Server
	shutdownTimeout    time.Duration
	maxRequestBody     int64
	validator          Validator
	autoValidate       bool
	JSONSerializer     JSONSerializer
	XMLSerializer      XMLSerializer
	MaxMultipartMemory int64
	noRoute            []HandlerFunc
	noMethod           []HandlerFunc
	noRouteChain       HandlerFunc
	noMethodChain      HandlerFunc
	tsrChain           HandlerFunc
}

// New creates an Engine with the given listen address and optional custom Config.
func New(addr string, config ...Config) *Engine {
	var cfg Config
	if len(config) > 0 {
		cfg = config[0]
	} else {
		cfg = DefaultConfig()
	}

	e := &Engine{
		router:             http.NewServeMux(),
		mirror:             http.NewServeMux(),
		mirrorPaths:        make(map[string]struct{}),
		shutdownTimeout:    cfg.ShutdownTimeout,
		maxRequestBody:     cfg.MaxRequestBodyBytes,
		JSONSerializer:     jsonSerializer{},
		XMLSerializer:      xmlSerializer{},
		MaxMultipartMemory: defaultMultipartMemory,
	}

	e.validator = &defaultValidate{inst: newValidator()}

	if e.shutdownTimeout == 0 {
		e.shutdownTimeout = 5 * time.Second
	}

	e.pool.New = func() any { return &Ctx{store: make(map[string]any, 8)} }
	e.writerPool.New = func() any { return &trackedWriter{} }
	e.probePool.New = func() any { return newProbeWriter() }
	e.RouterGroup = RouterGroup{prefix: "", engine: e, middleware: nil}
	e.rebuildNoRouteChains()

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

// ServeHTTP implements http.Handler using net/http.ServeMux.
func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v := e.pool.Get()
	c, ok := v.(*Ctx)
	if !ok {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	tw := e.writerPool.Get().(*trackedWriter)
	tw.reset(w)
	probe := e.probePool.Get().(*probeWriter)

	var handlerErr error
	state := &requestState{c: c, err: &handlerErr}
	req := r.WithContext(context.WithValue(r.Context(), requestStateKey{}, state))
	req = req.WithContext(context.WithValue(req.Context(), zenCtxKey{}, c))

	defer func() {
		// Request copies own MultipartForm; net/http only cleans the original.
		if req.MultipartForm != nil {
			req.MultipartForm.RemoveAll()
		}
		c.reset(nil, nil, nil)
		e.pool.Put(c)
		probe.reset()
		e.probePool.Put(probe)
		tw.reset(nil)
		e.writerPool.Put(tw)
	}()

	e.mu.RLock()
	noRouteChain := e.noRouteChain
	noMethodChain := e.noMethodChain
	tsrChain := e.tsrChain
	e.mu.RUnlock()

	if e.maxRequestBody > 0 && req.ContentLength > e.maxRequestBody {
		handlerErr = &HTTPError{Status: http.StatusRequestEntityTooLarge, Message: http.StatusText(http.StatusRequestEntityTooLarge)}
	} else {
		if e.maxRequestBody > 0 && req.Body != nil {
			// Pass the original writer so net/http's request-too-large signal
			// reaches the server (trackedWriter does not forward it).
			req.Body = http.MaxBytesReader(w, req.Body, e.maxRequestBody)
		}

		kind, allow := e.classify(req, probe)
		switch kind {
		case routeKindNoRoute:
			c.reset(tw, req, e)
			handlerErr = noRouteChain(c)
		case routeKindNoMethod:
			c.reset(tw, req, e)
			tw.Header().Set("Allow", allow)
			handlerErr = noMethodChain(c)
		case routeKindTSR:
			c.reset(tw, req, e)
			handlerErr = tsrChain(c)
		default:
			e.router.ServeHTTP(tw, req)
		}
	}

	if handlerErr != nil {
		e.handleError(tw, req, handlerErr)
	}
}

// handleError writes a single consistent error response for errors returned by
// handlers. Responses already committed are not overwritten.
func (e *Engine) handleError(w *trackedWriter, r *http.Request, err error) {
	if w.committed {
		log.Error("HTTP handler error after response started: method=%s path=%s error=%v", r.Method, r.URL.Path, err)
		return
	}

	httpErr := NewHTTPError(err)
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		httpErr = &HTTPError{Status: http.StatusRequestEntityTooLarge, Message: http.StatusText(http.StatusRequestEntityTooLarge)}
	}
	// Copy before adjusting so reused/sentinel HTTPError values are never mutated.
	response := *httpErr
	if response.Status < 400 {
		response.Status = http.StatusInternalServerError
	}
	if response.Status >= 500 && response.Status < 600 {
		log.Error("HTTP handler error: method=%s path=%s error=%v", r.Method, r.URL.Path, err)
		response.Message = http.StatusText(http.StatusInternalServerError)
	}
	c := &Ctx{Response: w, Request: r, engine: e}
	if err := c.JSON(response.Status, &response); err != nil {
		log.Error("HTTP error response failed: method=%s path=%s error=%v", r.Method, r.URL.Path, err)
	}
}

// NoRoute registers handlers that run when no route matches the request.
// They replace the default 404 response and run after the root middleware
// chain. Handlers are responsible for writing the response.
func (e *Engine) NoRoute(handlers ...HandlerFunc) {
	if len(handlers) == 0 {
		panic("zen: NoRoute requires at least one handler")
	}
	e.mu.Lock()
	e.noRoute = handlers
	e.rebuildNoRouteChainsLocked()
	e.mu.Unlock()
}

// NoMethod registers handlers that run when a path matches but the request
// method does not. They replace the default 405 response and run after the
// root middleware chain. The Allow header is set before they run.
func (e *Engine) NoMethod(handlers ...HandlerFunc) {
	if len(handlers) == 0 {
		panic("zen: NoMethod requires at least one handler")
	}
	e.mu.Lock()
	e.noMethod = handlers
	e.rebuildNoRouteChainsLocked()
	e.mu.Unlock()
}

// rebuildNoRouteChains compiles the 404, 405, and trailing-slash-redirect
// handler chains from the current root middleware and any NoRoute/NoMethod
// overrides. Called whenever the root middleware list or overrides change.
func (e *Engine) rebuildNoRouteChains() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rebuildNoRouteChainsLocked()
}

// rebuildNoRouteChainsLocked is the lock-free implementation of
// rebuildNoRouteChains. Callers must hold e.mu for writing.
func (e *Engine) rebuildNoRouteChainsLocked() {
	base := e.RouterGroup.middleware

	default404 := func(c *Ctx) error {
		c.Response.WriteHeader(http.StatusNotFound)
		_, _ = c.Response.Write([]byte("404 page not found\n"))
		return nil
	}
	default405 := func(c *Ctx) error {
		c.Response.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = c.Response.Write([]byte("405 method not allowed\n"))
		return nil
	}
	defaultTSR := func(c *Ctx) error {
		u := *c.Request.URL // copy so the request URL is not mutated
		path := u.Path
		if len(path) == 0 {
			path = "/"
		} else if path[len(path)-1] == '/' {
			path = path[:len(path)-1]
		} else {
			path = path + "/"
		}
		u.Path = path
		u.RawPath = "" // no longer matches the toggled path
		return c.Redirect(http.StatusMovedPermanently, u.String())
	}

	e.noRouteChain = compileChainWithFallback(base, e.noRoute, default404)
	e.noMethodChain = compileChainWithFallback(base, e.noMethod, default405)
	e.tsrChain = compileChainWithFallback(base, nil, defaultTSR)
}

// compileChainWithFallback compiles a chain of root middleware plus optional
// override handlers. When no override handlers are provided, the fallback
// handler (the default 404/405/redirect) is appended as the terminal element.
func compileChainWithFallback(base, extra []HandlerFunc, fallback HandlerFunc) HandlerFunc {
	chain := slices.Concat(base, extra)
	if len(extra) == 0 {
		chain = append(chain, fallback)
	}
	return compileChain(chain)
}

// File serves a single file at the given path pattern via http.ServeFile.
func (e *Engine) File(pattern, filePath string) {
	e.HandleRaw("GET "+pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filePath)
	}))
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

	if prefix == "/" {
		e.HandleRaw("GET /{any...}", fsHandler)
		e.HandleRaw("HEAD /{any...}", fsHandler)
	} else {
		e.HandleRaw("GET "+prefix, fsHandler)
		e.HandleRaw("HEAD "+prefix, fsHandler)
		e.HandleRaw("GET "+prefix+"/{any...}", fsHandler)
		e.HandleRaw("HEAD "+prefix+"/{any...}", fsHandler)
	}
}

// --- Engine validation config ---

// SetValidator sets a custom validator for request validation on this engine.
// Pass nil to disable validation entirely.
func (e *Engine) SetValidator(v Validator) {
	e.mu.Lock()
	e.validator = v
	e.mu.Unlock()
}

// EnableAutoValidation enables automatic Validate() calls after
// BindJSON and BindXML for this engine.
func (e *Engine) EnableAutoValidation() {
	e.mu.Lock()
	e.autoValidate = true
	e.mu.Unlock()
}

// Validate runs struct validation on dest using the engine's configured validator.
// Returns nil if no validator is set (validation is opt-in).
func (e *Engine) Validate(dest any) error {
	e.mu.RLock()
	v := e.validator
	e.mu.RUnlock()
	if v == nil {
		return nil
	}
	return v.Validate(dest)
}

// DefaultValidator returns the underlying go-playground/validator/v10 instance
// when using the default built-in validator, or nil if a custom validator is set.
// Use this to register custom validation tags:
//
//	e.DefaultValidator().RegisterValidation("is-even", func(fl validator.FieldLevel) bool {
//	    return fl.Field().Int()%2 == 0
//	})
func (e *Engine) DefaultValidator() *validator.Validate {
	e.mu.RLock()
	v := e.validator
	e.mu.RUnlock()
	if dv, ok := v.(*defaultValidate); ok {
		return dv.inst
	}
	return nil
}

// Run starts the HTTP server and blocks until a shutdown signal is received.
func (e *Engine) Run() {
	e.runServer(e.server.ListenAndServe, false)
}

// RunTLS starts the HTTPS server with the given certificate and key files,
// and blocks until a shutdown signal is received.
func (e *Engine) RunTLS(certFile, keyFile string) {
	e.runServer(func() error {
		return e.server.ListenAndServeTLS(certFile, keyFile)
	}, true)
}

// Internal execution runner for handling system interrupts and process execution loops.
func (e *Engine) runServer(listen func() error, secure bool) {
	fmt.Print(system.Banner(e.server.Addr, secure))

	errCh := make(chan error, 1)
	go func() {
		errCh <- listen()
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("Server error: %v", err)
		}
		return
	case <-quit:
	}

	e.gracefulShutdown()
}

// gracefulShutdown shuts down the HTTP server with the configured timeout.
// Called after a signal is received by runServer.
func (e *Engine) gracefulShutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), e.shutdownTimeout)
	defer cancel()

	if err := e.server.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("Server shutdown error: %v", err)
	}
}
