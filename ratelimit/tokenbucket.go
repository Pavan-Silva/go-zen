package ratelimit

import (
	"context"
	"fmt"
	"time"
)

// TokenBucketConfig configures a token bucket limiter. Capacity is the burst
// size; Refill is the interval required to add one token.
type TokenBucketConfig struct {
	Capacity int64
	Refill   time.Duration
	Store    Store
}

// TokenBucket is a rate limiter whose state can live in any Store.
type TokenBucket struct {
	capacity int64
	refill   time.Duration
	store    Store
}

var _ Strategy = (*TokenBucket)(nil)

// NewTokenBucket creates a token bucket limiter. It panics on invalid limits.
// A nil Store uses NewMemoryStore.
func NewTokenBucket(config TokenBucketConfig) *TokenBucket {
	if config.Capacity <= 0 {
		panic("ratelimit: token bucket Capacity must be positive")
	}
	if config.Refill <= 0 {
		panic("ratelimit: token bucket Refill must be positive")
	}
	store := config.Store
	if store == nil {
		store = NewMemoryStore()
	}
	return &TokenBucket{capacity: config.Capacity, refill: config.Refill, store: store}
}

// Allow spends one token for key when available. Refill happens in whole
// intervals, carrying partial time forward in the stored LastRefill value.
func (b *TokenBucket) Allow(ctx context.Context, key string, now time.Time) (Decision, error) {
	nowNs := now.UnixNano()
	refillNs := int64(b.refill)

	for {
		if err := ctx.Err(); err != nil {
			return Decision{}, err
		}

		loaded, err := b.store.Load(ctx, key)
		if err != nil {
			return Decision{}, fmt.Errorf("ratelimit: load %q: %w", key, err)
		}
		old := loaded
		if old.LastRefill == 0 {
			old = State{Tokens: b.capacity, LastRefill: nowNs}
		}

		next := old
		if elapsed := nowNs - next.LastRefill; elapsed >= refillNs {
			add := elapsed / refillNs
			next.Tokens = min(b.capacity, next.Tokens+add)
			next.LastRefill += add * refillNs
		}

		allowed := next.Tokens > 0
		if allowed {
			next.Tokens--
		}
		since := max(nowNs-next.LastRefill, 0)
		resetAfter := resetDuration(b.capacity-next.Tokens, b.refill)
		if since > 0 && resetAfter > 0 {
			resetAfter -= time.Duration(since)
		}
		decision := Decision{
			Allowed:    allowed,
			Limit:      b.capacity,
			Remaining:  next.Tokens,
			ResetAfter: max(resetAfter, 0),
		}
		if !allowed {
			waitNs := max(refillNs-since, 1)
			decision.RetryAfter = time.Duration(waitNs)
		}

		ok, err := b.store.CompareAndSwap(ctx, key, loaded, next)
		if err != nil {
			return Decision{}, fmt.Errorf("ratelimit: compare-and-swap %q: %w", key, err)
		}
		if ok {
			return decision, nil
		}
	}
}
