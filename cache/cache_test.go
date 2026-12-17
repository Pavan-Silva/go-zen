package cache

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewDefaults(t *testing.T) {
	responseCache := New()
	if responseCache == nil {
		t.Fatal("expected cache")
	}
	if responseCache.store == nil {
		t.Fatal("expected default store")
	}
	if responseCache.ttl != defaultTTL {
		t.Fatalf("expected default ttl %v, got %v", defaultTTL, responseCache.ttl)
	}
	if responseCache.key == nil {
		t.Fatal("expected default key func")
	}
}

func TestNewPanicsOnMultipleConfigs(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	New(Config{}, Config{})
}

func TestRememberCachesAndCoalesces(t *testing.T) {
	responseCache := New(Config{TTL: time.Minute})
	var loads atomic.Int32

	load := func(context.Context) ([]byte, error) {
		loads.Add(1)
		time.Sleep(10 * time.Millisecond)
		return []byte("value"), nil
	}

	type res struct {
		b   []byte
		err error
	}
	ch := make(chan res, 2)
	for i := 0; i < 2; i++ {
		go func() {
			b, err := responseCache.Remember(context.Background(), "k", load)
			ch <- res{b: b, err: err}
		}()
	}
	for i := 0; i < 2; i++ {
		r := <-ch
		if r.err != nil || string(r.b) != "value" {
			t.Fatalf("res=%q err=%v", r.b, r.err)
		}
	}
	if loads.Load() != 1 {
		t.Fatalf("loads=%d, want 1", loads.Load())
	}

	b, err := responseCache.Remember(context.Background(), "k", func(context.Context) ([]byte, error) {
		loads.Add(1)
		return []byte("other"), nil
	})
	if err != nil || string(b) != "value" {
		t.Fatalf("b=%q err=%v", b, err)
	}
	if loads.Load() != 1 {
		t.Fatalf("loads=%d, want 1", loads.Load())
	}
}

func TestRememberDoesNotCacheError(t *testing.T) {
	responseCache := New(Config{TTL: time.Minute})
	var loads atomic.Int32
	_, err := responseCache.Remember(context.Background(), "k", func(context.Context) ([]byte, error) {
		loads.Add(1)
		return nil, context.DeadlineExceeded
	})
	if err == nil {
		t.Fatal("expected error")
	}
	b, err := responseCache.Remember(context.Background(), "k", func(context.Context) ([]byte, error) {
		loads.Add(1)
		return []byte("ok"), nil
	})
	if err != nil || string(b) != "ok" {
		t.Fatalf("b=%q err=%v", b, err)
	}
	if loads.Load() != 2 {
		t.Fatalf("loads=%d, want 2", loads.Load())
	}
}

func TestRememberDisabledWhenTTLNonPositiveOrEmptyKey(t *testing.T) {
	responseCache := New(Config{TTL: -1})
	var loads atomic.Int32
	load := func(context.Context) ([]byte, error) { loads.Add(1); return []byte("v"), nil }
	if _, err := responseCache.Remember(context.Background(), "k", load); err != nil {
		t.Fatal(err)
	}
	if _, err := responseCache.Remember(context.Background(), "k", load); err != nil {
		t.Fatal(err)
	}
	if loads.Load() != 2 {
		t.Fatalf("loads=%d, want 2", loads.Load())
	}

	responseCache2 := New(Config{TTL: time.Minute})
	loads.Store(0)
	if _, err := responseCache2.Remember(context.Background(), "", load); err != nil {
		t.Fatal(err)
	}
	if _, err := responseCache2.Remember(context.Background(), "", load); err != nil {
		t.Fatal(err)
	}
	if loads.Load() != 2 {
		t.Fatalf("loads=%d, want 2 for empty key", loads.Load())
	}
}
