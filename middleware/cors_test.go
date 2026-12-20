package middleware

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

func corsTestEngine() (*zen.Engine, *bool) {
	app := zen.New(":0")
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"http://good.example"}
	app.Use(CORS(cfg))

	called := false
	app.OPTIONS("/api/thing", func(c *zen.Ctx) error { called = true; c.String(http.StatusOK, "options-ok"); return nil })
	return app, &called
}

// Regression: every OPTIONS request with an Origin header used to be treated
// as a preflight and answered 204, bypassing registered OPTIONS handlers even
// when the request was not a preflight.
func TestCORS_PlainOptionsReachesHandler(t *testing.T) {
	app, called := corsTestEngine()

	req := httptest.NewRequest("OPTIONS", "/api/thing", nil)
	req.Header.Set("Origin", "http://good.example")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if !*called {
		t.Fatalf("OPTIONS handler bypassed (status %d) for non-preflight request", w.Code)
	}
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 from OPTIONS handler, got %d", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://good.example" {
		t.Errorf("CORS response headers missing, got Allow-Origin=%q", got)
	}
}

func TestCORS_PreflightStillIntercepted(t *testing.T) {
	app, _ := corsTestEngine()

	req := httptest.NewRequest("OPTIONS", "/api/thing", nil)
	req.Header.Set("Origin", "http://good.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("preflight should be answered with 204, got %d", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Methods"); got == "" {
		t.Error("preflight response missing Access-Control-Allow-Methods")
	}
}

func TestCORS_OptionsWithoutOriginReachesHandler(t *testing.T) {
	app, called := corsTestEngine()

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("OPTIONS", "/api/thing", nil))

	if !*called || w.Code != http.StatusOK {
		t.Errorf("same-origin OPTIONS without Origin header must reach handler, called=%v status=%d", *called, w.Code)
	}
}

func TestCORS_DisallowedOriginSetsVaryOrigin(t *testing.T) {
	app, _ := corsTestEngine()

	req := httptest.NewRequest("OPTIONS", "/api/thing", nil)
	req.Header.Set("Origin", "http://bad.example")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 for a disallowed origin", w.Code)
	}

	found := false
	for _, value := range w.Header().Values("Vary") {
		if value == "Origin" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("Vary = %v, want an Origin entry", w.Header().Values("Vary"))
	}
}

func TestCORS_Default(t *testing.T) {
	app := zen.New(":0")
	app.Use(CORS(DefaultCORSConfig()))
	app.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	// No Origin header → pass through, no CORS headers
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("ACAO should not be set")
	}
}

func TestCORS_SpecificOrigin(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"https://app.example.com"}
	cfg.AllowCredentials = true

	app := zen.New(":0")
	app.Use(CORS(cfg))
	app.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Origin", "https://app.example.com")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" {
		t.Fatalf("ACAO = %q", w.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestCORS_OriginNotAllowed(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"https://allowed.com"}

	app := zen.New(":0")
	app.Use(CORS(cfg))
	app.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Origin", "https://not-allowed.com")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("ACAO should not be set for disallowed origin")
	}
}

func TestCORS_Preflight(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"https://example.com"}

	app := zen.New(":0")
	app.Use(CORS(cfg))
	app.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})
	app.OPTIONS("/api", func(c *zen.Ctx) error {
		c.Status(http.StatusNoContent)
		return nil
	})

	req := httptest.NewRequest("OPTIONS", "/api", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 204 {
		t.Fatalf("status = %d, want 204", w.Code)
	}
}

func TestCORS_AllowCredentials(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"https://app.example.com"}
	cfg.AllowCredentials = true

	app := zen.New(":0")
	app.Use(CORS(cfg))
	app.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Origin", "https://app.example.com")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" {
		t.Fatalf("ACAO = %q, want origin", w.Header().Get("Access-Control-Allow-Origin"))
	}
	if w.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatal("ACAC should be true")
	}
}

func TestCORS_NoCredentials_UsesWildcard(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"*"}
	cfg.AllowCredentials = false

	app := zen.New(":0")
	app.Use(CORS(cfg))
	app.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("ACAO = %q, want *", w.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestCORS_WildcardWithCredentialsPanics(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"*"}
	cfg.AllowCredentials = true

	got := panicValue(func() { CORS(cfg) })
	if got != `middleware: CORS wildcard origin "*" cannot be combined with AllowCredentials` {
		t.Fatalf("panic = %#v, want wildcard+credentials rejection", got)
	}
}

func TestCORS_InvalidConfigPanics(t *testing.T) {
	tests := []struct {
		name string
		edit func(*CORSConfig)
		want string
	}{
		{
			name: "empty AllowedMethods",
			edit: func(c *CORSConfig) { c.AllowedMethods = nil },
			want: "middleware: CORS AllowedMethods must not be empty",
		},
		{
			name: "negative MaxAge",
			edit: func(c *CORSConfig) { c.MaxAge = -1 },
			want: "middleware: CORS MaxAge must not be negative",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultCORSConfig()
			tc.edit(&cfg)
			if got := panicValue(func() { CORS(cfg) }); got != tc.want {
				t.Fatalf("panic = %#v, want %q", got, tc.want)
			}
		})
	}
}

// CORS must append to an existing Vary header, not overwrite it.
func TestCORS_VaryPreserved(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"https://example.com"}

	app := zen.New(":0")
	app.Use(CORS(cfg))
	app.GET("/api", func(c *zen.Ctx) error {
		c.Response.Header().Add("Vary", "X-Custom")
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	vals := w.Header().Values("Vary")
	if !slices.Contains(vals, "Origin") || !slices.Contains(vals, "X-Custom") {
		t.Fatalf("Vary = %v, want both Origin and X-Custom", vals)
	}
}
