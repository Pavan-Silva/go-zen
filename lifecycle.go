package zen

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/Pavan-Silva/go-zen/v2/internal/system"
)

// Run starts the HTTP server and blocks until a shutdown signal is received.
// It returns startup listen errors and errors from shutdown, such as
// context.DeadlineExceeded when draining in-flight requests exceeds the
// configured shutdown timeout; a clean graceful shutdown returns nil. Run is
// single-use after Shutdown: a server that has been shut down cannot listen
// again, so create a new Engine to restart.
func (e *Engine) Run() error {
	return e.runServer(e.server.ListenAndServe, false)
}

// RunTLS starts the HTTPS server with the given certificate and key files and
// blocks until a shutdown signal is received. It returns startup listen errors
// and errors from shutdown, such as context.DeadlineExceeded when draining
// in-flight requests exceeds the configured shutdown timeout; a clean graceful
// shutdown returns nil. Like Run, RunTLS is single-use after Shutdown.
func (e *Engine) RunTLS(certFile, keyFile string) error {
	return e.runServer(func() error {
		return e.server.ListenAndServeTLS(certFile, keyFile)
	}, true)
}

// OnShutdown registers best-effort hooks that run when the engine shuts down:
// after the server stops accepting connections and in-flight requests have
// drained, before Shutdown returns. Hooks run synchronously in registration
// order on the goroutine performing shutdown, once per engine, even when
// Shutdown returns an error. After a timeout, in-flight handlers may still be
// running when hooks execute. During Run and RunTLS, hooks also run when the
// server fails to listen, so resources opened before Run are still cleaned up.
// Register hooks before starting the server; hooks must not call Shutdown
// themselves.
func (e *Engine) OnShutdown(hooks ...func()) {
	e.shutdownHooks = append(e.shutdownHooks, hooks...)
}

// Shutdown gracefully stops the server without interrupting active requests.
// It blocks until connections are idle or ctx expires. The shutdown runs exactly
// once: later calls return the first call's result without running hooks again.
// OnShutdown hooks run once after the shutdown attempt, even when Shutdown
// returns an error such as context.DeadlineExceeded; after a timeout,
// in-flight handlers may still be running when hooks execute. A server that
// has been shut down cannot be restarted; create a new Engine instead.
func (e *Engine) Shutdown(ctx context.Context) error {
	e.shutdownOnce.Do(func() {
		e.shutdownErr = e.server.Shutdown(ctx)
		for _, hook := range e.shutdownHooks {
			hook()
		}
	})
	return e.shutdownErr
}

// Close immediately closes all active listeners and connections without
// waiting for in-flight requests to finish. It does not run OnShutdown hooks
// itself; call Shutdown first for graceful draining and hook execution. Like
// Shutdown, Close leaves the server unable to serve or restart.
func (e *Engine) Close() error {
	return e.server.Close()
}

// Internal execution runner for handling system interrupts and process execution loops.
// It returns startup listen errors or shutdown errors to the Run/RunTLS caller.
func (e *Engine) runServer(listen func() error, secure bool) error {
	if !e.disableBanner {
		fmt.Print(system.Banner(e.server.Addr, secure))
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- listen()
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)

	var listenErr error
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			listenErr = err
		}
	case <-quit:
	}

	// No-op when Shutdown was already called externally; the sync.Once also
	// guarantees shutdown (and its hooks) run at most once on startup failures
	// and signal-driven exits alike.
	shutdownErr := e.shutdownWithTimeout()
	if listenErr != nil {
		return listenErr
	}
	return shutdownErr
}

// shutdownWithTimeout applies the configured shutdown deadline when Run drives
// the shutdown; explicit Shutdown callers supply their own context.
func (e *Engine) shutdownWithTimeout() error {
	ctx, cancel := context.WithTimeout(context.Background(), e.shutdownTimeout)
	defer cancel()
	return e.Shutdown(ctx)
}
