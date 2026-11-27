// Package pprof installs Go's profiling endpoints on a zen router group.
package pprof

import (
	"net/http"
	netpprof "net/http/pprof"

	"github.com/Pavan-Silva/go-zen/v2"
)

// Config configures the prefix for profiling endpoints.
type Config struct {
	Prefix string // Base path for profiling endpoints (default "/debug/pprof").
}

// Profiler installs profiling endpoints on a router group.
type Profiler struct {
	prefix string
}

var _ zen.Installer = (*Profiler)(nil)

// New creates a profiler with the given configuration.
func New(config ...Config) *Profiler {
	c := Config{}
	if len(config) > 0 {
		c = config[0]
	}
	if c.Prefix == "" {
		c.Prefix = "/debug/pprof"
	}
	return &Profiler{prefix: c.Prefix}
}

// Install mounts the profiling endpoints on g.
func (p *Profiler) Install(g *zen.RouterGroup) {
	prefix := p.prefix

	g.GET(prefix+"/", wrapHandler(http.HandlerFunc(netpprof.Index)))
	g.GET(prefix+"/cmdline", wrapHandler(http.HandlerFunc(netpprof.Cmdline)))
	g.GET(prefix+"/profile", wrapHandler(http.HandlerFunc(netpprof.Profile)))
	g.GET(prefix+"/symbol", wrapHandler(http.HandlerFunc(netpprof.Symbol)))
	g.GET(prefix+"/trace", wrapHandler(http.HandlerFunc(netpprof.Trace)))

	// Individual profiles are served by their dedicated pprof.Handler instead
	// of pprof.Index: Index resolves profile names by trimming a hardcoded
	// "/debug/pprof/" prefix from the request path, which breaks any custom
	// Prefix (the request would fall through to the HTML index page).
	for _, profile := range []string{"goroutine", "heap", "threadcreate", "block", "mutex", "allocs"} {
		g.GET(prefix+"/"+profile, wrapHandler(netpprof.Handler(profile)))
	}

	g.POST(prefix+"/symbol", wrapHandler(http.HandlerFunc(netpprof.Symbol)))
}

// wrapHandler converts an http.Handler into a zen.HandlerFunc.
func wrapHandler(h http.Handler) zen.HandlerFunc {
	return func(c zen.Ctx) error {
		h.ServeHTTP(c.Response, c.Request)
		return nil
	}
}
