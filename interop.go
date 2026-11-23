package zen

import "net/http"

// WrapMiddleware adapts standard net/http middleware for use as zen middleware.
// It lets any func(http.Handler) http.Handler — including third-party and
// http.TimeoutHandler-style middleware — wrap a zen chain:
//
//	r.Use(zen.WrapMiddleware(func(next http.Handler) http.Handler {
//	    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
//	        w.Header().Set("X-Middleware", "yes")
//	        next.ServeHTTP(w, r)
//	    })
//	}))
//
// Replacements made by the wrapped middleware to the ResponseWriter or request
// are assigned to Ctx before the next zen handler runs. Because Ctx is a value,
// those replacements are visible downstream only, not to zen middleware that
// runs before WrapMiddleware.
//
// Errors from downstream zen handlers propagate to the engine's error handler.
// If the wrapped middleware writes a response before the error is returned,
// that response cannot be replaced (standard net/http first-write-wins rules).
// Middleware must call next before its ServeHTTP method returns.
func WrapMiddleware(mw func(http.Handler) http.Handler) HandlerFunc {
	return func(c Ctx) error {
		var handlerErr error
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c.Response = w
			c.Request = r
			handlerErr = c.Next()
		})

		mw(next).ServeHTTP(c.Response, c.Request)
		return handlerErr
	}
}
