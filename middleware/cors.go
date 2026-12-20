package middleware

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Pavan-Silva/go-zen/v2"
)

// CORSConfig holds CORS middleware configuration.
type CORSConfig struct {
	AllowedOrigins   []string // Origins allowed to make cross-origin requests.
	AllowedMethods   []string // HTTP methods allowed for CORS requests.
	AllowedHeaders   []string // HTTP headers allowed in CORS requests.
	ExposeHeaders    []string // Headers exposed to the client in the response.
	AllowCredentials bool     // Whether to allow credentials (cookies, auth headers).
	MaxAge           int      // Seconds the preflight result can be cached.
}

// DefaultCORSConfig returns a CORSConfig with secure defaults.
func DefaultCORSConfig() CORSConfig {
	return CORSConfig{
		AllowedOrigins: nil, // Locked down by default
		AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS"},
		AllowedHeaders: []string{"Content-Type", "Authorization", "Accept", "X-Requested-With"},
		ExposeHeaders:  []string{"Content-Length", "Date"},
		MaxAge:         3600,
	}
}

// CORS returns a CORS middleware handler. It panics when AllowedMethods is
// empty, MaxAge is negative, or AllowedOrigins contains "*" together with
// AllowCredentials.
func CORS(config CORSConfig) zen.HandlerFunc {
	if len(config.AllowedMethods) == 0 {
		panic("middleware: CORS AllowedMethods must not be empty")
	}
	if config.MaxAge < 0 {
		panic("middleware: CORS MaxAge must not be negative")
	}

	// Pre-compute configuration values.
	allowedOriginsMap := make(map[string]struct{}, len(config.AllowedOrigins))
	allowAll := false

	for _, origin := range config.AllowedOrigins {
		if origin == "*" {
			allowAll = true
			break
		}
		allowedOriginsMap[origin] = struct{}{}
	}
	if allowAll && config.AllowCredentials {
		panic(`middleware: CORS wildcard origin "*" cannot be combined with AllowCredentials`)
	}

	allowedMethodsStr := strings.Join(config.AllowedMethods, ", ")
	allowedHeadersStr := strings.Join(config.AllowedHeaders, ", ")
	exposeHeadersStr := strings.Join(config.ExposeHeaders, ", ")
	maxAgeStr := strconv.Itoa(config.MaxAge)

	return func(c *zen.Ctx) error {
		respHeaders := c.Response.Header()
		origin := ""
		if ov := c.Request.Header["Origin"]; len(ov) > 0 {
			origin = ov[0]
		}

		// No Origin header means this is not a cross-origin request.
		if origin == "" {
			return c.Next()
		}

		// Check origin against allowed list.
		if !allowAll {
			if _, allowed := allowedOriginsMap[origin]; !allowed {
				// Caches must not reuse an allowed response for this origin.
				respHeaders.Add("Vary", "Origin")
				return zen.NewHTTPError(http.StatusForbidden, "CORS: Origin Disallowed")
			}
		}

		// Set CORS headers. "*" is only echoed with no credentials; with
		// AllowCredentials, or when the origin is allow-listed, the request
		// Origin is reflected back.
		if allowAll && !config.AllowCredentials {
			respHeaders["Access-Control-Allow-Origin"] = []string{"*"}
		} else {
			respHeaders["Access-Control-Allow-Origin"] = []string{origin}
			// Vary header for CDN caching. Append so pre-existing Vary
			// values (e.g. Accept-Encoding from the compress middleware)
			// are preserved.
			respHeaders.Add("Vary", "Origin")
		}

		// Set optional CORS headers.
		if exposeHeadersStr != "" {
			respHeaders["Access-Control-Expose-Headers"] = []string{exposeHeadersStr}
		}
		if config.AllowCredentials {
			respHeaders["Access-Control-Allow-Credentials"] = []string{"true"}
		}

		// Handle preflight requests. Per the Fetch spec a preflight is an
		// OPTIONS request carrying Access-Control-Request-Method; plain
		// OPTIONS requests (even with an Origin header) must reach the
		// router so user-registered OPTIONS handlers keep working.
		if c.Request.Method == http.MethodOptions &&
			c.Request.Header.Get("Access-Control-Request-Method") != "" {
			respHeaders["Access-Control-Allow-Methods"] = []string{allowedMethodsStr}
			respHeaders["Access-Control-Allow-Headers"] = []string{allowedHeadersStr}
			respHeaders["Access-Control-Max-Age"] = []string{maxAgeStr}

			// Return 204 for preflight.
			c.Response.WriteHeader(http.StatusNoContent)
			return nil
		}

		// Continue to next handler.
		return c.Next()
	}
}
