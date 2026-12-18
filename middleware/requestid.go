package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"

	"github.com/Pavan-Silva/go-zen/v2"
)

// HeaderXRequestID is the canonical header name for request IDs.
const HeaderXRequestID = "X-Request-ID"

// requestIDContextKey is the unexported key under which the request ID is
// stored in the standard net/http request context.
type requestIDContextKey struct{}

// ContextWithRequestID returns a copy of ctx carrying id as the request ID.
// A nil ctx is treated as context.Background().
func ContextWithRequestID(ctx context.Context, id string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, requestIDContextKey{}, id)
}

// RequestIDFromContext returns the request ID stored in ctx, or "" when ctx is
// nil or holds no string request ID.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDContextKey{}).(string)
	return id
}

// RequestIDConfig holds configuration for the Request ID middleware.
type RequestIDConfig struct {
	// Header is the request/response header for the request ID.
	// Default: HeaderXRequestID ("X-Request-ID")
	Header string
	// Generator generates a unique request ID. Default: 16-byte hex.
	Generator func() string
	// Skipper optionally skips certain requests.
	Skipper zen.SkipFunc
}

// DefaultRequestIDConfig returns a RequestIDConfig with sensible defaults.
func DefaultRequestIDConfig() RequestIDConfig {
	return RequestIDConfig{
		Header: HeaderXRequestID,
	}
}

func defaultRequestIDGenerator() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// RequestID returns middleware that injects a request ID into the request
// context and response header. If the client sends a request ID header, it
// is used as-is; otherwise a new ID is generated.
func RequestID() zen.HandlerFunc {
	return RequestIDWithConfig(DefaultRequestIDConfig())
}

// RequestIDWithConfig returns Request ID middleware with the given config.
func RequestIDWithConfig(config RequestIDConfig) zen.HandlerFunc {
	if config.Header == "" {
		config.Header = HeaderXRequestID
	}
	if config.Generator == nil {
		config.Generator = defaultRequestIDGenerator
	}

	return func(c *zen.Ctx) error {
		if skipped, err := skipIfSkipped(c, config.Skipper); skipped {
			return err
		}

		id := c.Request.Header.Get(config.Header)
		if id == "" {
			id = config.Generator()
		}

		c.Response.Header().Set(config.Header, id)
		c.Set("request_id", id)
		c.Request = c.Request.WithContext(ContextWithRequestID(c.Request.Context(), id))

		return c.Next()
	}
}

// GetRequestID retrieves the request ID. The standard request context takes
// precedence; the "request_id" store key is a fallback for values set manually.
func GetRequestID(c *zen.Ctx) string {
	if c.Request != nil {
		if id := RequestIDFromContext(c.Request.Context()); id != "" {
			return id
		}
	}
	if val, ok := c.Get("request_id"); ok {
		if id, ok := val.(string); ok {
			return id
		}
	}
	return ""
}
