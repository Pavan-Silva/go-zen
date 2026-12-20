package middleware

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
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
	app.GET("/boom", func(c *zen.Ctx) error {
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
	app.GET("/boom", func(c *zen.Ctx) error {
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
	if !strings.Contains(tail, `"title":"Internal Server Error"`) {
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
	app.GET("/bad", func(c *zen.Ctx) error {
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
	app.GET("/data", func(c *zen.Ctx) error {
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
	app.GET("/data", func(c *zen.Ctx) error {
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
	app.GET("/data", func(c *zen.Ctx) error {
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
	app.GET("/stream", func(c *zen.Ctx) error {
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

// Test Compress middleware
func TestCompress_GzipResponse(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/api", func(c *zen.Ctx) error {
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", w.Header().Get("Content-Encoding"))
	}
}

func TestCompress_NoGzip_Skip(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/api", func(c *zen.Ctx) error {
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("Content-Encoding should not be set")
	}
}

func TestCompress_Level(t *testing.T) {
	app := zen.New(":0")
	app.Use(CompressWithLevel(gzip.BestSpeed))
	app.GET("/api", func(c *zen.Ctx) error {
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("Content-Encoding should be gzip")
	}
}

// A panic with Recover + Compress must produce a real 500, not an empty 200.
func TestCompress_RecoverPanic(t *testing.T) {
	app := zen.New(":0")
	app.Use(Recover, Compress())
	app.GET("/boom", func(c *zen.Ctx) error {
		panic("kaboom")

	})

	req := httptest.NewRequest("GET", "/boom", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 500 {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Internal Server Error") {
		t.Fatalf("body = %q, want it to contain the 500 message", w.Body.String())
	}
}

// The first WriteHeader must win, matching the http.ResponseWriter contract.
func TestCompress_WriteHeaderFirstWins(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/twice", func(c *zen.Ctx) error {
		c.Response.WriteHeader(404)
		c.Response.WriteHeader(200)
		_, _ = c.Response.Write([]byte("body"))
		return nil
	})

	req := httptest.NewRequest("GET", "/twice", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 404 {
		t.Fatalf("status = %d, want 404 (first WriteHeader must win)", w.Code)
	}
	if w.Body.String() != "body" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "body")
	}
}

// Small SSE events must be delivered on Flush even when below the 1 KB
// compression threshold, not withheld until the response completes.
func TestCompress_SSEStreams(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/events", func(c *zen.Ctx) error {
		_ = c.SSEvent("msg", "first")
		_ = c.SSEvent("msg", "second")
		return nil
	})

	req := httptest.NewRequest("GET", "/events", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Header().Get("Content-Encoding") == "gzip" {
		t.Fatal("streaming response should not be gzip compressed")
	}
	body := w.Body.String()
	if !strings.Contains(body, "event: msg") || !strings.Contains(body, "first") || !strings.Contains(body, "second") {
		t.Fatalf("body = %q, want both SSE events delivered", body)
	}
}

// Compress must append to an existing Vary header, not overwrite it.
func TestCompress_VaryAppend(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/api", func(c *zen.Ctx) error {
		c.Response.Header().Set("Vary", "Origin")
		c.String(200, strings.Repeat("x", 2048))
		return nil
	})

	req := httptest.NewRequest("GET", "/api", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	vals := w.Header().Values("Vary")
	if !slices.Contains(vals, "Origin") || !slices.Contains(vals, "Accept-Encoding") {
		t.Fatalf("Vary = %v, want both Origin and Accept-Encoding", vals)
	}
}

// A handler that only sets a status without a body (e.g. 204/304) must not be
// rewritten to 200 by the deferred compression flush.
func TestCompress_StatusOnly(t *testing.T) {
	for _, status := range []int{204, 304} {
		app := zen.New(":0")
		app.Use(Compress())
		app.GET("/status", func(c *zen.Ctx) error {
			c.Status(status)
			return nil
		})

		req := httptest.NewRequest("GET", "/status", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		if w.Code != status {
			t.Fatalf("status = %d, want %d", w.Code, status)
		}
	}
}

func TestCompress_PreservesHandlerContentEncoding(t *testing.T) {
	tests := []struct {
		name   string
		prefix bool
		size   int
	}{
		{name: "small buffered", size: 128},
		{name: "large streamed", size: 4096},
		{name: "buffered prefix then large", prefix: true, size: 4096},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			payload := strings.Repeat("e", tc.size)
			app := zen.New(":0")
			app.Use(Compress())
			app.GET("/encoded", func(c *zen.Ctx) error {
				if tc.prefix {
					if _, err := io.WriteString(c.Response, "prefix"); err != nil {
						return err
					}
				}
				c.Response.Header().Set("Content-Encoding", "br")
				_, err := io.WriteString(c.Response, payload)
				return err
			})

			req := httptest.NewRequest(http.MethodGet, "/encoded", nil)
			req.Header.Set("Accept-Encoding", "gzip")
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", w.Code)
			}
			if got := w.Header().Get("Content-Encoding"); got != "br" {
				t.Fatalf("Content-Encoding = %q, want handler value br", got)
			}
			want := payload
			if tc.prefix {
				want = "prefix" + payload
			}
			if got := w.Body.String(); got != want {
				t.Fatalf("body was re-encoded or truncated: got %d bytes, want %d", len(got), len(want))
			}
		})
	}
}

func TestCompress_VaryOnUncompressedResponse(t *testing.T) {
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/small", func(c *zen.Ctx) error { return c.String(http.StatusOK, "small") })

	req := httptest.NewRequest(http.MethodGet, "/small", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if got := w.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want uncompressed", got)
	}
	if !slices.Contains(w.Header().Values("Vary"), "Accept-Encoding") {
		t.Fatalf("Vary = %v, want Accept-Encoding on below-threshold response", w.Header().Values("Vary"))
	}
	if w.Body.String() != "small" {
		t.Fatalf("body = %q, want small", w.Body.String())
	}
}

func TestCompress_SkipsUpgradeRequests(t *testing.T) {
	tests := []struct {
		name    string
		method  string
		headers map[string]string
	}{
		{
			name:   "websocket upgrade",
			method: http.MethodGet,
			headers: map[string]string{
				"Connection": "keep-alive, Upgrade",
				"Upgrade":    "websocket",
			},
		},
		{name: "CONNECT tunnel", method: http.MethodConnect},
	}
	payload := strings.Repeat("u", 4096)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := zen.New(":0")
			app.Use(Compress())
			app.Handle(tc.method, "/data", func(c *zen.Ctx) error {
				_, err := io.WriteString(c.Response, payload)
				return err
			})

			req := httptest.NewRequest(tc.method, "/data", nil)
			req.Header.Set("Accept-Encoding", "gzip")
			for name, value := range tc.headers {
				req.Header.Set(name, value)
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)

			if got := w.Header().Get("Content-Encoding"); got != "" {
				t.Fatalf("Content-Encoding = %q, want upgrade/CONNECT bypass", got)
			}
			if got := w.Body.String(); got != payload {
				t.Fatalf("body length = %d, want raw %d bytes", len(got), len(payload))
			}
		})
	}
}

func TestCompress_OptionalInterfaces(t *testing.T) {
	var hasHijacker, hasPusher, hasReaderFrom bool
	app := zen.New(":0")
	app.Use(Compress())
	app.GET("/opt", func(c *zen.Ctx) error {
		_, hasHijacker = c.Response.(http.Hijacker)
		_, hasPusher = c.Response.(http.Pusher)
		_, hasReaderFrom = c.Response.(io.ReaderFrom)
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodGet, "/opt", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	if !hasHijacker || !hasPusher || !hasReaderFrom {
		t.Fatalf("interfaces Hijacker=%v Pusher=%v ReaderFrom=%v, want all true", hasHijacker, hasPusher, hasReaderFrom)
	}
}

type optionalResponseWriter struct {
	*httptest.ResponseRecorder
	hijacked bool
	pushed   string
}

func (w *optionalResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacked = true
	return nil, nil, errors.New("hijack test sentinel")
}

func (w *optionalResponseWriter) Push(target string, _ *http.PushOptions) error {
	w.pushed = target
	return nil
}

func TestCompressResponseWriter_InformationalStatusDoesNotFinalize(t *testing.T) {
	base := &sequenceResponseWriter{header: make(http.Header)}
	cw := &compressResponseWriter{
		ResponseWriter: base,
		status:         http.StatusOK,
		bodyBuffer:     &bytes.Buffer{},
	}

	cw.WriteHeader(http.StatusEarlyHints)
	if cw.handlerStatusCaptured {
		t.Fatal("103 must not be captured as the final status")
	}
	if len(base.statuses) != 1 || base.statuses[0] != http.StatusEarlyHints {
		t.Fatalf("underlying statuses after 103 = %v, want [103]", base.statuses)
	}

	cw.WriteHeader(http.StatusCreated)
	if !cw.handlerStatusCaptured || cw.status != http.StatusCreated {
		t.Fatalf("after 201: captured=%v status=%d, want true/201", cw.handlerStatusCaptured, cw.status)
	}
	cw.writeFinal()
	if len(base.statuses) != 2 || base.statuses[1] != http.StatusCreated {
		t.Fatalf("underlying statuses = %v, want [103 201]", base.statuses)
	}
}

func TestCompressResponseWriter_ForwardsHijackPushAndReadFrom(t *testing.T) {
	underlying := &optionalResponseWriter{ResponseRecorder: httptest.NewRecorder()}
	cw := &compressResponseWriter{ResponseWriter: underlying, bodyBuffer: &bytes.Buffer{}}

	if err := cw.Push("/asset.js", nil); err != nil || underlying.pushed != "/asset.js" {
		t.Fatalf("Push() = %v, pushed %q; want nil and /asset.js", err, underlying.pushed)
	}
	if _, _, err := cw.Hijack(); err == nil || !underlying.hijacked {
		t.Fatalf("Hijack() error = %v, forwarding = %v; want forwarded error", err, underlying.hijacked)
	}
	n, err := cw.ReadFrom(strings.NewReader("small-body"))
	if err != nil || n != int64(len("small-body")) || cw.bodyBuffer.String() != "small-body" {
		t.Fatalf("ReadFrom() = %d, %v, buffer %q; want body through compression writer", n, err, cw.bodyBuffer.String())
	}
}
