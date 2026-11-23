package middleware

import (
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

func TestCORS_Default(t *testing.T) {
	r := zen.New(":0")
	r.Use(CORS(DefaultCORSConfig()))
	r.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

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

	r := zen.New(":0")
	r.Use(CORS(cfg))
	r.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Origin", "https://app.example.com")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" {
		t.Fatalf("ACAO = %q", w.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestCORS_OriginNotAllowed(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"https://allowed.com"}

	r := zen.New(":0")
	r.Use(CORS(cfg))
	r.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Origin", "https://not-allowed.com")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("ACAO should not be set for disallowed origin")
	}
}

func TestCORS_Preflight(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"https://example.com"}

	r := zen.New(":0")
	r.Use(CORS(cfg))
	r.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})
	r.OPTIONS("/api", func(c *zen.Ctx) error {
		c.Status(http.StatusNoContent)
		return nil
	})

	req := httptest.NewRequest("OPTIONS", "/api", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 204 {
		t.Fatalf("status = %d, want 204", w.Code)
	}
}

func TestCORS_AllowCredentials(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"https://app.example.com"}
	cfg.AllowCredentials = true

	r := zen.New(":0")
	r.Use(CORS(cfg))
	r.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Origin", "https://app.example.com")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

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

	r := zen.New(":0")
	r.Use(CORS(cfg))
	r.GET("/api", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("ACAO = %q, want *", w.Header().Get("Access-Control-Allow-Origin"))
	}
}

// CORS must append to an existing Vary header, not overwrite it.
func TestCORS_VaryPreserved(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"https://example.com"}

	r := zen.New(":0")
	r.Use(CORS(cfg))
	r.GET("/api", func(c *zen.Ctx) error {
		c.Response.Header().Add("Vary", "X-Custom")
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	vals := w.Header().Values("Vary")
	if !slices.Contains(vals, "Origin") || !slices.Contains(vals, "X-Custom") {
		t.Fatalf("Vary = %v, want both Origin and X-Custom", vals)
	}
}

func TestRecover(t *testing.T) {
	r := zen.New(":0")
	r.Use(Recover)
	r.GET("/panic", func(c *zen.Ctx) error {
		panic("test panic")
		return nil
	})

	req := httptest.NewRequest("GET", "/panic", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 500 {
		t.Fatalf("status = %d, want 500", w.Code)
	}
}

func TestLogger(t *testing.T) {
	r := zen.New(":0")
	r.Use(Logger)
	r.GET("/log", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/log", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestClientIP_XForwardedFor(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 5.6.7.8")
	req.RemoteAddr = "127.0.0.1:12345"

	c := &zen.Ctx{Request: req}
	got := c.ClientIP()
	if got != "1.2.3.4" {
		t.Fatalf("ip = %q, want %q", got, "1.2.3.4")
	}
}

func TestClientIP_XRealIP(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Real-IP", "10.0.0.1")
	req.RemoteAddr = "127.0.0.1:12345"

	c := &zen.Ctx{Request: req}
	got := c.ClientIP()
	if got != "10.0.0.1" {
		t.Fatalf("ip = %q, want %q", got, "10.0.0.1")
	}
}

func TestClientIP_RemoteAddr(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.168.1.1:54321"

	c := &zen.Ctx{Request: req}
	got := c.ClientIP()
	if got != "192.168.1.1" {
		t.Fatalf("ip = %q, want %q", got, "192.168.1.1")
	}
}

// Test Compress middleware
func TestCompress_GzipResponse(t *testing.T) {
	r := zen.New(":0")
	r.Use(Compress())
	r.GET("/api", func(c *zen.Ctx) error {
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", w.Header().Get("Content-Encoding"))
	}
}

func TestCompress_NoGzip_Skip(t *testing.T) {
	r := zen.New(":0")
	r.Use(Compress())
	r.GET("/api", func(c *zen.Ctx) error {
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("Content-Encoding should not be set")
	}
}

func TestCompress_Level(t *testing.T) {
	r := zen.New(":0")
	r.Use(CompressWithLevel(gzip.BestSpeed))
	r.GET("/api", func(c *zen.Ctx) error {
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("Content-Encoding should be gzip")
	}
}

// A panic with Recover + Compress must produce a real 500, not an empty 200.
func TestCompress_RecoverPanic(t *testing.T) {
	r := zen.New(":0")
	r.Use(Recover, Compress())
	r.GET("/boom", func(c *zen.Ctx) error {
		panic("kaboom")
		return nil
	})

	req := httptest.NewRequest("GET", "/boom", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 500 {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Internal Server Error") {
		t.Fatalf("body = %q, want it to contain the 500 message", w.Body.String())
	}
}

// The first WriteHeader must win, matching the http.ResponseWriter contract.
func TestCompress_WriteHeaderFirstWins(t *testing.T) {
	r := zen.New(":0")
	r.Use(Compress())
	r.GET("/twice", func(c *zen.Ctx) error {
		c.Response.WriteHeader(404)
		c.Response.WriteHeader(200)
		_, _ = c.Response.Write([]byte("body"))
		return nil
	})

	req := httptest.NewRequest("GET", "/twice", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 404 {
		t.Fatalf("status = %d, want 404 (first WriteHeader must win)", w.Code)
	}
	if w.Body.String() != "body" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "body")
	}
}

// Small SSE events must be delivered on Flush even when below the 1 KB
// compression threshold, not withheld until the response completes.
func TestCompress_SSEStreams(t *testing.T) {
	r := zen.New(":0")
	r.Use(Compress())
	r.GET("/events", func(c *zen.Ctx) error {
		_ = c.SSEvent("msg", "first")
		_ = c.SSEvent("msg", "second")
		return nil
	})

	req := httptest.NewRequest("GET", "/events", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get("Content-Encoding") == "gzip" {
		t.Fatal("streaming response should not be gzip compressed")
	}
	body := w.Body.String()
	if !strings.Contains(body, "event: msg") || !strings.Contains(body, "first") || !strings.Contains(body, "second") {
		t.Fatalf("body = %q, want both SSE events delivered", body)
	}
}

// Compress must append to an existing Vary header, not overwrite it.
func TestCompress_VaryAppend(t *testing.T) {
	r := zen.New(":0")
	r.Use(Compress())
	r.GET("/api", func(c *zen.Ctx) error {
		c.Response.Header().Set("Vary", "Origin")
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	vals := w.Header().Values("Vary")
	if !slices.Contains(vals, "Origin") || !slices.Contains(vals, "Accept-Encoding") {
		t.Fatalf("Vary = %v, want both Origin and Accept-Encoding", vals)
	}
}

// A handler that only sets a status without a body (e.g. 204/304) must not be
// rewritten to 200 by the deferred compression flush.
func TestCompress_StatusOnly(t *testing.T) {
	for _, status := range []int{204, 304} {
		r := zen.New(":0")
		r.Use(Compress())
		r.GET("/status", func(c *zen.Ctx) error {
			c.Status(status)
			return nil
		})

		req := httptest.NewRequest("GET", "/status", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != status {
			t.Fatalf("status = %d, want %d", w.Code, status)
		}
	}
}

func TestLogger_SingleWriteHeader(t *testing.T) {
	r := zen.New(":0")
	r.Use(Logger)
	r.GET("/twice", func(c *zen.Ctx) error {
		c.Response.WriteHeader(404)
		c.Response.WriteHeader(200)
		return nil
	})

	req := httptest.NewRequest("GET", "/twice", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 404 {
		t.Fatalf("status = %d, want 404 (first WriteHeader must win)", w.Code)
	}
}

// Test RateLimiter middleware

// Make 3 requests (exceeds limit of 2)

// Different key should be allowed

// Same key as first should be blocked

// Skipped route: unlimited

// Non-skipped route: limited

func TestPprof_Handler(t *testing.T) {
	r := zen.New(":0")
	RegisterPprof(r)

	req := httptest.NewRequest("GET", "/debug/pprof/", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequestID_Default(t *testing.T) {
	r := zen.New(":0")
	r.Use(RequestID())
	r.GET("/", func(c *zen.Ctx) error {
		id := GetRequestID(c)
		if id == "" {
			t.Fatal("expected non-empty request ID")
		}
		c.String(200, id)
		return nil
	})

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get(HeaderXRequestID) == "" {
		t.Fatal("expected X-Request-Id header")
	}
	if w.Body.String() != w.Header().Get(HeaderXRequestID) {
		t.Fatal("response body should match request ID")
	}
}

// TestRequestID_HeaderConstant pins the middleware output to the exported
// HeaderXRequestID constant so a rename on either side fails here.
func TestRequestID_HeaderConstant(t *testing.T) {
	r := zen.New(":0")
	r.Use(RequestID())
	r.GET("/", func(c *zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	r.ServeHTTP(w, req)

	if got := w.Header().Get(HeaderXRequestID); got == "" {
		t.Fatalf("expected non-empty %q response header", HeaderXRequestID)
	}
}

func TestRequestID_ClientProvided(t *testing.T) {
	r := zen.New(":0")
	r.Use(RequestID())
	r.GET("/", func(c *zen.Ctx) error {
		c.String(200, GetRequestID(c))
		return nil
	})

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Request-ID", "client-id-123")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Body.String() != "client-id-123" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "client-id-123")
	}
}

func TestRequestID_CustomHeader(t *testing.T) {
	cfg := DefaultRequestIDConfig()
	cfg.Header = "X-Trace-ID"
	cfg.Generator = func() string { return "trace-42" }

	r := zen.New(":0")
	r.Use(RequestIDWithConfig(cfg))
	r.GET("/", func(c *zen.Ctx) error {
		c.String(200, GetRequestID(c))
		return nil
	})

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Header().Get("X-Trace-Id") != "trace-42" {
		t.Fatalf("X-Trace-Id = %q, want %q", w.Header().Get("X-Trace-Id"), "trace-42")
	}
}

func TestRequestID_Skipper(t *testing.T) {
	cfg := DefaultRequestIDConfig()
	cfg.Skipper = func(r *http.Request) bool {
		return r.URL.Path == "/skip"
	}

	r := zen.New(":0")
	r.Use(RequestIDWithConfig(cfg))
	r.GET("/skip", func(c *zen.Ctx) error {
		c.String(200, GetRequestID(c))
		return nil
	})

	req := httptest.NewRequest("GET", "/skip", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Header().Get("X-Request-ID") != "" {
		t.Fatal("expected no X-Request-ID for skipped request")
	}
}
