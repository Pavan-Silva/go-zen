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

func TestTicker_ResetAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ticker := NewTicker(TickerConfig{Interval: 10 * time.Millisecond, Burst: 2})
		defer ticker.Close()

		time.Sleep(20 * time.Millisecond)
		synctest.Wait()

		got, err := ticker.Allow(context.Background(), "k", time.Now())
		if err != nil || !got.Allowed || got.Remaining != 1 || got.ResetAfter != 10*time.Millisecond {
			t.Fatalf("first = %+v, %v; want allowed, remaining 1, reset 10ms", got, err)
		}
		got, err = ticker.Allow(context.Background(), "k", time.Now())
		if err != nil || !got.Allowed || got.Remaining != 0 || got.ResetAfter != 20*time.Millisecond {
			t.Fatalf("second = %+v, %v; want allowed, remaining 0, reset 20ms", got, err)
		}
		got, err = ticker.Allow(context.Background(), "k", time.Now())
		if err != nil || got.Allowed || got.RetryAfter != 10*time.Millisecond || got.ResetAfter != 20*time.Millisecond {
			t.Fatalf("third = %+v, %v; want denied, retry 10ms, reset 20ms", got, err)
		}
	})
}

func TestTicker_AllowSetsRetryAfterOnlyOnDenial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ticker := NewTicker(TickerConfig{Interval: 10 * time.Millisecond, Burst: 1})
		defer ticker.Close()

		time.Sleep(10 * time.Millisecond)
		synctest.Wait()

		allowed, err := ticker.Allow(context.Background(), "k", time.Now())
		if err != nil || !allowed.Allowed || allowed.RetryAfter != 0 {
			t.Fatalf("allowed = %+v, %v; want allowed with no RetryAfter", allowed, err)
		}
		denied, err := ticker.Allow(context.Background(), "k", time.Now())
		if err != nil || denied.Allowed || denied.RetryAfter != 10*time.Millisecond {
			t.Fatalf("denied = %+v, %v; want retry 10ms", denied, err)
		}
	})
}

func TestTicker_AllowRespectsContextCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ticker := NewTicker(TickerConfig{Interval: 10 * time.Millisecond, Burst: 1})
		defer ticker.Close()

		time.Sleep(10 * time.Millisecond)
		synctest.Wait()

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := ticker.Allow(ctx, "k", time.Now()); !errors.Is(err, context.Canceled) {
			t.Fatalf("Allow error = %v, want context.Canceled", err)
		}

		// The rejected call must not have consumed the buffered token.
		got, err := ticker.Allow(context.Background(), "k", time.Now())
		if err != nil || !got.Allowed {
			t.Fatalf("Allow after canceled call = %+v, %v; want buffered token still available", got, err)
		}
	})
}

func TestTicker_AllowAfterCloseRejectsBufferedTokens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ticker := NewTicker(TickerConfig{Interval: 10 * time.Millisecond, Burst: 2})
		time.Sleep(20 * time.Millisecond)
		synctest.Wait()

		if len(ticker.throttle) != 2 {
			t.Fatalf("buffered tokens = %d, want 2 before Close", len(ticker.throttle))
		}
		ticker.Close()

		if _, err := ticker.Allow(context.Background(), "k", time.Now()); !errors.Is(err, errTickerClosed) {
			t.Fatalf("Allow after Close error = %v, want errTickerClosed", err)
		}
		if got := len(ticker.throttle); got != 2 {
			t.Fatalf("buffered tokens = %d after closed Allow, want 2 untouched", got)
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
