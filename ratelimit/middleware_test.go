package ratelimit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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

	t.Run("unknown reset omitted", func(t *testing.T) {
		app := zen.New(":0")
		app.Use(Middleware(stubStrategy{decision: Decision{Allowed: true, Limit: 1}}))
		app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
		if got := w.Header().Get("RateLimit-Reset"); got != "" {
			t.Errorf("RateLimit-Reset = %q, want omitted when ResetAfter is zero", got)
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
		name      string
		reset     time.Duration
		retry     time.Duration
		wantReset string
		wantRetry string
	}{
		{name: "distinct reset", reset: 5 * time.Second, retry: 1500 * time.Millisecond, wantReset: "5", wantRetry: "2"},
		{name: "zero reset", reset: 0, retry: 1500 * time.Millisecond, wantReset: "", wantRetry: "2"},
		{name: "zero retry", reset: 5 * time.Second, retry: 0, wantReset: "5", wantRetry: ""},
		{name: "both unknown", reset: 0, retry: 0, wantReset: "", wantRetry: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := zen.New(":0")
			app.Use(Middleware(stubStrategy{decision: Decision{
				Allowed: false, Limit: 2, Remaining: 0, ResetAfter: tc.reset, RetryAfter: tc.retry,
			}}))
			app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
			if w.Code != http.StatusTooManyRequests {
				t.Fatalf("status = %d, want 429", w.Code)
			}
			if got := w.Header().Get("RateLimit-Reset"); got != tc.wantReset {
				t.Errorf("RateLimit-Reset = %q, want %q", got, tc.wantReset)
			}
			if got := w.Header().Get("Retry-After"); got != tc.wantRetry {
				t.Errorf("Retry-After = %q, want %q", got, tc.wantRetry)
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
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
	if gotKey != "tenant-7" {
		t.Fatalf("key = %q, want tenant-7", gotKey)
	}
	if got := w.Header().Get("RateLimit-Limit"); got != "1" {
		t.Fatalf("RateLimit-Limit = %q, want default headers preserved when Config is supplied", got)
	}
}

func TestMiddleware_OnDenied(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(stubStrategy{decision: Decision{Allowed: false, Limit: 1, RetryAfter: time.Second}}, Config{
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

func TestMiddleware_DisableHeaders(t *testing.T) {
	for _, tc := range []struct {
		name      string
		decision  Decision
		status    int
		wantRetry string
	}{
		{
			name:     "allowed",
			decision: Decision{Allowed: true, Limit: 1, ResetAfter: time.Second},
			status:   http.StatusOK,
		},
		{
			name:      "denied with retry",
			decision:  Decision{Allowed: false, Limit: 1, ResetAfter: time.Second, RetryAfter: time.Second},
			status:    http.StatusTooManyRequests,
			wantRetry: "1",
		},
		{
			name:     "denied without retry",
			decision: Decision{Allowed: false, Limit: 1},
			status:   http.StatusTooManyRequests,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := zen.New(":0")
			app.Use(Middleware(stubStrategy{decision: tc.decision}, Config{
				DisableHeaders: true,
			}))
			app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
			if w.Code != tc.status {
				t.Fatalf("status = %d, want %d", w.Code, tc.status)
			}
			for _, name := range []string{"RateLimit-Limit", "RateLimit-Remaining", "RateLimit-Reset"} {
				if got := w.Header().Get(name); got != "" {
					t.Errorf("%s = %q, want empty", name, got)
				}
			}
			if got := w.Header().Get("Retry-After"); got != tc.wantRetry {
				t.Errorf("Retry-After = %q, want %q", got, tc.wantRetry)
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

func TestMiddleware_DefaultKeyUsesTrustedProxyForwarding(t *testing.T) {
	var gotKey string
	strategy := keyCaptureStrategy{fn: func(key string) { gotKey = key }}

	app := zen.New(":0")
	if err := app.SetTrustedProxies("10.0.0.0/8"); err != nil {
		t.Fatalf("SetTrustedProxies = %v", err)
	}
	app.Use(Middleware(strategy))
	app.GET("/api", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	req := httptest.NewRequest(http.MethodGet, "/api", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	req.Header.Set("X-Forwarded-For", "1.1.1.1, 203.0.113.9, 10.0.0.6")
	req.Header.Set("X-Real-IP", "203.0.113.10")
	app.ServeHTTP(httptest.NewRecorder(), req)

	if gotKey != "203.0.113.9" {
		t.Fatalf("default key = %q, want trusted forwarded client 203.0.113.9", gotKey)
	}
}

func TestMiddleware_DefaultKeyIgnoresSpoofedForwardingHeaders(t *testing.T) {
	var gotKey string
	strategy := keyCaptureStrategy{fn: func(key string) { gotKey = key }}

	app := zen.New(":0")
	app.Use(Middleware(strategy))
	app.GET("/api", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	req := httptest.NewRequest(http.MethodGet, "/api", nil)
	req.RemoteAddr = "198.51.100.7:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	req.Header.Set("X-Real-IP", "203.0.113.10")
	app.ServeHTTP(httptest.NewRecorder(), req)

	if gotKey != "198.51.100.7" {
		t.Fatalf("default key = %q, want network peer address 198.51.100.7", gotKey)
	}
}

func TestClientIPKeyAndGlobalKey(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "198.51.100.7:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	req.Header.Set("X-Real-IP", "203.0.113.10")

	if got := ClientIPKey(&zen.Ctx{Request: req}); got != "198.51.100.7" {
		t.Fatalf("ClientIPKey = %q, want 198.51.100.7", got)
	}
	if got := GlobalKey(&zen.Ctx{}); got != "global" {
		t.Fatalf("GlobalKey = %q, want global", got)
	}
}
