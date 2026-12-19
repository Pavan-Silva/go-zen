// Copyright 2023 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE-go file.

// Adapted from Go 1.27 net/http (server.go): findHandler, matchOrRedirect,
// urlFromEscaped, exactMatch and stripHostPort. cleanPath is in
// router_pattern.go.

// This file holds the router's registration records and request lookup,
// including redirects for trailing slashes and unclean paths and the 405
// Allow list.

package zen

import (
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// router holds the routing tree and the pattern index used for conflict
// detection. Its zero value is ready to use.
type router struct {
	tree  routingNode
	index routingIndex
}

// routeEntry is the registration record attached to a routing tree leaf.
type routeEntry struct {
	pattern   string
	wildcards []string
	chain     HandlerFunc
}

// matchKind identifies the outcome of matching a request against the routing
// tree. The zero value is matchNotFound.
type matchKind uint8

const (
	matchNotFound matchKind = iota
	matchRoute
	matchMethodNotAllowed
	matchRedirect
	matchBadRequest
)

// routeMatch is the structured result of matching an HTTP request against a
// router's tree.
type routeMatch struct {
	kind            matchKind
	route           *routeEntry
	params          []string
	redirectURL     string
	redirectPattern string
	allow           string
}

// addPattern parses pattern, rejects nil entries and conflicting patterns by
// panicking, records the parsed pattern and wildcard names on entry, and adds
// the route to the tree and index.
func (rt *router) addPattern(pattern string, entry *routeEntry) {
	if entry == nil {
		panic("zen: nil route entry")
	}
	p, err := parsePattern(pattern)
	if err != nil {
		panic(fmt.Errorf("zen: parsing pattern %q: %w", pattern, err))
	}
	if err := rt.checkConflict(p); err != nil {
		panic(err)
	}
	entry.pattern = p.str
	entry.wildcards = patternWildcards(p)
	rt.tree.addPattern(p, entry)
	rt.index.addPattern(p)
}

// checkConflict returns an error describing the first registered pattern that
// conflicts with p, if any.
func (rt *router) checkConflict(p *pattern) error {
	return rt.index.possiblyConflictingPatterns(p, func(other *pattern) error {
		if p.conflictsWith(other) {
			return fmt.Errorf("zen: pattern %q conflicts with pattern %q: %s", p.str, other, describeConflict(p, other))
		}
		return nil
	})
}

// patternWildcards returns the named path wildcards of p in order, skipping
// the anonymous multi wildcard that represents a trailing slash and the "{$}"
// segment, which is stored as a literal.
func patternWildcards(p *pattern) []string {
	var names []string
	for _, seg := range p.segments {
		if seg.wild && seg.s != "" {
			names = append(names, seg.s)
		}
	}
	return names
}

// match returns the result of matching r against rt's routing tree. It does
// not write a response and does not modify r.
func (rt *router) match(r *http.Request) routeMatch {
	var m routeMatch
	rt.matchInto(r, &m, nil)
	return m
}

// matchInto writes the result of matching r into m without modifying r.
// scratch, when non-nil with spare capacity, is reused for wildcard captures.
func (rt *router) matchInto(r *http.Request, m *routeMatch, scratch []string) {
	if r.RequestURI == "*" {
		// ServeMux rejects the asterisk-form request target before matching.
		*m = routeMatch{kind: matchBadRequest}
		return
	}

	host := r.URL.Host
	escapedPath := r.URL.EscapedPath()
	path := escapedPath

	// CONNECT requests are not canonicalized.
	if r.Method == "CONNECT" {
		// If r.URL.Path is /tree and its handler is not registered,
		// the /tree -> /tree/ redirect applies to CONNECT requests
		// but the path canonicalization does not.
		_, matches, u := rt.matchOrRedirect(host, r.Method, path, r.URL, scratch)
		if u != nil {
			clear(matches)
			*m = routeMatch{
				kind:            matchRedirect,
				redirectURL:     u.String(),
				redirectPattern: u.Path,
			}
			return
		}
		clear(matches)
		// Redo the match, this time with r.Host instead of r.URL.Host.
		// Pass a nil URL to skip the trailing-slash redirect logic.
		n, matches, _ := rt.matchOrRedirect(r.Host, r.Method, path, nil, scratch)
		if n == nil {
			clear(matches)
			*m = rt.notFoundOrMethodNotAllowed(host, path)
			return
		}
		*m = routeMatch{kind: matchRoute, route: n.route, params: matches}
		return
	}

	// All other requests have any port stripped and path cleaned
	// before passing to the tree.
	host = stripHostPort(r.Host)
	path = cleanPath(path)

	// If the given path is /tree and its handler is not registered,
	// redirect for /tree/.
	n, matches, redirectTo := rt.matchOrRedirect(host, r.Method, path, r.URL, scratch)
	if redirectTo != nil {
		clear(matches)
		*m = routeMatch{
			kind:            matchRedirect,
			redirectURL:     redirectTo.String(),
			redirectPattern: n.pattern.String(),
		}
		return
	}
	if path != escapedPath {
		// Redirect to cleaned path.
		clear(matches)
		patStr := ""
		if n != nil {
			patStr = n.pattern.String()
		}
		u := urlFromEscaped(path, r.URL.RawQuery)
		*m = routeMatch{
			kind:            matchRedirect,
			redirectURL:     u.String(),
			redirectPattern: patStr,
		}
		return
	}
	if n == nil {
		clear(matches)
		*m = rt.notFoundOrMethodNotAllowed(host, path)
		return
	}
	*m = routeMatch{kind: matchRoute, route: n.route, params: matches}
}

// notFoundOrMethodNotAllowed distinguishes a 404 from a 405 for a request that
// did not match a route, returning the sorted Allow list for a 405.
func (rt *router) notFoundOrMethodNotAllowed(host, path string) routeMatch {
	methodSet := map[string]bool{}
	rt.tree.matchingMethods(host, path, methodSet)
	// matchOrRedirect will try appending a trailing slash if there is no match.
	if !strings.HasSuffix(path, "/") {
		rt.tree.matchingMethods(host, path+"/", methodSet)
	}
	allowedMethods := slices.Sorted(maps.Keys(methodSet))
	if len(allowedMethods) > 0 {
		return routeMatch{
			kind:  matchMethodNotAllowed,
			allow: strings.Join(allowedMethods, ", "),
		}
	}
	return routeMatch{kind: matchNotFound}
}

// matchOrRedirect looks up a node in the tree that matches the host, method and path.
//
// If the url argument is non-nil, matchOrRedirect also deals with trailing-slash
// redirection: when a path doesn't match exactly, the match is tried again
// after appending "/" to the path. If that second match succeeds, the last
// return value is the URL to redirect to.
func (rt *router) matchOrRedirect(host, method, path string, u *url.URL, scratch []string) (_ *routingNode, matches []string, redirectTo *url.URL) {
	n, matches := rt.tree.match(host, method, path, scratch)
	// We can terminate here if any of the following is true:
	// - We have an exact match already.
	// - We were asked not to try trailing slash redirection.
	// - The URL already has a trailing slash.
	// - The URL is an empty string.
	if !exactMatch(n, path) && u != nil && !strings.HasSuffix(path, "/") && path != "" {
		// If there is an exact match with a trailing slash, then redirect.
		path += "/"
		n2, _ := rt.tree.match(host, method, path, nil)
		if exactMatch(n2, path) {
			// It is safe to return n2 here: it is used only in the second RedirectHandler case
			// of findHandler, and that method returns before it does the "n == nil" check where
			// the first return value matters. We return it here only to make the pattern available
			// to findHandler.
			clear(matches)
			return n2, nil, urlFromEscaped(path, u.RawQuery)
		}
	}
	return n, matches, nil
}

// urlFromEscaped returns a url.URL constructed from an escaped path and a raw
// query.
//
// It ensures that the Path and RawPath fields are in sync by unescaping the
// escaped path. Populating only the Path field and leaving RawPath empty (or
// failing to keep them in sync) can cause url.URL.String to produce a URL with
// either unexpected escaping (e.g., double-escaping "%" into "%25" in an
// already escaped path) or a lack thereof (e.g., losing the escaping of "%2f"
// and turning it into a literal path separator "/").
func urlFromEscaped(escaped, rawQuery string) *url.URL {
	unescaped, err := url.PathUnescape(escaped)
	// Should be impossible, since ServeMux will reject unparsable URLs way
	// earlier.
	if err != nil {
		unescaped = escaped
	}
	return &url.URL{
		Path:     unescaped,
		RawPath:  escaped,
		RawQuery: rawQuery,
	}
}

// exactMatch reports whether the node's pattern exactly matches the path.
// As a special case, if the node is nil, exactMatch returns false.
//
// Before wildcards were introduced, it was clear that an exact match meant
// that the pattern and path were the same string. The only other possibility
// was that a trailing-slash pattern, like "/", matched a path longer than
// it, like "/a".
//
// With wildcards, we define an inexact match as any one where a multi wildcard
// matches a non-empty string. All other matches are exact.
// For example, these are all exact matches:
//
//	pattern   path
//	/a        /a
//	/{x}      /a
//	/a/{$}    /a/
//	/a/       /a/
//
// The last case has a multi wildcard (implicitly), but the match is exact because
// the wildcard matches the empty string.
//
// Examples of matches that are not exact:
//
//	pattern   path
//	/         /a
//	/a/{x...} /a/b
func exactMatch(n *routingNode, path string) bool {
	if n == nil {
		return false
	}
	// We can't directly implement the definition (empty match for multi
	// wildcard) because we don't record a match for anonymous multis.

	// If there is no multi, the match is exact.
	if !n.pattern.lastSegment().multi {
		return true
	}

	// If the path doesn't end in a trailing slash, then the multi match
	// is non-empty.
	if len(path) > 0 && path[len(path)-1] != '/' {
		return false
	}
	// Only patterns ending in {$} or a multi wildcard can
	// match a path with a trailing slash.
	// For the match to be exact, the number of pattern
	// segments should be the same as the number of slashes in the path.
	// E.g. "/a/b/{$}" and "/a/b/{...}" exactly match "/a/b/", but "/a/" does not.
	return len(n.pattern.segments) == strings.Count(path, "/")
}

// stripHostPort returns h without any trailing ":<port>".
func stripHostPort(h string) string {
	// If no port on host, return unchanged
	if !strings.Contains(h, ":") {
		return h
	}
	host, _, err := net.SplitHostPort(h)
	if err != nil {
		return h // on error, return unchanged
	}
	return host
}
