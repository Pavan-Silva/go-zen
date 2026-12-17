package zen

import (
	"net/http"
	"sync"
	"time"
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
