package zen

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMaxRequestBodyBytes_EarlyReject(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxRequestBodyBytes = 4
	app := New(":0", cfg)
	called := false
	middlewareCalled := false
	app.Use(func(c *Ctx) error {
		middlewareCalled = true
		return c.Next()
	})
	app.POST("/upload", func(c *Ctx) error {
		called = true
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("too long"))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", w.Code)
	}
	if called {
		t.Fatal("handler should not run for oversized declared bodies")
	}
	if !middlewareCalled {
		t.Fatal("global middleware should run for oversized requests")
	}
}

func TestMaxRequestBodyBytes_ReadError(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxRequestBodyBytes = 4
	app := New(":0", cfg)
	app.POST("/upload", func(c *Ctx) error {
		_, err := io.ReadAll(c.Request.Body)
		return err
	})

	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("too long"))
	req.ContentLength = -1
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", w.Code)
	}
}
