// Package ratelimit provides rate-limiting strategies and middleware for zen.
// It is an add-on with a one-way dependency, zen ← ratelimit, so the core
// imports none of its types. The strategies follow the patterns in the
// [Go wiki rate-limiting guide]: a ticker channel for low rates and a token
// bucket for higher rates with externally stored state.
//
// [Go wiki rate-limiting guide]: https://go.dev/wiki/RateLimiting
package ratelimit

import (
	"context"
	"math"
	"time"
)

// Decision is the result of one rate-limit check. RetryAfter is zero when the
// operation was allowed; otherwise it is the time until another attempt may
// succeed.
type Decision struct {
	Allowed    bool
	Limit      int64
	Remaining  int64
	RetryAfter time.Duration
	// ResetAfter is the time until the full quota is available again.
	// Zero means the strategy did not report a reset.
	ResetAfter time.Duration
}

// Strategy decides whether an operation identified by key may proceed at now.
// Implementations must respect ctx cancellation and must not allow work after
// a failed state read.
type Strategy interface {
	Allow(ctx context.Context, key string, now time.Time) (Decision, error)
}

func resetDuration(tokens int64, interval time.Duration) time.Duration {
	if tokens <= 0 || interval <= 0 {
		return 0
	}
	if tokens > int64(math.MaxInt64)/int64(interval) {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(tokens) * interval
}
