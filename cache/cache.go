// Package cache provides HTTP response caching for zen applications.
package cache

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
	"golang.org/x/sync/singleflight"
)

const (
	cacheHitHeader = "X-Cache"
	cacheHitValue  = "HIT"
	cacheMissValue = "MISS"
	defaultTTL     = 5 * time.Minute

	// defaultStoreMaxEntries bounds the default in-memory store created by New.
	// Callers needing a different bound can pass a configured Store.
	defaultStoreMaxEntries = 10_000
)

// KeyFunc returns the cache key for a request. Returning an empty string skips
// caching for that request.
type KeyFunc func(*zen.Ctx) string

// Config configures a Cache. A zero-value Config uses defaults: in-memory
// store, 5 minute TTL, GET/HEAD only, status 200 only, and a key of
// method + request URI.
type Config struct {
	// Store persists cached entries. Default: a bounded NewMemoryStore with
	// 10,000 entries.
	Store Store
	// TTL is how long a cached entry remains valid. Default: 5 minutes.
	// Zero uses the default; a negative TTL disables caching.
	TTL time.Duration
	// Key builds the cache key. Default: method + space + request URI.
	Key KeyFunc
	// Skipper skips caching for matching requests.
	Skipper zen.SkipFunc
	// MaxBodyBytes limits the response body size that will be cached.
	// Responses larger than this limit are served but not stored. Zero means no
	// limit.
	MaxBodyBytes int64
	// CacheAuthorized allows caching requests that carry an authorization
	// header. Default false to avoid storing user-specific responses under a
	// shared key.
	CacheAuthorized bool
	// AuthHeaders lists request headers that mark a request as authenticated.
	// Requests carrying any of these headers bypass the cache unless
	// CacheAuthorized is true.
	// Default: Authorization, Cookie, and X-API-Key.
	AuthHeaders []string
	// RespectCacheControl uses Cache-Control request/response directives.
	// When true (default), request no-store/no-cache bypasses lookup/store and
	// response no-store/private/no-cache/max-age=0 prevent storage; max-age and
	// s-maxage cap the storage TTL. Responses with Vary are not cached.
	// Set false for explicit per-route TTL-only caching.
	RespectCacheControl *bool
	// OnError is called when the cache store returns an error. Cache errors are
	// treated as misses or skipped stores so requests still succeed.
	OnError func(error)
}

// Cache caches HTTP responses using a pluggable Store.
type Cache struct {
	store               Store
	ttl                 time.Duration
	key                 KeyFunc
	skipper             zen.SkipFunc
	maxBodyBytes        int64
	cacheAuthorized     bool
	authHeaders         []string
	respectCacheControl bool
	onError             func(error)
	sf                  singleflight.Group
}

func defaultAuthHeaders() []string {
	return []string{"Authorization", "Cookie", "X-API-Key"}
}

// New creates a Cache. At most one Config may be passed; more than one is a
// misconfiguration and panics.
func New(config ...Config) *Cache {
	if len(config) > 1 {
		panic("cache: New accepts at most one Config")
	}

	cfg := Config{}
	if len(config) > 0 {
		cfg = config[0]
	}

	ttl := cfg.TTL
	if ttl == 0 {
		ttl = defaultTTL
	}

	store := cfg.Store
	if store == nil {
		// A negative TTL disables caching, so do not allocate the default
		// store (and its cleanup janitor) for a disabled cache.
		if ttl > 0 {
			store = NewMemoryStore(MemoryStoreConfig{MaxEntries: defaultStoreMaxEntries})
		}
	}

	keyFn := cfg.Key
	if keyFn == nil {
		keyFn = DefaultKey
	}

	maxBodyBytes := max(cfg.MaxBodyBytes, 0)

	authHeaders := cfg.AuthHeaders
	if authHeaders == nil {
		authHeaders = defaultAuthHeaders()
	} else {
		authHeaders = slices.Clone(authHeaders)
	}

	respectCacheControl := true
	if cfg.RespectCacheControl != nil {
		respectCacheControl = *cfg.RespectCacheControl
	}

	return &Cache{
		store:               store,
		ttl:                 ttl,
		key:                 keyFn,
		skipper:             cfg.Skipper,
		maxBodyBytes:        maxBodyBytes,
		cacheAuthorized:     cfg.CacheAuthorized,
		authHeaders:         authHeaders,
		respectCacheControl: respectCacheControl,
		onError:             cfg.OnError,
	}
}

// DefaultKey returns a cache key from the request method, host, and URI.
func DefaultKey(c *zen.Ctx) string {
	r := c.Request
	if r == nil || r.URL == nil {
		return ""
	}
	uri := r.URL.RequestURI()
	if uri == "" {
		uri = "/"
	}
	host := r.Host
	if host == "" {
		host = r.URL.Host
	}
	return strings.ToUpper(r.Method) + " " + host + " " + uri
}

// Delete removes a cached entry.
func (c *Cache) Delete(ctx context.Context, key string) error {
	if c == nil || c.store == nil {
		return nil
	}
	return c.store.Delete(ctx, key)
}

// Close closes the underlying store when it implements Close() or Close() error.
// It is safe to call on a nil Cache.
func (c *Cache) Close() error {
	if c == nil || c.store == nil {
		return nil
	}
	switch s := c.store.(type) {
	case interface{ Close() error }:
		return s.Close()
	case interface{ Close() }:
		s.Close()
		return nil
	default:
		return nil
	}
}

func (c *Cache) reportErr(err error) {
	if err == nil || c == nil || c.onError == nil {
		return
	}
	c.onError(err)
}

type cacheControl struct {
	noStore bool
	noCache bool
	private bool
	maxAge  time.Duration
	hasMax  bool
}

func parseCacheControl(values []string) cacheControl {
	var cc cacheControl
	for _, v := range values {
		for part := range strings.SplitSeq(v, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			name, val, hasVal := strings.Cut(part, "=")
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "no-store":
				cc.noStore = true
			case "no-cache":
				cc.noCache = true
			case "private":
				cc.private = true
			case "max-age", "s-maxage":
				if !hasVal {
					continue
				}
				secs, err := strconv.ParseInt(strings.TrimSpace(strings.Trim(val, `"`)), 10, 64)
				if err != nil {
					continue
				}
				if secs <= 0 {
					cc.maxAge = 0
					cc.hasMax = true
					continue
				}
				d := time.Duration(secs) * time.Second
				if !cc.hasMax || d < cc.maxAge {
					cc.maxAge = d
					cc.hasMax = true
				}
			}
		}
	}
	return cc
}

func (cc cacheControl) disallowsStore() bool {
	return cc.noStore || cc.private || cc.noCache || (cc.hasMax && cc.maxAge <= 0)
}
