package zen

import (
	"net/http"
	"strings"
)

type routeKind uint8

const (
	routeKindMatched routeKind = iota
	routeKindNoRoute
	routeKindNoMethod
	routeKindTSR
)

// classify uses the real mux for method matching and a method-less mirror mux
// to answer "does any route exist for this path?" without running user code.
// That answer separates 404 (no path) from 405 (path exists, method differs)
// and lets zen keep its bidirectional trailing-slash redirects.
func (e *Engine) classify(r *http.Request, probe *probeWriter) (routeKind, string) {
	_, mirrorPattern := e.mirror.Handler(r)
	if mirrorPattern == "" {
		// ServeMux only redirects in one direction for subtree patterns;
		// check the toggled path to keep zen's bidirectional 301 behavior.
		if alt := toggleTrailingSlash(r.URL.Path); alt != "" {
			altReq := new(http.Request)
			*altReq = *r
			urlCopy := *r.URL
			urlCopy.Path = alt
			urlCopy.RawPath = ""
			altReq.URL = &urlCopy
			if h, pattern := e.mirror.Handler(altReq); pattern != "" {
				probe.reset()
				h.ServeHTTP(probe, altReq)
				if probe.status != http.StatusMovedPermanently {
					return routeKindTSR, ""
				}
			}
		}
		return routeKindNoRoute, ""
	}

	routerHandler, pattern := e.router.Handler(r)
	if pattern != "" {
		return routeKindMatched, ""
	}

	// The path exists in the mirror but the real mux rejected the method.
	// Probe the synthetic 405 handler to recover the Allow header.
	probe.reset()
	routerHandler.ServeHTTP(probe, r)
	if probe.status == http.StatusMethodNotAllowed {
		return routeKindNoMethod, probe.header.Get("Allow")
	}
	return routeKindNoRoute, ""
}

// toggleTrailingSlash returns path with its trailing slash toggled.
func toggleTrailingSlash(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasSuffix(path, "/") {
		return strings.TrimSuffix(path, "/")
	}
	return path + "/"
}

// pathParamNames extracts wildcard names from the pattern ServeMux recorded on
// the matched request (for example: "GET /users/{id}").
func pathParamNames(pattern string) []string {
	_, path, _ := strings.Cut(pattern, " ")
	var names []string
	for {
		start := strings.IndexByte(path, '{')
		if start < 0 {
			return names
		}
		end := strings.IndexByte(path[start:], '}')
		if end < 0 {
			return names
		}
		name := path[start+1 : start+end]
		path = path[start+end+1:]
		name, _ = strings.CutSuffix(name, "...")
		if name != "" && name != "$" {
			names = append(names, name)
		}
	}
}
