package middleware

import (
	"bufio"
	"errors"
	"io"
	"net"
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

type sequenceResponseWriter struct {
	header   http.Header
	statuses []int
}

func (w *sequenceResponseWriter) Header() http.Header { return w.header }
func (w *sequenceResponseWriter) WriteHeader(code int) {
	w.statuses = append(w.statuses, code)
}
func (w *sequenceResponseWriter) Write(p []byte) (int, error) { return len(p), nil }

func TestLoggerResponseWriter_InformationalStatusDoesNotFinalize(t *testing.T) {
	base := &sequenceResponseWriter{header: make(http.Header)}
	rw := &responseWriter{ResponseWriter: base, status: http.StatusOK}

	rw.WriteHeader(http.StatusEarlyHints)
	if rw.wrote || rw.status != http.StatusOK {
		t.Fatalf("after 103: wrote=%v status=%d, want false/200", rw.wrote, rw.status)
	}
	if len(base.statuses) != 1 || base.statuses[0] != http.StatusEarlyHints {
		t.Fatalf("underlying statuses after 103 = %v, want [103]", base.statuses)
	}

	rw.WriteHeader(http.StatusCreated)
	if !rw.wrote || rw.status != http.StatusCreated {
		t.Fatalf("after 201: wrote=%v status=%d, want true/201", rw.wrote, rw.status)
	}
	if len(base.statuses) != 2 || base.statuses[1] != http.StatusCreated {
		t.Fatalf("underlying statuses = %v, want [103 201]", base.statuses)
	}
	rw.WriteHeader(http.StatusInternalServerError)
	if rw.status != http.StatusCreated || len(base.statuses) != 2 {
		t.Fatalf("late status changed response: status=%d underlying=%v", rw.status, base.statuses)
	}
}

func TestLoggerResponseWriter_WriteImplicitlyCommits200(t *testing.T) {
	base := &sequenceResponseWriter{header: make(http.Header)}
	rw := &responseWriter{ResponseWriter: base, status: http.StatusOK}

	rw.WriteHeader(http.StatusEarlyHints)
	if _, err := rw.Write([]byte("ok")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if !rw.wrote || rw.status != http.StatusOK {
		t.Fatalf("after Write: wrote=%v status=%d, want true/200", rw.wrote, rw.status)
	}
	if len(base.statuses) != 2 || base.statuses[0] != http.StatusEarlyHints || base.statuses[1] != http.StatusOK {
		t.Fatalf("underlying statuses = %v, want [103 200]", base.statuses)
	}
}

func TestPadHelpers(t *testing.T) {
	if got := string(leftPad(nil, "7", 3)); got != "  7" {
		t.Errorf("leftPad = %q, want %q", got, "  7")
	}
	if got := string(rightPad(nil, "7", 3)); got != "7  " {
		t.Errorf("rightPad = %q, want %q", got, "7  ")
	}
}

type forwardingResponseWriter struct {
	*sequenceResponseWriter
	hijacked bool
	pushed   string
	readFrom string
}

func (w *forwardingResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacked = true
	return nil, nil, errors.New("hijack test sentinel")
}

func (w *forwardingResponseWriter) Push(target string, _ *http.PushOptions) error {
	w.pushed = target
	return nil
}

func (w *forwardingResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return 0, err
	}
	w.readFrom = string(b)
	return int64(len(b)), nil
}

func TestLoggerResponseWriter_ForwardsOptionalInterfaces(t *testing.T) {
	base := &forwardingResponseWriter{sequenceResponseWriter: &sequenceResponseWriter{header: make(http.Header)}}
	rw := &responseWriter{ResponseWriter: base, status: http.StatusOK}

	if err := rw.Push("/asset.js", nil); err != nil || base.pushed != "/asset.js" {
		t.Fatalf("Push() = %v, pushed %q; want nil and /asset.js", err, base.pushed)
	}
	if _, _, err := rw.Hijack(); err == nil || !base.hijacked {
		t.Fatalf("Hijack() error = %v, forwarding = %v; want forwarded error", err, base.hijacked)
	}
	n, err := rw.ReadFrom(strings.NewReader("payload"))
	if err != nil || n != int64(len("payload")) || base.readFrom != "payload" {
		t.Fatalf("ReadFrom() = %d, %v, forwarded %q; want payload via underlying ReaderFrom", n, err, base.readFrom)
	}
	if !rw.wrote || rw.status != http.StatusOK || rw.written != len("payload") {
		t.Fatalf("after ReadFrom: wrote=%v status=%d written=%d, want true/200/%d", rw.wrote, rw.status, rw.written, len("payload"))
	}
}

func TestLoggerResponseWriter_ReadFromFallback(t *testing.T) {
	base := httptest.NewRecorder()
	rw := &responseWriter{ResponseWriter: base, status: http.StatusOK}

	n, err := rw.ReadFrom(strings.NewReader("fallback"))
	if err != nil || n != int64(len("fallback")) {
		t.Fatalf("ReadFrom() = %d, %v; want %d, nil", n, err, len("fallback"))
	}
	if base.Body.String() != "fallback" || rw.written != len("fallback") || !rw.wrote {
		t.Fatalf("fallback body=%q written=%d wrote=%v, want fallback/%d/true", base.Body.String(), rw.written, rw.wrote, len("fallback"))
	}
	if base.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", base.Code)
	}
}

func TestLoggerResponseWriter_UnsupportedPushAndHijack(t *testing.T) {
	rw := &responseWriter{ResponseWriter: httptest.NewRecorder(), status: http.StatusOK}
	if err := rw.Push("/asset.js", nil); !errors.Is(err, http.ErrNotSupported) {
		t.Errorf("Push error = %v, want http.ErrNotSupported", err)
	}
	if _, _, err := rw.Hijack(); !errors.Is(err, http.ErrNotSupported) {
		t.Errorf("Hijack error = %v, want http.ErrNotSupported", err)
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
