package zen

import (
	"net/http"
	"reflect"
	"testing"
)

// routerAcceptsPatterns reports whether rt accepts every pattern in order
// without panicking.
func routerAcceptsPatterns(patterns []string) (accepted bool) {
	defer func() {
		if recover() != nil {
			accepted = false
		}
	}()
	rt := &router{}
	for _, p := range patterns {
		rt.addPattern(p, &routeEntry{})
	}
	return true
}

// muxAcceptsPatterns reports whether http.ServeMux accepts every pattern in
// order without panicking.
func muxAcceptsPatterns(patterns []string) (accepted bool) {
	defer func() {
		if recover() != nil {
			accepted = false
		}
	}()
	mux := http.NewServeMux()
	for _, p := range patterns {
		mux.Handle(p, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	}
	return true
}

func TestRouterPatternRegistrationParity(t *testing.T) {
	tests := []struct {
		pattern string
		valid   bool
	}{
		// Invalid patterns.
		{pattern: "", valid: false},
		{pattern: "GET", valid: false},
		{pattern: "GET /a/../b", valid: false},
		{pattern: "GET /a//b", valid: false},
		{pattern: "GET /x/{", valid: false},
		{pattern: "GET /x/{}", valid: false},
		{pattern: "GET /x/{1a}", valid: false},
		{pattern: "GET /x/{id}/{id}", valid: false},
		{pattern: "GET /x/{rest...}/tail", valid: false},
		{pattern: "GET /x/{$}/tail", valid: false},
		// Valid patterns.
		{pattern: "/", valid: true},
		{pattern: "/{$}", valid: true},
		{pattern: "/a/", valid: true},
		{pattern: "/a/{id}", valid: true},
		{pattern: "/a/{rest...}", valid: true},
		{pattern: "/a/%7Btag%7D/{id}", valid: true},
		{pattern: "GET /a", valid: true},
		{pattern: "GET example.com/a", valid: true},
		{pattern: "example.com/a", valid: true},
	}

	for _, tc := range tests {
		t.Run(tc.pattern, func(t *testing.T) {
			gotRouter := routerAcceptsPatterns([]string{tc.pattern})
			gotMux := muxAcceptsPatterns([]string{tc.pattern})
			if gotRouter != gotMux {
				t.Fatalf("router accepted %q = %v, http.ServeMux accepted = %v", tc.pattern, gotRouter, gotMux)
			}
			// Guard the table itself: a case marked valid must be accepted by
			// ServeMux, and an invalid one rejected, so the parity assertion
			// above cannot pass for the wrong reason.
			if gotMux != tc.valid {
				t.Fatalf("http.ServeMux accepted %q = %v, want %v", tc.pattern, gotMux, tc.valid)
			}
		})
	}
}

func TestRouterConflictParity(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		conflict bool
	}{
		// Duplicate patterns.
		{name: "duplicate", patterns: []string{"/a", "/a"}, conflict: true},
		// A method-specific pattern is more specific than a methodless one, so
		// ServeMux allows this pair.
		{name: "method-specific vs methodless", patterns: []string{"GET /a", "/a"}, conflict: false},
		// A methodless literal path overlaps a method-specific catch-all.
		{name: "methodless literal vs GET catch-all", patterns: []string{"GET /", "/index.html"}, conflict: true},
		// Overlapping wildcard positions.
		{name: "overlapping wildcards", patterns: []string{"GET /a/{x}/b", "GET /a/b/{y}"}, conflict: true},
		// Non-conflicting pairs.
		{name: "GET vs HEAD", patterns: []string{"GET /a", "HEAD /a"}, conflict: false},
		{name: "host vs no host", patterns: []string{"GET example.com/a", "GET /a"}, conflict: false},
		{name: "wildcard vs literal", patterns: []string{"GET /a/{x}", "GET /a/b"}, conflict: false},
		{name: "GET vs POST", patterns: []string{"GET /a", "POST /a"}, conflict: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotRouter := routerAcceptsPatterns(tc.patterns)
			gotMux := muxAcceptsPatterns(tc.patterns)
			if gotRouter != gotMux {
				t.Fatalf("router accepted %v = %v, http.ServeMux accepted = %v", tc.patterns, gotRouter, gotMux)
			}
			if gotMux == tc.conflict {
				t.Fatalf("http.ServeMux accepted %v = %v, want conflict = %v", tc.patterns, gotMux, tc.conflict)
			}
		})
	}
}

func TestRouterEntryMetadata(t *testing.T) {
	rt := &router{}

	users := &routeEntry{}
	rt.addPattern("/users/{id}", users)
	if users.pattern != "/users/{id}" {
		t.Fatalf("pattern = %q, want %q", users.pattern, "/users/{id}")
	}
	if want := []string{"id"}; !reflect.DeepEqual(users.wildcards, want) {
		t.Fatalf("wildcards = %v, want %v", users.wildcards, want)
	}

	static := &routeEntry{}
	rt.addPattern("/static/", static)
	if static.pattern != "/static/" {
		t.Fatalf("pattern = %q, want %q", static.pattern, "/static/")
	}
	if len(static.wildcards) != 0 {
		t.Fatalf("wildcards = %v, want none", static.wildcards)
	}
}
