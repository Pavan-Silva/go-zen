package zen

import (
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

	app.ErrorHandler = func(c Ctx, err error) {
		gotErr = err
		gotMethod = c.Request.Method
		gotPath = c.Request.URL.Path
		gotEngine = c.engine != nil
		_ = c.String(http.StatusTeapot, "custom error")
	}
	app.GET("/boom", func(c Ctx) error { return sentinel })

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

func TestErrorHandler_EngineLevelError(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxRequestBodyBytes = 4
	app := New(":0", cfg)

	called := false
	handlerCalled := false
	app.ErrorHandler = func(c Ctx, err error) {
		called = true
		he := NewHTTPError(err)
		_ = c.String(he.Status, "rejected")
	}
	app.POST("/upload", func(c Ctx) error {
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
