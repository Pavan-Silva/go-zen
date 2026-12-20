package cache

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

func TestMiddlewareBypassesCacheOnRequestMaxAgeZero(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/items", func(c *zen.Ctx) error {
		n := hits.Add(1)
		return c.String(http.StatusOK, fmt.Sprintf("hit-%d", n))
	})

	first := httptest.NewRecorder()
	app.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/items", nil))
	if first.Body.String() != "hit-1" {
		t.Fatalf("first body = %q, want hit-1", first.Body.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/items", nil)
	req.Header.Set("Cache-Control", "max-age=0")
	fresh := httptest.NewRecorder()
	app.ServeHTTP(fresh, req)
	if fresh.Body.String() != "hit-2" {
		t.Fatalf("max-age=0 body = %q, want hit-2 (handler must run)", fresh.Body.String())
	}

	cached := httptest.NewRecorder()
	app.ServeHTTP(cached, httptest.NewRequest(http.MethodGet, "/items", nil))
	if cached.Body.String() != "hit-1" {
		t.Fatalf("following body = %q, want cached hit-1", cached.Body.String())
	}
	if hits.Load() != 2 {
		t.Fatalf("hits = %d, want 2", hits.Load())
	}
}

func TestMiddlewareWeakETagMatches(t *testing.T) {
	newApp := func() *zen.Engine {
		app := zen.New(":0")
		app.Use(New(Config{TTL: time.Minute}).Middleware())
		app.GET("/items", func(c *zen.Ctx) error {
			c.Response.Header().Set("ETag", `W/"version-1"`)
			return c.String(http.StatusOK, "body")
		})
		return app
	}

	// Cached-hit path: both weak and strong If-None-Match values match the weak
	// stored tag under weak comparison.
	app := newApp()
	warm := httptest.NewRecorder()
	app.ServeHTTP(warm, httptest.NewRequest(http.MethodGet, "/items", nil))
	if warm.Code != http.StatusOK {
		t.Fatalf("warm status = %d, want 200", warm.Code)
	}
	for _, inm := range []string{`W/"version-1"`, `"version-1"`} {
		req := httptest.NewRequest(http.MethodGet, "/items", nil)
		req.Header.Set("If-None-Match", inm)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotModified {
			t.Errorf("If-None-Match %q status = %d, want 304", inm, rec.Code)
		}
	}

	// Fresh path: the first request can also be answered with 304 when the
	// handler-produced weak ETag matches.
	freshApp := newApp()
	req := httptest.NewRequest(http.MethodGet, "/items", nil)
	req.Header.Set("If-None-Match", `"version-1"`)
	rec := httptest.NewRecorder()
	freshApp.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("fresh weak ETag status = %d, want 304", rec.Code)
	}
}

func TestNewNegativeTTLSkipsDefaultStore(t *testing.T) {
	responseCache := New(Config{TTL: -time.Second})
	if responseCache.store != nil {
		t.Fatalf("negative TTL allocated default store %T", responseCache.store)
	}
	if err := responseCache.Close(); err != nil {
		t.Fatalf("Close = %v, want nil", err)
	}

	app := zen.New(":0")
	app.Use(responseCache.Middleware())
	var hits atomic.Int32
	app.GET("/", func(c *zen.Ctx) error { hits.Add(1); return c.String(http.StatusOK, "ok") })
	for range 2 {
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	}
	if hits.Load() != 2 {
		t.Fatalf("hits = %d, want 2 with negative TTL", hits.Load())
	}
}

func TestNewDefaultStoreIsBounded(t *testing.T) {
	responseCache := New()
	store, ok := responseCache.store.(*MemoryStore)
	if !ok {
		t.Fatalf("default store = %T, want *MemoryStore", responseCache.store)
	}
	if store.max <= 0 {
		t.Fatalf("default store max = %d, want bounded", store.max)
	}
	if store.max != defaultStoreMaxEntries {
		t.Fatalf("default store max = %d, want %d", store.max, defaultStoreMaxEntries)
	}
}

func TestCacheWriterUnwrapAndInformationalResponses(t *testing.T) {
	base := &statusSequenceWriter{header: make(http.Header)}
	rw := &cacheWriter{ResponseWriter: base, header: make(http.Header)}

	unwrapper, ok := any(rw).(interface{ Unwrap() http.ResponseWriter })
	if !ok {
		t.Fatal("cacheWriter does not implement Unwrap")
	}
	if unwrapper.Unwrap() != base {
		t.Fatalf("Unwrap() = %v, want underlying writer", unwrapper.Unwrap())
	}

	rw.WriteHeader(http.StatusEarlyHints)
	if rw.wroteHeader || rw.statusCode() != http.StatusOK {
		t.Fatalf("after 103: wroteHeader=%v status=%d, want false/200", rw.wroteHeader, rw.statusCode())
	}
	if len(base.status) != 1 || base.status[0] != http.StatusEarlyHints {
		t.Fatalf("underlying statuses after 103 = %v, want [103]", base.status)
	}
	rw.WriteHeader(http.StatusCreated)
	if !rw.wroteHeader || rw.statusCode() != http.StatusCreated {
		t.Fatalf("after 201: wroteHeader=%v status=%d, want true/201", rw.wroteHeader, rw.statusCode())
	}
	rw.WriteHeader(http.StatusInternalServerError)
	if rw.statusCode() != http.StatusCreated {
		t.Fatalf("final status = %d, want 201", rw.statusCode())
	}
}

type statusSequenceWriter struct {
	header  http.Header
	status  []int
	bodyLen int
}

func (w *statusSequenceWriter) Header() http.Header { return w.header }
func (w *statusSequenceWriter) WriteHeader(code int) {
	w.status = append(w.status, code)
}
func (w *statusSequenceWriter) Write(p []byte) (int, error) {
	w.bodyLen += len(p)
	return len(p), nil
}
func (w *statusSequenceWriter) Flush() {}
func (w *statusSequenceWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, http.ErrNotSupported
}

type plainReader struct {
	r *strings.Reader
}

func (p plainReader) Read(b []byte) (int, error) { return p.r.Read(b) }

func TestCacheWriterReadFromBuffersBody(t *testing.T) {
	base := &statusSequenceWriter{header: make(http.Header)}
	rw := &cacheWriter{ResponseWriter: base, header: make(http.Header)}

	n, err := rw.ReadFrom(plainReader{r: strings.NewReader("streamed-body")})
	if err != nil || n != int64(len("streamed-body")) {
		t.Fatalf("ReadFrom() = %d, %v; want %d, nil", n, err, len("streamed-body"))
	}
	if rw.body.String() != "streamed-body" {
		t.Fatalf("buffered body = %q, want streamed-body", rw.body.String())
	}
	if base.bodyLen != 0 {
		t.Fatalf("underlying writer received %d bytes before flush, want 0", base.bodyLen)
	}

	rw.Flush()
	if base.bodyLen != len("streamed-body") {
		t.Fatalf("underlying writer received %d bytes after Flush, want %d", base.bodyLen, len("streamed-body"))
	}
}

func TestMiddlewareCachesHandlerReadFrom(t *testing.T) {
	responseCache := New(Config{Store: NewMemoryStore(MemoryStoreConfig{CleanupInterval: -1})})
	app := zen.New(":0")
	app.Use(responseCache.Middleware())
	var hits atomic.Int32
	app.GET("/stream", func(c *zen.Ctx) error {
		hits.Add(1)
		_, err := io.Copy(c.Response, plainReader{r: strings.NewReader("streamed-body")})
		return err
	})

	first := httptest.NewRecorder()
	app.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/stream", nil))
	if first.Body.String() != "streamed-body" {
		t.Fatalf("first body = %q, want streamed-body", first.Body.String())
	}
	second := httptest.NewRecorder()
	app.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/stream", nil))
	if second.Body.String() != "streamed-body" {
		t.Fatalf("second body = %q, want cached streamed-body", second.Body.String())
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}
}
