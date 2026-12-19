package zen

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEngine_DeclaredBodyLimitRunsGlobalBeforeFailure(t *testing.T) {
	app := New(":0", Config{MaxRequestBodyBytes: 4})

	globalCalls, groupCalls, routeCalls, handlerCalls := 0, 0, 0, 0
	errorCalls := 0
	var gotErr error
	app.ErrorHandler = func(c *Ctx, err error) {
		errorCalls++
		gotErr = err
		_ = c.String(http.StatusRequestEntityTooLarge, "custom too large")
	}

	app.Use(func(c *Ctx) error {
		globalCalls++
		return c.Next()
	})
	api := app.Group("/api", func(c *Ctx) error {
		groupCalls++
		return c.Next()
	})
	api.POST("/upload",
		func(c *Ctx) error {
			routeCalls++
			return c.Next()
		},
		func(c *Ctx) error {
			handlerCalls++
			return c.String(http.StatusOK, "ok")
		},
	)

	req := httptest.NewRequest(http.MethodPost, "/api/upload", strings.NewReader("too long"))
	if req.ContentLength <= 4 {
		t.Fatalf("ContentLength = %d, want > 4", req.ContentLength)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if globalCalls != 1 {
		t.Fatalf("global middleware calls = %d, want 1", globalCalls)
	}
	if groupCalls != 0 {
		t.Fatalf("group middleware calls = %d, want 0", groupCalls)
	}
	if routeCalls != 0 {
		t.Fatalf("route middleware calls = %d, want 0", routeCalls)
	}
	if handlerCalls != 0 {
		t.Fatalf("handler calls = %d, want 0", handlerCalls)
	}
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", w.Code)
	}
	if errorCalls != 1 {
		t.Fatalf("ErrorHandler calls = %d, want 1", errorCalls)
	}
	var httpErr *HTTPError
	if !errors.As(gotErr, &httpErr) || httpErr.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("ErrorHandler err = %v, want 413 HTTPError", gotErr)
	}
}

func TestEngine_DeclaredBodyLimitFallback(t *testing.T) {
	app := New(":0", Config{MaxRequestBodyBytes: 4})

	globalCalls := 0
	app.Use(func(c *Ctx) error {
		globalCalls++
		return c.Next()
	})

	req := httptest.NewRequest(http.MethodPost, "/missing", strings.NewReader("too long"))
	if req.ContentLength <= 4 {
		t.Fatalf("ContentLength = %d, want > 4", req.ContentLength)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if globalCalls != 1 {
		t.Fatalf("global middleware calls = %d, want 1", globalCalls)
	}
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413 rather than 404", w.Code)
	}
}

func TestEngine_GlobalMiddlewareCanHandleBodyLimitError(t *testing.T) {
	app := New(":0", Config{MaxRequestBodyBytes: 4})

	handlerCalls := 0
	errorCalls := 0
	app.ErrorHandler = func(c *Ctx, _ error) {
		errorCalls++
		_ = c.String(http.StatusInternalServerError, "error handler")
	}
	app.Use(func(c *Ctx) error {
		if err := c.Next(); err != nil {
			return c.String(http.StatusOK, "handled by middleware")
		}
		return nil
	})
	app.POST("/upload", func(c *Ctx) error {
		handlerCalls++
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("too long"))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Body.String(); got != "handled by middleware" {
		t.Fatalf("body = %q, want %q", got, "handled by middleware")
	}
	if handlerCalls != 0 {
		t.Fatalf("handler calls = %d, want 0", handlerCalls)
	}
	if errorCalls != 0 {
		t.Fatalf("ErrorHandler calls = %d, want 0", errorCalls)
	}
}

func TestEngine_StreamingBodyLimitRunsRouteChain(t *testing.T) {
	app := New(":0", Config{MaxRequestBodyBytes: 4})

	globalCalls, groupCalls, routeCalls := 0, 0, 0
	app.Use(func(c *Ctx) error {
		globalCalls++
		return c.Next()
	})
	api := app.Group("/api", func(c *Ctx) error {
		groupCalls++
		return c.Next()
	})
	api.POST("/upload",
		func(c *Ctx) error {
			routeCalls++
			return c.Next()
		},
		func(c *Ctx) error {
			_, err := io.ReadAll(c.Request.Body)
			return err
		},
	)

	req := httptest.NewRequest(http.MethodPost, "/api/upload", strings.NewReader("too long"))
	req.ContentLength = -1
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if globalCalls != 1 {
		t.Fatalf("global middleware calls = %d, want 1", globalCalls)
	}
	if groupCalls != 1 {
		t.Fatalf("group middleware calls = %d, want 1", groupCalls)
	}
	if routeCalls != 1 {
		t.Fatalf("route middleware calls = %d, want 1", routeCalls)
	}
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", w.Code)
	}
}

func TestEngine_ErrorHandlerSkipsRouterOutcomes(t *testing.T) {
	app := New(":0", Config{MaxRequestBodyBytes: 4})

	errorCalls := 0
	app.ErrorHandler = func(c *Ctx, _ error) {
		errorCalls++
		_ = c.String(http.StatusInternalServerError, "error handled")
	}
	app.GET("/users/{id}", func(c *Ctx) error { return c.String(http.StatusOK, "ok") })
	app.GET("/tree/", func(c *Ctx) error { return c.String(http.StatusOK, "tree") })
	app.GET("/fail", func(c *Ctx) error { return errors.New("handler failed") })
	app.POST("/upload", func(c *Ctx) error { return c.String(http.StatusOK, "ok") })

	cases := []struct {
		name       string
		method     string
		target     string
		mutate     func(*http.Request)
		wantStatus int
	}{
		{name: "not-found", method: http.MethodGet, target: "/missing", wantStatus: http.StatusNotFound},
		{name: "method-not-allowed", method: http.MethodPost, target: "/users/42", wantStatus: http.StatusMethodNotAllowed},
		{name: "redirect", method: http.MethodGet, target: "/tree", wantStatus: http.StatusTemporaryRedirect},
		{name: "bad-request", method: http.MethodGet, target: "/users/42", mutate: func(r *http.Request) { r.RequestURI = "*" }, wantStatus: http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errorCalls = 0
			req := httptest.NewRequest(tc.method, tc.target, nil)
			if tc.mutate != nil {
				tc.mutate(req)
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)

			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			if errorCalls != 0 {
				t.Fatalf("ErrorHandler calls = %d, want 0", errorCalls)
			}
		})
	}

	t.Run("handler error", func(t *testing.T) {
		errorCalls = 0
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/fail", nil))

		if errorCalls != 1 {
			t.Fatalf("ErrorHandler calls = %d, want 1", errorCalls)
		}
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", w.Code)
		}
	})

	t.Run("body-limit error", func(t *testing.T) {
		errorCalls = 0
		req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("too long"))
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		if errorCalls != 1 {
			t.Fatalf("ErrorHandler calls = %d, want 1", errorCalls)
		}
	})
}

func TestEngine_GlobalMiddlewareBodyReadIsLimited(t *testing.T) {
	app := New(":0", Config{MaxRequestBodyBytes: 4})

	var readErr error
	handlerCalls := 0
	app.Use(func(c *Ctx) error {
		_, readErr = io.ReadAll(c.Request.Body)
		if readErr != nil {
			return readErr
		}
		return c.Next()
	})
	app.POST("/upload", func(c *Ctx) error {
		handlerCalls++
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("too long"))
	req.ContentLength = -1
	req.TransferEncoding = []string{"chunked"}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	var maxErr *http.MaxBytesError
	if !errors.As(readErr, &maxErr) {
		t.Fatalf("global middleware read error = %v, want *http.MaxBytesError", readErr)
	}
	if handlerCalls != 0 {
		t.Fatalf("handler calls = %d, want 0", handlerCalls)
	}
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", w.Code)
	}
}
