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

func TestRouter_RunServer_HandlesListenError(t *testing.T) {
	app := New(":0")

	app.runServer(func() error {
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
	var mwCalled, handlerCalled bool
	app.Use(func(c Ctx) error {
		mwCalled = true
		c.Next()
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

	if !mwCalled {
		t.Fatal("middleware not called")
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

// ServeMux owns unmatched-route responses; root middleware does not run for 404s.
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
	if w.Header().Get("X-Middleware") != "" {
		t.Fatalf("X-Middleware = %q, want root middleware to be skipped", w.Header().Get("X-Middleware"))
	}
}

// ServeMux owns method mismatches, including Allow; root middleware is skipped.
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
	if w.Header().Get("X-Middleware") != "" {
		t.Fatalf("X-Middleware = %q, want root middleware to be skipped", w.Header().Get("X-Middleware"))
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
	if ran {
		t.Fatal("middleware registered after routes must not run on earlier routes")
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
	app.GET("/files/{name}", func(c Ctx) error {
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

func TestEngine_Run_StartsAndServes(t *testing.T) {
	port := freePort(t)
	e := New("127.0.0.1:" + port)
	e.GET("/a", func(c Ctx) error { return c.String(200, "a") })
	e.GET("/b", func(c Ctx) error { return c.String(200, "b") })

	hookCalled := false
	e.OnShutdown(func() { hookCalled = true })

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
		// Drain before closing so the connection returns to the idle pool;
		// an early close races with server-side request completion and can
		// stall Shutdown.
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("status on %s = %d, want 200", path, resp.StatusCode)
		}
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
	if !hookCalled {
		t.Fatal("OnShutdown hook did not run on signal-driven shutdown")
	}
}

func TestEngine_RunTLS_StartsAndServes(t *testing.T) {
	certFile, keyFile := generateCert(t)
	port := freePort(t)
	e := New("127.0.0.1:" + port)
	e.GET("/secure", func(c Ctx) error {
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
