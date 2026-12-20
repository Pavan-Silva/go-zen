package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

func TestRequestID_Default(t *testing.T) {
	app := zen.New(":0")
	app.Use(RequestID())
	app.GET("/", func(c *zen.Ctx) error {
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
	app.GET("/", func(c *zen.Ctx) error {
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
	app.GET("/", func(c *zen.Ctx) error {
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
	app.GET("/skip", func(c *zen.Ctx) error {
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
	app.GET("/", func(c *zen.Ctx) error {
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
	app.GET("/", func(c *zen.Ctx) error {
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
	app.GET("/", func(c *zen.Ctx) error {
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
	app.GET("/", func(c *zen.Ctx) error {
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
	app.GET("/skip", func(c *zen.Ctx) error {
		if got := RequestIDFromContext(c.Request.Context()); got != "" {
			t.Errorf("context request ID = %q, want empty", got)
		}
		return c.String(http.StatusOK, "ok")
	})

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/skip", nil))
}

func TestRequestID_ClientIDValidation(t *testing.T) {
	maxLen := strings.Repeat("a", 128)
	tests := []struct {
		name     string
		clientID string
		want     string
	}{
		{name: "valid ID reused", clientID: "trace-123.abc_DEF:/+=~", want: "trace-123.abc_DEF:/+=~"},
		{name: "maximum length reused", clientID: maxLen, want: maxLen},
		{name: "space replaced", clientID: "bad id", want: "generated-id"},
		{name: "control replaced", clientID: "bad\nid", want: "generated-id"},
		{name: "too long replaced", clientID: strings.Repeat("a", 129), want: "generated-id"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := zen.New(":0")
			app.Use(RequestIDWithConfig(RequestIDConfig{
				Generator: func() string { return "generated-id" },
			}))
			app.GET("/", func(c *zen.Ctx) error {
				if got := RequestIDFromContext(c.Request.Context()); got != tc.want {
					t.Errorf("context request ID = %q, want %q", got, tc.want)
				}
				return c.String(http.StatusOK, GetRequestID(c))
			})

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(HeaderXRequestID, tc.clientID)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)

			if w.Body.String() != tc.want {
				t.Errorf("body = %q, want %q", w.Body.String(), tc.want)
			}
			if got := w.Header().Get(HeaderXRequestID); got != tc.want {
				t.Errorf("response header = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRequestID_InvalidGeneratorFallsBackToDefault(t *testing.T) {
	for _, produced := range []string{"", "bad id", "bad\nid", strings.Repeat("a", 129)} {
		app := zen.New(":0")
		app.Use(RequestIDWithConfig(RequestIDConfig{
			Generator: func() string { return produced },
		}))
		app.GET("/", func(c *zen.Ctx) error { return c.String(http.StatusOK, GetRequestID(c)) })

		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		id := w.Header().Get(HeaderXRequestID)
		if len(id) != 32 {
			t.Errorf("generator %q produced fallback ID %q, want 32 hex chars", produced, id)
			continue
		}
		for _, ch := range id {
			if !strings.ContainsRune("0123456789abcdef", ch) {
				t.Errorf("fallback ID %q is not lowercase hex", id)
				break
			}
		}
		if w.Body.String() != id {
			t.Errorf("body = %q, want fallback ID %q", w.Body.String(), id)
		}
	}
}

func TestRequestIDFromContext_NilContext(t *testing.T) {
	if got := RequestIDFromContext(nil); got != "" {
		t.Errorf("RequestIDFromContext(nil) = %q, want empty", got)
	}
}
