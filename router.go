package zen

import (
	"net/http"
	"net/url"
	"strings"
)

// fallbackMethod is reserved for registration-time mux lookups. No real route
// uses it, so only fallback patterns registered with this method can match.
const fallbackMethod = "ZEN_FALLBACK"

// fallbackProbeRequest builds a request that matches only reserved-method
// fallback patterns.
func fallbackProbeRequest(path string) *http.Request {
	return &http.Request{
		Method: fallbackMethod,
		URL:    &url.URL{Path: syntheticPath(path)},
	}
}

// syntheticPath replaces wildcards in a ServeMux pattern with literal segments
// so the mux can be queried for an existing fallback adapter at registration.
func syntheticPath(pattern string) string {
	var b strings.Builder
	b.WriteByte('/')
	for _, seg := range strings.Split(strings.Trim(pattern, "/"), "/") {
		switch {
		case seg == "" || seg == "{$}":
			continue
		case len(seg) >= 2 && seg[0] == '{' && seg[len(seg)-1] == '}':
			name := seg[1 : len(seg)-1]
			name, _ = strings.CutSuffix(name, "...")
			if name == "" || name == "$" {
				continue
			}
			seg = "zen"
		}
		if b.Len() > 1 {
			b.WriteByte('/')
		}
		b.WriteString(seg)
	}
	return b.String()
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

// pathParamNames extracts wildcard names from a ServeMux pattern
// (for example, "GET /users/{id}").
func pathParamNames(pattern string) []string {
	if _, after, found := strings.Cut(pattern, " "); found {
		pattern = after
	}
	var names []string
	for {
		start := strings.IndexByte(pattern, '{')
		if start < 0 {
			return names
		}
		end := strings.IndexByte(pattern[start:], '}')
		if end < 0 {
			return names
		}
		name := pattern[start+1 : start+end]
		pattern = pattern[start+end+1:]
		name, _ = strings.CutSuffix(name, "...")
		if name != "" && name != "$" {
			names = append(names, name)
		}
	}
}
