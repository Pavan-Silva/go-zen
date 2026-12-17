package zen

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRouter_New(t *testing.T) {
	app := New(":8080")
	if app == nil {
		t.Fatal("New returned nil")
	}
	if app.server == nil {
		t.Fatal("Server not initialized")
	}
	if app.server.Addr != ":8080" {
		t.Fatalf("Addr = %q, want %q", app.server.Addr, ":8080")
	}
}

func TestRouter_New_WithConfig(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ReadTimeout = 15 * 1000000000
	cfg.ShutdownTimeout = 10 * 1000000000
	app := New(":9090", cfg)

	if app.server.ReadTimeout != 15*1000000000 {
		t.Fatalf("ReadTimeout = %v, want %v", app.server.ReadTimeout, 15*1000000000)
	}
	if app.shutdownTimeout != 10*1000000000 {
		t.Fatalf("shutdownTimeout = %v, want %v", app.shutdownTimeout, 10*1000000000)
	}
}

func TestRouter_DefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.ReadTimeout != 0 {
		t.Fatalf("ReadTimeout = %v", cfg.ReadTimeout)
	}
	if cfg.WriteTimeout != 0 {
		t.Fatalf("WriteTimeout = %v", cfg.WriteTimeout)
	}
	if cfg.IdleTimeout != 0 {
		t.Fatalf("IdleTimeout = %v", cfg.IdleTimeout)
	}
	if cfg.ReadHeaderTimeout != 0 {
		t.Fatalf("ReadHeaderTimeout = %v", cfg.ReadHeaderTimeout)
	}
	if cfg.MaxHeaderBytes != 0 {
		t.Fatalf("MaxHeaderBytes = %v", cfg.MaxHeaderBytes)
	}
}

func TestRouter_ServeHTTP_NoMiddleware(t *testing.T) {
	app := New(":0")
	var called bool
	app.GET("/test", func(c Ctx) error {
		called = true
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if !called {
		t.Fatal("handler not called")
	}
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.String() != "ok" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "ok")
	}
}

func TestRouter_ServeHTTP_WithMiddleware(t *testing.T) {
	app := New(":0")
	var mwCalls int
	var handlerCalled bool
	app.Use(func(c Ctx) error {
		mwCalls++
		c.Set("from-middleware", "available")
		c.Next()
		return nil
	})
	app.GET("/test", func(c Ctx) error {
		handlerCalled = true
		if value, ok := c.Get("from-middleware"); !ok || value != "available" {
			t.Errorf("middleware context value = %v, %t; want available, true", value, ok)
		}
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if mwCalls != 1 {
		t.Fatalf("middleware calls = %d, want 1", mwCalls)
	}
	if !handlerCalled {
		t.Fatal("handler not called")
	}
}

func TestRouter_Middleware_ShortCircuit(t *testing.T) {
	app := New(":0")
	var handlerCalled bool
	app.Use(func(c Ctx) error {
		c.Error(401, "unauthorized")
		return nil
	})
	app.GET("/test", func(c Ctx) error {
		handlerCalled = true
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 401 {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if handlerCalled {
		t.Fatal("handler should not be called after short-circuit")
	}
}

func TestRouter_Middleware_Order(t *testing.T) {
	app := New(":0")
	var order []string
	app.Use(func(c Ctx) error {
		order = append(order, "1-before")
		c.Next()
		order = append(order, "1-after")
		return nil
	})
	app.Use(func(c Ctx) error {
		order = append(order, "2-before")
		c.Next()
		order = append(order, "2-after")
		return nil
	})
	app.GET("/test", func(c Ctx) error {
		order = append(order, "handler")
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	want := []string{"1-before", "2-before", "handler", "2-after", "1-after"}
	if len(order) != len(want) {
		t.Fatalf("order length = %d, want %d", len(order), len(want))
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order[%d] = %q, want %q", i, order[i], want[i])
		}
	}
}

func TestRouter_File(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "test.txt")
	_ = os.WriteFile(path, []byte("file content"), 0644)

	app := New(":0")
	app.File("/file", path)

	req := httptest.NewRequest("GET", "/file", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.String() != "file content" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "file content")
	}
}

func TestRouter_Static(t *testing.T) {
	tmp := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmp, "hello.txt"), []byte("hello"), 0644)

	app := New(":0")
	app.Static("/static", tmp)

	req := httptest.NewRequest("GET", "/static", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 && w.Code != 301 {
		t.Fatalf("status = %d, want 200 or 301", w.Code)
	}
}

// ServeMux owns unmatched-route responses, but root middleware wraps them.
func TestRouter_NotFoundNative(t *testing.T) {
	app := New(":0")
	app.Use(func(c Ctx) error {
		c.Response.Header().Set("X-Middleware", "ran")
		c.Next()
		return nil
	})
	app.GET("/exists", func(c Ctx) error {
		return c.String(200, "ok")
	})

	req := httptest.NewRequest("GET", "/notfound", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 404 {
		t.Fatalf("status = %d, want 404", w.Code)
	}
	if w.Body.String() != "404 page not found\n" {
		t.Fatalf("body = %q, want ServeMux's default 404", w.Body.String())
	}
	if w.Header().Get("X-Middleware") != "ran" {
		t.Fatalf("X-Middleware = %q, want root middleware to run", w.Header().Get("X-Middleware"))
	}
}

// ServeMux owns method mismatches, including Allow; root middleware wraps them.
func TestRouter_MethodNotAllowedNative(t *testing.T) {
	app := New(":0")
	app.Use(func(c Ctx) error {
		c.Response.Header().Set("X-Middleware", "ran")
		c.Next()
		return nil
	})
	app.GET("/only-get", func(c Ctx) error {
		return c.String(200, "ok")
	})

	req := httptest.NewRequest("POST", "/only-get", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 405 {
		t.Fatalf("status = %d, want 405", w.Code)
	}
	if !strings.Contains(w.Header().Get("Allow"), "GET") {
		t.Fatalf("Allow = %q, want it to contain GET", w.Header().Get("Allow"))
	}
	if w.Header().Get("X-Middleware") != "ran" {
		t.Fatalf("X-Middleware = %q, want root middleware to run", w.Header().Get("X-Middleware"))
	}
}

func TestRouter_RootMethodNotAllowed(t *testing.T) {
	app := New(":0")
	app.GET("/", func(c Ctx) error {
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", w.Code)
	}
	if !strings.Contains(w.Header().Get("Allow"), "GET") {
		t.Fatalf("Allow = %q, want it to contain GET", w.Header().Get("Allow"))
	}
}

func TestRouter_SubtreeMethodNotAllowedWithoutSlash(t *testing.T) {
	app := New(":0")
	app.GET("/tree/", func(c Ctx) error {
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodPost, "/tree", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", w.Code)
	}
	if !strings.Contains(w.Header().Get("Allow"), "GET") {
		t.Fatalf("Allow = %q, want it to contain GET", w.Header().Get("Allow"))
	}
}

// ServeMux only redirects leaf paths in one direction; /slash/ does not match
// /slash and is reported as not found.
func TestRouter_LeafTrailingSlashIsNotRedirected(t *testing.T) {
	app := New(":0")
	app.GET("/slash", func(c Ctx) error {
		return c.String(200, "ok")
	})

	req := httptest.NewRequest("GET", "/slash/", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 404 {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

func TestRouter_UseAfterRoutes(t *testing.T) {
	app := New(":0")
	ran := false
	app.GET("/after", func(c Ctx) error { c.String(200, "ok"); return nil })
	app.Use(func(c Ctx) error { ran = true; c.Next(); return nil })

	req := httptest.NewRequest("GET", "/after", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !ran {
		t.Fatal("global middleware must wrap routes registered earlier")
	}
}

// Test per-route middleware
func TestRouter_HandleWith_PerRouteMiddleware(t *testing.T) {
	app := New(":0")
	var middlewareCalled bool

	app.GET("/protected", func(c Ctx) error {
		middlewareCalled = true
		c.Next()
		return nil
	}, func(c Ctx) error {
		c.String(200, "protected")
		return nil
	})

	req := httptest.NewRequest("GET", "/protected", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if !middlewareCalled {
		t.Fatal("per-route middleware not called")
	}
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRouter_HandleWith_MiddlewareOrder(t *testing.T) {
	app := New(":0")
	var order []string

	app.Use(func(c Ctx) error {
		order = append(order, "global")
		c.Next()
		return nil
	})

	app.GET("/test", func(c Ctx) error {
		order = append(order, "per-route")
		c.Next()
		return nil
	}, func(c Ctx) error {
		order = append(order, "handler")
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	want := []string{"global", "per-route", "handler"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Errorf("order[%d] = %q, want %q", i, order[i], want[i])
		}
	}
}

func TestRouter_StaticFS(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "hello.txt"), []byte("hello world"), 0644); err != nil {
		t.Fatal(err)
	}

	app := New(":0")
	app.StaticFS("/static", os.DirFS(tmpDir))

	req := httptest.NewRequest("GET", "/static/hello.txt", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	// StaticFS with DirFS and subpath — accept 200 or 301 (directory redirect)
	if w.Code != 200 && w.Code != 301 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if w.Code == 200 && w.Body.String() != "hello world\n" && !strings.Contains(w.Body.String(), "hello world") {
		t.Fatalf("body = %q, should contain hello world", w.Body.String())
	}
}

func TestRouter_StaticFS_RootPrefix(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "hello.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "index.html"), []byte("<h1>home</h1>"), 0644); err != nil {
		t.Fatal(err)
	}

	app := New(":0")
	app.StaticFS("/", os.DirFS(tmpDir))

	for _, tc := range []struct{ path, body string }{
		{"/hello.txt", "hello"},
		{"/", "<h1>home</h1>"},
	} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), tc.body) {
			t.Errorf("GET %s = %d %q, want 200 containing %q", tc.path, w.Code, w.Body.String(), tc.body)
		}
	}
}

func TestRouter_PathParamUnescaping(t *testing.T) {
	app := New(":0")
	var middlewareParamBefore, middlewareParamAfter, handlerParam string
	app.Use(func(c Ctx) error {
		middlewareParamBefore = c.Param("name")
		err := c.Next()
		middlewareParamAfter = c.Param("name")
		return err
	})
	app.GET("/files/{name}", func(c Ctx) error {
		handlerParam = c.Request.PathValue("name")
		return c.String(http.StatusOK, c.Param("name"))
	})

	req := httptest.NewRequest("GET", "/files/a%2Fb", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if w.Body.String() != "a/b" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "a/b")
	}
	if handlerParam != "a/b" {
		t.Fatalf("handler request path param = %q, want %q", handlerParam, "a/b")
	}
	if middlewareParamBefore != "a/b" || middlewareParamAfter != "a/b" {
		t.Fatalf("middleware path params = %q before / %q after, want %q both times",
			middlewareParamBefore, middlewareParamAfter, "a/b")
	}
}

func TestRouter_MultiplePathParams(t *testing.T) {
	app := New(":0")
	app.GET("/users/{userID}/posts/{postID}", func(c Ctx) error {
		userID := c.Param("userID")
		postID := c.Param("postID")
		c.String(http.StatusOK, userID+":"+postID)
		return nil
	})

	req := httptest.NewRequest("GET", "/users/u1/posts/p2", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.String() != "u1:p2" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "u1:p2")
	}
}

func TestRouter_WildcardRoute(t *testing.T) {
	app := New(":0")
	app.GET("/static/{path...}", func(c Ctx) error {
		c.String(http.StatusOK, "wildcard:"+c.Param("path"))
		return nil
	})

	req := httptest.NewRequest("GET", "/static/js/app.js", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "js/app.js") {
		t.Fatalf("body = %q, should contain path", body)
	}
}

func TestRouter_HEADMethod(t *testing.T) {
	app := New(":0")
	app.GET("/items", func(c Ctx) error {
		c.Response.Header().Set("Content-Length", "5")
		c.String(http.StatusOK, "hello")
		return nil
	})

	req := httptest.NewRequest("HEAD", "/items", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestPathCleanRedirectPreservesQuery(t *testing.T) {
	app := New(":0")
	app.GET("/users/{id}", func(c Ctx) error { return c.String(200, "ok") })

	req := httptest.NewRequest("GET", "/users//42?page=2&q=hello", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want 307", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/users/42?page=2&q=hello" {
		t.Fatalf("Location = %q, want %q", loc, "/users/42?page=2&q=hello")
	}
}

func TestRouter_LiteralBracesInPattern(t *testing.T) {
	app := New(":0")
	// ServeMux spells literal braces in patterns as %7B/%7D.
	app.GET(`/literal%7Btag%7D/{id}`, func(c Ctx) error {
		return c.String(http.StatusOK, c.Param("id"))
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/literal%7Btag%7D/42", nil))
	if w.Code != http.StatusOK || w.Body.String() != "42" {
		t.Fatalf("GET escaped-brace route = %d %q, want 200 42", w.Code, w.Body.String())
	}
}

func TestRouter_PatternAndParamsVisibleBeforeNext(t *testing.T) {
	app := New(":0")

	type observed struct {
		pattern string
		param   string
	}
	observe := func(c Ctx) observed {
		return observed{pattern: c.Request.Pattern, param: c.Param("id")}
	}
	var globalBefore, globalAfter, groupBefore, groupAfter, routeBefore, routeAfter, handler observed

	app.Use(func(c Ctx) error {
		globalBefore = observe(c)
		err := c.Next()
		globalAfter = observe(c)
		return err
	})
	group := app.Group("", func(c Ctx) error {
		groupBefore = observe(c)
		err := c.Next()
		groupAfter = observe(c)
		return err
	})
	group.GET("/users/{id}",
		func(c Ctx) error {
			routeBefore = observe(c)
			err := c.Next()
			routeAfter = observe(c)
			return err
		},
		func(c Ctx) error {
			handler = observe(c)
			return c.String(http.StatusOK, "ok")
		},
	)

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/users/42", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %q", w.Code, http.StatusOK, w.Body.String())
	}
	want := observed{pattern: "GET /users/{id}", param: "42"}
	for _, check := range []struct {
		name string
		got  observed
	}{
		{"global-before", globalBefore},
		{"global-after", globalAfter},
		{"group-before", groupBefore},
		{"group-after", groupAfter},
		{"route-before", routeBefore},
		{"route-after", routeAfter},
		{"handler", handler},
	} {
		if check.got != want {
			t.Errorf("%s = %+v, want %+v", check.name, check.got, want)
		}
	}
}

func TestRouter_OwnedDifferentialResponses(t *testing.T) {
	patterns := []string{
		"GET /users/{id}",
		"GET /files/{path...}",
		"GET /tree/",
	}

	mux := http.NewServeMux()
	app := New(":0")
	matched := func(c Ctx) error { return c.String(http.StatusOK, "matched") }

	var wildcards []string
	seenWildcard := map[string]bool{}
	for _, pattern := range patterns {
		p, err := parsePattern(pattern)
		if err != nil {
			t.Fatalf("parsePattern(%q): %v", pattern, err)
		}
		for _, name := range patternWildcards(p) {
			if !seenWildcard[name] {
				seenWildcard[name] = true
				wildcards = append(wildcards, name)
			}
		}

		mux.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("matched"))
		}))
		app.router.addPattern(pattern, &routeEntry{chain: matched})
	}

	cases := []struct {
		name   string
		method string
		target string
		mutate func(*http.Request)
	}{
		{name: "matched", method: "GET", target: "/users/42"},
		{name: "matched-multi-wildcard", method: "GET", target: "/files/a/b"},
		{name: "not-found", method: "GET", target: "/missing"},
		{name: "method-not-allowed", method: "POST", target: "/users/42"},
		{name: "trailing-slash-redirect", method: "GET", target: "/tree?x=1"},
		{name: "clean-path-redirect", method: "GET", target: "/users//42?x=1"},
		{name: "clean-path-redirect-unmatched", method: "GET", target: "/missing//path"},
		{name: "bad-request-http11", method: "GET", target: "/users/42", mutate: func(r *http.Request) {
			r.RequestURI = "*"
			r.Pattern = "preexisting"
		}},
		{name: "bad-request-http10", method: "GET", target: "/users/42", mutate: func(r *http.Request) {
			r.RequestURI = "*"
			r.Pattern = "preexisting"
			r.Proto = "HTTP/1.0"
			r.ProtoMajor, r.ProtoMinor = 1, 0
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			muxReq := httptest.NewRequest(tc.method, tc.target, nil)
			appReq := httptest.NewRequest(tc.method, tc.target, nil)
			if tc.mutate != nil {
				tc.mutate(muxReq)
				tc.mutate(appReq)
			}
			muxW := httptest.NewRecorder()
			appW := httptest.NewRecorder()
			mux.ServeHTTP(muxW, muxReq)
			app.ServeHTTP(appW, appReq)

			if appW.Code != muxW.Code {
				t.Fatalf("status = %d, ServeMux = %d", appW.Code, muxW.Code)
			}
			for _, name := range []string{
				"Allow", "Location", "Content-Type", "Content-Length",
				"X-Content-Type-Options", "Connection",
			} {
				if got, want := appW.Header().Get(name), muxW.Header().Get(name); got != want {
					t.Errorf("%s header = %q, ServeMux = %q", name, got, want)
				}
			}
			if appW.Body.String() != muxW.Body.String() {
				t.Errorf("body = %q, ServeMux = %q", appW.Body.String(), muxW.Body.String())
			}
			if appReq.Pattern != muxReq.Pattern {
				t.Errorf("request Pattern = %q, ServeMux = %q", appReq.Pattern, muxReq.Pattern)
			}
			for _, name := range wildcards {
				if got, want := appReq.PathValue(name), muxReq.PathValue(name); got != want {
					t.Errorf("path value %q = %q, ServeMux = %q", name, got, want)
				}
			}
		})
	}
}

func TestRouter_StaticFS_GETOverrideHandlesHEAD(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("static"), 0644); err != nil {
		t.Fatal(err)
	}
	app := New(":0")
	app.Static("/static", dir)
	app.GET("/static/hello.txt", func(c Ctx) error { return c.String(http.StatusOK, "override") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("HEAD", "/static/hello.txt", nil))
	if got := w.Body.String(); got != "override" {
		t.Fatalf("HEAD served %q, want GET override %q", got, "override")
	}
}
