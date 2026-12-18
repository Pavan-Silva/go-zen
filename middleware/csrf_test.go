package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

func TestCrossOriginProtection_SafeMethods(t *testing.T) {
	register := func(app *zen.Engine, method, path string, handler zen.HandlerFunc) {
		switch method {
		case "GET":
			app.GET(path, handler)
		case "HEAD":
			app.HEAD(path, handler)
		case "OPTIONS":
			app.OPTIONS(path, handler)
		}
	}
	methods := []string{"GET", "HEAD", "OPTIONS"}
	for _, method := range methods {
		app := zen.New(":0")
		app.Use(CrossOriginProtection())
		register(app, method, "/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

		req := httptest.NewRequest(method, "/api", nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		if w.Code != 200 {
			t.Fatalf("method %s: status = %d, want 200", method, w.Code)
		}
	}
}

func TestCrossOriginProtection_UnsafeMethodsNoHeaders(t *testing.T) {
	register := func(app *zen.Engine, method, path string, handler zen.HandlerFunc) {
		switch method {
		case "POST":
			app.POST(path, handler)
		case "PUT":
			app.PUT(path, handler)
		case "DELETE":
			app.DELETE(path, handler)
		case "PATCH":
			app.PATCH(path, handler)
		}
	}
	methods := []string{"POST", "PUT", "DELETE", "PATCH"}
	for _, method := range methods {
		app := zen.New(":0")
		app.Use(CrossOriginProtection())
		register(app, method, "/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

		req := httptest.NewRequest(method, "/api", nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		// No Sec-Fetch-Site, no Origin → allowed (assumed same-origin or non-browser)
		if w.Code != 200 {
			t.Fatalf("method %s: status = %d, want 200", method, w.Code)
		}
	}
}

func TestCrossOriginProtection_SecFetchSiteSameOrigin(t *testing.T) {
	app := zen.New(":0")
	app.Use(CrossOriginProtection())
	app.POST("/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

	req := httptest.NewRequest("POST", "/api", nil)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestCrossOriginProtection_SecFetchSiteNone(t *testing.T) {
	app := zen.New(":0")
	app.Use(CrossOriginProtection())
	app.POST("/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

	req := httptest.NewRequest("POST", "/api", nil)
	req.Header.Set("Sec-Fetch-Site", "none")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestCrossOriginProtection_SecFetchSiteCrossSite(t *testing.T) {
	app := zen.New(":0")
	app.Use(CrossOriginProtection())
	app.POST("/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

	req := httptest.NewRequest("POST", "/api", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 403 {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestCrossOriginProtection_SecFetchSiteSameSite(t *testing.T) {
	app := zen.New(":0")
	app.Use(CrossOriginProtection())
	app.POST("/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

	req := httptest.NewRequest("POST", "/api", nil)
	req.Header.Set("Sec-Fetch-Site", "same-site")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 403 {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestCrossOriginProtection_OriginMatch(t *testing.T) {
	app := zen.New(":0")
	app.Use(CrossOriginProtection())
	app.POST("/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

	req := httptest.NewRequest("POST", "/api", nil)
	req.Host = "example.com"
	req.Header.Set("Origin", "http://example.com")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestCrossOriginProtection_OriginMismatch(t *testing.T) {
	app := zen.New(":0")
	app.Use(CrossOriginProtection())
	app.POST("/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

	req := httptest.NewRequest("POST", "/api", nil)
	req.Host = "example.com"
	req.Header.Set("Origin", "http://evil.com")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 403 {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestCrossOriginProtection_TrustedOrigin(t *testing.T) {
	cfg := DefaultCrossOriginProtectionConfig()
	cfg.TrustedOrigins = []string{"https://trusted.example.com"}
	app := zen.New(":0")
	app.Use(CrossOriginProtectionWithConfig(cfg))
	app.POST("/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

	req := httptest.NewRequest("POST", "/api", nil)
	req.Host = "app.example.com"
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Origin", "https://trusted.example.com")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestCrossOriginProtection_BypassPattern(t *testing.T) {
	cfg := DefaultCrossOriginProtectionConfig()
	cfg.InsecureBypassPatterns = []string{"POST /api"}
	app := zen.New(":0")
	app.Use(CrossOriginProtectionWithConfig(cfg))
	app.POST("/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

	req := httptest.NewRequest("POST", "/api", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestCrossOriginProtection_DenyHandler(t *testing.T) {
	cfg := DefaultCrossOriginProtectionConfig()
	cfg.DenyHandler = func(c *zen.Ctx) error {
		c.String(400, "custom csrf error")
		return nil
	}
	app := zen.New(":0")
	app.Use(CrossOriginProtectionWithConfig(cfg))
	app.POST("/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

	req := httptest.NewRequest("POST", "/api", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	if w.Body.String() != "custom csrf error" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "custom csrf error")
	}
}

func TestCrossOriginProtection_Skipper(t *testing.T) {
	cfg := DefaultCrossOriginProtectionConfig()
	cfg.Skipper = func(r *http.Request) bool {
		return r.URL.Path == "/skip"
	}
	app := zen.New(":0")
	app.Use(CrossOriginProtectionWithConfig(cfg))
	app.POST("/skip", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

	req := httptest.NewRequest("POST", "/skip", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestCrossOriginProtection_DefaultConfig(t *testing.T) {
	cfg := DefaultCrossOriginProtectionConfig()
	if cfg.TrustedOrigins != nil {
		t.Fatal("TrustedOrigins should be nil by default")
	}
	if cfg.InsecureBypassPatterns != nil {
		t.Fatal("InsecureBypassPatterns should be nil by default")
	}
	if cfg.DenyHandler != nil {
		t.Fatal("DenyHandler should be nil by default")
	}
	if cfg.Skipper != nil {
		t.Fatal("Skipper should be nil by default")
	}
}

func TestCrossOriginProtection_SafeMethodWithCrossSite(t *testing.T) {
	app := zen.New(":0")
	app.Use(CrossOriginProtection())
	app.GET("/api", func(c *zen.Ctx) error { c.String(200, "ok"); return nil })

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	// Safe methods are always allowed regardless of Sec-Fetch-Site
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}
