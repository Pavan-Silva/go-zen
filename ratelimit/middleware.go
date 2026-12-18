package ratelimit

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

// KeyFunc returns the rate-limit bucket key for a request.
type KeyFunc func(*zen.Ctx) string

// ClientIPKey keys by the request-derived client IP. Use it only when the
// request headers are set by a proxy you trust; otherwise prefer a trusted
// authenticated identity.
func ClientIPKey(c *zen.Ctx) string {
	return zen.ClientIP(c.Request)
}

// GlobalKey puts every request in the same bucket.
func GlobalKey(*zen.Ctx) string {
	return "global"
}

// Config customizes Middleware. When no Config is supplied, the key is
// ClientIPKey and rate-limit headers are included. When a Config is supplied,
// a nil Key falls back to ClientIPKey; IncludeHeaders takes the value given.
type Config struct {
	Key            KeyFunc
	Skipper        zen.SkipFunc
	IncludeHeaders bool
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

	cfg := Config{Key: ClientIPKey, IncludeHeaders: true}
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
		if cfg.IncludeHeaders {
			setRateLimitHeaders(c, decision)
			if !decision.Allowed {
				setRetryAfterHeader(c, decision)
			}
		}
		if !decision.Allowed {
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
	header.Set("RateLimit-Reset", strconv.FormatInt(resetSeconds(decision.ResetAfter), 10))
}

func setRetryAfterHeader(c *zen.Ctx, decision Decision) {
	if c.Response == nil {
		return
	}
	c.Response.Header().Set("Retry-After", strconv.FormatInt(retrySeconds(decision.RetryAfter), 10))
}

func resetSeconds(d time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	seconds := int64(d / time.Second)
	if d%time.Second > 0 {
		seconds++
	}
	return seconds
}

func retrySeconds(d time.Duration) int64 {
	seconds := int64(d / time.Second)
	if d%time.Second > 0 {
		seconds++
	}
	if seconds < 1 {
		return 1
	}
	return seconds
}
