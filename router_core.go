package zen

import "fmt"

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
