package otel

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const testTraceParent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

func TestMiddleware_CreatesServerSpanWithRouteAndAttributes(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(provider), WithPropagators(propagation.TraceContext{})))
	app.GET("/items/{id}", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	req := httptest.NewRequest(http.MethodGet, "http://example.com:8080/items/42", nil)
	req.Header.Set("traceparent", testTraceParent)
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 10.0.0.1")
	req.Header.Set("User-Agent", "test-agent")

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("response status = %d, want 200", rec.Code)
	}

	spans := tracer.snapshot()
	if len(spans) != 1 {
		t.Fatalf("spans = %d, want 1", len(spans))
	}
	s := spans[0]
	if s.kind != trace.SpanKindServer {
		t.Errorf("kind = %v, want server", s.kind)
	}
	if s.name != "GET /items/{id}" {
		t.Errorf("name = %q, want %q", s.name, "GET /items/{id}")
	}
	if got := s.parent.TraceID().String(); got != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Errorf("parent trace ID = %q, want extracted traceparent", got)
	}
	checks := map[string]string{
		"http.request.method":      "GET",
		"http.route":               "/items/{id}",
		"url.path":                 "/items/42",
		"url.scheme":               "http",
		"server.address":           "example.com",
		"network.protocol.version": "1.1",
		"client.address":           "192.0.2.1",
		"user_agent.original":      "test-agent",
		"network.peer.address":     "192.0.2.1",
	}
	for key, want := range checks {
		if got := attrValue(t, s.attrs, key).AsString(); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got := attrValue(t, s.attrs, "server.port").AsInt64(); got != 8080 {
		t.Errorf("server.port = %d, want 8080", got)
	}
	if got := attrValue(t, s.attrs, "http.response.status_code").AsInt64(); got != 200 {
		t.Errorf("http.response.status_code = %d, want 200", got)
	}
	if got := attrValue(t, s.attrs, "http.response.body.size").AsInt64(); got != 2 {
		t.Errorf("http.response.body.size = %d, want 2", got)
	}
	if hasAttr(s.attrs, "http.request.method_original") {
		t.Error("standard method must not record http.request.method_original")
	}
	if s.status != codes.Unset {
		t.Errorf("status = %v, want Unset", s.status)
	}
	if s.ended != 1 {
		t.Errorf("ended = %d, want 1", s.ended)
	}
}

func TestMiddleware_ClientAddressUsesTrustedProxy(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	if err := app.SetTrustedProxies("192.0.2.0/24"); err != nil {
		t.Fatalf("SetTrustedProxies = %v", err)
	}
	app.Use(Middleware("", WithTracerProvider(provider), WithPropagators(propagation.TraceContext{})))
	app.GET("/items", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	req := httptest.NewRequest(http.MethodGet, "http://example.com/items", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 192.0.2.2")

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("response status = %d, want 200", rec.Code)
	}

	spans := tracer.snapshot()
	if len(spans) != 1 {
		t.Fatalf("spans = %d, want 1", len(spans))
	}
	if got := attrValue(t, spans[0].attrs, "client.address").AsString(); got != "203.0.113.7" {
		t.Errorf("client.address = %q, want 203.0.113.7", got)
	}
	if got := attrValue(t, spans[0].attrs, "network.peer.address").AsString(); got != "192.0.2.1" {
		t.Errorf("network.peer.address = %q, want direct peer 192.0.2.1", got)
	}
}

func TestMiddleware_SkipperLeavesRequestUntouched(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(provider), WithSkipper(func(*http.Request) bool { return true })))
	app.GET("/x", func(c *zen.Ctx) error {
		if trace.SpanContextFromContext(c.Request.Context()).IsValid() {
			t.Error("skipped request must not get a span context")
		}
		return c.String(http.StatusOK, "ok")
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("response status = %d, want 200", rec.Code)
	}
	if got := len(tracer.snapshot()); got != 0 {
		t.Fatalf("spans = %d, want 0", got)
	}
}

func TestMiddleware_StatusMapping(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		wantStatus codes.Code
	}{
		{"ok", http.StatusOK, codes.Unset},
		{"client_error", http.StatusNotFound, codes.Unset},
		{"server_error", http.StatusInternalServerError, codes.Error},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider, tracer := newRecordingProvider()
			app := zen.New(":0")
			app.Use(Middleware("", WithTracerProvider(provider)))
			app.GET("/x", func(c *zen.Ctx) error { return c.Status(tc.status) })

			app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))

			spans := tracer.snapshot()
			if len(spans) != 1 {
				t.Fatalf("spans = %d, want 1", len(spans))
			}
			s := spans[0]
			if s.status != tc.wantStatus {
				t.Errorf("status = %v, want %v", s.status, tc.wantStatus)
			}
			if got := attrValue(t, s.attrs, "http.response.status_code").AsInt64(); int(got) != tc.status {
				t.Errorf("status attr = %d, want %d", got, tc.status)
			}
		})
	}
}

func TestMiddleware_ReturnedErrorIsRenderedAndRecorded(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(provider)))
	app.GET("/x", func(*zen.Ctx) error { return zen.NewHTTPError(http.StatusNotFound, "missing") })

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("response status = %d, want 404", rec.Code)
	}
	if rec.Body.Len() == 0 {
		t.Error("expected rendered error body")
	}
	s := tracer.snapshot()[0]
	if len(s.errs) != 1 {
		t.Fatalf("recorded errors = %d, want 1", len(s.errs))
	}
	if s.status != codes.Unset {
		t.Errorf("status = %v, want Unset for 4xx", s.status)
	}
	if got := attrValue(t, s.attrs, "http.response.status_code").AsInt64(); got != 404 {
		t.Errorf("http.response.status_code = %d, want 404", got)
	}
}

func TestMiddleware_CommittedResponseWinsOverReturnedError(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(provider)))
	app.GET("/x", func(c *zen.Ctx) error {
		_ = c.String(http.StatusOK, "body")
		return errors.New("after write")
	})

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))

	if rec.Code != http.StatusOK || rec.Body.String() != "body" {
		t.Fatalf("response = %d %q, want 200 %q", rec.Code, rec.Body.String(), "body")
	}
	s := tracer.snapshot()[0]
	if len(s.errs) != 1 {
		t.Fatalf("recorded errors = %d, want 1", len(s.errs))
	}
	if s.status != codes.Unset {
		t.Errorf("status = %v, want Unset", s.status)
	}
	if got := attrValue(t, s.attrs, "http.response.status_code").AsInt64(); got != 200 {
		t.Errorf("http.response.status_code = %d, want 200", got)
	}
}

func TestMiddleware_PanicRecordsEndsOnceAndRepanics(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(provider)))
	app.GET("/x", func(*zen.Ctx) error { panic("boom") })

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	}()
	if recovered == nil {
		t.Fatal("expected panic to propagate")
	}
	s := tracer.snapshot()[0]
	if s.ended != 1 {
		t.Errorf("ended = %d, want 1", s.ended)
	}
	if s.status != codes.Error {
		t.Errorf("status = %v, want Error", s.status)
	}
	if got := attrValue(t, s.attrs, "http.response.status_code").AsInt64(); got != 500 {
		t.Errorf("http.response.status_code = %d, want 500", got)
	}
	if len(s.errs) != 1 {
		t.Fatalf("recorded errors = %d, want 1", len(s.errs))
	}
	if !strings.Contains(s.errs[0].Error(), "boom") {
		t.Errorf("recorded panic error = %q, want mention of boom", s.errs[0])
	}
}

func TestMiddleware_PanicAfterWriteKeepsStatusAndMarksSpanError(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(provider)))
	app.GET("/x", func(c *zen.Ctx) error {
		_ = c.String(http.StatusCreated, "created")
		panic("after-write")
	})

	rec := httptest.NewRecorder()
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	}()
	if recovered == nil {
		t.Fatal("expected panic to propagate")
	}
	if rec.Code != http.StatusCreated || rec.Body.String() != "created" {
		t.Fatalf("response = %d %q, want 201 created", rec.Code, rec.Body.String())
	}

	s := tracer.snapshot()[0]
	if s.status != codes.Error {
		t.Errorf("span status = %v, want Error after panic", s.status)
	}
	if got := attrValue(t, s.attrs, "http.response.status_code").AsInt64(); got != http.StatusCreated {
		t.Errorf("http.response.status_code = %d, want 201", got)
	}
	if len(s.errs) != 1 || !strings.Contains(s.errs[0].Error(), "after-write") {
		t.Errorf("recorded errors = %v, want panic", s.errs)
	}
}

func TestMiddleware_HTTP2ProtocolVersion(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(provider)))
	app.GET("/x", func(c *zen.Ctx) error { return c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Proto = "HTTP/2.0"
	req.ProtoMajor = 2
	req.ProtoMinor = 0
	app.ServeHTTP(httptest.NewRecorder(), req)

	s := tracer.snapshot()[0]
	if got := attrValue(t, s.attrs, "network.protocol.version").AsString(); got != "2" {
		t.Errorf("network.protocol.version = %q, want 2", got)
	}
}

func TestProtocolAttrsVersions(t *testing.T) {
	for proto, want := range map[string]string{
		"HTTP/1.0": "1.0",
		"HTTP/1.1": "1.1",
		"HTTP/2.0": "2",
		"HTTP/3.0": "3",
	} {
		attrs := protocolAttrs(proto)
		found := ""
		for _, attr := range attrs {
			if string(attr.Key) == "network.protocol.version" {
				found = attr.Value.AsString()
			}
		}
		if found != want {
			t.Errorf("protocolAttrs(%q) version = %q, want %q", proto, found, want)
		}
	}
}

func TestMiddleware_BodyLimitErrorRenderedAndRecorded(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0", zen.Config{MaxRequestBodyBytes: 3})
	app.Use(Middleware("", WithTracerProvider(provider)))
	app.POST("/x", func(*zen.Ctx) error { return nil })

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("hello")))

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("response status = %d, want 413", rec.Code)
	}
	if rec.Body.Len() == 0 {
		t.Error("expected rendered body-limit error body")
	}
	s := tracer.snapshot()[0]
	if len(s.errs) != 1 {
		t.Fatalf("recorded errors = %d, want 1", len(s.errs))
	}
	if got := attrValue(t, s.attrs, "http.response.status_code").AsInt64(); got != 413 {
		t.Errorf("http.response.status_code = %d, want 413", got)
	}
}

func TestMiddleware_TracesUnmatchedRouteOutcome(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(provider)))

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("response status = %d, want 404", rec.Code)
	}
	s := tracer.snapshot()[0]
	if s.name != "GET" {
		t.Errorf("name = %q, want GET", s.name)
	}
	if hasAttr(s.attrs, "http.route") {
		t.Error("unmatched request must not record http.route")
	}
	if got := attrValue(t, s.attrs, "http.response.status_code").AsInt64(); got != 404 {
		t.Errorf("http.response.status_code = %d, want 404", got)
	}
	if s.status != codes.Unset {
		t.Errorf("status = %v, want Unset", s.status)
	}
}

func TestMiddleware_NonStandardAndLowercaseMethods(t *testing.T) {
	for _, tc := range []struct {
		name         string
		method       string
		wantSpanName string
		wantMethod   string
		wantOriginal string
	}{
		{"non_standard", "PROPFIND", "HTTP /x", "_OTHER", "PROPFIND"},
		{"lowercase_standard", "get", "GET /x", "GET", "get"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider, tracer := newRecordingProvider()
			app := zen.New(":0")
			app.Use(Middleware("", WithTracerProvider(provider)))
			app.Handle(tc.method, "/x", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

			req := httptest.NewRequest(tc.method, "/x", nil)
			if req.Method != tc.method {
				t.Fatalf("request method = %q, want %q", req.Method, tc.method)
			}
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("response status = %d, want 200", rec.Code)
			}
			s := tracer.snapshot()[0]
			if s.name != tc.wantSpanName {
				t.Errorf("name = %q, want %q", s.name, tc.wantSpanName)
			}
			if got := attrValue(t, s.attrs, "http.request.method").AsString(); got != tc.wantMethod {
				t.Errorf("http.request.method = %q, want %q", got, tc.wantMethod)
			}
			if got := attrValue(t, s.attrs, "http.request.method_original").AsString(); got != tc.wantOriginal {
				t.Errorf("http.request.method_original = %q, want %q", got, tc.wantOriginal)
			}
		})
	}
}

func TestMiddleware_NilOptionsUseDefaults(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware("",
		WithTracerProvider(nil),
		WithPropagators(nil),
		WithSkipper(nil),
		WithSpanNameFormatter(nil),
		nil,
	))
	app.GET("/x", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("response status = %d, want 200", rec.Code)
	}
}

func TestMiddleware_CustomServerNameAndFormatter(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	app.Use(Middleware("checkout:9090",
		WithTracerProvider(provider),
		WithSpanNameFormatter(func(c *zen.Ctx) string { return "custom " + c.Request.Pattern }),
	))
	app.GET("/x", func(c *zen.Ctx) error { return c.Status(http.StatusOK) })

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	s := tracer.snapshot()[0]
	if s.name != "custom GET /x" {
		t.Errorf("name = %q, want custom GET /x", s.name)
	}
	if got := attrValue(t, s.attrs, "server.address").AsString(); got != "checkout" {
		t.Errorf("server.address = %q, want checkout", got)
	}
	if got := attrValue(t, s.attrs, "server.port").AsInt64(); got != 9090 {
		t.Errorf("server.port = %d, want 9090", got)
	}
}

func TestMiddleware_ServerNameFallsBackToHostPort(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	app.Use(Middleware("checkout", WithTracerProvider(provider)))
	app.GET("/x", func(c *zen.Ctx) error { return c.Status(http.StatusOK) })

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://api.example.com:8080/x", nil))
	s := tracer.snapshot()[0]
	if got := attrValue(t, s.attrs, "server.address").AsString(); got != "checkout" {
		t.Errorf("server.address = %q, want checkout", got)
	}
	if got := attrValue(t, s.attrs, "server.port").AsInt64(); got != 8080 {
		t.Errorf("server.port = %d, want 8080", got)
	}
}

type allInterfacesWriter struct {
	*httptest.ResponseRecorder
	flushes     int
	hijacks     int
	pushes      int
	deadlineSet bool
}

func (w *allInterfacesWriter) Flush() {
	w.flushes++
	w.ResponseRecorder.Flush()
}

func (w *allInterfacesWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijacks++
	return nil, nil, nil
}

func (w *allInterfacesWriter) Push(string, *http.PushOptions) error {
	w.pushes++
	return nil
}

func (w *allInterfacesWriter) SetWriteDeadline(time.Time) error {
	w.deadlineSet = true
	return nil
}

func TestMiddleware_ResponseWriterPreservesOptionalInterfaces(t *testing.T) {
	provider, _ := newRecordingProvider()
	base := &allInterfacesWriter{ResponseRecorder: httptest.NewRecorder()}

	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(provider)))
	app.GET("/x", func(c *zen.Ctx) error {
		if _, ok := c.Response.(http.Flusher); !ok {
			t.Error("wrapped writer must implement http.Flusher")
		}
		if _, ok := c.Response.(http.Hijacker); !ok {
			t.Error("wrapped writer must implement http.Hijacker")
		}
		if _, ok := c.Response.(http.Pusher); !ok {
			t.Error("wrapped writer must implement http.Pusher")
		}
		if _, ok := c.Response.(io.ReaderFrom); !ok {
			t.Error("wrapped writer must implement io.ReaderFrom")
		}
		unwrap, ok := c.Response.(interface{ Unwrap() http.ResponseWriter })
		if !ok || unwrap.Unwrap() != base {
			t.Error("wrapped writer must unwrap to the original writer")
		}
		if err := http.NewResponseController(c.Response).SetWriteDeadline(time.Now()); err != nil {
			t.Errorf("ResponseController.SetWriteDeadline through Unwrap: %v", err)
		}
		if _, _, err := c.Response.(http.Hijacker).Hijack(); err != nil {
			t.Errorf("Hijack: %v", err)
		}
		if err := c.Response.(http.Pusher).Push("/asset.js", nil); err != nil {
			t.Errorf("Push: %v", err)
		}
		c.Response.(http.Flusher).Flush()
		return c.String(http.StatusOK, "ok")
	})

	app.ServeHTTP(base, httptest.NewRequest(http.MethodGet, "/x", nil))
	if base.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", base.Code)
	}
	if base.flushes != 1 {
		t.Errorf("flushes = %d, want 1", base.flushes)
	}
	if base.hijacks != 1 {
		t.Errorf("hijacks = %d, want 1", base.hijacks)
	}
	if base.pushes != 1 {
		t.Errorf("pushes = %d, want 1", base.pushes)
	}
	if !base.deadlineSet {
		t.Error("underlying SetWriteDeadline was not called")
	}
}

func TestMiddleware_ConcurrentRequests(t *testing.T) {
	provider, tracer := newRecordingProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(provider)))
	app.GET("/x", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
		}()
	}
	wg.Wait()
	if got := len(tracer.snapshot()); got != 32 {
		t.Fatalf("spans = %d, want 32", got)
	}
}
