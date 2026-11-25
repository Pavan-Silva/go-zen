package zen

import "net/http"

// HandlerFunc handles a request or acts as middleware; a returned error
// produces an error response.
type HandlerFunc func(Ctx) error

// SkipFunc decides whether a request should bypass middleware (auth, RBAC, etc.).
// It receives the current request and returns true for routes to skip.
type SkipFunc func(*http.Request) bool
