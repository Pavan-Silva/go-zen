package ratelimit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

type stubStrategy struct {
	decision Decision
	err      error
}

func (s stubStrategy) Allow(context.Context, string, time.Time) (Decision, error) {
	return s.decision, s.err
}

type keyCaptureStrategy struct {
	fn func(string)
}

func (s keyCaptureStrategy) Allow(_ context.Context, key string, _ time.Time) (Decision, error) {
	if s.fn != nil {
		s.fn(key)
	}
	return Decision{Allowed: true, Limit: 1}, nil
}

func TestMiddleware_AllowedHeaders(t *testing.T) {
	t.Run("explicit reset", func(t *testing.T) {
		app := zen.New(":0")
		app.Use(Middleware(stubStrategy{decision: Decision{
			Allowed: true, Limit: 2, Remaining: 1, ResetAfter: 1500 * time.Millisecond,
		}}))
		app.GET("/api", func(c *zen.Ctx) error {
			c.Response.Header().Set("X-Observed-Reset", c.Response.Header().Get("RateLimit-Reset"))
			return c.String(200, "ok")
		})

		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))

		if w.Code != http.StatusOK || w.Body.String() != "ok" {
			t.Fatalf("status = %d, body = %q; want 200, ok", w.Code, w.Body.String())
		}
		wantHeaders := map[string]string{
			"RateLimit-Limit":     "2",
			"RateLimit-Remaining": "1",
			"RateLimit-Reset":     "2",
			"Retry-After":         "",
			"X-Observed-Reset":    "2",
		}
		for name, want := range wantHeaders {
			if got := w.Header().Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
	})

	t.Run("zero reset", func(t *testing.T) {
		app := zen.New(":0")
		app.Use(Middleware(stubStrategy{decision: Decision{Allowed: true, Limit: 1}}))
		app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
		if got := w.Header().Get("RateLimit-Reset"); got != "0" {
			t.Errorf("RateLimit-Reset = %q, want 0", got)
		}
	})
}

func TestMiddleware_DeniedHeaders(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(stubStrategy{decision: Decision{
		Allowed: false, Limit: 2, Remaining: 0, RetryAfter: 1500 * time.Millisecond, ResetAfter: 1500 * time.Millisecond,
	}}))
	app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))

	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", w.Code)
	}
	wantHeaders := map[string]string{
		"RateLimit-Limit":     "2",
		"RateLimit-Remaining": "0",
		"RateLimit-Reset":     "2",
		"Retry-After":         "2",
	}
	for name, want := range wantHeaders {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestMiddleware_DeniedHeaderSemantics(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reset time.Duration
		retry string
	}{
		{name: "distinct reset", reset: 5 * time.Second, retry: "2"},
		{name: "zero reset", reset: 0, retry: "2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := zen.New(":0")
			app.Use(Middleware(stubStrategy{decision: Decision{
				Allowed: false, Limit: 2, Remaining: 0, ResetAfter: tc.reset, RetryAfter: 1500 * time.Millisecond,
			}}))
			app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
			if w.Code != http.StatusTooManyRequests {
				t.Fatalf("status = %d, want 429", w.Code)
			}
			wantReset := strconv.FormatInt(int64(tc.reset/time.Second), 10)
			if got := w.Header().Get("RateLimit-Reset"); got != wantReset {
				t.Errorf("RateLimit-Reset = %q, want %q", got, wantReset)
			}
			if got := w.Header().Get("Retry-After"); got != tc.retry {
				t.Errorf("Retry-After = %q, want %q", got, tc.retry)
			}
		})
	}
}

func TestMiddleware_AllowedContinues(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(stubStrategy{decision: Decision{Allowed: true, Limit: 1, Remaining: 0}}))
	app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
	if w.Code != 200 || w.Body.String() != "ok" {
		t.Fatalf("status = %d, body = %q; want 200, ok", w.Code, w.Body.String())
	}
}

func TestMiddleware_KeyFuncAndSkipper(t *testing.T) {
	var gotKey string
	strategy := keyCaptureStrategy{fn: func(key string) { gotKey = key }}
	app := zen.New(":0")
	app.Use(Middleware(strategy, Config{
		Key:     func(*zen.Ctx) string { return "tenant-7" },
		Skipper: func(r *http.Request) bool { return r.URL.Path == "/health" },
	}))
	app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/health", nil))
	if gotKey != "" {
		t.Fatalf("skipped request key = %q, want empty", gotKey)
	}
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api", nil))
	if gotKey != "tenant-7" {
		t.Fatalf("key = %q, want tenant-7", gotKey)
	}
}

func TestMiddleware_OnDenied(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(stubStrategy{decision: Decision{Allowed: false, Limit: 1, RetryAfter: time.Second}}, Config{
		IncludeHeaders: true,
		OnDenied: func(c *zen.Ctx, d Decision) error {
			return c.String(http.StatusTooManyRequests, "custom")
		},
	}))
	app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
	if w.Code != http.StatusTooManyRequests || w.Body.String() != "custom" {
		t.Fatalf("status = %d, body = %q; want 429, custom", w.Code, w.Body.String())
	}
	if w.Header().Get("Retry-After") != "1" {
		t.Fatalf("Retry-After = %q, want 1", w.Header().Get("Retry-After"))
	}
}

func TestMiddleware_IncludeHeadersFalse(t *testing.T) {
	for _, tc := range []struct {
		name     string
		decision Decision
		status   int
	}{
		{name: "allowed", decision: Decision{Allowed: true, Limit: 1, ResetAfter: time.Second}, status: http.StatusOK},
		{name: "denied", decision: Decision{Allowed: false, Limit: 1, RetryAfter: time.Second}, status: http.StatusTooManyRequests},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := zen.New(":0")
			app.Use(Middleware(stubStrategy{decision: tc.decision}, Config{
				IncludeHeaders: false,
			}))
			app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			for _, name := range []string{"RateLimit-Limit", "RateLimit-Remaining", "RateLimit-Reset", "Retry-After"} {
				if got := w.Header().Get(name); got != "" {
					t.Errorf("%s = %q, want empty", name, got)
				}
			}
		})
	}
}

func TestMiddleware_StrategyError(t *testing.T) {
	wantErr := errors.New("store unavailable")
	app := zen.New(":0")
	app.Use(Middleware(stubStrategy{err: wantErr}))
	app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
}

func TestClientIPKeyAndGlobalKey(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "198.51.100.7:1234"

	if got := ClientIPKey(&zen.Ctx{Request: req}); got != "198.51.100.7" {
		t.Fatalf("ClientIPKey = %q, want 198.51.100.7", got)
	}
	if got := GlobalKey(&zen.Ctx{}); got != "global" {
		t.Fatalf("GlobalKey = %q, want global", got)
	}
}
