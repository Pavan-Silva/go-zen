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
}

// Strategy decides whether an operation identified by key may proceed at now.
// Implementations must respect ctx cancellation and must not allow work after
// a failed state read.
type Strategy interface {
	Allow(ctx context.Context, key string, now time.Time) (Decision, error)
}
