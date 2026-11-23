// Package middleware provides built-in HTTP middleware for zen: recovery,
// logging, CORS, CSRF, compression, pprof, and request IDs.
package middleware

import (
	"errors"
	"runtime/debug"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/internal/log"
)

// Recover catches panics, logs the stack trace, and returns an error so the
// engine emits a clean 500. If a response was already committed, the engine
// logs instead of overwriting it.
// Must be registered first (outermost) to catch panics from subsequent handlers.
//
// Example:
//
//	r := zen.New(":8080")
//	r.Use(middleware.Recover) // Must be first
//	r.Use(middleware.Logger)
func Recover(c *zen.Ctx) (err error) {
	defer func() {
		if r := recover(); r != nil {
			stack := debug.Stack()
			log.Error("HTTP panic recovered, error=%v method=%s path=%s remote_ip=%s\n%s",
				r, c.Request.Method, c.Request.URL.Path, c.Request.RemoteAddr, stack)
			err = errors.New("internal server error")
		}
	}()

	return c.Next()
}
