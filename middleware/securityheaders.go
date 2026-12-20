package middleware

import (
	"github.com/Pavan-Silva/go-zen/v2"
)

// SecurityHeadersConfig configures the SecurityHeaders middleware. Each header
// field holds the full header value; an empty field omits that header. Start
// from DefaultSecurityHeadersConfig and override fields to keep the rest.
type SecurityHeadersConfig struct {
	// ContentSecurityPolicy sets Content-Security-Policy on responses.
	ContentSecurityPolicy string
	// StrictTransportSecurity sets Strict-Transport-Security. Browsers ignore
	// it on plain-HTTP responses, so it is set on every response when non-empty.
	StrictTransportSecurity string
	// XContentTypeOptions sets X-Content-Type-Options.
	XContentTypeOptions string
	// XFrameOptions sets X-Frame-Options.
	XFrameOptions string
	// ReferrerPolicy sets Referrer-Policy.
	ReferrerPolicy string
	// CrossOriginOpenerPolicy sets Cross-Origin-Opener-Policy.
	CrossOriginOpenerPolicy string
	// CrossOriginResourcePolicy sets Cross-Origin-Resource-Policy.
	CrossOriginResourcePolicy string
	// PermissionsPolicy sets Permissions-Policy.
	PermissionsPolicy string
	// Skipper optionally skips the middleware for selected requests.
	Skipper zen.SkipFunc
}

// DefaultSecurityHeadersConfig returns a secure baseline: a self-only CSP with
// no framing, one-year HSTS with subdomains, nosniff, DENY framing, a
// strict-origin-when-cross-origin referrer policy, same-origin cross-origin
// isolation, and camera/geolocation/microphone disabled.
func DefaultSecurityHeadersConfig() SecurityHeadersConfig {
	return SecurityHeadersConfig{
		ContentSecurityPolicy:     "default-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'; object-src 'none'",
		StrictTransportSecurity:   "max-age=31536000; includeSubDomains",
		XContentTypeOptions:       "nosniff",
		XFrameOptions:             "DENY",
		ReferrerPolicy:            "strict-origin-when-cross-origin",
		CrossOriginOpenerPolicy:   "same-origin",
		CrossOriginResourcePolicy: "same-origin",
		PermissionsPolicy:         "camera=(), geolocation=(), microphone=()",
	}
}

// SecurityHeaders returns middleware that adds baseline browser security
// headers to every response unless the Skipper bypasses the request.
func SecurityHeaders() zen.HandlerFunc {
	return SecurityHeadersWithConfig(DefaultSecurityHeadersConfig())
}

// SecurityHeadersWithConfig returns SecurityHeaders middleware using config.
// Headers already present on the response are left unchanged, and handlers can
// override values after this middleware runs.
func SecurityHeadersWithConfig(config SecurityHeadersConfig) zen.HandlerFunc {
	headers := []struct{ name, value string }{
		{"Content-Security-Policy", config.ContentSecurityPolicy},
		{"Strict-Transport-Security", config.StrictTransportSecurity},
		{"X-Content-Type-Options", config.XContentTypeOptions},
		{"X-Frame-Options", config.XFrameOptions},
		{"Referrer-Policy", config.ReferrerPolicy},
		{"Cross-Origin-Opener-Policy", config.CrossOriginOpenerPolicy},
		{"Cross-Origin-Resource-Policy", config.CrossOriginResourcePolicy},
		{"Permissions-Policy", config.PermissionsPolicy},
	}

	return func(c *zen.Ctx) error {
		if skipped, err := skipIfSkipped(c, config.Skipper); skipped {
			return err
		}

		header := c.Response.Header()
		for _, h := range headers {
			if h.value != "" && header.Get(h.name) == "" {
				header.Set(h.name, h.value)
			}
		}
		return c.Next()
	}
}
