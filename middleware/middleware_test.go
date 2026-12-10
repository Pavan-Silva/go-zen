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
	app := zen.New(":0")
	app.Use(CORS(DefaultCORSConfig()))
	app.GET("/api", func(c zen.Ctx) error {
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
	app.GET("/api", func(c zen.Ctx) error {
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
	app.GET("/api", func(c zen.Ctx) error {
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
	app.GET("/api", func(c zen.Ctx) error {
		c.String(200, "ok")
		return nil
	})
	app.OPTIONS("/api", func(c zen.Ctx) error {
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
	app.GET("/api", func(c zen.Ctx) error {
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
	app.GET("/api", func(c zen.Ctx) error {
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

// CORS must append to an existing Vary header, not overwrite it.
func TestCORS_VaryPreserved(t *testing.T) {
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"https://example.com"}

	app := zen.New(":0")
	app.Use(CORS(cfg))
	app.GET("/api", func(c zen.Ctx) error {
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

func TestRecover(t *testing.T) {
	app := zen.New(":0")
	app.Use(Recover)
	app.GET("/panic", func(c zen.Ctx) error {
		panic("test panic")

	})

	req := httptest.NewRequest("GET", "/panic", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 500 {
		t.Fatalf("status = %d, want 500", w.Code)
	}
}

// Test Compress middleware
func TestCompress_GzipResponse(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/api", func(c zen.Ctx) error {
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", w.Header().Get("Content-Encoding"))
	}
}

func TestCompress_NoGzip_Skip(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/api", func(c zen.Ctx) error {
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("Content-Encoding should not be set")
	}
}

func TestCompress_Level(t *testing.T) {
	app := zen.New(":0")
	app.Use(CompressWithLevel(gzip.BestSpeed))
	app.GET("/api", func(c zen.Ctx) error {
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("Content-Encoding should be gzip")
	}
}

// A panic with Recover + Compress must produce a real 500, not an empty 200.
func TestCompress_RecoverPanic(t *testing.T) {
	app := zen.New(":0")
	app.Use(Recover, Compress())
	app.GET("/boom", func(c zen.Ctx) error {
		panic("kaboom")

	})

	req := httptest.NewRequest("GET", "/boom", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 500 {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Internal Server Error") {
		t.Fatalf("body = %q, want it to contain the 500 message", w.Body.String())
	}
}

// The first WriteHeader must win, matching the http.ResponseWriter contract.
func TestCompress_WriteHeaderFirstWins(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/twice", func(c zen.Ctx) error {
		c.Response.WriteHeader(404)
		c.Response.WriteHeader(200)
		_, _ = c.Response.Write([]byte("body"))
		return nil
	})

	req := httptest.NewRequest("GET", "/twice", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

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
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/events", func(c zen.Ctx) error {
		_ = c.SSEvent("msg", "first")
		_ = c.SSEvent("msg", "second")
		return nil
	})

	req := httptest.NewRequest("GET", "/events", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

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
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/api", func(c zen.Ctx) error {
		c.Response.Header().Set("Vary", "Origin")
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	vals := w.Header().Values("Vary")
	if !slices.Contains(vals, "Origin") || !slices.Contains(vals, "Accept-Encoding") {
		t.Fatalf("Vary = %v, want both Origin and Accept-Encoding", vals)
	}
}

// A handler that only sets a status without a body (e.g. 204/304) must not be
// rewritten to 200 by the deferred compression flush.
func TestCompress_StatusOnly(t *testing.T) {
	for _, status := range []int{204, 304} {
		app := zen.New(":0")
		app.Use(Compress())
		app.GET("/status", func(c zen.Ctx) error {
			c.Status(status)
			return nil
		})

		req := httptest.NewRequest("GET", "/status", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		if w.Code != status {
			t.Fatalf("status = %d, want %d", w.Code, status)
		}
	}
}

func TestLogger_SingleWriteHeader(t *testing.T) {
	app := zen.New(":0")
	app.Use(Logger)
	app.GET("/twice", func(c zen.Ctx) error {
		c.Response.WriteHeader(404)
		c.Response.WriteHeader(200)
		return nil
	})

	req := httptest.NewRequest("GET", "/twice", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 404 {
		t.Fatalf("status = %d, want 404 (first WriteHeader must win)", w.Code)
	}
}

func TestRequestID_Default(t *testing.T) {
	app := zen.New(":0")
	app.Use(RequestID())
	app.GET("/", func(c zen.Ctx) error {
		id := GetRequestID(c)
		if id == "" {
			t.Fatal("expected non-empty request ID")
		}
		c.String(200, id)
		return nil
	})

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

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

func TestRequestID_ClientProvided(t *testing.T) {
	app := zen.New(":0")
	app.Use(RequestID())
	app.GET("/", func(c zen.Ctx) error {
		c.String(200, GetRequestID(c))
		return nil
	})

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Request-ID", "client-id-123")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Body.String() != "client-id-123" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "client-id-123")
	}
}

func TestRequestID_CustomHeader(t *testing.T) {
	cfg := DefaultRequestIDConfig()
	cfg.Header = "X-Trace-ID"
	cfg.Generator = func() string { return "trace-42" }

	app := zen.New(":0")
	app.Use(RequestIDWithConfig(cfg))
	app.GET("/", func(c zen.Ctx) error {
		c.String(200, GetRequestID(c))
		return nil
	})

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Header().Get("X-Trace-Id") != "trace-42" {
		t.Fatalf("X-Trace-Id = %q, want %q", w.Header().Get("X-Trace-Id"), "trace-42")
	}
}

func TestRequestID_Skipper(t *testing.T) {
	cfg := DefaultRequestIDConfig()
	cfg.Skipper = func(r *http.Request) bool {
		return r.URL.Path == "/skip"
	}

	app := zen.New(":0")
	app.Use(RequestIDWithConfig(cfg))
	app.GET("/skip", func(c zen.Ctx) error {
		c.String(200, GetRequestID(c))
		return nil
	})

	req := httptest.NewRequest("GET", "/skip", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Header().Get("X-Request-ID") != "" {
		t.Fatal("expected no X-Request-ID for skipped request")
	}
}

func TestRequestID_ContextValue(t *testing.T) {
	app := zen.New(":0")
	app.Use(RequestIDWithConfig(RequestIDConfig{
		Generator: func() string { return "generated-id" },
	}))
	app.GET("/", func(c zen.Ctx) error {
		if got := RequestIDFromContext(c.Request.Context()); got != "generated-id" {
			t.Errorf("context request ID = %q, want %q", got, "generated-id")
		}
		if got := GetRequestID(c); got != "generated-id" {
			t.Errorf("GetRequestID = %q, want %q", got, "generated-id")
		}
		return c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := w.Header().Get(HeaderXRequestID); got != "generated-id" {
		t.Errorf("response header = %q, want %q", got, "generated-id")
	}
}

func TestRequestID_ClientProvidedInContext(t *testing.T) {
	app := zen.New(":0")
	app.Use(RequestID())
	app.GET("/", func(c zen.Ctx) error {
		if got := RequestIDFromContext(c.Request.Context()); got != "client-id-123" {
			t.Errorf("context request ID = %q, want %q", got, "client-id-123")
		}
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(HeaderXRequestID, "client-id-123")
	app.ServeHTTP(httptest.NewRecorder(), req)
}

func TestRequestID_ContextTakesPrecedenceOverStore(t *testing.T) {
	app := zen.New(":0")
	app.Use(RequestIDWithConfig(RequestIDConfig{
		Generator: func() string { return "context-id" },
	}))
	app.GET("/", func(c zen.Ctx) error {
		c.Set("request_id", "store-id")
		if got := GetRequestID(c); got != "context-id" {
			t.Errorf("GetRequestID = %q, want %q", got, "context-id")
		}
		return c.String(http.StatusOK, "ok")
	})

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}

func TestRequestID_ManualStoreFallback(t *testing.T) {
	app := zen.New(":0")
	app.GET("/", func(c zen.Ctx) error {
		c.Set("request_id", "manual-id")
		if got := GetRequestID(c); got != "manual-id" {
			t.Errorf("GetRequestID = %q, want %q", got, "manual-id")
		}
		return c.String(http.StatusOK, "ok")
	})

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}

func TestRequestID_SkipperLeavesContextEmpty(t *testing.T) {
	cfg := DefaultRequestIDConfig()
	cfg.Skipper = func(r *http.Request) bool { return r.URL.Path == "/skip" }

	app := zen.New(":0")
	app.Use(RequestIDWithConfig(cfg))
	app.GET("/skip", func(c zen.Ctx) error {
		if got := RequestIDFromContext(c.Request.Context()); got != "" {
			t.Errorf("context request ID = %q, want empty", got)
		}
		return c.String(http.StatusOK, "ok")
	})

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/skip", nil))
}

func TestRequestIDFromContext_NilContext(t *testing.T) {
	if got := RequestIDFromContext(nil); got != "" {
		t.Errorf("RequestIDFromContext(nil) = %q, want empty", got)
	}
}
