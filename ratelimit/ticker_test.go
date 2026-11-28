package ratelimit

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestTicker_StartsEmptyAndFillsToBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ticker := NewTicker(TickerConfig{Interval: 10 * time.Millisecond, Burst: 2})
		defer ticker.Close()

		got, err := ticker.Allow(context.Background(), "k", time.Now())
		if err != nil || got.Allowed || got.Limit != 2 || got.Remaining != 0 {
			t.Fatalf("initial = %+v, %v; want denied, limit 2, remaining 0", got, err)
		}

		time.Sleep(10 * time.Millisecond)
		synctest.Wait()
		got, err = ticker.Allow(context.Background(), "k", time.Now())
		if err != nil || !got.Allowed || got.Remaining != 0 {
			t.Fatalf("after tick = %+v, %v; want allowed, remaining 0", got, err)
		}
	})
}

func TestTicker_BurstAccumulates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ticker := NewTicker(TickerConfig{Interval: 10 * time.Millisecond, Burst: 3})
		defer ticker.Close()

		time.Sleep(30 * time.Millisecond)
		synctest.Wait()
		for i := range 3 {
			got, err := ticker.Allow(context.Background(), "k", time.Now())
			if err != nil || !got.Allowed {
				t.Fatalf("burst %d = %+v, %v; want allowed", i, got, err)
			}
		}
		got, err := ticker.Allow(context.Background(), "k", time.Now())
		if err != nil || got.Allowed || got.RetryAfter != 10*time.Millisecond {
			t.Fatalf("after burst = %+v, %v; want denied, retry 10ms", got, err)
		}
	})
}

func TestTicker_WaitContextCancellation(t *testing.T) {
	ticker := NewTicker(TickerConfig{Interval: time.Hour, Burst: 1})
	defer ticker.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := ticker.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait error = %v, want context.Canceled", err)
	}
}

func TestTicker_CloseStopsGoroutine(t *testing.T) {
	ticker := NewTicker(TickerConfig{Interval: 10 * time.Millisecond, Burst: 1})

	ticker.Close()
	select {
	case <-ticker.done:
	case <-time.After(time.Second):
		t.Fatal("Close did not stop ticker goroutine")
	}

	ticker.Close() // must be idempotent
	if err := ticker.Wait(context.Background()); err == nil {
		t.Fatal("Wait after Close returned nil")
	}
}
