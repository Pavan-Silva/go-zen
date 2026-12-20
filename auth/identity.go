package auth

import (
	"encoding/json"
	"math"
	"math/big"
	"net/http"
	"reflect"

	"github.com/Pavan-Silva/go-zen/v2"
)

// User represents authenticated user information.
type User struct {
	ID       string // Unique identifier for the user.
	Username string // Display or login name of the user.
	// Roles are role names supplied by the identity provider. rbac consumes
	// them for authorization; auth does not resolve them.
	Roles  []string
	Claims map[string]any // Arbitrary claims associated with the user.
}

// Authenticator defines the interface for authentication logic. Implement
// this to provide custom authentication for HTTP, WebSocket, and SSE.
type Authenticator interface {
	// Authenticate validates the request and returns user info or an error.
	Authenticate(r *http.Request) (*User, error)
}

// Middleware creates authentication middleware for the given authenticator.
// Pass at most one SkipFunc to bypass authentication for selected requests;
// more than one is a misconfiguration and panics. Pass none to require
// authentication on every request.
//
//	app.Use(auth.Middleware(myAuthenticator, auth.SkipPaths("/health")))
func Middleware(authenticator Authenticator, skip ...zen.SkipFunc) zen.HandlerFunc {
	if authenticator == nil {
		panic("auth: nil Authenticator provided to Middleware")
	}
	if len(skip) > 1 {
		panic("auth: Middleware accepts at most one SkipFunc")
	}

	var skipper zen.SkipFunc
	if len(skip) == 1 {
		skipper = skip[0]
	}

	return func(c *zen.Ctx) error {
		if skipper != nil && skipper(c.Request) {
			return c.Next()
		}

		user, err := authenticator.Authenticate(c.Request)
		if err != nil || user == nil {
			// Let authenticators that need it (e.g. BasicAuth) add headers
			// such as WWW-Authenticate before the engine writes the error.
			if challenger, ok := authenticator.(interface{ Challenge(http.ResponseWriter) }); ok {
				challenger.Challenge(c.Response)
			}
			return zen.NewHTTPError(http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized))
		}

		c.Set("user", user)
		return c.Next()
	}
}

// GetUser retrieves the authenticated user from the context. Returns nil if
// no user was authenticated or the stored value has the wrong type.
func GetUser(c *zen.Ctx) *User {
	if userVal, ok := c.Get("user"); ok && userVal != nil {
		if user, ok := userVal.(*User); ok {
			return user
		}
	}
	return nil
}

// GetClaim retrieves a claim value from the authenticated user. Returns
// nil, false if no user is authenticated or the claim is missing.
func GetClaim(c *zen.Ctx, key string) (any, bool) {
	u := GetUser(c)
	if u == nil {
		return nil, false
	}
	val, ok := u.Claims[key]
	return val, ok
}

// RequireClaim creates middleware that requires a specific user claim value.
// It must be used after Middleware. At most one custom error handler may be
// passed; more than one is a misconfiguration and panics.
func RequireClaim(key string, expected any, onError ...func(*zen.Ctx) error) zen.HandlerFunc {
	if len(onError) > 1 {
		panic("auth: RequireClaim accepts at most one error handler")
	}

	return authorize(func(c *zen.Ctx) bool {
		value, exists := GetClaim(c, key)
		return exists && equalClaims(value, expected)
	}, onError...)
}

// authorize returns middleware that denies the request with 403 via onError
// when no authenticated *User is present or check reports unauthorized.
func authorize(check func(*zen.Ctx) bool, onError ...func(*zen.Ctx) error) zen.HandlerFunc {
	errFunc := func(c *zen.Ctx) error {
		return zen.NewHTTPError(http.StatusForbidden, http.StatusText(http.StatusForbidden))
	}
	if len(onError) > 0 && onError[0] != nil {
		errFunc = onError[0]
	}

	return func(c *zen.Ctx) error {
		if GetUser(c) == nil || !check(c) {
			return errFunc(c)
		}
		return c.Next()
	}
}

// equalClaims compares two claim values without conflating unrelated types.
// Numeric values (including JSON numbers and int/float types) compare by exact
// numeric value; other values must have the same type and contents.
func equalClaims(a, b any) bool {
	aNum, aIsNum := claimNumber(a)
	bNum, bIsNum := claimNumber(b)
	if aIsNum || bIsNum {
		return aIsNum && bIsNum && aNum.Cmp(bNum) == 0
	}
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return reflect.DeepEqual(a, b)
}

func claimNumber(value any) (*big.Rat, bool) {
	switch n := value.(type) {
	case int:
		return new(big.Rat).SetInt64(int64(n)), true
	case int8:
		return new(big.Rat).SetInt64(int64(n)), true
	case int16:
		return new(big.Rat).SetInt64(int64(n)), true
	case int32:
		return new(big.Rat).SetInt64(int64(n)), true
	case int64:
		return new(big.Rat).SetInt64(n), true
	case uint:
		return new(big.Rat).SetUint64(uint64(n)), true
	case uint8:
		return new(big.Rat).SetUint64(uint64(n)), true
	case uint16:
		return new(big.Rat).SetUint64(uint64(n)), true
	case uint32:
		return new(big.Rat).SetUint64(uint64(n)), true
	case uint64:
		return new(big.Rat).SetUint64(n), true
	case float32:
		return claimFloat(float64(n))
	case float64:
		return claimFloat(n)
	case json.Number:
		rat, ok := new(big.Rat).SetString(string(n))
		return rat, ok
	default:
		return nil, false
	}
}

func claimFloat(n float64) (*big.Rat, bool) {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return nil, false
	}
	return new(big.Rat).SetFloat64(n), true
}

func exactKeySet(values ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[value] = struct{}{}
	}
	return set
}

// SkipPaths returns a SkipFunc that bypasses authentication for exact path matches.
func SkipPaths(paths ...string) zen.SkipFunc {
	allowed := exactKeySet(paths...)
	return func(r *http.Request) bool {
		_, ok := allowed[r.URL.Path]
		return ok
	}
}

// SkipPrefixes returns a SkipFunc that bypasses authentication for matching path prefixes.
func SkipPrefixes(prefixes ...string) zen.SkipFunc {
	normalized := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		// Clean trailing slash up-front once during setup
		for len(p) > 1 && p[len(p)-1] == '/' {
			p = p[:len(p)-1]
		}
		if p != "" {
			normalized = append(normalized, p)
		}
	}

	return func(r *http.Request) bool {
		path := r.URL.Path
		pathLen := len(path)

		for _, prefix := range normalized {
			if prefix == "/" {
				return true
			}

			prefixLen := len(prefix)
			if pathLen < prefixLen {
				continue
			}

			// Slice boundary check: verifies match if exact match OR matched as a distinct route directory
			if path[:prefixLen] == prefix {
				if pathLen == prefixLen || path[prefixLen] == '/' {
					return true
				}
			}
		}
		return false
	}
}

// SkipMethodsAndPaths returns a SkipFunc that bypasses authentication for specific method/path pairs.
func SkipMethodsAndPaths(method string, paths ...string) zen.SkipFunc {
	keys := make([]string, len(paths))
	for i, p := range paths {
		keys[i] = method + " " + p
	}
	allowed := exactKeySet(keys...)
	return func(r *http.Request) bool {
		_, ok := allowed[r.Method+" "+r.URL.Path]
		return ok
	}
}
