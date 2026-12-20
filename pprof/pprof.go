// Package pprof installs Go's profiling endpoints on a zen router group.
package pprof

import (
	"net/http"
	netpprof "net/http/pprof"
	"path"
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
// be passed; more than one is a misconfiguration and panics. Prefix is cleaned
// to a single leading slash with no "." or ".." segments or trailing slash, so
// routes never contain "//".
func New(config ...Config) *Profiler {
	if len(config) > 1 {
		panic("pprof: New accepts at most one Config")
	}

	c := Config{}
	if len(config) > 0 {
		c = config[0]
	}

	prefix := ""
	if c.Prefix != "" {
		prefix = path.Clean("/" + strings.TrimLeft(c.Prefix, "/"))
		if prefix == "/" {
			prefix = ""
		}
	}
	if prefix == "" {
		prefix = "/debug/pprof"
	}
	return &Profiler{prefix: prefix}
}

// Install mounts the profiling endpoints on g.
func (p *Profiler) Install(g *zen.RouterGroup) {
	prefix := p.prefix
	mount := func(path string, handler http.Handler) {
		g.GET(path, zen.FromHTTPHandler(handler))
	}

	mount(prefix+"/", http.HandlerFunc(netpprof.Index))
	mount(prefix+"/cmdline", http.HandlerFunc(netpprof.Cmdline))
	mount(prefix+"/profile", http.HandlerFunc(netpprof.Profile))
	mount(prefix+"/symbol", http.HandlerFunc(netpprof.Symbol))
	mount(prefix+"/trace", http.HandlerFunc(netpprof.Trace))

	// Individual profiles are served by their dedicated pprof.Handler instead
	// of pprof.Index: Index resolves profile names by trimming a hardcoded
	// "/debug/pprof/" prefix from the request path, which breaks any custom
	// Prefix (the request would fall through to the HTML index page).
	for _, profile := range []string{"goroutine", "goroutineleak", "heap", "threadcreate", "block", "mutex", "allocs"} {
		mount(prefix+"/"+profile, netpprof.Handler(profile))
	}

	g.POST(prefix+"/symbol", zen.FromHTTPHandler(http.HandlerFunc(netpprof.Symbol)))
}
