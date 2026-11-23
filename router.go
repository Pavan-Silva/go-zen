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

// classify uses ServeMux directly. A non-empty pattern is a real match (or a
// ServeMux-managed redirect with a matched pattern). An empty pattern means a
// synthetic 404/405 handler or a path-cleaning redirect for a leaf route; we
// probe that handler's status to tell them apart without running user code.
func (e *Engine) classify(r *http.Request, probe *probeWriter) (routeKind, string) {
	h, pattern := e.router.Handler(r)
	if pattern != "" {
		return routeKindMatched, ""
	}

	probe.reset()
	h.ServeHTTP(probe, r)
	switch probe.status {
	case http.StatusMethodNotAllowed:
		return routeKindNoMethod, probe.header.Get("Allow")
	case http.StatusMovedPermanently, http.StatusTemporaryRedirect:
		// ServeMux's own path-cleaning redirect for a leaf route.
		return routeKindMatched, ""
	}

	// ServeMux only redirects one way for subtree patterns; check the toggled
	// path to keep zen's bidirectional trailing-slash behavior.
	if alt := toggleTrailingSlash(r.URL.Path); alt != "" {
		altReq := new(http.Request)
		*altReq = *r
		urlCopy := *r.URL
		urlCopy.Path = alt
		urlCopy.RawPath = ""
		altReq.URL = &urlCopy
		if _, altPattern := e.router.Handler(altReq); altPattern != "" {
			return routeKindTSR, ""
		}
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
