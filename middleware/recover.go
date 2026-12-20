// Package middleware provides built-in HTTP middleware for zen: recovery,
// logging, CORS, CSRF, compression, request IDs, and request timeouts.
package middleware

import (
	"errors"
	"net/http"
	"runtime/debug"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/internal/log"
)

// Recover catches panics, logs the stack trace, and returns an error so the
// engine emits a clean 500. It must be registered first (outermost) to catch
// panics from subsequent handlers. http.ErrAbortHandler is re-panicked so
// net/http can abort the connection as intended.
//
// Example:
//
//	app := zen.New(":8080")
//	app.Use(middleware.Recover) // Must be first
//	app.Use(middleware.Logger)
func Recover(c *zen.Ctx) (err error) {
	method, path, remoteAddr := "", "", ""
	if c.Request != nil {
		method = c.Request.Method
		remoteAddr = c.Request.RemoteAddr
		if c.Request.URL != nil {
			path = c.Request.URL.EscapedPath()
		}
	}

	defer func() {
		if r := recover(); r != nil {
			if r == http.ErrAbortHandler {
				panic(r)
			}
			stack := debug.Stack()
			log.Error("HTTP panic recovered, error=%v method=%s path=%s remote_ip=%s\n%s",
				r, method, path, remoteAddr, stack)
			err = errors.New("internal server error")
		}
	}()

	return c.Next()
}
