package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

func TestTimeout_DefaultConfig(t *testing.T) {
	cfg := DefaultTimeoutConfig()
	if cfg.Duration != 30*time.Second {
		t.Fatalf("Duration = %v, want 30s", cfg.Duration)
	}
	if cfg.Skipper != nil {
		t.Fatal("expected nil Skipper")
	}
}

func TestTimeout_DefaultConfigDeadline(t *testing.T) {
	app := zen.New(":0")
	app.Use(TimeoutWithConfig(DefaultTimeoutConfig()))
	app.GET("/", func(c *zen.Ctx) error {
		deadline, ok := c.Request.Context().Deadline()
		if !ok {
			t.Fatal("expected request deadline")
		}
		if remaining := time.Until(deadline); remaining <= 25*time.Second || remaining > 30*time.Second {
			t.Fatalf("remaining = %v, want approximately 30s", remaining)
		}
		return c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusOK || w.Body.String() != "ok" {
		t.Fatalf("response = %d %q, want 200 ok", w.Code, w.Body.String())
	}
}

func TestTimeout_ShorthandSuccess(t *testing.T) {
	app := zen.New(":0")
	app.Use(Timeout(time.Second))
	app.GET("/", func(c *zen.Ctx) error {
		deadline, ok := c.Request.Context().Deadline()
		if !ok {
			t.Fatal("expected request deadline")
		}
		if remaining := time.Until(deadline); remaining <= 0 || remaining > time.Second {
			t.Fatalf("remaining = %v, want within 1s", remaining)
		}
		return c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusOK || w.Body.String() != "ok" {
		t.Fatalf("response = %d %q, want 200 ok", w.Code, w.Body.String())
	}
}

func TestTimeout_DeadlineExceededMapsTo503(t *testing.T) {
	app := zen.New(":0")
	app.Use(Timeout(time.Millisecond))
	app.GET("/slow", func(c *zen.Ctx) error {
		<-c.Request.Context().Done()
		return c.Request.Context().Err()
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/slow", nil))

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	if got := w.Header().Get("Content-Type"); got != zen.ContentTypeProblem {
		t.Fatalf("Content-Type = %q, want %q", got, zen.ContentTypeProblem)
	}
	var problem zen.ProblemDetails
	if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
		t.Fatalf("invalid problem JSON: %v; body = %s", err, w.Body.String())
	}
	if problem.Type != "about:blank" || problem.Title != "Service Unavailable" || problem.Status != 503 ||
		problem.Detail != "request timeout" || problem.Instance != "/slow" {
		t.Fatalf("problem = %+v", problem)
	}
}

func TestTimeout_WrappedDeadlineExceeded(t *testing.T) {
	app := zen.New(":0")
	app.Use(Timeout(time.Second))
	app.GET("/", func(*zen.Ctx) error {
		return fmt.Errorf("query users: %w", context.DeadlineExceeded)
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `"detail":"request timeout"`) {
		t.Fatalf("body = %s, want timeout detail", body)
	}
	if strings.Contains(body, "query users") {
		t.Fatalf("body = %s, wrapped error leaked", body)
	}
}

func TestTimeout_ExplicitHTTPErrorPreserved(t *testing.T) {
	app := zen.New(":0")
	app.Use(Timeout(time.Second))
	app.GET("/", func(*zen.Ctx) error {
		return zen.NewHTTPError(http.StatusGatewayTimeout, "upstream timed out")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"detail":"upstream timed out"`) {
		t.Fatalf("body = %s, want explicit message", w.Body.String())
	}
}

func TestTimeout_NonDeadlineErrorsUnchanged(t *testing.T) {
	sentinel := errors.New("boom")
	tests := []struct {
		name       string
		handlerErr error
		match      func(error) bool
	}{
		{
			name:       "sentinel",
			handlerErr: sentinel,
			match:      func(err error) bool { return err == sentinel },
		},
		{
			name:       "canceled",
			handlerErr: fmt.Errorf("request canceled: %w", context.Canceled),
			match:      func(err error) bool { return errors.Is(err, context.Canceled) },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got error
			app := zen.New(":0")
			app.Use(Timeout(time.Second))
			app.ErrorHandler = func(c *zen.Ctx, err error) {
				got = err
				_ = c.String(http.StatusBadGateway, "custom")
			}
			app.GET("/", func(*zen.Ctx) error { return tc.handlerErr })

			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

			if w.Code != http.StatusBadGateway || w.Body.String() != "custom" {
				t.Fatalf("response = %d %q, want 502 custom", w.Code, w.Body.String())
			}
			if got == nil || !tc.match(got) {
				t.Fatalf("error = %#v, want original error", got)
			}
			var httpErr *zen.HTTPError
			if errors.As(got, &httpErr) {
				t.Fatalf("error = %#v, want original non-HTTPError", got)
			}
		})
	}
}

func TestTimeout_NilAfterDeadlineIsSuccess(t *testing.T) {
	app := zen.New(":0")
	app.Use(Timeout(time.Millisecond))
	app.GET("/", func(c *zen.Ctx) error {
		<-c.Request.Context().Done()
		return nil
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.Len() != 0 {
		t.Fatalf("body = %q, want empty", w.Body.String())
	}
}

func TestTimeout_CommittedResponseNotOverwritten(t *testing.T) {
	app := zen.New(":0")
	app.Use(Timeout(time.Millisecond))
	app.GET("/partial", func(c *zen.Ctx) error {
		if err := c.String(http.StatusOK, "partial"); err != nil {
			return err
		}
		<-c.Request.Context().Done()
		return c.Request.Context().Err()
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/partial", nil))

	if w.Code != http.StatusOK || w.Body.String() != "partial" {
		t.Fatalf("response = %d %q, want 200 partial", w.Code, w.Body.String())
	}
}

func TestTimeout_CustomErrorHandler(t *testing.T) {
	var gotErr error
	app := zen.New(":0")
	app.Use(Timeout(time.Millisecond))
	app.ErrorHandler = func(c *zen.Ctx, err error) {
		gotErr = err
		_ = c.String(http.StatusServiceUnavailable, "custom timeout")
	}
	app.GET("/", func(c *zen.Ctx) error {
		<-c.Request.Context().Done()
		return c.Request.Context().Err()
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusServiceUnavailable || w.Body.String() != "custom timeout" {
		t.Fatalf("response = %d %q, want 503 custom timeout", w.Code, w.Body.String())
	}
	httpErr, ok := gotErr.(*zen.HTTPError)
	if !ok {
		t.Fatalf("ErrorHandler error = %#v, want *zen.HTTPError", gotErr)
	}
	if httpErr.Status != http.StatusServiceUnavailable || httpErr.Message != "request timeout" {
		t.Fatalf("ErrorHandler error = %+v, want 503 request timeout", httpErr)
	}
}

func TestTimeout_Skipper(t *testing.T) {
	cfg := TimeoutConfig{
		Duration: time.Millisecond,
		Skipper:  func(r *http.Request) bool { return r.URL.Path == "/skip" },
	}

	app := zen.New(":0")
	app.Use(TimeoutWithConfig(cfg))
	app.GET("/skip", func(c *zen.Ctx) error {
		if _, ok := c.Request.Context().Deadline(); ok {
			t.Error("skipped request should not have a deadline")
		}
		return c.String(http.StatusOK, "skipped")
	})
	app.GET("/slow", func(c *zen.Ctx) error {
		<-c.Request.Context().Done()
		return c.Request.Context().Err()
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/skip", nil))
	if w.Code != http.StatusOK || w.Body.String() != "skipped" {
		t.Fatalf("GET /skip = %d %q, want 200 skipped", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/slow", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /slow = %d, want 503", w.Code)
	}
}

func TestTimeout_SkipperBypassesDeadlineMapping(t *testing.T) {
	cfg := TimeoutConfig{
		Duration: time.Millisecond,
		Skipper:  func(r *http.Request) bool { return r.URL.Path == "/skip" },
	}

	var got error
	app := zen.New(":0")
	app.Use(TimeoutWithConfig(cfg))
	app.ErrorHandler = func(c *zen.Ctx, err error) {
		got = err
		_ = c.String(http.StatusInternalServerError, "passthrough")
	}
	app.GET("/skip", func(*zen.Ctx) error {
		return fmt.Errorf("query users: %w", context.DeadlineExceeded)
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/skip", nil))

	if w.Code != http.StatusInternalServerError || w.Body.String() != "passthrough" {
		t.Fatalf("GET /skip = %d %q, want 500 passthrough", w.Code, w.Body.String())
	}
	if got == nil || !errors.Is(got, context.DeadlineExceeded) {
		t.Fatalf("error = %#v, want original deadline error", got)
	}
	var httpErr *zen.HTTPError
	if errors.As(got, &httpErr) {
		t.Fatalf("error = %#v, want original non-HTTPError", got)
	}
}

func TestTimeout_CancelsDerivedContext(t *testing.T) {
	var ctx context.Context
	app := zen.New(":0")
	app.Use(Timeout(time.Minute))
	app.GET("/", func(c *zen.Ctx) error {
		ctx = c.Request.Context()
		return c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ctx == nil || !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("derived context err = %v, want context.Canceled", ctx.Err())
	}
}

func panicValue(fn func()) (value any) {
	defer func() { value = recover() }()
	fn()
	return
}

func TestTimeout_InvalidDurationPanics(t *testing.T) {
	tests := []struct {
		name  string
		build func() zen.HandlerFunc
	}{
		{name: "Timeout zero", build: func() zen.HandlerFunc { return Timeout(0) }},
		{name: "Timeout negative", build: func() zen.HandlerFunc { return Timeout(-time.Second) }},
		{name: "config zero", build: func() zen.HandlerFunc { return TimeoutWithConfig(TimeoutConfig{}) }},
		{name: "config negative", build: func() zen.HandlerFunc {
			return TimeoutWithConfig(TimeoutConfig{Duration: -time.Millisecond})
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := panicValue(func() { tc.build() })
			if got != "middleware: Timeout requires a positive duration" {
				t.Fatalf("panic = %#v, want positive duration panic", got)
			}
		})
	}
}

func TestTimeout_RestoresRequestContext(t *testing.T) {
	app := zen.New(":0")
	var origReq *http.Request
	var origCtx context.Context
	app.Use(func(c *zen.Ctx) error {
		origReq = c.Request
		origCtx = c.Request.Context()
		err := c.Next()
		if c.Request != origReq {
			t.Error("Timeout did not restore the original request")
		}
		if c.Request.Context() != origCtx {
			t.Error("Timeout did not restore the original request context")
		}
		if err := c.Request.Context().Err(); err != nil {
			t.Errorf("restored request context err = %v, want nil", err)
		}
		return err
	})
	app.Use(Timeout(time.Minute))
	app.GET("/", func(c *zen.Ctx) error {
		if _, ok := c.Request.Context().Deadline(); !ok {
			t.Error("handler did not receive timeout deadline")
		}
		return c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestTimeout_RestoresRequestContextOnPanic(t *testing.T) {
	app := zen.New(":0")
	app.Use(func(c *zen.Ctx) error {
		origCtx := c.Request.Context()
		err := c.Next()
		if c.Request.Context() != origCtx || c.Request.Context().Err() != nil {
			t.Errorf("request context not restored after panic: %v", c.Request.Context().Err())
		}
		return err
	})
	app.Use(Recover, Timeout(time.Minute))
	app.GET("/", func(*zen.Ctx) error { panic("kaboom") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
}

func TestTimeout_ConcurrentRequests(t *testing.T) {
	app := zen.New(":0")
	app.Use(Timeout(5 * time.Millisecond))
	app.Use(func(c *zen.Ctx) error {
		c.Set("marker", c.Request.URL.Path)
		return c.Next()
	})
	app.GET("/ok", func(c *zen.Ctx) error {
		marker, _ := c.Get("marker")
		if marker != "/ok" {
			return fmt.Errorf("marker = %v", marker)
		}
		return c.String(http.StatusOK, "ok")
	})
	app.GET("/slow", func(c *zen.Ctx) error {
		marker, _ := c.Get("marker")
		if marker != "/slow" {
			return fmt.Errorf("marker = %v", marker)
		}
		<-c.Request.Context().Done()
		return c.Request.Context().Err()
	})

	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for range 16 {
		for _, path := range []string{"/ok", "/slow"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w := httptest.NewRecorder()
				app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
				if path == "/ok" {
					if w.Code != http.StatusOK || w.Body.String() != "ok" {
						errs <- fmt.Errorf("GET /ok = %d %q", w.Code, w.Body.String())
					}
					return
				}
				if w.Code != http.StatusServiceUnavailable {
					errs <- fmt.Errorf("GET /slow = %d %q", w.Code, w.Body.String())
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
