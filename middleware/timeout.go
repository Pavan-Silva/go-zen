package middleware

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

// TimeoutConfig holds configuration for the Timeout middleware.
type TimeoutConfig struct {
	// Duration is the maximum time a request may run. It must be positive.
	Duration time.Duration
	// Skipper optionally bypasses the timeout for selected requests.
	Skipper zen.SkipFunc
}

// DefaultTimeoutConfig returns a TimeoutConfig with a 30-second duration.
func DefaultTimeoutConfig() TimeoutConfig {
	return TimeoutConfig{Duration: 30 * time.Second}
}

// Timeout returns middleware that sets duration as the deadline for each
// request context. A non-positive duration panics at construction.
func Timeout(duration time.Duration) zen.HandlerFunc {
	return TimeoutWithConfig(TimeoutConfig{Duration: duration})
}

// TimeoutWithConfig returns Timeout middleware with the given config.
// A non-positive config.Duration panics at construction.
//
// The middleware is cooperative: it derives context.WithTimeout from
// c.Request.Context(), runs the downstream chain on the same goroutine, and
// maps an error wrapping context.DeadlineExceeded to a 503 HTTPError. Handlers
// must observe c.Request.Context().Done() and return ctx.Err() to time out.
func TimeoutWithConfig(config TimeoutConfig) zen.HandlerFunc {
	if config.Duration <= 0 {
		panic("middleware: Timeout requires a positive duration")
	}

	return func(c *zen.Ctx) error {
		if skipped, err := skipIfSkipped(c, config.Skipper); skipped {
			return err
		}

		orig := c.Request
		ctx, cancel := context.WithTimeout(orig.Context(), config.Duration)
		defer cancel()
		c.Request = orig.WithContext(ctx)
		defer func() { c.Request = orig }()

		err := c.Next()
		if err != nil && errors.Is(err, context.DeadlineExceeded) {
			return zen.NewHTTPError(http.StatusServiceUnavailable, "request timeout")
		}
		return err
	}
}
