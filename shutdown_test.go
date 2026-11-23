package zen

import (
	"context"
	"testing"
	"time"
)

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
