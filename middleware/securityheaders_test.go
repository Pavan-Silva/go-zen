package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

func TestSecurityHeaders_Defaults(t *testing.T) {
	app := zen.New(":0")
	app.Use(SecurityHeaders())
	app.GET("/", func(c *zen.Ctx) error {
		return c.String(http.StatusOK, "ok")
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	want := map[string]string{
		"Content-Security-Policy":      "default-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'; object-src 'none'",
		"Strict-Transport-Security":    "max-age=31536000; includeSubDomains",
		"X-Content-Type-Options":       "nosniff",
		"X-Frame-Options":              "DENY",
		"Referrer-Policy":              "strict-origin-when-cross-origin",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Permissions-Policy":           "camera=(), geolocation=(), microphone=()",
	}
	for header, expected := range want {
		if got := rec.Header().Get(header); got != expected {
			t.Errorf("%s = %q, want %q", header, got, expected)
		}
	}
}

func TestSecurityHeaders_HandlerCanOverride(t *testing.T) {
	app := zen.New(":0")
	app.Use(SecurityHeaders())
	app.GET("/", func(c *zen.Ctx) error {
		c.Response.Header().Set("X-Frame-Options", "SAMEORIGIN")
		return c.String(http.StatusOK, "ok")
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := rec.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("X-Frame-Options = %q, want handler value SAMEORIGIN", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

func TestSecurityHeaders_PreservesEarlierMiddlewareHeader(t *testing.T) {
	app := zen.New(":0")
	app.Use(func(c *zen.Ctx) error {
		c.Response.Header().Set("Content-Security-Policy", "default-src https:")
		return c.Next()
	})
	app.Use(SecurityHeaders())
	app.GET("/", func(c *zen.Ctx) error {
		return c.String(http.StatusOK, "ok")
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := rec.Header().Get("Content-Security-Policy"); got != "default-src https:" {
		t.Fatalf("Content-Security-Policy = %q, want earlier middleware value", got)
	}
}

func TestSecurityHeaders_Skipper(t *testing.T) {
	app := zen.New(":0")
	cfg := DefaultSecurityHeadersConfig()
	cfg.Skipper = func(r *http.Request) bool { return r.URL.Path == "/skip" }
	app.Use(SecurityHeadersWithConfig(cfg))
	app.GET("/skip", func(c *zen.Ctx) error { return c.String(http.StatusOK, "skip") })
	app.GET("/keep", func(c *zen.Ctx) error { return c.String(http.StatusOK, "keep") })

	skipRec := httptest.NewRecorder()
	app.ServeHTTP(skipRec, httptest.NewRequest(http.MethodGet, "/skip", nil))
	if got := skipRec.Header().Get("X-Content-Type-Options"); got != "" {
		t.Fatalf("skipped request got X-Content-Type-Options = %q, want empty", got)
	}

	keepRec := httptest.NewRecorder()
	app.ServeHTTP(keepRec, httptest.NewRequest(http.MethodGet, "/keep", nil))
	if got := keepRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("kept request X-Content-Type-Options = %q, want nosniff", got)
	}
}

func TestSecurityHeaders_ConfiguredFieldsOnly(t *testing.T) {
	app := zen.New(":0")
	app.Use(SecurityHeadersWithConfig(SecurityHeadersConfig{XFrameOptions: "SAMEORIGIN"}))
	app.GET("/", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := rec.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("X-Frame-Options = %q, want SAMEORIGIN", got)
	}
	for _, header := range []string{
		"Content-Security-Policy",
		"Strict-Transport-Security",
		"X-Content-Type-Options",
		"Referrer-Policy",
		"Cross-Origin-Opener-Policy",
		"Cross-Origin-Resource-Policy",
		"Permissions-Policy",
	} {
		if got := rec.Header().Get(header); got != "" {
			t.Errorf("%s = %q, want omitted", header, got)
		}
	}
}

func TestSecurityHeaders_ErrorResponsesCarryHeaders(t *testing.T) {
	app := zen.New(":0")
	app.Use(SecurityHeaders())
	app.GET("/", func(c *zen.Ctx) error {
		return zen.NewHTTPError(http.StatusBadRequest, "bad")
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff on error response", got)
	}
}
