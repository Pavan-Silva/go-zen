package middleware

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

// A handler that writes a small (buffered) body and then panics must produce
// a clean 500 from the recovery middleware - the compress teardown must not
// flush the partial buffer as 200 first.
func TestCompress_PanicBeforeCommit_Clean500(t *testing.T) {
	app := zen.New(":0")
	app.Use(Recover)
	app.Use(Compress())
	app.GET("/boom", func(c zen.Ctx) error {
		if _, err := io.WriteString(c.Response, "partial-data"); err != nil {
			t.Fatal(err)
		}
		panic("kaboom")

	})

	req := httptest.NewRequest("GET", "/boom", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected clean 500, got %d with body %q", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "partial-data") {
		t.Errorf("buffered partial data leaked into the error response: %q", w.Body.String())
	}
}

// Once the gzip stream is committed the status stays 200 and the stream must
// be closed cleanly. The panic must still reach the outer Recover middleware,
// whose error response lands after the committed gzip stream.
func TestCompress_PanicAfterCommit_StreamClosedAndPanicPropagates(t *testing.T) {
	const size = 4096
	payload := strings.Repeat("A", size)

	app := zen.New(":0")
	app.Use(Recover)
	app.Use(Compress())
	app.GET("/boom", func(c zen.Ctx) error {
		if _, err := io.WriteString(c.Response, payload); err != nil {
			t.Fatal(err)
		}
		panic("kaboom")
	})

	req := httptest.NewRequest("GET", "/boom", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 after commit; body: %q", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}

	// The gzip stream itself contains exactly the committed payload and ends
	// cleanly, so a client can decompress all of it.
	zr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatalf("gzip stream was not closed cleanly: %v", err)
	}
	decoded := make([]byte, size)
	if _, err := io.ReadFull(zr, decoded); err != nil {
		t.Fatalf("decompressing committed body: %v", err)
	}
	if string(decoded) != payload {
		t.Fatalf("decoded body = %q, want %d A's", decoded, size)
	}

	// Recover observed the propagated panic and rendered its error after the
	// already-committed gzip bytes (the stream above remains intact).
	tail := w.Body.String()[max(0, w.Body.Len()-200):]
	if !strings.Contains(tail, `"message":"Internal Server Error"`) {
		t.Errorf("panic did not reach Recover; body tail = %q", tail)
	}
}

// Invalid configuration must fail at construction time, not on the first
// request that happens to need compression.
func TestCompressWithLevel_InvalidLevelPanicsEagerly(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("CompressWithLevel should panic on an invalid gzip level")
		}
	}()
	CompressWithLevel(gzip.BestCompression + 1)
}

func TestCompress_ReturnedErrorBeforeCommit_Clean400(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/bad", func(c zen.Ctx) error {
		if _, err := io.WriteString(c.Response, "partial-data"); err != nil {
			return err
		}
		return zen.NewHTTPError(http.StatusBadRequest, "bad input")
	})

	req := httptest.NewRequest("GET", "/bad", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 with body %q", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "partial-data") {
		t.Fatalf("buffered partial data leaked into the error response: %q", w.Body.String())
	}
}

func TestCompress_MultiValueAcceptEncoding(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/data", func(c zen.Ctx) error {
		c.Blob(http.StatusOK, "text/plain", []byte(strings.Repeat("z", 4096)))
		return nil
	})

	req := httptest.NewRequest("GET", "/data", nil)
	req.Header.Add("Accept-Encoding", "br")
	req.Header.Add("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if got := w.Header().Get("Content-Encoding"); got != "gzip" {
		t.Errorf("gzip offered on a second Accept-Encoding line should be honored, got Content-Encoding=%q", got)
	}
}

func TestCompress_GzipQZeroNotCompressed(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/data", func(c zen.Ctx) error {
		c.Blob(http.StatusOK, "text/plain", []byte(strings.Repeat("z", 4096)))
		return nil
	})

	for _, ae := range []string{"gzip;q=0", "gzip;q=0.000", "br, gzip;q=0", "gzip;q=0, *"} {
		req := httptest.NewRequest("GET", "/data", nil)
		req.Header.Set("Accept-Encoding", ae)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		if got := w.Header().Get("Content-Encoding"); got == "gzip" {
			t.Errorf("Accept-Encoding %q must not produce gzip responses", ae)
		}
	}
}

func TestCompress_WildcardAcceptEncoding(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/data", func(c zen.Ctx) error {
		c.Blob(http.StatusOK, "text/plain", []byte(strings.Repeat("z", 4096)))
		return nil
	})

	req := httptest.NewRequest("GET", "/data", nil)
	req.Header.Set("Accept-Encoding", "*")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if got := w.Header().Get("Content-Encoding"); got != "gzip" {
		t.Errorf("Accept-Encoding '*' should allow compression, got Content-Encoding=%q", got)
	}
}

func TestCompress_AcceptsGzipUnit(t *testing.T) {
	cases := []struct {
		values []string
		want   bool
	}{
		{[]string{"gzip"}, true},
		{[]string{"GZIP"}, true},
		{[]string{"x-gzip"}, true},
		{[]string{"deflate"}, false},
		{[]string{"br", "gzip"}, true},
		{[]string{"gzip;q=0"}, false},
		{[]string{"gzip;q=0.5"}, true},
		{[]string{"gzip;q=0, br;q=1"}, false},
		{[]string{"*"}, true},
		{[]string{"*;q=0"}, false},
		{[]string{"gzip;q=0", "*"}, false},
		{[]string{"*;q=0.3"}, true},
		{nil, false},
	}
	for _, tc := range cases {
		h := http.Header{}
		for _, v := range tc.values {
			h.Add("Accept-Encoding", v)
		}
		if got := acceptsGzip(h); got != tc.want {
			t.Errorf("acceptsGzip(%v) = %v, want %v", tc.values, got, tc.want)
		}
	}
}

func TestCompress_EmptyFlushThenLargeWriteStaysRaw(t *testing.T) {
	const payload = "raw-stream-payload"

	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/stream", func(c zen.Ctx) error {
		flusher, ok := c.Response.(http.Flusher)
		if !ok {
			t.Fatal("compress writer must implement http.Flusher")
		}
		flusher.Flush()
		_, err := io.WriteString(c.Response, payload)
		return err
	})

	req := httptest.NewRequest("GET", "/stream", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if got := w.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want no compression after an empty flush", got)
	}
	if got := w.Body.String(); got != payload {
		t.Fatalf("body = %q, want raw payload %q", got, payload)
	}
}

func TestCompressResponseWriter_Unwrap(t *testing.T) {
	underlying := httptest.NewRecorder()
	cw := &compressResponseWriter{ResponseWriter: underlying}

	unwrapper, ok := any(cw).(interface{ Unwrap() http.ResponseWriter })
	if !ok {
		t.Fatal("compress writer must expose Unwrap for http.ResponseController")
	}
	if got := unwrapper.Unwrap(); got != underlying {
		t.Fatalf("Unwrap returned %T, want the underlying writer", got)
	}
}

func TestRecover_NilRequestFromOuterMiddleware(t *testing.T) {
	app := zen.New(":0")
	app.Use(func(c zen.Ctx) error {
		c.Request = nil
		return c.Next()
	})
	app.Use(Recover)
	app.GET("/", func(c zen.Ctx) error { panic("boom with nil request") })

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
	app.Use(func(c zen.Ctx) error {
		c.Next()
		c.Response.Header().Set("X-After", "1")
		headerSetOK = true
		return nil
	})
	app.Use(Logger)
	app.GET("/ok", func(c zen.Ctx) error { c.String(http.StatusOK, "hi"); return nil })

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
	app.GET("/boom", func(zen.Ctx) error { return errors.New("boom") })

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
	app.GET("/boom", func(c zen.Ctx) error { panic("kaboom") })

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
