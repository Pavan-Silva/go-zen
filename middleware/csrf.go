package middleware

import (
	"net/http"

	"github.com/Pavan-Silva/go-zen/v2"
)

// CrossOriginProtectionConfig configures the native Go Cross-Origin CSRF protection.
type CrossOriginProtectionConfig struct {
	Skipper                zen.SkipFunc          // Optional function to skip CSRF checks for certain requests.
	TrustedOrigins         []string              // Origins trusted to make cross-origin requests.
	InsecureBypassPatterns []string              // URL patterns that bypass CSRF protection.
	DenyHandler            func(c zen.Ctx) error // Custom handler invoked when a request is denied.
}

// DefaultCrossOriginProtectionConfig returns an empty configuration structure.
func DefaultCrossOriginProtectionConfig() CrossOriginProtectionConfig {
	return CrossOriginProtectionConfig{}
}

// CrossOriginProtection returns CSRF middleware using http.CrossOriginProtection.
func CrossOriginProtection() zen.HandlerFunc {
	return CrossOriginProtectionWithConfig(DefaultCrossOriginProtectionConfig())
}

// CrossOriginProtectionWithConfig returns the same middleware with custom settings.
func CrossOriginProtectionWithConfig(config CrossOriginProtectionConfig) zen.HandlerFunc {
	// Initialize the official standard library engine
	cop := http.NewCrossOriginProtection()

	for _, origin := range config.TrustedOrigins {
		if err := cop.AddTrustedOrigin(origin); err != nil {
			panic("CSRF: unable to add trusted origin: " + err.Error())
		}
	}
	for _, pattern := range config.InsecureBypassPatterns {
		cop.AddInsecureBypassPattern(pattern)
	}

	return func(c zen.Ctx) error {
		// Respect the custom framework skipper guard
		if skipped, err := skipIfSkipped(c, config.Skipper); skipped {
			return err
		}

		// Let the standard library inspect browser-native context headers (Sec-Fetch-Site / Origin)
		if err := cop.Check(c.Request); err != nil {
			if config.DenyHandler != nil {
				return config.DenyHandler(c)
			}
			return &zen.HTTPError{
				Status:  http.StatusForbidden,
				Message: http.StatusText(http.StatusForbidden),
			}
		}

		return c.Next()
	}
}
