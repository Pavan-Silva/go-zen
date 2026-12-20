package ratelimit

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

// KeyFunc returns the rate-limit bucket key for a request.
type KeyFunc func(*zen.Ctx) string

// ClientIPKey keys by the request's network peer address (RemoteAddr host),
// ignoring forwarding headers such as X-Forwarded-For and X-Real-IP that
// clients can spoof. Behind a trusted proxy, provide a Key function that uses
// a validated client identity or a header your proxy sets and strips.
func ClientIPKey(c *zen.Ctx) string {
	if c == nil || c.Request == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		return c.Request.RemoteAddr
	}
	return host
}

// GlobalKey puts every request in the same bucket.
func GlobalKey(*zen.Ctx) string {
	return "global"
}

// Config customizes Middleware. The key defaults to ClientIPKey and
// RateLimit-* headers are enabled unless DisableHeaders is true. Retry-After
// is still emitted on denials when RetryAfter is positive, even with headers
// disabled, so clients know when to retry.
type Config struct {
	Key            KeyFunc
	Skipper        zen.SkipFunc
	DisableHeaders bool
	OnDenied       func(*zen.Ctx, Decision) error
}

// Middleware returns per-request rate-limit middleware for strategy. It panics
// when strategy is nil or more than one Config is supplied.
func Middleware(strategy Strategy, config ...Config) zen.HandlerFunc {
	if strategy == nil {
		panic("ratelimit: strategy must not be nil")
	}
	if len(config) > 1 {
		panic("ratelimit: Middleware accepts at most one Config")
	}

	cfg := Config{Key: ClientIPKey}
	if len(config) == 1 {
		cfg = config[0]
		if cfg.Key == nil {
			cfg.Key = ClientIPKey
		}
	}

	return func(c *zen.Ctx) error {
		if cfg.Skipper != nil && cfg.Skipper(c.Request) {
			return c.Next()
		}

		ctx := context.Background()
		if c.Request != nil {
			ctx = c.Request.Context()
		}
		decision, err := strategy.Allow(ctx, cfg.Key(c), time.Now())
		if err != nil {
			return err
		}
		if !cfg.DisableHeaders {
			setRateLimitHeaders(c, decision)
		}
		if !decision.Allowed {
			setRetryAfterHeader(c, decision)
			if cfg.OnDenied != nil {
				return cfg.OnDenied(c, decision)
			}
			return zen.NewHTTPError(http.StatusTooManyRequests, http.StatusText(http.StatusTooManyRequests))
		}
		return c.Next()
	}
}

func setRateLimitHeaders(c *zen.Ctx, decision Decision) {
	if c.Response == nil {
		return
	}
	header := c.Response.Header()
	header.Set("RateLimit-Limit", strconv.FormatInt(decision.Limit, 10))
	header.Set("RateLimit-Remaining", strconv.FormatInt(decision.Remaining, 10))
	if seconds := ceilSeconds(decision.ResetAfter); seconds > 0 {
		header.Set("RateLimit-Reset", strconv.FormatInt(seconds, 10))
	}
}

func setRetryAfterHeader(c *zen.Ctx, decision Decision) {
	if c.Response == nil {
		return
	}
	if seconds := ceilSeconds(decision.RetryAfter); seconds > 0 {
		c.Response.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
	}
}

// ceilSeconds converts a positive duration to delta-seconds, rounding partial
// seconds up. Non-positive durations report zero (unknown).
func ceilSeconds(d time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	seconds := int64(d / time.Second)
	if d%time.Second > 0 {
		seconds++
	}
	return seconds
}
