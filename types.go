package zen

import "net/http"

// HandlerFunc is the universal type for both route handlers and middleware.
// Ctx is passed by value so the hot path allocates nothing beyond ServeMux's
// own path matching. Handlers return an error to let Engine produce a
// consistent error response.
type HandlerFunc func(Ctx) error

// SkipFunc decides whether a request should bypass middleware (auth, body limit, etc.).
// It receives the current request and returns true for routes to skip.
type SkipFunc func(*http.Request) bool
