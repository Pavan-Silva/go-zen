package zen

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestContext_Set_Get(t *testing.T) {
	c := &Ctx{}

	c.Set("user_id", 42)
	c.Set("request_id", "abc-123")
	c.Set("flag", true)

	if got, ok := c.Get("user_id"); !ok || got != 42 {
		t.Fatalf("user_id = %v, want 42", got)
	}
	if got, ok := c.Get("request_id"); !ok || got != "abc-123" {
		t.Fatalf("request_id = %v, want abc-123", got)
	}
	if got, ok := c.Get("flag"); !ok || got != true {
		t.Fatalf("flag = %v, want true", got)
	}
	if _, ok := c.Get("missing"); ok {
		t.Fatal("missing should not exist")
	}
}

func TestContext_Set_UpdatesExisting(t *testing.T) {
	c := &Ctx{}

	c.Set("foo", "bar")
	c.Set("foo", "baz")

	if got, ok := c.Get("foo"); !ok || got != "baz" {
		t.Fatalf("foo = %v, want baz", got)
	}
}

func TestContext_GetNilStore(t *testing.T) {
	c := &Ctx{Request: httptest.NewRequest("GET", "/", nil)}
	if _, ok := c.Get("a"); ok {
		t.Fatal("Get with nil store should return false")
	}
}

func TestContext_ConcurrentAccess(t *testing.T) {
	// Every goroutine shares the one pointer passed through the handler chain;
	// the value store is safe for concurrent access.
	c := &Ctx{}

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			n := i
			key := "goroutine_" + strconv.Itoa(n)
			c.Set(key, n)
			val, ok := c.Get(key)
			if !ok {
				t.Errorf("goroutine %d: key not found", n)
				return
			}
			if val.(int) != n {
				t.Errorf("goroutine %d: val = %d, want %d", n, val, n)
			}
			_ = c.Keys()
		})
	}
	wg.Wait()
}

func TestCtxPool_ReleaseClearsTransientState(t *testing.T) {
	r := httptest.NewRequest("GET", "/x", nil)
	w := httptest.NewRecorder()
	app := New(":0")
	c := &Ctx{
		Response: w, Request: r, engine: app,
		next: func(*Ctx) error { return nil },
		match: routeMatch{
			kind: matchRoute, route: &routeEntry{pattern: "GET /x"},
			params: []string{"1"}, allow: "GET", redirectURL: "/r", redirectPattern: "GET /r",
		},
		matchParams: [inlineMatchParams]string{"secret"},
		committed:   true, errorRendered: true,
	}
	for i := range 5 {
		c.Set(strconv.Itoa(i), i)
	}

	releaseCtx(c)

	if c.Response != nil || c.Request != nil || c.next != nil || c.engine != nil {
		t.Fatal("released context retains response, request, next, or engine")
	}
	if c.match.kind != matchNotFound || c.match.route != nil || c.match.params != nil ||
		c.match.allow != "" || c.match.redirectURL != "" || c.match.redirectPattern != "" {
		t.Fatal("released context retains routing match")
	}
	if c.matchParams != [inlineMatchParams]string{} {
		t.Fatal("released context retains inline match params")
	}
	if c.committed || c.errorRendered {
		t.Fatal("released context retains response flags")
	}
	if c.n != 0 || c.values != nil || c.entries != [storeInlineEntries]contextEntry{} {
		t.Fatal("released context retains value-store data")
	}
}

func TestCtxPool_ReleaseClearsInlineStore(t *testing.T) {
	c := &Ctx{}
	c.Set("inline-a", "secret-a")
	c.Set("inline-b", "secret-b")

	releaseCtx(c)

	if c.n != 0 || c.values != nil || c.entries != [storeInlineEntries]contextEntry{} {
		t.Fatal("released context retains inline value entries")
	}
}

func TestContext_CopyIndependentMutexAndSurvivesRelease(t *testing.T) {
	app := New(":0")
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/x", nil)
	c := &Ctx{Response: w, Request: req, engine: app, committed: true}
	for i := range 5 {
		c.Set(strconv.Itoa(i), i)
	}

	cp := c.Copy()
	releaseCtx(c)

	if cp == c || cp.Response != w || cp.Request != req || cp.engine != app || !cp.committed {
		t.Fatal("Copy did not preserve fields and flags on an independent context")
	}
	if got, ok := cp.Get("4"); !ok || got != 4 {
		t.Fatalf("Copy lost overflow value: %v, %v", got, ok)
	}
	cp.Set("copy-only", true)
	if got, ok := cp.Get("copy-only"); !ok || got != true {
		t.Fatalf("Copy Set failed after original release: %v, %v", got, ok)
	}
}

func TestContext_FieldChangesVisibleAcrossChain(t *testing.T) {
	app := New(":0")
	var innerReq, outerReq *http.Request
	app.Use(func(c *Ctx) error {
		err := c.Next()
		outerReq = c.Request
		return err
	})
	app.GET("/x", func(c *Ctx) error {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), struct{}{}, "inner"))
		innerReq = c.Request
		return c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if innerReq == nil || outerReq != innerReq {
		t.Fatal("downstream Request replacement is not visible on the shared pointer")
	}
}

func TestContext_ValuesVisibleUpstreamAndInErrorHandler(t *testing.T) {
	app := New(":0")
	var upstream any
	var inErrorHandler any
	app.ErrorHandler = func(c *Ctx, _ error) {
		inErrorHandler, _ = c.Get("inner")
		_ = c.String(http.StatusInternalServerError, "handled")
	}
	app.GET("/x",
		func(c *Ctx) error {
			err := c.Next()
			upstream, _ = c.Get("inner")
			return err
		},
		func(c *Ctx) error {
			c.Set("inner", "value")
			return errors.New("boom")
		},
	)

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
	if upstream != "value" {
		t.Errorf("upstream saw %v, want value", upstream)
	}
	if inErrorHandler != "value" {
		t.Errorf("ErrorHandler saw %v, want value", inErrorHandler)
	}
}

func TestContext_SetVisibleInErrorHandlerWithReplacedRequest(t *testing.T) {
	type requestKey struct{}
	app := New(":0")
	var inErrorHandler any

	app.ErrorHandler = func(c *Ctx, _ error) {
		inErrorHandler, _ = c.Get("inner")
		_ = c.String(http.StatusInternalServerError, "handled")
	}
	app.Use(func(c *Ctx) error {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), requestKey{}, true))
		return c.Next()
	})
	app.GET("/x", func(c *Ctx) error {
		c.Set("inner", "value")
		return errors.New("boom")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))

	if inErrorHandler != "value" {
		t.Errorf("ErrorHandler saw %v, want value", inErrorHandler)
	}
}

func TestContext_Keys(t *testing.T) {
	c := &Ctx{}
	c.Set("a", 1)
	c.Set("b", "two")
	c.Set("c", true)

	keys := c.Keys()
	if keys == nil {
		t.Fatal("Keys() should not return nil")
	}
	if len(keys) != 3 {
		t.Fatalf("Keys() len = %d, want 3", len(keys))
	}
	if keys["a"] != 1 || keys["b"] != "two" || keys["c"] != true {
		t.Fatal("Keys() returned wrong values")
	}

	// modification to returned map should not affect original
	keys["a"] = 99
	if v, _ := c.Get("a"); v != 1 {
		t.Fatal("modifying Keys() map should not affect context")
	}
}

func TestContext_OverflowStore(t *testing.T) {
	c := &Ctx{}
	for i := range 12 {
		c.Set(strconv.Itoa(i), i)
	}
	// Overwriting both inline and overflow keys must keep the latest value.
	c.Set("0", "first")
	c.Set("11", "last")
	c.Set("extra", true)

	for i := range 12 {
		want := any(i)
		if i == 0 {
			want = "first"
		}
		if i == 11 {
			want = "last"
		}
		got, ok := c.Get(strconv.Itoa(i))
		if !ok || got != want {
			t.Fatalf("key %d = %v, want %v", i, got, want)
		}
	}
	if got, ok := c.Get("extra"); !ok || got != true {
		t.Fatalf("extra = %v, want true", got)
	}

	keys := c.Keys()
	if len(keys) != 13 {
		t.Fatalf("Keys() len = %d, want 13", len(keys))
	}
	keys["0"] = 99
	if got, _ := c.Get("0"); got != "first" {
		t.Fatal("modifying Keys() map changed the store")
	}

	cp := c.Copy()
	c.Set("0", "changed")
	if got, _ := cp.Get("0"); got != "first" {
		t.Fatal("Copy() did not isolate the overflow store")
	}
	if got, ok := cp.Get("extra"); !ok || got != true {
		t.Fatal("Copy() lost overflow values")
	}
	cp.Set("copy-only", 1)
	if got, ok := cp.Get("copy-only"); !ok || got != 1 {
		t.Fatal("Set on copy with overflow store failed")
	}
}

func TestContext_Keys_NilStore(t *testing.T) {
	c := &Ctx{}
	if keys := c.Keys(); keys != nil {
		t.Fatal("Keys() on empty context should return nil")
	}
}

func TestContext_Copy(t *testing.T) {
	c := &Ctx{}
	c.Set("a", 1)
	c.Set("b", "two")

	cp := c.Copy()
	if cp == c {
		t.Fatal("Copy() should return a new pointer")
	}

	v, ok := cp.Get("a")
	if !ok || v != 1 {
		t.Fatal("Copy() should preserve values")
	}
	v, ok = cp.Get("b")
	if !ok || v != "two" {
		t.Fatal("Copy() should preserve values")
	}

	// modify original, copy should be unaffected
	c.Set("a", 99)
	if v, _ := cp.Get("a"); v != 1 {
		t.Fatal("Copy() should be independent of original")
	}

	// setting on the copy must not reset its copied store
	cp.Set("c", true)
	if v, ok := cp.Get("b"); !ok || v != "two" {
		t.Fatal("Set on copy should preserve copied values")
	}
	if v, ok := cp.Get("c"); !ok || v != true {
		t.Fatal("Set on copy should store new values")
	}
}

func TestContext_Copy_NilStore(t *testing.T) {
	c := &Ctx{}
	cp := c.Copy()
	if cp == c {
		t.Fatal("Copy() should return a new pointer")
	}
	if _, ok := cp.Get("any"); ok {
		t.Fatal("Copy() of empty context should have empty store")
	}
}

func TestCtx_CopyPreservesRouting(t *testing.T) {
	app := New(":0")
	app.Use(func(c *Ctx) error {
		cp := c.Copy()
		return cp.Next()
	})

	var gotPattern, gotParam string
	app.GET("/users/{id}", func(c *Ctx) error {
		gotPattern = c.Request.Pattern
		gotParam = c.Param("id")
		return c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/users/42", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %q", w.Code, http.StatusOK, w.Body.String())
	}
	if gotPattern != "GET /users/{id}" {
		t.Fatalf("handler Pattern = %q, want %q", gotPattern, "GET /users/{id}")
	}
	if gotParam != "42" {
		t.Fatalf("handler Param(id) = %q, want %q", gotParam, "42")
	}
}

func TestContext_CopyRoutingParamsIndependent(t *testing.T) {
	c := &Ctx{match: routeMatch{kind: matchRoute}}
	c.match.params = c.matchParams[:1]
	c.matchParams[0] = "alpha"

	cp := c.Copy()
	if len(cp.match.params) != 1 || cp.match.params[0] != "alpha" {
		t.Fatalf("copy match params = %v, want [alpha]", cp.match.params)
	}
	c.matchParams[0] = "changed"
	if cp.match.params[0] != "alpha" {
		t.Fatal("copy match params alias the original inline buffer")
	}

	c2 := &Ctx{match: routeMatch{kind: matchRoute, params: []string{"a", "b"}}}
	cp2 := c2.Copy()
	cp2.match.params[0] = "z"
	if c2.match.params[0] != "a" {
		t.Fatal("copy match params alias the original overflow slice")
	}
}

func TestEngine_RouteParamsWithScratch(t *testing.T) {
	app := New(":0")
	type result struct{ pattern, x, y string }
	got := map[string]result{}
	app.GET("/users/{id}", func(c *Ctx) error {
		got["one"] = result{pattern: c.Request.Pattern, x: c.Param("id")}
		return c.String(http.StatusOK, "ok")
	})
	app.GET("/a/{x}/b/{y}", func(c *Ctx) error {
		got["two"] = result{pattern: c.Request.Pattern, x: c.Param("x"), y: c.Param("y")}
		return c.String(http.StatusOK, "ok")
	})
	app.GET("/files/{rest...}", func(c *Ctx) error {
		got["multi"] = result{pattern: c.Request.Pattern, x: c.Param("rest")}
		return c.String(http.StatusOK, "ok")
	})

	for target, key := range map[string]string{
		"/users/42":    "one",
		"/a/one/b/two": "two",
		"/files/a/b/c": "multi",
	} {
		t.Run(target, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest("GET", target, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", w.Code)
			}
			r := got[key]
			switch key {
			case "one":
				if r.pattern != "GET /users/{id}" || r.x != "42" {
					t.Fatalf("got %+v", r)
				}
			case "two":
				if r.pattern != "GET /a/{x}/b/{y}" || r.x != "one" || r.y != "two" {
					t.Fatalf("got %+v", r)
				}
			case "multi":
				if r.pattern != "GET /files/{rest...}" || r.x != "a/b/c" {
					t.Fatalf("got %+v", r)
				}
			}
		})
	}
}

func TestNextRepeatsDownstreamChain(t *testing.T) {
	app := New(":0")
	var order []string
	app.GET("/x",
		func(c *Ctx) error {
			order = append(order, "mw1")
			_ = c.Next()
			_ = c.Next()
			return c.String(200, "ok")
		},
		func(c *Ctx) error {
			order = append(order, "mw2")
			return c.Next()
		},
		func(c *Ctx) error {
			order = append(order, "handler")
			return nil
		},
	)

	req := httptest.NewRequest("GET", "/x", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	want := []string{"mw1", "mw2", "handler", "mw2", "handler"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
}

func TestCtxFail_NilEngineDoesNotConsumeError(t *testing.T) {
	w := httptest.NewRecorder()
	c := &Ctx{Response: w}
	first := errors.New("first error")

	if got := c.Fail(first); got != first {
		t.Fatalf("Fail with no engine = %v, want the original error", got)
	}
	if c.errorRendered {
		t.Fatal("Fail with no engine must not mark the error as rendered")
	}

	c.engine = New(":0")
	second := NewHTTPError(http.StatusBadRequest, "second error")
	if err := c.Fail(second); err != nil {
		t.Fatalf("Fail after setting engine = %v, want nil", err)
	}
	if !strings.Contains(w.Body.String(), "second error") {
		t.Fatalf("body = %q, want the second error", w.Body.String())
	}
}

func TestRenderError_NilRequestURL(t *testing.T) {
	app := New(":0")
	w := httptest.NewRecorder()
	c := &Ctx{
		Response: w,
		Request:  &http.Request{Method: http.MethodGet},
		engine:   app,
	}

	if err := c.Fail(errors.New("boom")); err != nil {
		t.Fatalf("Fail = %v, want nil", err)
	}
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
}
