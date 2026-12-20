package zen

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRouter_RunServer_HandlesListenError(t *testing.T) {
	app := New(":0")

	_ = app.runServer(func() error {
		return errors.New("listen failed")
	}, false)
}

func TestEngine_Run_StartsAndServes(t *testing.T) {
	port := freePort(t)
	e := New("127.0.0.1:" + port)
	e.GET("/a", func(c *Ctx) error { return c.String(200, "a") })
	e.GET("/b", func(c *Ctx) error { return c.String(200, "b") })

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
	e.GET("/secure", func(c *Ctx) error {
		return c.String(200, "secure")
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

func TestEngine_Shutdown_Manual(t *testing.T) {
	port := freePort(t)
	e := New("127.0.0.1:" + port)

	var hooks []string
	e.OnShutdown(
		func() { hooks = append(hooks, "first") },
		func() { hooks = append(hooks, "second") },
	)

	done := make(chan struct{})
	go func() {
		e.Run()
		close(done)
	}()
	waitListen(t, e.server.Addr, 5*time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Shutdown")
	}

	if len(hooks) != 2 || hooks[0] != "first" || hooks[1] != "second" {
		t.Fatalf("hooks = %v, want [first second]", hooks)
	}

	// Idempotent: same result, no repeated hooks.
	if err := e.Shutdown(ctx); err != nil {
		t.Fatalf("second Shutdown() = %v", err)
	}
	if len(hooks) != 2 {
		t.Fatalf("hooks ran again: %v", hooks)
	}
}

func TestEngine_Shutdown_TimeoutStillRunsHooks(t *testing.T) {
	e := New("127.0.0.1:0")
	hooks := 0
	e.OnShutdown(func() { hooks++ })
	started := make(chan struct{})
	release := make(chan struct{})
	e.GET("/block", func(c *Ctx) error {
		close(started)
		<-release
		return c.String(http.StatusOK, "ok")
	})

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- e.server.Serve(l) }()

	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		conn, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("GET /block HTTP/1.1\r\nHost: localhost\r\n\r\n"))
		_, _ = conn.Read(make([]byte, 1))
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not start")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err = e.Shutdown(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown() = %v, want deadline exceeded", err)
	}
	if hooks != 1 {
		t.Fatalf("OnShutdown hooks ran %d times after timed-out Shutdown, want 1", hooks)
	}

	// Idempotent: same result, no rerun of hooks.
	if err := e.Shutdown(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second Shutdown() = %v, want deadline exceeded", err)
	}
	if hooks != 1 {
		t.Fatalf("OnShutdown hooks ran again: %d, want 1", hooks)
	}

	close(release)
	<-clientDone
	_ = e.server.Close()
}

func TestEngine_Run_ReturnsShutdownError(t *testing.T) {
	port := freePort(t)
	e := New("127.0.0.1:"+port, Config{DisableBanner: true})
	started := make(chan struct{})
	release := make(chan struct{})
	e.GET("/block", func(c *Ctx) error {
		close(started)
		<-release
		return c.String(http.StatusOK, "ok")
	})

	runDone := make(chan error, 1)
	go func() { runDone <- e.Run() }()
	waitListen(t, e.server.Addr, 5*time.Second)

	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		resp, err := http.Get("http://" + e.server.Addr + "/block")
		if err != nil {
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("blocked handler did not start")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := e.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown() = %v, want deadline exceeded", err)
	}

	select {
	case err := <-runDone:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Run() = %v, want deadline exceeded", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after timed-out Shutdown")
	}

	close(release)
	<-clientDone
	_ = e.server.Close()
}

func TestEngine_Close_ForceClosesConnectionsWithoutHooks(t *testing.T) {
	e := New("127.0.0.1:0")
	hookRan := false
	e.OnShutdown(func() { hookRan = true })
	started := make(chan struct{})
	release := make(chan struct{})
	e.GET("/block", func(c *Ctx) error {
		close(started)
		<-release
		return c.String(http.StatusOK, "ok")
	})

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- e.server.Serve(l) }()

	clientErr := make(chan error, 1)
	go func() {
		conn, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			clientErr <- err
			return
		}
		defer conn.Close()
		if _, err := conn.Write([]byte("GET /block HTTP/1.1\r\nHost: localhost\r\n\r\n")); err != nil {
			clientErr <- err
			return
		}
		_, err = conn.Read(make([]byte, 1))
		clientErr <- err
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not start")
	}

	if err := e.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	if hookRan {
		t.Fatal("Close ran OnShutdown hooks, want none")
	}
	select {
	case err := <-served:
		if !errors.Is(err, http.ErrServerClosed) {
			t.Fatalf("Serve() = %v, want http.ErrServerClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after Close")
	}
	select {
	case err := <-clientErr:
		if err == nil {
			t.Fatal("client read succeeded after Close, want connection closed")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("client connection was not closed by Close")
	}
	close(release)
}

func TestEngine_Run_ListenErrorRunsShutdownHooks(t *testing.T) {
	e := New("bad-address", Config{DisableBanner: true})
	hookRan := false
	e.OnShutdown(func() { hookRan = true })

	if err := e.Run(); err == nil {
		t.Fatal("Run() = nil, want listen error")
	}
	if !hookRan {
		t.Fatal("OnShutdown hook did not run after listen failure")
	}
}

func TestEngine_Run_ListenError(t *testing.T) {
	e := New("bad-address")
	if err := e.Run(); err == nil {
		t.Fatal("Run() = nil, want the listen error")
	}
}

func TestEngine_RunTLS_ListenError(t *testing.T) {
	e := New("bad-address")
	if err := e.RunTLS("cert.pem", "key.pem"); err == nil {
		t.Fatal("RunTLS() = nil, want the listen error")
	}
}

func TestEngine_Run_StopsOnShutdown(t *testing.T) {
	port := freePort(t)
	e := New("127.0.0.1:" + port)

	done := make(chan error, 1)
	go func() { done <- e.Run() }()
	waitListen(t, e.server.Addr, 5*time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() = %v", err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() = %v, want nil after graceful shutdown", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after Shutdown")
	}
}

func TestEngine_DisableBanner(t *testing.T) {
	capture := func(disabled bool) string {
		t.Helper()
		cfg := DefaultConfig()
		cfg.DisableBanner = disabled
		e := New("bad-address", cfg)

		old := os.Stdout
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		os.Stdout = w
		defer func() {
			os.Stdout = old
			_ = r.Close()
			_ = w.Close()
		}()

		_ = e.Run()
		_ = w.Close()
		out, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}

	if got := capture(false); !strings.Contains(got, "ZEN") {
		t.Fatalf("banner output = %q, want a startup banner", got)
	}
	if got := capture(true); strings.Contains(got, "ZEN") {
		t.Fatalf("banner output = %q, want no banner with DisableBanner", got)
	}
}
