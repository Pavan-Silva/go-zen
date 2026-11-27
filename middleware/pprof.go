package middleware

import (
	"net/http"
	"net/http/pprof"

	"github.com/Pavan-Silva/go-zen/v2"
)

// PprofConfig configures the prefix for profiling endpoints.
type PprofConfig struct {
	Prefix string // Base path for profiling endpoints (default "/debug/pprof").
}

// Pprof installs Go's profiling endpoints on a router group.
type Pprof struct {
	prefix string
}

var _ zen.Installer = (*Pprof)(nil)

// NewPprof creates a pprof installer with the given configuration.
func NewPprof(config ...PprofConfig) *Pprof {
	c := PprofConfig{}
	if len(config) > 0 {
		c = config[0]
	}
	if c.Prefix == "" {
		c.Prefix = "/debug/pprof"
	}
	return &Pprof{prefix: c.Prefix}
}

// Install mounts the profiling endpoints on g.
func (p *Pprof) Install(g *zen.RouterGroup) {
	prefix := p.prefix

	g.GET(prefix+"/", wrapHandler(http.HandlerFunc(pprof.Index)))
	g.GET(prefix+"/cmdline", wrapHandler(http.HandlerFunc(pprof.Cmdline)))
	g.GET(prefix+"/profile", wrapHandler(http.HandlerFunc(pprof.Profile)))
	g.GET(prefix+"/symbol", wrapHandler(http.HandlerFunc(pprof.Symbol)))
	g.GET(prefix+"/trace", wrapHandler(http.HandlerFunc(pprof.Trace)))

	// Individual profiles are served by their dedicated pprof.Handler instead
	// of pprof.Index: Index resolves profile names by trimming a hardcoded
	// "/debug/pprof/" prefix from the request path, which breaks any custom
	// Prefix (the request would fall through to the HTML index page).
	for _, profile := range []string{"goroutine", "heap", "threadcreate", "block", "mutex", "allocs"} {
		g.GET(prefix+"/"+profile, wrapHandler(pprof.Handler(profile)))
	}

	g.POST(prefix+"/symbol", wrapHandler(http.HandlerFunc(pprof.Symbol)))
}

// wrapHandler converts an http.Handler into a zen.HandlerFunc.
func wrapHandler(h http.Handler) zen.HandlerFunc {
	return func(c zen.Ctx) error {
		h.ServeHTTP(c.Response, c.Request)
		return nil
	}
}
