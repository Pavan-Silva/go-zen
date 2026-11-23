package zen

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Pavan-Silva/go-zen/v2/rbac"
)

func TestRouter_New(t *testing.T) {
	r := New(":8080")
	if r == nil {
		t.Fatal("New returned nil")
	}
	if r.server == nil {
		t.Fatal("Server not initialized")
	}
	if r.server.Addr != ":8080" {
		t.Fatalf("Addr = %q, want %q", r.server.Addr, ":8080")
	}
}

func TestRouter_New_WithConfig(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ReadTimeout = 15 * 1000000000
	r := New(":9090", cfg)

	if r.server.ReadTimeout != 15*1000000000 {
		t.Fatalf("ReadTimeout = %v, want %v", r.server.ReadTimeout, 15*1000000000)
	}
}

func TestRouter_RunServer_HandlesListenError(t *testing.T) {
	r := New(":0")

	r.runServer(func() error {
		return errors.New("listen failed")
	}, false)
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
	r := New(":0")
	var called bool
	r.GET("/test", func(c *Ctx) error {
		called = true
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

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
	r := New(":0")
	var mwCalled, handlerCalled bool
	r.Use(func(c *Ctx) error {
		mwCalled = true
		c.Next()
		return nil
	})
	r.GET("/test", func(c *Ctx) error {
		handlerCalled = true
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if !mwCalled {
		t.Fatal("middleware not called")
	}
	if !handlerCalled {
		t.Fatal("handler not called")
	}
}

func TestRouter_Middleware_ShortCircuit(t *testing.T) {
	r := New(":0")
	var handlerCalled bool
	r.Use(func(c *Ctx) error {
		c.Error(401, "unauthorized")
		return nil
	})
	r.GET("/test", func(c *Ctx) error {
		handlerCalled = true
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 401 {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if handlerCalled {
		t.Fatal("handler should not be called after short-circuit")
	}
}

func TestRouter_Middleware_Order(t *testing.T) {
	r := New(":0")
	var order []string
	r.Use(func(c *Ctx) error {
		order = append(order, "1-before")
		c.Next()
		order = append(order, "1-after")
		return nil
	})
	r.Use(func(c *Ctx) error {
		order = append(order, "2-before")
		c.Next()
		order = append(order, "2-after")
		return nil
	})
	r.GET("/test", func(c *Ctx) error {
		order = append(order, "handler")
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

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

func TestRouter_HandleRaw(t *testing.T) {
	r := New(":0")
	r.HandleRaw("GET /raw", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("raw"))
	}))

	req := httptest.NewRequest("GET", "/raw", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.String() != "raw" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "raw")
	}
}

// FromRequest must resolve the live Ctx inside a raw handler.
func TestRouter_HandleRawFromRequest(t *testing.T) {
	r := New(":0")
	r.HandleRaw("GET /raw/{name}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := FromRequest(r)
		if !ok {
			http.Error(w, "no ctx", http.StatusInternalServerError)
			return
		}
		c.String(200, c.Param("name"))
	}))

	req := httptest.NewRequest("GET", "/raw/john", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if w.Body.String() != "john" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "john")
	}
}

// FromRequest stays available inside zen handlers for http.Handler interop.
func TestRouter_HandlerFromRequest(t *testing.T) {
	r := New(":0")
	r.GET("/ctx/{name}", func(c *Ctx) error {
		from, ok := FromRequest(c.Request)
		if !ok || from != c {
			return c.String(http.StatusInternalServerError, "no ctx")
		}
		return c.String(http.StatusOK, c.Param("name"))
	})

	req := httptest.NewRequest("GET", "/ctx/john", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if w.Body.String() != "john" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "john")
	}
}

func TestRouter_File(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "test.txt")
	_ = os.WriteFile(path, []byte("file content"), 0644)

	r := New(":0")
	r.File("/file", path)

	req := httptest.NewRequest("GET", "/file", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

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

	r := New(":0")
	r.Static("/static", tmp)

	req := httptest.NewRequest("GET", "/static", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 && w.Code != 301 {
		t.Fatalf("status = %d, want 200 or 301", w.Code)
	}
}

func TestRouter_PathParams(t *testing.T) {
	r := New(":0")
	var captured string
	r.GET("/users/{id}", func(c *Ctx) error {
		captured = c.Param("id")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/users/42", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if captured != "42" {
		t.Fatalf("param = %q, want %q", captured, "42")
	}
}

func TestRouter_QueryParams(t *testing.T) {
	r := New(":0")
	var captured string
	r.GET("/search", func(c *Ctx) error {
		captured = c.QueryParam("q")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/search?q=golang&page=2", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if captured != "golang" {
		t.Fatalf("query = %q, want %q", captured, "golang")
	}
}

func TestRouter_NotFound(t *testing.T) {
	r := New(":0")
	r.GET("/exists", func(c *Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/notfound", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 404 {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

func TestRouter_MethodNotAllowed(t *testing.T) {
	r := New(":0")
	r.GET("/only-get", func(c *Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("POST", "/only-get", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 405 {
		t.Fatalf("status = %d, want 405", w.Code)
	}
}

// Root middleware must run for unmatched routes (404).
func TestRouter_NotFoundThroughMiddleware(t *testing.T) {
	r := New(":0")
	r.Use(func(c *Ctx) error {
		c.Response.Header().Set("X-Middleware", "ran")
		c.Next()
		return nil
	})
	r.GET("/exists", func(c *Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/notfound", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 404 {
		t.Fatalf("status = %d, want 404", w.Code)
	}
	if w.Header().Get("X-Middleware") != "ran" {
		t.Fatalf("X-Middleware = %q, want root middleware to run for 404s", w.Header().Get("X-Middleware"))
	}
}

// Root middleware must run for 405 responses and the Allow header must survive.
func TestRouter_MethodNotAllowedThroughMiddleware(t *testing.T) {
	r := New(":0")
	r.Use(func(c *Ctx) error {
		c.Response.Header().Set("X-Middleware", "ran")
		c.Next()
		return nil
	})
	r.GET("/only-get", func(c *Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("POST", "/only-get", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 405 {
		t.Fatalf("status = %d, want 405", w.Code)
	}
	if w.Header().Get("X-Middleware") != "ran" {
		t.Fatalf("X-Middleware = %q, want root middleware to run for 405s", w.Header().Get("X-Middleware"))
	}
	if !strings.Contains(w.Header().Get("Allow"), "GET") {
		t.Fatalf("Allow = %q, want it to contain GET", w.Header().Get("Allow"))
	}
}

func TestRouter_RootMethodNotAllowed(t *testing.T) {
	r := New(":0")
	r.GET("/", func(c *Ctx) error {
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", w.Code)
	}
	if !strings.Contains(w.Header().Get("Allow"), "GET") {
		t.Fatalf("Allow = %q, want it to contain GET", w.Header().Get("Allow"))
	}
}

func TestRouter_SubtreeMethodNotAllowedWithoutSlash(t *testing.T) {
	r := New(":0")
	r.GET("/tree/", func(c *Ctx) error {
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodPost, "/tree", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", w.Code)
	}
	if !strings.Contains(w.Header().Get("Allow"), "GET") {
		t.Fatalf("Allow = %q, want it to contain GET", w.Header().Get("Allow"))
	}
}

// Root middleware must run for trailing-slash redirects.
func TestRouter_TSRThroughMiddleware(t *testing.T) {
	r := New(":0")
	r.Use(func(c *Ctx) error {
		c.Response.Header().Set("X-Middleware", "ran")
		c.Next()
		return nil
	})
	r.GET("/slash", func(c *Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/slash/", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 301 {
		t.Fatalf("status = %d, want 301", w.Code)
	}
	if w.Header().Get("X-Middleware") != "ran" {
		t.Fatalf("X-Middleware = %q, want root middleware to run for TSR redirects", w.Header().Get("X-Middleware"))
	}
	if w.Header().Get("Location") != "/slash" {
		t.Fatalf("Location = %q, want %q", w.Header().Get("Location"), "/slash")
	}
}

func TestRouter_UseAfterRoutes(t *testing.T) {
	r := New(":0")
	ran := false
	r.GET("/after", func(c *Ctx) error { c.String(200, "ok"); return nil })
	r.Use(func(c *Ctx) error { ran = true; c.Next(); return nil })

	req := httptest.NewRequest("GET", "/after", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ran {
		t.Fatal("middleware registered after routes must not run on earlier routes")
	}
}

func TestRouter_NoRouteCustom(t *testing.T) {
	r := New(":0")
	r.NoRoute(func(c *Ctx) error {
		c.String(404, "custom not found")
		return nil
	})

	req := httptest.NewRequest("GET", "/notfound", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 404 {
		t.Fatalf("status = %d, want 404", w.Code)
	}
	if w.Body.String() != "custom not found" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "custom not found")
	}
}

func TestRouter_NoMethodCustom(t *testing.T) {
	r := New(":0")
	r.NoMethod(func(c *Ctx) error {
		c.String(405, "custom 405")
		return nil
	})
	r.GET("/only-get", func(c *Ctx) error {
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("POST", "/only-get", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 405 {
		t.Fatalf("status = %d, want 405", w.Code)
	}
	if w.Body.String() != "custom 405" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "custom 405")
	}
	if !strings.Contains(w.Header().Get("Allow"), "GET") {
		t.Fatalf("Allow = %q, want it to contain GET", w.Header().Get("Allow"))
	}
}

func TestRouter_HandleRawMissingMethodPanics(t *testing.T) {
	r := New(":0")
	defer func() {
		if recover() == nil {
			t.Fatal("expected HandleRaw without an HTTP method to panic")
		}
	}()
	r.HandleRaw("/missing-method", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
}

func TestRouter_ShutdownTimeout(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ShutdownTimeout = 10 * 1000000000
	r := New(":0", cfg)

	if r.shutdownTimeout != 10*1000000000 {
		t.Fatalf("shutdownTimeout = %v, want %v", r.shutdownTimeout, 10*1000000000)
	}
}

// Test per-route middleware
func TestRouter_HandleWith_PerRouteMiddleware(t *testing.T) {
	r := New(":0")
	var middlewareCalled bool

	r.GET("/protected", func(c *Ctx) error {
		middlewareCalled = true
		c.Next()
		return nil
	}, func(c *Ctx) error {
		c.String(200, "protected")
		return nil
	})

	req := httptest.NewRequest("GET", "/protected", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if !middlewareCalled {
		t.Fatal("per-route middleware not called")
	}
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRouter_HandleWith_MiddlewareOrder(t *testing.T) {
	r := New(":0")
	var order []string

	r.Use(func(c *Ctx) error {
		order = append(order, "global")
		c.Next()
		return nil
	})

	r.GET("/test", func(c *Ctx) error {
		order = append(order, "per-route")
		c.Next()
		return nil
	}, func(c *Ctx) error {
		order = append(order, "handler")
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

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

	r := New(":0")
	r.StaticFS("/static", os.DirFS(tmpDir))

	req := httptest.NewRequest("GET", "/static/hello.txt", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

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

	r := New(":0")
	r.StaticFS("/", os.DirFS(tmpDir))

	req := httptest.NewRequest("GET", "/hello.txt", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
}

func TestRouter_PathParamUnescaping(t *testing.T) {
	r := New(":0")
	r.GET("/files/{name}", func(c *Ctx) error {
		return c.String(http.StatusOK, c.Param("name"))
	})

	req := httptest.NewRequest("GET", "/files/a%2Fb", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if w.Body.String() != "a/b" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "a/b")
	}
}

func TestRouter_MultiplePathParams(t *testing.T) {
	r := New(":0")
	r.GET("/users/{userID}/posts/{postID}", func(c *Ctx) error {
		userID := c.Param("userID")
		postID := c.Param("postID")
		c.String(http.StatusOK, userID+":"+postID)
		return nil
	})

	req := httptest.NewRequest("GET", "/users/u1/posts/p2", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.String() != "u1:p2" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "u1:p2")
	}
}

func TestRouter_WildcardRoute(t *testing.T) {
	r := New(":0")
	r.GET("/static/{path...}", func(c *Ctx) error {
		c.String(http.StatusOK, "wildcard:"+c.Param("path"))
		return nil
	})

	req := httptest.NewRequest("GET", "/static/js/app.js", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "js/app.js") {
		t.Fatalf("body = %q, should contain path", body)
	}
}

func TestRouter_HEADMethod(t *testing.T) {
	r := New(":0")
	r.GET("/items", func(c *Ctx) error {
		c.Response.Header().Set("Content-Length", "5")
		c.String(http.StatusOK, "hello")
		return nil
	})

	req := httptest.NewRequest("HEAD", "/items", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRouter_HandleWith_EmptyMiddleware(t *testing.T) {
	r := New(":0")
	var called bool
	r.GET("/test", func(c *Ctx) error {
		called = true
		c.String(http.StatusOK, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !called {
		t.Fatal("handler should be called")
	}
}

func TestRouter_StaticFile(t *testing.T) {
	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(tmpFile, []byte("file content"), 0644); err != nil {
		t.Fatal(err)
	}

	r := New(":0")
	r.File("/file", tmpFile)

	req := httptest.NewRequest("GET", "/file", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "file content") {
		t.Fatalf("body should contain file content: %s", w.Body.String())
	}
}

func TestEngine_Run_StartsAndServes(t *testing.T) {
	port := freePort(t)
	e := New("127.0.0.1:" + port)
	e.GET("/ping", func(c *Ctx) error {
		c.String(200, "pong")
		return nil
	})

	errCh := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				errCh <- fmt.Errorf("panic: %v", r)
			}
		}()
		e.Run()
		errCh <- nil
	}()

	addr := waitListen(t, e.server.Addr, 5*time.Second)

	resp, err := http.Get("http://" + addr + "/ping")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}

	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	p, _ := os.FindProcess(os.Getpid())
	if err := p.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func TestEngine_Run_ServesMultiple(t *testing.T) {
	port := freePort(t)
	e := New("127.0.0.1:" + port)
	e.GET("/a", func(c *Ctx) error { c.String(200, "a"); return nil })
	e.GET("/b", func(c *Ctx) error { c.String(200, "b"); return nil })

	errCh := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				errCh <- fmt.Errorf("panic: %v", r)
			}
		}()
		e.Run()
		errCh <- nil
	}()

	addr := waitListen(t, e.server.Addr, 5*time.Second)

	for _, path := range []string{"/a", "/b"} {
		resp, err := http.Get("http://" + addr + path)
		if err != nil {
			t.Fatalf("request to %s failed: %v", path, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("status on %s = %d, want 200", path, resp.StatusCode)
		}
	}

	p, _ := os.FindProcess(os.Getpid())
	if err := p.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	<-errCh
}

func TestEngine_RunTLS_StartsAndServes(t *testing.T) {
	certFile, keyFile := generateCert(t)
	port := freePort(t)
	e := New("127.0.0.1:" + port)
	e.GET("/secure", func(c *Ctx) error {
		c.String(200, "secure")
		return nil
	})

	errCh := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				errCh <- fmt.Errorf("panic: %v", r)
			}
		}()
		e.RunTLS(certFile, keyFile)
		errCh <- nil
	}()

	addr := waitListen(t, e.server.Addr, 5*time.Second)

	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	resp, err := client.Get("https://" + addr + "/secure")
	if err != nil {
		t.Fatalf("TLS request failed: %v", err)
	}

	defer func(Body io.ReadCloser) {
		_ = Body.Close()
	}(resp.Body)

	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	p, _ := os.FindProcess(os.Getpid())
	if err := p.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	<-errCh
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, portStr, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return portStr
}

func waitListen(t *testing.T, addr string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if addr == "" || addr == "127.0.0.1:0" {
			time.Sleep(10 * time.Millisecond)
			continue
		}

		conn, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return addr
		}

		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("server did not start listening on %s within %v", addr, timeout)
	return ""
}

func generateCert(t *testing.T) (certFile, keyFile string) {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now(),
		NotAfter:     time.Now().Add(1 * time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")

	f, err := os.Create(certFile)
	if err != nil {
		t.Fatal(err)
	}

	if err := pem.Encode(f, &pem.Block{Type: "CERTIFICATE", Bytes: certDER}); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}

	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	f, err = os.Create(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := pem.Encode(f, &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)}); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}

	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	return
}

func TestEngine_EnableRBAC_DefaultConfigPath(t *testing.T) {
	if rbac.DefaultConfigPath != "configs/rbac.json" {
		t.Fatalf("DefaultConfigPath = %q, want configs/rbac.json", rbac.DefaultConfigPath)
	}

	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "configs", "rbac.json"), `{
		"roles": [
			{"name": "viewer", "permissions": ["posts:read"]},
			{"name": "editor", "permissions": ["posts:write"], "inheritsFrom": ["viewer"]}
		]
	}`)

	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	New(":0").EnableRBAC()

	if !rbac.HasPermission([]string{"editor"}, "posts:read") {
		t.Fatal("editor should inherit viewer's permission from the default config")
	}
	if !rbac.HasPermission([]string{"editor"}, "posts:write") {
		t.Fatal("editor should have its own permission from the default config")
	}
}

func TestEngine_EnableRBAC_CustomFile(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "rbac.json")
	writeTestFile(t, cfg, `{
		"roles": [{"name": "admin", "permissions": ["users:delete"]}]
	}`)

	New(":0").EnableRBAC(cfg)

	if !rbac.HasPermission([]string{"admin"}, "users:delete") {
		t.Fatal("admin role not registered from custom config")
	}
}

func TestEngine_EnableRBAC_MissingConfigPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for missing config file")
		}
	}()

	New(":0").EnableRBAC(filepath.Join(t.TempDir(), "does-not-exist.json"))
}

func TestEngine_EnableRBAC_InvalidConfigPanics(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "rbac.json")
	writeTestFile(t, cfg, `{"roles": [{"name": "viewer",`)

	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for invalid config file")
		}
	}()

	New(":0").EnableRBAC(cfg)
}

func TestEngine_EnableRBACRoles(t *testing.T) {
	New(":0").EnableRBACRoles(
		rbac.Role{Name: "admin", Permissions: []string{"users:delete"}},
		rbac.Role{Name: "editor", Permissions: []string{"docs:write"}, InheritsFrom: []string{"viewer"}},
		rbac.Role{Name: "viewer", Permissions: []string{"docs:read"}},
	)

	if !rbac.HasPermission([]string{"admin"}, "users:delete") {
		t.Fatal("admin role not registered from inline definitions")
	}
	if !rbac.HasPermission([]string{"editor"}, "docs:write") {
		t.Fatal("editor should have its own permission")
	}
	if !rbac.HasPermission([]string{"editor"}, "docs:read") {
		t.Fatal("editor should inherit viewer's permission")
	}
	if rbac.HasPermission([]string{"viewer"}, "users:delete") {
		t.Fatal("viewer should not inherit unrelated permissions")
	}
}

func TestEngine_EnableRBAC_MultiplePathsPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for multiple config file paths")
		}
	}()

	New(":0").EnableRBAC("a.json", "b.json")
}

func TestEngine_EnableRBAC_MixedFileAndRoles(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "rbac.json")
	writeTestFile(t, cfg, `{
		"roles": [{"name": "viewer", "permissions": ["posts:read"]}]
	}`)

	New(":0").EnableRBAC(cfg)
	New(":0").EnableRBACRoles(rbac.Role{Name: "editor", Permissions: []string{"posts:write"}, InheritsFrom: []string{"viewer"}})

	if !rbac.HasPermission([]string{"editor"}, "posts:write") {
		t.Fatal("editor should own its inline permission")
	}
	if !rbac.HasPermission([]string{"editor"}, "posts:read") {
		t.Fatal("editor should inherit viewer's permission from the config file")
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
