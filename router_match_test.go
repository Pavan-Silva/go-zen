package zen

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strings"
	"testing"
)

// muxCapture records the pattern and path values seen by the ServeMux handler
// that matched the most recent request.
type muxCapture struct {
	called  bool
	pattern string
	values  map[string]string
}

func (c *muxCapture) reset() {
	*c = muxCapture{}
}

// testWildcardNames extracts named wildcard names from a pattern without using
// the production parser, so differential expectations are independent of
// patternWildcards. Test patterns are validated and literal braces are
// percent-encoded.
func testWildcardNames(pattern string) []string {
	if i := strings.IndexByte(pattern, '/'); i >= 0 {
		pattern = pattern[i:]
	}
	var names []string
	for _, seg := range strings.Split(pattern, "/") {
		if len(seg) < 2 || seg[0] != '{' || seg[len(seg)-1] != '}' {
			continue
		}
		name := seg[1 : len(seg)-1]
		if name == "$" {
			continue
		}
		names = append(names, strings.TrimSuffix(name, "..."))
	}
	return names
}

// newDifferentialMux registers patterns on a fresh ServeMux. Each pattern's
// handler records r.Pattern and the PathValue for each named wildcard in that
// pattern.
func newDifferentialMux(t testing.TB, patterns []string) (*http.ServeMux, *muxCapture) {
	t.Helper()
	mux := http.NewServeMux()
	cap := &muxCapture{}
	for _, pat := range patterns {
		names := testWildcardNames(pat)
		mux.Handle(pat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cap.called = true
			cap.pattern = r.Pattern
			cap.values = make(map[string]string, len(names))
			for _, name := range names {
				cap.values[name] = r.PathValue(name)
			}
			w.WriteHeader(http.StatusOK)
		}))
	}
	return mux, cap
}

// newDifferentialRouter registers patterns on a fresh router.
func newDifferentialRouter(t testing.TB, patterns []string) *router {
	t.Helper()
	rt := &router{}
	for _, pat := range patterns {
		rt.addPattern(pat, &routeEntry{})
	}
	return rt
}

type matchRequestCase struct {
	name                   string
	method                 string
	target                 string
	proto                  string
	protoMajor, protoMinor int
	mutate                 func(*http.Request)
}

func (tc matchRequestCase) request(t testing.TB) *http.Request {
	t.Helper()
	r := httptest.NewRequest(tc.method, tc.target, nil)
	if tc.proto != "" {
		r.Proto = tc.proto
	}
	if tc.protoMajor != 0 {
		r.ProtoMajor = tc.protoMajor
		r.ProtoMinor = tc.protoMinor
	}
	if tc.mutate != nil {
		tc.mutate(r)
	}
	return r
}

func setHosts(urlHost, host string) func(*http.Request) {
	return func(r *http.Request) {
		r.URL.Host = urlHost
		r.Host = host
	}
}

func matchedPattern(m routeMatch) string {
	if m.route == nil {
		return ""
	}
	return m.route.pattern
}

// compareRouterMatch runs ServeMux into a recorder and compares the router's
// structured match result with ServeMux's status, headers, pattern and path
// values for the same request.
func compareRouterMatch(t *testing.T, rt *router, mux *http.ServeMux, cap *muxCapture, r *http.Request) routeMatch {
	t.Helper()

	m := rt.match(r.Clone(context.Background()))

	cap.reset()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)

	switch m.kind {
	case matchRoute:
		if rec.Code != http.StatusOK {
			t.Fatalf("router matched route %q but ServeMux status = %d (pattern %q)", matchedPattern(m), rec.Code, r.Pattern)
		}
		if !cap.called {
			t.Fatalf("router matched route %q but ServeMux handler was not called", matchedPattern(m))
		}
		if m.route == nil {
			t.Fatalf("matchRoute with nil route; ServeMux handler pattern = %q", cap.pattern)
		}
		if m.route.pattern != cap.pattern {
			t.Fatalf("route.pattern = %q, ServeMux handler pattern = %q", m.route.pattern, cap.pattern)
		}
		if r.Pattern != cap.pattern {
			t.Fatalf("ServeMux request Pattern = %q, handler pattern = %q", r.Pattern, cap.pattern)
		}
		if len(m.params) != len(m.route.wildcards) {
			t.Fatalf("params %v do not match wildcards %v", m.params, m.route.wildcards)
		}
		for i, name := range m.route.wildcards {
			if got, want := m.params[i], cap.values[name]; got != want {
				t.Fatalf("param %q = %q, ServeMux PathValue = %q", name, got, want)
			}
		}
		if m.allow != "" || m.redirectURL != "" || m.redirectPattern != "" {
			t.Fatalf("matchRoute has unexpected fields: %+v", m)
		}
	case matchMethodNotAllowed:
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("router kind matchMethodNotAllowed but ServeMux status = %d (pattern %q)", rec.Code, r.Pattern)
		}
		if cap.called {
			t.Fatalf("router 405 but ServeMux called handler %q", cap.pattern)
		}
		if m.allow == "" {
			t.Fatal("matchMethodNotAllowed with empty allow")
		}
		if got := rec.Header().Get("Allow"); m.allow != got {
			t.Fatalf("router allow = %q, ServeMux Allow = %q", m.allow, got)
		}
		if m.route != nil || len(m.params) != 0 || m.redirectURL != "" || m.redirectPattern != "" {
			t.Fatalf("matchMethodNotAllowed has unexpected fields: %+v", m)
		}
	case matchRedirect:
		if rec.Code != http.StatusTemporaryRedirect {
			t.Fatalf("router redirect %q but ServeMux status = %d, Location = %q", m.redirectURL, rec.Code, rec.Header().Get("Location"))
		}
		if cap.called {
			t.Fatalf("router redirect but ServeMux called handler %q", cap.pattern)
		}
		if m.redirectURL == "" {
			t.Fatal("matchRedirect with empty redirectURL")
		}
		// ServeMux writes redirectURL through http.Redirect, which may
		// sanitize non-ASCII bytes and clean the URL before setting Location.
		// Compare the response that the same writer produces from redirectURL.
		redirectRec := httptest.NewRecorder()
		http.Redirect(redirectRec, r, m.redirectURL, http.StatusTemporaryRedirect)
		if got, want := redirectRec.Header().Get("Location"), rec.Header().Get("Location"); got != want {
			t.Fatalf("router redirectURL = %q writes Location %q, ServeMux Location = %q", m.redirectURL, got, want)
		}
		if m.redirectPattern != r.Pattern {
			t.Fatalf("router redirectPattern = %q, ServeMux request Pattern = %q", m.redirectPattern, r.Pattern)
		}
		if m.route != nil || len(m.params) != 0 || m.allow != "" {
			t.Fatalf("matchRedirect has unexpected fields: %+v", m)
		}
	case matchNotFound:
		if rec.Code != http.StatusNotFound {
			t.Fatalf("router kind matchNotFound but ServeMux status = %d (pattern %q)", rec.Code, r.Pattern)
		}
		if cap.called {
			t.Fatalf("router 404 but ServeMux called handler %q", cap.pattern)
		}
		if m.route != nil || len(m.params) != 0 || m.allow != "" || m.redirectURL != "" || m.redirectPattern != "" {
			t.Fatalf("matchNotFound has unexpected fields: %+v", m)
		}
	case matchBadRequest:
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("router kind matchBadRequest but ServeMux status = %d", rec.Code)
		}
		if cap.called {
			t.Fatalf("router 400 but ServeMux called handler %q", cap.pattern)
		}
		wantConnection := ""
		if r.ProtoAtLeast(1, 1) {
			wantConnection = "close"
		}
		if got := rec.Header().Get("Connection"); got != wantConnection {
			t.Fatalf("ServeMux bad request Connection = %q, want %q", got, wantConnection)
		}
		if m.route != nil || len(m.params) != 0 || m.allow != "" || m.redirectURL != "" || m.redirectPattern != "" {
			t.Fatalf("matchBadRequest has unexpected fields: %+v", m)
		}
	default:
		t.Fatalf("unexpected matchKind %d", m.kind)
	}
	return m
}

func TestRouterMatchParity(t *testing.T) {
	routeSets := []struct {
		name     string
		patterns []string
		cases    []matchRequestCase
	}{
		{
			name: "methods-wildcards-and-clean-paths",
			patterns: []string{
				"GET /head",
				"HEAD /head-explicit",
				"GET /both",
				"HEAD /both",
				"POST /submit",
				"OPTIONS /opts",
				"TRACE /trace",
				"GET /users/{id}",
				"GET /files/{path...}",
				"GET /exact/{$}",
				"GET /literal/%7Bbrace%7D",
				"GET /tree/",
				"GET /clean/path",
				"GET /a/{id}",
				"GET /a/{$}",
				"GET /a/{id}/b",
				"GET /a/%7Bbrace%7D",
				"GET /a/b",
				"GET /b",
				"DELETE /a/b",
			},
			cases: []matchRequestCase{
				// Methods, HEAD fallback, explicit HEAD, and 405 Allow lists.
				{name: "get-head", method: "GET", target: "/head"},
				{name: "head-falls-back-to-get", method: "HEAD", target: "/head"},
				{name: "head-explicit", method: "HEAD", target: "/head-explicit"},
				{name: "get-explicit-head-only", method: "GET", target: "/head-explicit"},
				{name: "head-explicit-beats-get", method: "HEAD", target: "/both"},
				{name: "get-own-method", method: "GET", target: "/both"},
				{name: "post-both-not-allowed", method: "POST", target: "/both"},
				{name: "post-submit", method: "POST", target: "/submit"},
				{name: "get-submit-not-allowed", method: "GET", target: "/submit"},
				{name: "delete-submit-not-allowed", method: "DELETE", target: "/submit"},
				{name: "options-opts", method: "OPTIONS", target: "/opts"},
				{name: "get-opts-not-allowed", method: "GET", target: "/opts"},
				{name: "trace-trace", method: "TRACE", target: "/trace"},
				{name: "get-trace-not-allowed", method: "GET", target: "/trace"},
				{name: "propfind-trace-not-allowed", method: "PROPFIND", target: "/trace"},
				{name: "put-missing-not-found", method: "PUT", target: "/missing"},
				{name: "head-missing-not-found", method: "HEAD", target: "/missing"},

				// Path parameters and multi wildcards.
				{name: "param-simple", method: "GET", target: "/users/42"},
				{name: "param-escaped-slash", method: "GET", target: "/users/a%2Fb"},
				{name: "param-escaped-dots", method: "GET", target: "/users/%2e%2e"},
				{name: "param-missing-trailing-segment", method: "GET", target: "/users/"},
				{name: "param-query", method: "GET", target: "/users/42?x=1"},
				{name: "multi-wildcard", method: "GET", target: "/files/a/b/c"},
				{name: "multi-wildcard-escaped-slash", method: "GET", target: "/files/a%2Fb/c"},
				{name: "multi-wildcard-slash", method: "GET", target: "/files/"},
				{name: "multi-wildcard-no-slash-redirect", method: "GET", target: "/files"},
				{name: "dollar-exact", method: "GET", target: "/exact/"},
				{name: "dollar-redirect", method: "GET", target: "/exact"},
				{name: "dollar-extra-segment", method: "GET", target: "/exact/more"},
				{name: "dollar-encoded-slash", method: "GET", target: "/exact/%2F"},

				// Literal braces versus wildcard segments.
				{name: "literal-braces-escaped", method: "GET", target: "/literal/%7Bbrace%7D"},
				{name: "literal-braces-raw", method: "GET", target: "/literal/{brace}"},
				{name: "literal-braces-miss", method: "GET", target: "/literal/brace"},

				// Literal vs wildcard precedence under /a.
				{name: "a-wildcard", method: "GET", target: "/a/xyz"},
				{name: "a-literal-b", method: "GET", target: "/a/b"},
				{name: "a-literal-braces", method: "GET", target: "/a/%7Bbrace%7D"},
				{name: "a-trailing-slash-dollar", method: "GET", target: "/a/"},
				{name: "a-encoded-slash-dollar", method: "GET", target: "/a/%2F"},
				{name: "a-no-slash-redirect", method: "GET", target: "/a"},
				{name: "a-three-segments", method: "GET", target: "/a/x/b"},
				{name: "a-three-segments-escaped-dots", method: "GET", target: "/a/%2e%2e/b"},
				{name: "a-three-segments-escaped-dot", method: "GET", target: "/a/%2e/b"},
				{name: "a-three-segments-literal-dot", method: "GET", target: "/a/./b"},
				{name: "a-three-segments-literal-dotdot", method: "GET", target: "/a/../b"},
				{name: "delete-a-b", method: "DELETE", target: "/a/b"},

				// Trailing-slash subtree and query preservation.
				{name: "tree-slash", method: "GET", target: "/tree/"},
				{name: "tree-redirect", method: "GET", target: "/tree"},
				{name: "tree-redirect-query", method: "GET", target: "/tree?x=1"},
				{name: "tree-subtree", method: "GET", target: "/tree/a/b"},
				{name: "tree-double-slash", method: "GET", target: "/tree//"},
				{name: "tree-double-slash-query", method: "GET", target: "/tree//?x=1"},
				{name: "tree-post-not-allowed", method: "POST", target: "/tree/"},
				{name: "tree-post-no-slash-not-allowed", method: "POST", target: "/tree"},

				// Clean-path redirects.
				{name: "clean-double-slash", method: "GET", target: "/a//b"},
				{name: "clean-dot", method: "GET", target: "/a/./b"},
				{name: "clean-dotdot-matched", method: "GET", target: "/a/../b"},
				{name: "clean-dotdot-unmatched", method: "GET", target: "/a/../c"},
				{name: "clean-leading-double-slash", method: "GET", target: "//x"},
				{name: "clean-leading-double-slash-query", method: "GET", target: "//x?q=1"},
				{name: "clean-double-slash-root", method: "GET", target: "//"},
				{name: "clean-query-preserved", method: "GET", target: "/clean//path?q=1"},
				{name: "clean-dot-query-preserved", method: "GET", target: "/clean/./path?q=1"},
				{name: "clean-dotdot-query-preserved", method: "GET", target: "/clean/x/../path?q=1"},
				{name: "clean-escaped-braces-preserved", method: "GET", target: "/a//%7Bbrace%7D"},
				{name: "clean-non-ascii-query", method: "GET", target: "/.?\x8a"},
			},
		},
		{
			name: "combined-wildcards",
			patterns: []string{
				"GET /a/{id}/{$}",
				"GET /a/{id}/{rest...}",
			},
			cases: []matchRequestCase{
				{name: "id-and-dollar", method: "GET", target: "/a/42/"},
				{name: "id-and-rest", method: "GET", target: "/a/42/x/y"},
				{name: "id-and-rest-single", method: "GET", target: "/a/42/x"},
				{name: "id-only-redirect", method: "GET", target: "/a/42"},
			},
		},
		{
			name: "root-catchall",
			patterns: []string{
				"GET /",
				"POST /data",
			},
			cases: []matchRequestCase{
				{name: "get-root", method: "GET", target: "/"},
				{name: "get-anything", method: "GET", target: "/anything"},
				{name: "get-deep", method: "GET", target: "/anything/deep"},
				{name: "head-fallback-anything", method: "HEAD", target: "/anything"},
				{name: "post-data", method: "POST", target: "/data"},
				{name: "get-data-uses-catchall", method: "GET", target: "/data"},
				{name: "delete-data-not-allowed", method: "DELETE", target: "/data"},
				{name: "put-missing-not-allowed", method: "PUT", target: "/missing"},
				{name: "post-missing-not-allowed", method: "POST", target: "/missing"},
				{name: "get-query", method: "GET", target: "/x?q=1"},
				{name: "clean-double-slash-catchall", method: "GET", target: "/a//b"},
				{name: "clean-dotdot-catchall", method: "GET", target: "/a/../b"},
				{name: "head-clean-double-slash-catchall", method: "HEAD", target: "/a//b"},
			},
		},
	}

	for _, rs := range routeSets {
		t.Run(rs.name, func(t *testing.T) {
			rt := newDifferentialRouter(t, rs.patterns)
			mux, cap := newDifferentialMux(t, rs.patterns)
			for _, tc := range rs.cases {
				t.Run(tc.name, func(t *testing.T) {
					compareRouterMatch(t, rt, mux, cap, tc.request(t))
				})
			}
		})
	}
}

func TestRouterMatchHostParity(t *testing.T) {
	patterns := []string{
		"GET example.com/x",
		"GET /x",
		"GET other.com/x",
		"POST example.com/x",
		"GET hostonly.com/y",
		"GET /y",
		"GET example.com/port",
		"GET /port",
		"GET example.com:8080/onlyport",
		"GET /onlyport",
	}
	rt := newDifferentialRouter(t, patterns)
	mux, cap := newDifferentialMux(t, patterns)

	cases := []matchRequestCase{
		{name: "origin-form-host-specific", method: "GET", target: "/x"},
		{name: "host-specific-with-port", method: "GET", target: "http://example.com:8080/x"},
		{name: "host-specific-with-https-port", method: "GET", target: "http://example.com:443/x"},
		{name: "hostless-fallback", method: "GET", target: "http://unknown.com/x"},
		{name: "other-host-specific", method: "GET", target: "http://other.com/x"},
		{name: "post-host-specific", method: "POST", target: "http://example.com/x"},
		{name: "delete-host-not-allowed", method: "DELETE", target: "http://example.com/x"},
		{name: "hostless-y", method: "GET", target: "/y"},
		{name: "host-specific-y", method: "GET", target: "http://hostonly.com/y"},
		{name: "host-specific-y-with-port", method: "GET", target: "http://hostonly.com:8080/y"},
		{name: "pattern-host-port-is-not-matched", method: "GET", target: "http://example.com:9090/onlyport"},
		{name: "hostless-onlyport", method: "GET", target: "/onlyport"},
		{name: "request-host-port-stripped", method: "GET", target: "/x", mutate: func(r *http.Request) {
			r.Host = "example.com:9000"
		}},
		{name: "host-specific-beats-hostless-port", method: "GET", target: "/port"},
		{name: "host-url-mismatch-uses-request-host", method: "GET", target: "http://urlhost.com/x", mutate: func(r *http.Request) {
			r.Host = "example.com"
		}},
		{name: "host-url-mismatch-request-host-port", method: "GET", target: "http://urlhost.com/x", mutate: func(r *http.Request) {
			r.Host = "example.com:8080"
		}},
		{name: "host-url-mismatch-hostless-fallback", method: "GET", target: "http://example.com/x", mutate: func(r *http.Request) {
			r.Host = "unknown.com"
		}},
		{name: "hostless-fallback-with-port", method: "GET", target: "http://unknown.com:1234/x"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			compareRouterMatch(t, rt, mux, cap, tc.request(t))
		})
	}
}

func TestRouterMatchHostMethodlessParity(t *testing.T) {
	patterns := []string{
		"GET example.com/x",
		"example.com/x",
		"GET /x",
		"POST example.com/x",
		"/any",
		"TRACE /trace",
	}
	rt := newDifferentialRouter(t, patterns)
	mux, cap := newDifferentialMux(t, patterns)

	cases := []matchRequestCase{
		{name: "get-host-method-specific", method: "GET", target: "/x"},
		{name: "post-host-method-specific", method: "POST", target: "/x"},
		{name: "put-host-methodless", method: "PUT", target: "/x"},
		{name: "delete-host-methodless", method: "DELETE", target: "/x"},
		{name: "head-host-get-fallback", method: "HEAD", target: "/x"},
		{name: "get-host-port", method: "GET", target: "http://example.com:8080/x"},
		{name: "put-host-port", method: "PUT", target: "http://example.com:8080/x"},
		{name: "get-other-host-hostless", method: "GET", target: "http://other.com/x"},
		{name: "post-other-host-not-allowed", method: "POST", target: "http://other.com/x"},
		{name: "put-other-host-not-allowed", method: "PUT", target: "http://other.com/x"},
		{name: "delete-other-host-not-allowed", method: "DELETE", target: "http://other.com/x"},
		{name: "get-host-methodless-any", method: "GET", target: "http://example.com/any"},
		{name: "post-host-methodless-any", method: "POST", target: "http://example.com/any"},
		{name: "options-methodless-any", method: "OPTIONS", target: "/any"},
		{name: "head-methodless-any", method: "HEAD", target: "/any"},
		{name: "trace-trace", method: "TRACE", target: "/trace"},
		{name: "get-trace-not-allowed", method: "GET", target: "/trace"},
		{name: "delete-trace-not-allowed", method: "DELETE", target: "/trace"},
		{name: "get-missing-not-found", method: "GET", target: "/missing"},
		{name: "get-any-query", method: "GET", target: "/any?q=1"},
		{name: "put-any-query", method: "PUT", target: "/any?q=1"},
		{name: "host-url-mismatch-methodless", method: "PUT", target: "http://other.com/x", mutate: func(r *http.Request) {
			r.Host = "example.com"
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			compareRouterMatch(t, rt, mux, cap, tc.request(t))
		})
	}
}

func TestRouterMatchConnectParity(t *testing.T) {
	patterns := []string{
		"CONNECT example.com/x",
		"CONNECT /connectpath",
		"CONNECT example.com/tree/",
		"GET /tree/",
		"GET /b",
		"CONNECT /b",
		"GET example.com/y",
		"CONNECT /cport",
	}
	rt := newDifferentialRouter(t, patterns)
	mux, cap := newDifferentialMux(t, patterns)

	cases := []matchRequestCase{
		{name: "url-host-wins", method: "CONNECT", target: "/x", mutate: setHosts("example.com", "other.com")},
		{name: "request-host-retry", method: "CONNECT", target: "/x", mutate: setHosts("other.com", "example.com")},
		{name: "both-hosts-miss", method: "CONNECT", target: "/x", mutate: setHosts("other.com", "third.com")},
		{name: "hostless-connect-path", method: "CONNECT", target: "/connectpath", mutate: setHosts("example.com", "other.com")},
		{name: "hostless-connect-path-default-host", method: "CONNECT", target: "/connectpath"},
		{name: "trailing-slash-redirect", method: "CONNECT", target: "/tree", mutate: setHosts("example.com", "other.com")},
		{name: "trailing-slash-redirect-query", method: "CONNECT", target: "/tree?a=1", mutate: setHosts("example.com", "other.com")},
		{name: "retry-skips-trailing-redirect", method: "CONNECT", target: "/tree", mutate: setHosts("other.com", "example.com")},
		{name: "port-not-stripped", method: "CONNECT", target: "/x", mutate: setHosts("example.com:443", "example.com:443")},
		{name: "port-hostless-fallback", method: "CONNECT", target: "/cport", mutate: setHosts("example.com:443", "example.com:443")},
		{name: "no-path-cleaning", method: "CONNECT", target: "/a/../b", mutate: setHosts("example.com", "example.com")},
		{name: "url-host-used-for-allowed-methods", method: "CONNECT", target: "/y", mutate: setHosts("example.com", "other.com")},
		{name: "request-host-not-used-for-allowed-methods", method: "CONNECT", target: "/y", mutate: setHosts("other.com", "example.com")},
		{name: "authority-target", method: "CONNECT", target: "example.com:443"},
		{name: "get-cleans-path-contrast", method: "GET", target: "/a/../b", mutate: setHosts("example.com", "example.com")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			compareRouterMatch(t, rt, mux, cap, tc.request(t))
		})
	}
}

func TestRouterMatchBadRequest(t *testing.T) {
	patterns := []string{"GET /x"}
	rt := newDifferentialRouter(t, patterns)
	mux, cap := newDifferentialMux(t, patterns)

	cases := []matchRequestCase{
		{name: "http-1.1", method: "GET", target: "/x", proto: "HTTP/1.1", protoMajor: 1, protoMinor: 1},
		{name: "http-1.0", method: "GET", target: "/x", proto: "HTTP/1.0", protoMajor: 1, protoMinor: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.request(t)
			r.RequestURI = "*"
			m := compareRouterMatch(t, rt, mux, cap, r)
			if m.kind != matchBadRequest {
				t.Fatalf("kind = %d, want matchBadRequest", m.kind)
			}
		})
	}
}

func TestCleanPathMatchesSlowPath(t *testing.T) {
	reference := func(p string) string {
		if p == "" {
			return "/"
		}
		if p[0] != '/' {
			p = "/" + p
		}
		np := path.Clean(p)
		if p[len(p)-1] == '/' && np != "/" {
			if len(p) == len(np)+1 && strings.HasPrefix(p, np) {
				np = p
			} else {
				np += "/"
			}
		}
		return np
	}
	paths := []string{
		"", "a", "a/", "/", "/a", "/a/", "/a//", "//", "//a", "/a//b",
		"/a/./b", "/a/../b", "/a/.", "/a/..", "/a/...", "/a/b", "/a/b/",
		"/a/b//", "/./", "/../", "/a//b/", "/a%2Fb/..", "/a%2Fb/./c",
	}
	for _, p := range paths {
		if got, want := cleanPath(p), reference(p); got != want {
			t.Errorf("cleanPath(%q) = %q, want %q", p, got, want)
		}
	}
}

func FuzzRouterServeMuxOutcomeParity(f *testing.F) {
	patterns := []string{
		"GET /",
		"POST /tree/",
		"GET /tree/",
		"GET /users/{id}",
		"GET /files/{path...}",
		"GET /exact/{$}",
		"GET /literal/%7Bbrace%7D",
		"HEAD /head",
		"GET /head",
		"GET /a/{id}/b",
		"DELETE /a/b",
		"POST example.com/x",
		"GET example.com/tree/",
		"GET /x",
	}
	rt := newDifferentialRouter(f, patterns)
	mux, cap := newDifferentialMux(f, patterns)

	seeds := []struct{ method, path string }{
		{"GET", "/"},
		{"GET", "/tree"},
		{"GET", "/tree/"},
		{"GET", "/tree//"},
		{"GET", "/tree//?x=1"},
		{"GET", "/a/../tree/"},
		{"POST", "/tree/"},
		{"GET", "/users/42"},
		{"HEAD", "/users/42"},
		{"POST", "/users/42"},
		{"GET", "/users/a%2Fb"},
		{"GET", "/users/%2e%2e"},
		{"GET", "/files/a/b/c"},
		{"GET", "/files/a%2Fb/c"},
		{"GET", "/files/"},
		{"GET", "/files"},
		{"GET", "/exact"},
		{"GET", "/exact/"},
		{"GET", "/exact/%2F"},
		{"GET", "/literal/%7Bbrace%7D"},
		{"GET", "/literal/{brace}"},
		{"GET", "/a/x/b"},
		{"GET", "/a/./b"},
		{"GET", "/a/%2e/b"},
		{"GET", "/a//b"},
		{"DELETE", "/a/b"},
		{"POST", "/x"},
		{"GET", "/x"},
		{"GET", "/head"},
		{"HEAD", "/head"},
		{"TRACE", "/head"},
		{"GET", "/a//%7Bbrace%7D?q=1"},
		{"GET", "/.?\x8a"},
	}
	for _, s := range seeds {
		f.Add(s.method, s.path)
	}

	f.Fuzz(func(t *testing.T, method, path string) {
		if !strings.HasPrefix(path, "/") {
			t.Skip()
		}
		u, err := url.ParseRequestURI(path)
		if err != nil {
			t.Skip()
		}
		r := &http.Request{
			Method:     method,
			URL:        u,
			Host:       "example.com",
			RequestURI: path,
			Proto:      "HTTP/1.1",
			ProtoMajor: 1,
			ProtoMinor: 1,
			Header:     make(http.Header),
		}
		compareRouterMatch(t, rt, mux, cap, r)
	})
}
