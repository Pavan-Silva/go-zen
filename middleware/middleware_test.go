package middleware

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

func TestRecover(t *testing.T) {
	app := zen.New(":0")
	app.Use(Recover)
	app.GET("/panic", func(c *zen.Ctx) error {
		panic("test panic")

	})

	req := httptest.NewRequest("GET", "/panic", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 500 {
		t.Fatalf("status = %d, want 500", w.Code)
	}
}

func TestLogger_SingleWriteHeader(t *testing.T) {
	app := zen.New(":0")
	app.Use(Logger)
	app.GET("/twice", func(c *zen.Ctx) error {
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

func TestRecover_NilRequestFromOuterMiddleware(t *testing.T) {
	app := zen.New(":0")
	app.Use(func(c *zen.Ctx) error {
		c.Request = nil
		return c.Next()
	})
	app.Use(Recover)
	app.GET("/", func(c *zen.Ctx) error { panic("boom with nil request") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 after recovery", w.Code)
	}
}

// Regression: Logger never restored c.Response, so any outer middleware that
// touched c.Response after Next() hit a pooled wrapper whose embedded writer
// was nil and panicked with a nil pointer dereference.
func TestLogger_RestoresResponseWriter(t *testing.T) {
	app := zen.New(":0")
	headerSetOK := false
	app.Use(func(c *zen.Ctx) error {
		c.Next()
		c.Response.Header().Set("X-After", "1")
		headerSetOK = true
		return nil
	})
	app.Use(Logger)
	app.GET("/ok", func(c *zen.Ctx) error { c.String(http.StatusOK, "hi"); return nil })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/ok", nil))

	if !headerSetOK {
		t.Error("outer middleware post-Next processing skipped")
	}
	if w.Header().Get("X-After") != "1" {
		t.Error("header set after Next() did not reach the real ResponseWriter")
	}
}

func TestLogger_LogsReturnedErrorStatus(t *testing.T) {
	old := os.Stdout
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = wr

	app := zen.New(":0")
	app.Use(Logger)
	app.GET("/boom", func(*zen.Ctx) error { return errors.New("boom") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))

	_ = wr.Close()
	os.Stdout = old
	out, _ := io.ReadAll(rd)
	_ = rd.Close()

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if !strings.Contains(string(out), "500") {
		t.Fatalf("returned error logged as non-500: %q", string(out))
	}
}

// Regression: requests that panic produced no access-log entry because the
// logging code lived after c.Next().
func TestLogger_LogsPanickingRequests(t *testing.T) {
	old := os.Stdout
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = wr

	app := zen.New(":0")
	app.Use(Recover)
	app.Use(Logger)
	app.GET("/boom", func(c *zen.Ctx) error { panic("kaboom") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))

	_ = wr.Close()
	os.Stdout = old
	out, _ := io.ReadAll(rd)
	_ = rd.Close()

	if !strings.Contains(string(out), "/boom") {
		t.Errorf("panicking request was not logged, stdout: %q", string(out))
	}
	if w.Code != http.StatusInternalServerError {
		t.Errorf("Recover should still produce 500, got %d", w.Code)
	}
}

func TestLogger_LogsPanicStatus500(t *testing.T) {
	old := os.Stdout
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = wr

	app := zen.New(":0")
	app.Use(Recover, Logger)
	app.GET("/boom", func(*zen.Ctx) error { panic("kaboom") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))

	_ = wr.Close()
	os.Stdout = old
	out, _ := io.ReadAll(rd)
	_ = rd.Close()

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if !strings.Contains(string(out), string(colorRed)+"500") {
		t.Fatalf("panicking request logged without 500 status: %q", string(out))
	}
}

func TestLogger_EscapesControlCharactersInPath(t *testing.T) {
	old := os.Stdout
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = wr

	app := zen.New(":0")
	app.Use(Logger)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/a%0Ab%1B[31mc", nil))

	_ = wr.Close()
	os.Stdout = old
	out, _ := io.ReadAll(rd)
	_ = rd.Close()

	if strings.Count(string(out), "\n") != 1 {
		t.Fatalf("control characters forged extra log lines: %q", string(out))
	}
	if !strings.Contains(string(out), "/a%0Ab%1B[31mc") {
		t.Fatalf("path was not escaped in log: %q", string(out))
	}
}

func TestRecover_RepanicsErrAbortHandler(t *testing.T) {
	app := zen.New(":0")
	app.Use(Recover)
	app.GET("/abort", func(*zen.Ctx) error { panic(http.ErrAbortHandler) })

	got := panicValue(func() {
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/abort", nil))
	})
	if got != http.ErrAbortHandler {
		t.Fatalf("recovered panic = %#v, want http.ErrAbortHandler", got)
	}
}
