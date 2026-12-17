package cache

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestMemoryStoreCloseConcurrent(t *testing.T) {
	store := NewMemoryStore(MemoryStoreConfig{CleanupInterval: time.Nanosecond})

	var closers sync.WaitGroup
	for range 8 {
		closers.Add(1)
		go func() {
			defer closers.Done()
			store.Close()
		}()
	}

	done := make(chan struct{})
	go func() {
		closers.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("concurrent Close calls did not stop the cleanup goroutine")
	}
}

func TestMemoryStoreNilSafe(t *testing.T) {
	var s MemoryStore
	ctx := context.Background()
	if _, found, err := s.Get(ctx, "k"); err != nil || found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if err := s.Set(ctx, "k", Entry{Status: 200, Body: []byte("x")}, time.Minute); err != nil {
		t.Fatal(err)
	}
	e, found, err := s.Get(ctx, "k")
	if err != nil || !found || string(e.Body) != "x" {
		t.Fatalf("entry=%+v found=%v err=%v", e, found, err)
	}
	if err := s.Delete(ctx, "k"); err != nil {
		t.Fatal(err)
	}
}
