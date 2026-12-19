package cache

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

func TestMiddlewareCachesGET(t *testing.T) {
	app := zen.New(":0")
	responseCache := New(Config{TTL: time.Minute})
	app.Use(responseCache.Middleware())

	var hits atomic.Int32
	app.GET("/items", func(ctx *zen.Ctx) error {
		hits.Add(1)
		return ctx.String(http.StatusOK, "hello")
	})

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/items", nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("status=%d", w.Code)
		}
		if got := w.Body.String(); got != "hello" {
			t.Fatalf("body=%q", got)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("handler hits=%d, want 1", hits.Load())
	}
}

func TestMiddlewareCacheHitHeader(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	app.GET("/", func(ctx *zen.Ctx) error { return ctx.String(http.StatusOK, "ok") })

	w1 := httptest.NewRecorder()
	app.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/", nil))
	w2 := httptest.NewRecorder()
	app.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := w1.Header().Get("X-Cache"); got != "MISS" {
		t.Fatalf("first X-Cache=%q", got)
	}
	if got := w2.Header().Get("X-Cache"); got != "HIT" {
		t.Fatalf("second X-Cache=%q", got)
	}
}

func TestMiddlewareDifferentQueryDifferentKey(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/items", func(ctx *zen.Ctx) error {
		hits.Add(1)
		return ctx.String(http.StatusOK, ctx.Request.URL.RawQuery)
	})

	for _, q := range []string{"/items?a=1", "/items?a=2", "/items?a=1"} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, q, nil))
		if w.Code != 200 {
			t.Fatalf("status=%d", w.Code)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2", hits.Load())
	}
}

func TestMiddlewareSkipsNonGETByDefault(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.POST("/items", func(ctx *zen.Ctx) error {
		hits.Add(1)
		return ctx.String(http.StatusOK, "ok")
	})

	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/items", nil))
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2", hits.Load())
	}
}

func TestMiddlewareSkipsNon200ByDefault(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/bad", func(ctx *zen.Ctx) error {
		hits.Add(1)
		return ctx.String(http.StatusTeapot, "no")
	})
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/bad", nil))
		if w.Code != http.StatusTeapot {
			t.Fatalf("status=%d", w.Code)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2", hits.Load())
	}
}

func TestMiddlewareTTLExpiry(t *testing.T) {
	store := NewMemoryStore()
	app := zen.New(":0")
	app.Use(New(Config{TTL: 20 * time.Millisecond, Store: store}).Middleware())
	var hits atomic.Int32
	app.GET("/", func(ctx *zen.Ctx) error { hits.Add(1); return ctx.String(200, "ok") })

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if hits.Load() != 1 {
		t.Fatalf("hits before expiry=%d", hits.Load())
	}
	time.Sleep(30 * time.Millisecond)
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if hits.Load() != 2 {
		t.Fatalf("hits after expiry=%d", hits.Load())
	}
}

func TestMiddlewareDelete(t *testing.T) {
	app := zen.New(":0")
	responseCache := New(Config{TTL: time.Minute})
	app.Use(responseCache.Middleware())
	var hits atomic.Int32
	app.GET("/items", func(ctx *zen.Ctx) error { hits.Add(1); return ctx.String(200, "ok") })

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/items", nil))
	if err := responseCache.Delete(context.Background(), "GET example.com /items"); err != nil {
		t.Fatal(err)
	}
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/items", nil))
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2", hits.Load())
	}
}

func TestMiddlewareSkipper(t *testing.T) {
	app := zen.New(":0")
	responseCache := New(Config{TTL: time.Minute, Skipper: func(r *http.Request) bool { return r.URL.Path == "/skip" }})
	app.Use(responseCache.Middleware())
	var hits atomic.Int32
	app.GET("/skip", func(ctx *zen.Ctx) error { hits.Add(1); return ctx.String(200, "ok") })
	for i := 0; i < 2; i++ {
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/skip", nil))
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d", hits.Load())
	}
}

func TestMiddlewareCustomKey(t *testing.T) {
	app := zen.New(":0")
	responseCache := New(Config{TTL: time.Minute, Key: func(ctx *zen.Ctx) string { return "static" }})
	app.Use(responseCache.Middleware())
	var hits atomic.Int32
	app.GET("/a", func(ctx *zen.Ctx) error { hits.Add(1); return ctx.String(200, "a") })
	app.GET("/b", func(ctx *zen.Ctx) error { hits.Add(1); return ctx.String(200, "b") })

	w1 := httptest.NewRecorder()
	app.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/a", nil))
	w2 := httptest.NewRecorder()
	app.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/b", nil))
	if w2.Body.String() != "a" {
		// same key means cached response from /a is served
		t.Fatalf("expected cached 'a', got %q", w2.Body.String())
	}
	if hits.Load() != 1 {
		t.Fatalf("hits=%d", hits.Load())
	}
	_ = w1
}

func TestMiddlewareDoesNotCacheSetCookie(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/", func(ctx *zen.Ctx) error {
		hits.Add(1)
		ctx.Response.Header().Add("Set-Cookie", "a=b")
		return ctx.String(200, "ok")
	})
	for i := 0; i < 2; i++ {
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2", hits.Load())
	}
}

func TestMiddlewareSkipsAuthorizationByDefault(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/", func(c *zen.Ctx) error { hits.Add(1); return c.String(200, "ok") })

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer token")
		app.ServeHTTP(httptest.NewRecorder(), req)
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2", hits.Load())
	}
}

func TestMiddlewareCanCacheAuthorizationWhenEnabled(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute, CacheAuthorized: true}).Middleware())
	var hits atomic.Int32
	app.GET("/", func(c *zen.Ctx) error { hits.Add(1); return c.String(200, "ok") })

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer token")
		app.ServeHTTP(httptest.NewRecorder(), req)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits=%d, want 1", hits.Load())
	}
}

func TestMiddlewareSkipsCookieByDefault(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/me", func(c *zen.Ctx) error {
		hits.Add(1)
		return c.String(http.StatusOK, c.Request.Header.Get("Cookie"))
	})

	for _, cookie := range []string{"session=alice", "session=bob"} {
		req := httptest.NewRequest(http.MethodGet, "/me", nil)
		req.Header.Set("Cookie", cookie)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if got := w.Body.String(); got != cookie {
			t.Fatalf("Cookie %q: body=%q, want %q", cookie, got, cookie)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("handler hits=%d, want 2 (cookie requests must bypass cache)", hits.Load())
	}
}

func TestMiddlewareConcurrentCookieRequestsDoNotCoalesce(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())

	var hits atomic.Int32
	app.GET("/me", func(c *zen.Ctx) error {
		hits.Add(1)
		time.Sleep(20 * time.Millisecond)
		return c.String(http.StatusOK, c.Request.Header.Get("Cookie"))
	})

	type result struct {
		status int
		body   string
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for _, cookie := range []string{"session=alice", "session=bob"} {
		go func(cookie string) {
			<-start
			req := httptest.NewRequest(http.MethodGet, "/me", nil)
			req.Header.Set("Cookie", cookie)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			results <- result{status: w.Code, body: w.Body.String()}
		}(cookie)
	}

	close(start)
	r1, r2 := <-results, <-results
	if r1.status != http.StatusOK || r2.status != http.StatusOK {
		t.Fatalf("statuses=%d,%d, want 200,200", r1.status, r2.status)
	}
	got := map[string]bool{r1.body: true, r2.body: true}
	if !got["session=alice"] || !got["session=bob"] {
		t.Fatalf("bodies=%q,%q, want alice and bob", r1.body, r2.body)
	}
	if hits.Load() != 2 {
		t.Fatalf("handler hits=%d, want 2", hits.Load())
	}
}

func TestMiddlewareSkipsCustomAuthHeadersByDefault(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/me", func(c *zen.Ctx) error { hits.Add(1); return c.String(200, "ok") })

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/me", nil)
		req.Header.Set("X-API-Key", "secret")
		app.ServeHTTP(httptest.NewRecorder(), req)
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2 (X-API-Key requests must bypass cache)", hits.Load())
	}
}

func TestMiddlewareAuthHeadersConfig(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{
		TTL:         time.Minute,
		AuthHeaders: []string{"X-Custom-Auth"},
	}).Middleware())
	var hits atomic.Int32
	app.GET("/me", func(c *zen.Ctx) error { hits.Add(1); return c.String(200, "ok") })

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/me", nil)
		req.Header.Set("X-Custom-Auth", "secret")
		app.ServeHTTP(httptest.NewRecorder(), req)
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2 (configured auth header must bypass cache)", hits.Load())
	}

	// The configured list replaces the defaults, so Authorization is now
	// cacheable.
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/me", nil)
		req.Header.Set("Authorization", "Bearer token")
		app.ServeHTTP(httptest.NewRecorder(), req)
	}
	if hits.Load() != 3 {
		t.Fatalf("hits=%d, want 3", hits.Load())
	}
}

func TestMiddlewareSkipsVaryStarResponse(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/", func(c *zen.Ctx) error {
		hits.Add(1)
		c.Response.Header().Set("Vary", "*")
		return c.String(200, "ok")
	})
	for i := 0; i < 2; i++ {
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2", hits.Load())
	}
}

func TestMiddlewareMaxBodyBytes(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute, MaxBodyBytes: 4}).Middleware())
	var hits atomic.Int32
	app.GET("/", func(c *zen.Ctx) error { hits.Add(1); return c.String(200, "hello") })
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if w.Body.String() != "hello" {
			t.Fatalf("body=%q", w.Body.String())
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2 (oversized body should not be cached)", hits.Load())
	}
}

func TestMiddlewareSingleflightCoalescesMisses(t *testing.T) {
	app := zen.New(":0")
	responseCache := New(Config{TTL: time.Minute})
	app.Use(responseCache.Middleware())

	var hits atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})

	app.GET("/", func(c *zen.Ctx) error {
		hits.Add(1)
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
		return c.String(200, "ok")
	})

	const n = 10
	type result struct {
		code int
		body string
		hit  string
	}
	results := make(chan result, n)

	for i := 0; i < n; i++ {
		go func() {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
			results <- result{code: w.Code, body: w.Body.String(), hit: w.Header().Get("X-Cache")}
		}()
	}

	<-started
	time.Sleep(20 * time.Millisecond)
	close(release)

	for i := 0; i < n; i++ {
		r := <-results
		if r.code != 200 || r.body != "ok" {
			t.Fatalf("result=%+v", r)
		}
	}

	if got := hits.Load(); got != 1 {
		t.Fatalf("handler hits=%d, want 1", got)
	}
}

func TestMiddlewareETagAndNotModified(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/", func(c *zen.Ctx) error { hits.Add(1); return c.String(200, "hello") })

	w1 := httptest.NewRecorder()
	app.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/", nil))
	etag := w1.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected etag")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set("If-None-Match", etag)
	w2 := httptest.NewRecorder()
	app.ServeHTTP(w2, req2)
	if w2.Code != http.StatusNotModified {
		t.Fatalf("status=%d, want 304", w2.Code)
	}
	if w2.Body.Len() != 0 {
		t.Fatalf("body=%q", w2.Body.String())
	}
	if got := w2.Header().Get("X-Cache"); got != "HIT" {
		t.Fatalf("x-cache=%q", got)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits=%d, want 1", hits.Load())
	}
}

func TestMiddlewareRespectsResponseMaxAge(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/", func(c *zen.Ctx) error {
		hits.Add(1)
		c.Response.Header().Set("Cache-Control", "max-age=0")
		return c.String(200, "ok")
	})
	for i := 0; i < 2; i++ {
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2", hits.Load())
	}
}

func TestMiddlewareRequestNoStoreBypassesCache(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/", func(c *zen.Ctx) error { hits.Add(1); return c.String(200, "ok") })

	// Prime cache.
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if hits.Load() != 1 {
		t.Fatalf("hits=%d", hits.Load())
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Cache-Control", "no-store")
	app.ServeHTTP(httptest.NewRecorder(), req)
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2 (request no-store should bypass)", hits.Load())
	}
}

type errStore struct{ err error }

func (s errStore) Get(context.Context, string) (Entry, bool, error) { return Entry{}, false, s.err }

func (s errStore) Set(context.Context, string, Entry, time.Duration) error { return s.err }

func (s errStore) Delete(context.Context, string) error { return s.err }

func TestMiddlewareStoreErrorsFallbackToHandler(t *testing.T) {
	var errs atomic.Int32
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute, Store: errStore{err: context.DeadlineExceeded}, OnError: func(error) { errs.Add(1) }}).Middleware())
	var hits atomic.Int32
	app.GET("/", func(c *zen.Ctx) error { hits.Add(1); return c.String(200, "ok") })

	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if w.Code != 200 || w.Body.String() != "ok" {
			t.Fatalf("code=%d body=%q", w.Code, w.Body.String())
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2", hits.Load())
	}
	if errs.Load() == 0 {
		t.Fatal("expected store errors to be reported")
	}
}

func TestMiddlewareSkipsVaryResponse(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	var hits atomic.Int32
	app.GET("/", func(c *zen.Ctx) error {
		hits.Add(1)
		c.Response.Header().Set("Vary", "Accept-Encoding")
		return c.String(200, "ok")
	})
	for i := 0; i < 2; i++ {
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d, want 2 (Vary responses should not be cached by default)", hits.Load())
	}
}

func TestMiddlewareDoesNotCacheRangeRequests(t *testing.T) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())

	hits := 0
	app.GET("/", func(c *zen.Ctx) error {
		hits++
		return c.String(http.StatusOK, "ok")
	})

	r1 := httptest.NewRequest(http.MethodGet, "/", nil)
	r1.Header.Set("Range", "bytes=0-1")
	w1 := httptest.NewRecorder()
	app.ServeHTTP(w1, r1)

	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	r2.Header.Set("Range", "bytes=0-1")
	w2 := httptest.NewRecorder()
	app.ServeHTTP(w2, r2)

	if hits != 2 {
		t.Fatalf("hits=%d, want 2 (Range requests should bypass cache)", hits)
	}
}

func TestMiddlewareCanDisableCacheControlRespect(t *testing.T) {
	app := zen.New(":0")
	respect := false
	app.Use(New(Config{TTL: time.Minute, RespectCacheControl: &respect}).Middleware())

	hits := 0
	app.GET("/", func(c *zen.Ctx) error {
		hits++
		c.Response.Header().Set("Cache-Control", "no-store")
		return c.String(http.StatusOK, "ok")
	})

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("status=%d, want 200", w.Code)
		}
	}

	if hits != 1 {
		t.Fatalf("hits=%d, want 1 (no-store ignored when RespectCacheControl disabled)", hits)
	}
}
