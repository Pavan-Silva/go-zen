package ratelimit

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMemoryStore_ZeroValueIsUsable(t *testing.T) {
	var store MemoryStore
	ctx := context.Background()

	state, err := store.Load(ctx, "client-a")
	if err != nil || state != (State{}) {
		t.Fatalf("Load() = %+v, %v; want zero State, nil", state, err)
	}

	next := State{Tokens: 4, LastRefill: 1000}
	ok, err := store.CompareAndSwap(ctx, "client-a", State{}, next)
	if err != nil || !ok {
		t.Fatalf("CompareAndSwap() = %v, %v; want true, nil", ok, err)
	}

	got, err := store.Load(ctx, "client-a")
	if err != nil || got != next {
		t.Fatalf("Load() = %+v, %v; want %+v, nil", got, err, next)
	}
}

func TestMemoryStore_CompareAndSwapRejectsStaleState(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	old := State{Tokens: 3, LastRefill: 1000}
	stale := State{Tokens: 2, LastRefill: 900}

	if ok, err := store.CompareAndSwap(ctx, "k", State{}, old); err != nil || !ok {
		t.Fatalf("seed CompareAndSwap() = %v, %v; want true, nil", ok, err)
	}
	if ok, err := store.CompareAndSwap(ctx, "k", stale, State{Tokens: 1, LastRefill: 2000}); err != nil || ok {
		t.Fatalf("stale CompareAndSwap() = %v, %v; want false, nil", ok, err)
	}
}

func TestMemoryStore_ConcurrentCAS(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()

	const workers = 32
	var successes atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			state, err := store.Load(ctx, "k")
			if err != nil {
				t.Errorf("Load: %v", err)
				return
			}
			ok, err := store.CompareAndSwap(ctx, "k", state, State{Tokens: state.Tokens + 1, LastRefill: state.LastRefill})
			if err != nil {
				t.Errorf("CompareAndSwap: %v", err)
				return
			}
			if ok {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()

	got := successes.Load()
	if got < 1 || got > workers {
		t.Fatalf("successes = %d, want 1..%d", got, workers)
	}
	final, err := store.Load(ctx, "k")
	if err != nil {
		t.Fatal(err)
	}
	if final.Tokens != got {
		t.Fatalf("tokens = %d, want %d", final.Tokens, got)
	}
}

func TestMemoryStore_ContextCancellation(t *testing.T) {
	store := NewMemoryStore()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := store.Load(ctx, "k"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Load error = %v, want context.Canceled", err)
	}
	if _, err := store.CompareAndSwap(ctx, "k", State{}, State{Tokens: 1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("CompareAndSwap error = %v, want context.Canceled", err)
	}
}

func TestMemoryStore_MaxEntriesEvictsOldKey(t *testing.T) {
	store := NewMemoryStore(MemoryStoreConfig{MaxEntries: 1})
	ctx := context.Background()

	ok, err := store.CompareAndSwap(ctx, "a", State{}, State{Tokens: 1, LastRefill: 1})
	if err != nil || !ok {
		t.Fatalf("first CAS = %v, %v; want true, nil", ok, err)
	}
	ok, err = store.CompareAndSwap(ctx, "b", State{}, State{Tokens: 2, LastRefill: 2})
	if err != nil || !ok {
		t.Fatalf("second CAS = %v, %v; want true, nil", ok, err)
	}

	gotA, err := store.Load(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	gotB, err := store.Load(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	if gotA != (State{}) {
		t.Fatalf("evicted key a state = %+v, want zero", gotA)
	}
	if gotB != (State{Tokens: 2, LastRefill: 2}) {
		t.Fatalf("key b state = %+v, want stored value", gotB)
	}
}

func TestNewMemoryStore_PanicsOnMultipleConfigs(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	NewMemoryStore(MemoryStoreConfig{}, MemoryStoreConfig{})
}

func TestMemoryStore_TTLExpiresOnLoad(t *testing.T) {
	store := NewMemoryStore(MemoryStoreConfig{TTL: 20 * time.Millisecond, CleanupInterval: -1})
	ctx := context.Background()

	ok, err := store.CompareAndSwap(ctx, "k", State{}, State{Tokens: 1, LastRefill: 1})
	if err != nil || !ok {
		t.Fatalf("CAS = %v, %v; want true, nil", ok, err)
	}
	time.Sleep(30 * time.Millisecond)
	got, err := store.Load(ctx, "k")
	if err != nil {
		t.Fatal(err)
	}
	if got != (State{}) {
		t.Fatalf("state = %+v, want zero after TTL expiry", got)
	}
}

func TestMemoryStore_CloseIdempotent(t *testing.T) {
	store := NewMemoryStore(MemoryStoreConfig{TTL: time.Minute, CleanupInterval: time.Millisecond})
	store.Close()
	store.Close()
	var zero *MemoryStore
	zero.Close()
}

func TestMemoryStore_CloseConcurrent(t *testing.T) {
	store := NewMemoryStore(MemoryStoreConfig{TTL: time.Minute, CleanupInterval: time.Millisecond})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			store.Close()
		}()
	}
	wg.Wait()
}
