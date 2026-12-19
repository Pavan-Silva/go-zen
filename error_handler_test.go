package zen

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestErrorHandler_CustomResponse(t *testing.T) {
	app := New(":0")
	sentinel := errors.New("boom")
	var gotErr error
	var gotMethod, gotPath string
	var gotEngine bool

	app.ErrorHandler = func(c *Ctx, err error) {
		gotErr = err
		gotMethod = c.Request.Method
		gotPath = c.Request.URL.Path
		gotEngine = c.engine != nil
		_ = c.String(http.StatusTeapot, "custom error")
	}
	app.GET("/boom", func(c *Ctx) error { return sentinel })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))

	if gotErr != sentinel {
		t.Fatalf("handler got error %v, want original sentinel", gotErr)
	}
	if gotMethod != "GET" || gotPath != "/boom" {
		t.Fatalf("handler got %s %s, want GET /boom", gotMethod, gotPath)
	}
	if !gotEngine {
		t.Fatal("handler Ctx is missing engine reference")
	}
	if w.Code != http.StatusTeapot || w.Body.String() != "custom error" {
		t.Fatalf("response = %d %q, want 418 custom error", w.Code, w.Body.String())
	}
}

type auditCaptureWriter struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (w *auditCaptureWriter) WriteHeader(status int) { w.status = status }

func (w *auditCaptureWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(b)
}

func TestErrorHandler_UsesMiddlewareResponseWriter(t *testing.T) {
	app := New(":0")
	var captured *auditCaptureWriter

	app.Use(func(c *Ctx) error {
		w := &auditCaptureWriter{ResponseWriter: c.Response}
		captured = w
		c.Response = w
		err := c.Next()
		if err != nil {
			_ = c.Fail(err)
		}
		c.Response = w.ResponseWriter
		return err
	})
	app.GET("/boom", func(c *Ctx) error {
		return NewHTTPError(http.StatusBadRequest, "bad input")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))

	if captured == nil {
		t.Fatal("middleware writer was not installed")
	}
	if captured.status != http.StatusBadRequest {
		t.Fatalf("wrapped status = %d, want %d", captured.status, http.StatusBadRequest)
	}
	if !strings.Contains(captured.body.String(), "bad input") {
		t.Fatalf("wrapped body = %q, want bad input", captured.body.String())
	}
	if w.Body.Len() != 0 {
		t.Fatalf("error rendered twice; original body = %q", w.Body.String())
	}
}

func TestErrorHandler_Explicit5xxMessagePreserved(t *testing.T) {
	app := New(":0")
	app.GET("/db", func(c *Ctx) error {
		return NewHTTPError(http.StatusServiceUnavailable, "database unavailable")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/db", nil))

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	if !strings.Contains(w.Body.String(), "database unavailable") {
		t.Fatalf("body = %q, want explicit message", w.Body.String())
	}
}

func TestErrorHandler_CommittedResponseNotOverwritten(t *testing.T) {
	app := New(":0")
	app.GET("/partial", func(c *Ctx) error {
		if err := c.String(http.StatusOK, "partial"); err != nil {
			return err
		}
		return errors.New("boom")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/partial", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Body.String(); got != "partial" {
		t.Fatalf("body = %q, want only partial", got)
	}
}

func TestErrorHandler_EngineLevelError(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxRequestBodyBytes = 4
	app := New(":0", cfg)

	called := false
	handlerCalled := false
	app.ErrorHandler = func(c *Ctx, err error) {
		called = true
		var he *HTTPError
		if !errors.As(err, &he) {
			he = NewHTTPError(http.StatusInternalServerError, err.Error())
		}
		_ = c.String(he.Status, "rejected")
	}
	app.POST("/upload", func(c *Ctx) error {
		handlerCalled = true
		return c.String(200, "ok")
	})

	req := httptest.NewRequest("POST", "/upload", strings.NewReader("too long"))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if !called {
		t.Fatal("ErrorHandler was not called for body-limit rejection")
	}
	if handlerCalled {
		t.Fatal("route handler ran despite body-limit rejection")
	}
	if w.Code != http.StatusRequestEntityTooLarge || w.Body.String() != "rejected" {
		t.Fatalf("response = %d %q, want 413 rejected", w.Code, w.Body.String())
	}
}

func TestHandleErrorDoesNotMutateSentinel(t *testing.T) {
	sentinel := NewHTTPError(http.StatusInternalServerError, "original")
	app := New(":0")
	app.GET("/boom", func(c *Ctx) error { return sentinel })

	req := httptest.NewRequest("GET", "/boom", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if sentinel.Status != http.StatusInternalServerError || sentinel.Message != "original" {
		t.Fatalf("sentinel mutated: status=%d message=%q", sentinel.Status, sentinel.Message)
	}
}

func TestErrorHandler_TypedNilHTTPError(t *testing.T) {
	app := New(":0")
	app.GET("/nil", func(c *Ctx) error {
		var err *HTTPError
		return err
	})

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("renderer panicked on typed-nil HTTPError: %v", r)
		}
	}()

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/nil", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body = %q", w.Code, w.Body.String())
	}
	if got := w.Body.String(); !strings.Contains(got, http.StatusText(http.StatusInternalServerError)) {
		t.Fatalf("body = %q, want internal-server-error detail", got)
	}
}
