package zen

import (
	"net/http"
	"net/url"
	"strings"
)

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

// applyPattern records the matched pattern and its wildcard values on the
// request. ServeMux normally does this inside ServeHTTP; calling the handler
// returned by Handler directly skips that step, so we do it here.
func applyPattern(r *http.Request, pattern string) {
	r.Pattern = pattern
	path := pattern
	if before, after, found := strings.Cut(pattern, " "); found {
		path = after
	} else {
		path = before
	}
	if i := strings.IndexByte(path, '/'); i > 0 {
		path = path[i:]
	}

	// ServeMux matches escaped path segments, then unescapes wildcard values.
	pat, rawPath := path, r.URL.EscapedPath()
	for {
		pat = strings.TrimPrefix(pat, "/")
		pEnd := strings.IndexByte(pat, '/')
		p := pat
		if pEnd >= 0 {
			p, pat = pat[:pEnd], pat[pEnd+1:]
		} else {
			pat = ""
		}

		rawPath = strings.TrimPrefix(rawPath, "/")
		uEnd := strings.IndexByte(rawPath, '/')
		u := rawPath
		if uEnd >= 0 {
			u, rawPath = rawPath[:uEnd], rawPath[uEnd+1:]
		} else {
			rawPath = ""
		}

		if len(p) >= 3 && p[0] == '{' && p[len(p)-1] == '}' {
			name := p[1 : len(p)-1]
			if name != "" && name != "$" {
				if rest, ok := strings.CutSuffix(name, "..."); ok {
					if uEnd >= 0 {
						u += "/" + rawPath
					}
					if decoded, err := url.PathUnescape(u); err == nil {
						u = decoded
					}
					r.SetPathValue(rest, u)
					break
				}
				if decoded, err := url.PathUnescape(u); err == nil {
					u = decoded
				}
				r.SetPathValue(name, u)
			}
		}
		if pat == "" {
			break
		}
	}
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
