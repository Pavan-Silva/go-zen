package cache

import (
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
