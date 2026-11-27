// Package pprof installs Go's profiling endpoints on a zen router group.
package pprof

import (
	"net/http"
	netpprof "net/http/pprof"
	"strings"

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

// New creates a profiler with the given configuration. At most one Config may
// be passed; more than one is a misconfiguration and panics. Trailing slashes
// in Prefix are ignored so routes never contain "//".
func New(config ...Config) *Profiler {
	if len(config) > 1 {
		panic("pprof: New accepts at most one Config")
	}

	c := Config{}
	if len(config) > 0 {
		c = config[0]
	}

	prefix := strings.TrimRight(c.Prefix, "/")
	if prefix == "" {
		prefix = "/debug/pprof"
	}
	return &Profiler{prefix: prefix}
}

// Install mounts the profiling endpoints on g.
func (p *Profiler) Install(g *zen.RouterGroup) {
	prefix := p.prefix

	g.GET(prefix+"/", zen.FromHTTPHandler(http.HandlerFunc(netpprof.Index)))
	g.GET(prefix+"/cmdline", zen.FromHTTPHandler(http.HandlerFunc(netpprof.Cmdline)))
	g.GET(prefix+"/profile", zen.FromHTTPHandler(http.HandlerFunc(netpprof.Profile)))
	g.GET(prefix+"/symbol", zen.FromHTTPHandler(http.HandlerFunc(netpprof.Symbol)))
	g.GET(prefix+"/trace", zen.FromHTTPHandler(http.HandlerFunc(netpprof.Trace)))

	// Individual profiles are served by their dedicated pprof.Handler instead
	// of pprof.Index: Index resolves profile names by trimming a hardcoded
	// "/debug/pprof/" prefix from the request path, which breaks any custom
	// Prefix (the request would fall through to the HTML index page).
	for _, profile := range []string{"goroutine", "heap", "threadcreate", "block", "mutex", "allocs"} {
		g.GET(prefix+"/"+profile, zen.FromHTTPHandler(netpprof.Handler(profile)))
	}

	g.POST(prefix+"/symbol", zen.FromHTTPHandler(http.HandlerFunc(netpprof.Symbol)))
}
