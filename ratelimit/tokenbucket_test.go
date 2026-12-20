package ratelimit

import (
	"context"
	"errors"
	"testing"
	"time"
)

type failingStore struct{ err error }

func (s failingStore) Load(context.Context, string) (State, error) {
	return State{}, s.err
}

func (s failingStore) CompareAndSwap(context.Context, string, State, State) (bool, error) {
	return false, s.err
}

type retryStore struct{ calls int }

func (*retryStore) Load(context.Context, string) (State, error) {
	return State{}, nil
}

func (s *retryStore) CompareAndSwap(context.Context, string, State, State) (bool, error) {
	s.calls++
	return s.calls >= 2, nil
}

type recordingStore struct{ casOld State }

func (*recordingStore) Load(context.Context, string) (State, error) {
	return State{}, nil
}

func (s *recordingStore) CompareAndSwap(_ context.Context, _ string, old, _ State) (bool, error) {
	s.casOld = old
	return true, nil
}

func TestTokenBucket_DefaultStoreIsBounded(t *testing.T) {
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 1, Refill: time.Second})
	store, ok := bucket.store.(*MemoryStore)
	if !ok {
		t.Fatalf("default store = %T, want *MemoryStore", bucket.store)
	}
	if store.max != defaultStoreMaxEntries {
		t.Errorf("default store MaxEntries = %d, want %d", store.max, defaultStoreMaxEntries)
	}
	if store.ttl != defaultStoreTTL {
		t.Errorf("default store TTL = %v, want %v", store.ttl, defaultStoreTTL)
	}
}

func TestTokenBucket_CASUsesLoadedStateOnFirstUse(t *testing.T) {
	store := &recordingStore{}
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 1, Refill: time.Second, Store: store})

	if _, err := bucket.Allow(context.Background(), "k", time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	if store.casOld != (State{}) {
		t.Fatalf("CAS old = %+v, want zero loaded state", store.casOld)
	}
}

func TestTokenBucket_InitialBucketIsFullAndSpendsOne(t *testing.T) {
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 3, Refill: time.Second})
	now := time.Unix(100, 0)

	first, err := bucket.Allow(context.Background(), "k", now)
	if err != nil || !first.Allowed || first.Limit != 3 || first.Remaining != 2 {
		t.Fatalf("first = %+v, %v; want allowed, limit 3, remaining 2", first, err)
	}
	second, err := bucket.Allow(context.Background(), "k", now)
	if err != nil || !second.Allowed || second.Remaining != 1 {
		t.Fatalf("second = %+v, %v; want allowed, remaining 1", second, err)
	}
	third, err := bucket.Allow(context.Background(), "k", now)
	if err != nil || !third.Allowed || third.Remaining != 0 {
		t.Fatalf("third = %+v, %v; want allowed, remaining 0", third, err)
	}
	fourth, err := bucket.Allow(context.Background(), "k", now)
	if err != nil || fourth.Allowed || fourth.Remaining != 0 || fourth.RetryAfter != time.Second {
		t.Fatalf("fourth = %+v, %v; want denied, remaining 0, retry 1s", fourth, err)
	}
}

func TestTokenBucket_ResetAfter(t *testing.T) {
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 3, Refill: time.Second, Store: NewMemoryStore()})
	now := time.Unix(100, 0)
	ctx := context.Background()

	first, err := bucket.Allow(ctx, "k", now)
	if err != nil || !first.Allowed || first.Remaining != 2 || first.ResetAfter != time.Second {
		t.Fatalf("first = %+v, %v; want allowed, remaining 2, reset 1s", first, err)
	}
	second, err := bucket.Allow(ctx, "k", now)
	if err != nil || !second.Allowed || second.Remaining != 1 || second.ResetAfter != 2*time.Second {
		t.Fatalf("second = %+v, %v; want allowed, remaining 1, reset 2s", second, err)
	}
	third, err := bucket.Allow(ctx, "k", now)
	if err != nil || !third.Allowed || third.Remaining != 0 || third.ResetAfter != 3*time.Second {
		t.Fatalf("third = %+v, %v; want allowed, remaining 0, reset 3s", third, err)
	}
	fourth, err := bucket.Allow(ctx, "k", now)
	if err != nil || fourth.Allowed || fourth.RetryAfter != time.Second || fourth.ResetAfter != 3*time.Second {
		t.Fatalf("fourth = %+v, %v; want denied, retry 1s, reset 3s", fourth, err)
	}
}

func TestTokenBucket_ResetAfterSubtractsPartialRefill(t *testing.T) {
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 3, Refill: time.Second, Store: NewMemoryStore()})
	start := time.Unix(100, 0)
	ctx := context.Background()

	first, err := bucket.Allow(ctx, "k", start)
	if err != nil || !first.Allowed || first.Remaining != 2 || first.ResetAfter != time.Second {
		t.Fatalf("first = %+v, %v; want allowed, remaining 2, reset 1s", first, err)
	}

	halfway := start.Add(500 * time.Millisecond)
	second, err := bucket.Allow(ctx, "k", halfway)
	if err != nil || !second.Allowed || second.Remaining != 1 || second.ResetAfter != 1500*time.Millisecond {
		t.Fatalf("second = %+v, %v; want allowed, remaining 1, reset 1.5s", second, err)
	}
	third, err := bucket.Allow(ctx, "k", halfway)
	if err != nil || !third.Allowed || third.Remaining != 0 || third.ResetAfter != 2500*time.Millisecond {
		t.Fatalf("third = %+v, %v; want allowed, remaining 0, reset 2.5s", third, err)
	}
	denied, err := bucket.Allow(ctx, "k", halfway)
	if err != nil || denied.Allowed || denied.RetryAfter != 500*time.Millisecond || denied.ResetAfter != 2500*time.Millisecond {
		t.Fatalf("denied = %+v, %v; want denied, retry 500ms, reset 2.5s", denied, err)
	}
}

func TestTokenBucket_RefillIsWholeIntervalsAndCapped(t *testing.T) {
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 2, Refill: time.Second})
	start := time.Unix(100, 0)

	for range 2 {
		if _, err := bucket.Allow(context.Background(), "k", start); err != nil {
			t.Fatal(err)
		}
	}

	got, err := bucket.Allow(context.Background(), "k", start.Add(5*time.Second))
	if err != nil || !got.Allowed || got.Remaining != 1 {
		t.Fatalf("after refill = %+v, %v; want allowed, remaining 1", got, err)
	}
	again, err := bucket.Allow(context.Background(), "k", start.Add(5*time.Second))
	if err != nil || !again.Allowed || again.Remaining != 0 {
		t.Fatalf("after cap = %+v, %v; want allowed, remaining 0", again, err)
	}
	denied, err := bucket.Allow(context.Background(), "k", start.Add(5*time.Second))
	if err != nil || denied.Allowed || denied.RetryAfter != time.Second {
		t.Fatalf("after cap denied = %+v, %v; want denied, retry 1s", denied, err)
	}
}

func TestTokenBucket_PartialIntervalCarriesForward(t *testing.T) {
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 2, Refill: time.Second})
	start := time.Unix(100, 0)

	for range 2 {
		if _, err := bucket.Allow(context.Background(), "k", start); err != nil {
			t.Fatal(err)
		}
	}

	got, err := bucket.Allow(context.Background(), "k", start.Add(900*time.Millisecond))
	if err != nil || got.Allowed || got.RetryAfter != 100*time.Millisecond {
		t.Fatalf("partial = %+v, %v; want denied, retry 100ms", got, err)
	}
}

func TestTokenBucket_ClockSkew(t *testing.T) {
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 1, Refill: time.Second})
	now := time.Unix(100, 0)

	if _, err := bucket.Allow(context.Background(), "k", now); err != nil {
		t.Fatal(err)
	}
	if _, err := bucket.Allow(context.Background(), "k", now); err != nil {
		t.Fatal(err)
	}

	got, err := bucket.Allow(context.Background(), "k", now.Add(-time.Hour))
	if err != nil || got.Allowed || got.RetryAfter != time.Second {
		t.Fatalf("skewed = %+v, %v; want denied, retry 1s", got, err)
	}
}

func TestTokenBucket_StoreError(t *testing.T) {
	wantErr := errors.New("redis down")
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 1, Refill: time.Second, Store: failingStore{err: wantErr}})

	_, err := bucket.Allow(context.Background(), "k", time.Unix(100, 0))
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want wrapped %v", err, wantErr)
	}
}

func TestTokenBucket_CASRetry(t *testing.T) {
	store := &retryStore{}
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 2, Refill: time.Second, Store: store})

	got, err := bucket.Allow(context.Background(), "k", time.Unix(100, 0))
	if err != nil || !got.Allowed {
		t.Fatalf("Allow() = %+v, %v; want allowed", got, err)
	}
	if store.calls < 2 {
		t.Fatalf("CAS calls = %d, want at least 2", store.calls)
	}
}

func TestTokenBucket_ContextCancellation(t *testing.T) {
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 1, Refill: time.Second})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := bucket.Allow(ctx, "k", time.Unix(100, 0))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
