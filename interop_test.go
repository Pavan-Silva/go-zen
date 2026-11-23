package zen

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type ctxTestKey struct{}

type taggingWriter struct {
	http.ResponseWriter
}

func TestWrapMiddleware_ReplacementsReachDownstream(t *testing.T) {
	r := New(":0")
	r.Use(WrapMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("X-Middleware", "yes")
			req = req.WithContext(context.WithValue(req.Context(), ctxTestKey{}, "value"))
			next.ServeHTTP(&taggingWriter{ResponseWriter: w}, req)
		})
	}))

	var sawWriter, sawRequest bool
	r.GET("/wrapped", func(c Ctx) error {
		_, sawWriter = c.Response.(*taggingWriter)
		sawRequest = c.Request.Context().Value(ctxTestKey{}) == "value"
		return c.String(200, "ok")
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/wrapped", nil))

	if !sawWriter {
		t.Fatal("downstream handler did not see the wrapped ResponseWriter")
	}
	if !sawRequest {
		t.Fatal("downstream handler did not see the replaced request")
	}
	if w.Header().Get("X-Middleware") != "yes" {
		t.Fatal("middleware header missing from response")
	}
	if w.Code != 200 || w.Body.String() != "ok" {
		t.Fatalf("response = %d %q, want 200 ok", w.Code, w.Body.String())
	}
}

func TestWrapMiddleware_ShortCircuit(t *testing.T) {
	r := New(":0")
	called := false
	r.GET("/blocked",
		WrapMiddleware(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.WriteHeader(http.StatusForbidden)
			})
		}),
		func(c Ctx) error {
			called = true
			return c.String(200, "ok")
		},
	)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/blocked", nil))

	if called {
		t.Fatal("downstream handler ran despite short circuit")
	}
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestWrapMiddleware_PropagatesHandlerError(t *testing.T) {
	r := New(":0")
	r.GET("/boom",
		WrapMiddleware(func(next http.Handler) http.Handler { return next }),
		func(c Ctx) error { return BadRequest("bad input") },
	)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	if !strings.Contains(w.Body.String(), "bad input") {
		t.Fatalf("body = %q, want error message", w.Body.String())
	}
}

func TestWrapMiddleware_TimeoutHandler(t *testing.T) {
	r := New(":0")
	r.GET("/slow",
		WrapMiddleware(func(next http.Handler) http.Handler {
			return http.TimeoutHandler(next, 10*time.Millisecond, "timeout")
		}),
		func(c Ctx) error {
			time.Sleep(50 * time.Millisecond)
			return c.String(200, "done")
		},
	)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/slow", nil))

	if w.Code != http.StatusServiceUnavailable || w.Body.String() != "timeout" {
		t.Fatalf("response = %d %q, want 503 timeout", w.Code, w.Body.String())
	}
}
