package cache

import (
	"context"
	"net/http"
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
)

// KeyFunc returns the cache key for a request. Returning an empty string skips
// caching for that request.
type KeyFunc func(zen.Ctx) string

// Config configures a Cache. A zero-value Config uses defaults: in-memory
// store, 5 minute TTL, GET/HEAD methods, status 200 only, and a key of
// method + request URI.
type Config struct {
	// Store persists cached entries. Default: NewMemoryStore().
	Store Store
	// TTL is how long a cached entry remains valid. Default: 5 minutes.
	// A non-positive TTL disables caching.
	TTL time.Duration
	// Methods are HTTP methods eligible for caching. Default: GET, HEAD.
	Methods []string
	// StatusCodes are response status codes eligible for caching. Default: 200.
	StatusCodes []int
	// Key builds the cache key. Default: method + space + request URI.
	Key KeyFunc
	// Skipper skips caching for matching requests.
	Skipper zen.SkipFunc
	// MaxBodyBytes limits the response body size that will be cached.
	// Responses larger than this limit are served but not stored. Zero means no
	// limit.
	MaxBodyBytes int64
	// CacheAuthorized allows caching requests that carry an Authorization
	// header. Default false to avoid storing user-specific responses under a
	// shared key.
	CacheAuthorized bool
	// CacheCookies allows caching requests that carry a Cookie header.
	// Default false to avoid storing user-specific responses.
	CacheCookies bool
	// RespectCacheControl uses Cache-Control request/response directives.
	// When true (default), request no-store/no-cache bypasses the cache, and
	// response no-store/no-cache/private/max-age=0 prevent storage. max-age and
	// s-maxage cap the storage TTL. When false, only explicit no-store/private
	// and Set-Cookie response guards are applied.
	RespectCacheControl *bool
	// OnError is called when the cache store returns an error. Cache errors are
	// treated as misses or skipped stores so requests still succeed.
	OnError func(error)
}

// Cache caches HTTP responses using a pluggable Store.
type Cache struct {
	store               Store
	ttl                 time.Duration
	methods             map[string]struct{}
	statusCodes         map[int]struct{}
	key                 KeyFunc
	skipper             zen.SkipFunc
	maxBodyBytes        int64
	cacheAuthorized     bool
	cacheCookies        bool
	respectCacheControl bool
	onError             func(error)
	sf                  singleflight.Group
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

	store := cfg.Store
	if store == nil {
		store = NewMemoryStore()
	}

	ttl := cfg.TTL
	if ttl == 0 {
		ttl = defaultTTL
	}

	methods := cfg.Methods
	if len(methods) == 0 {
		methods = []string{http.MethodGet, http.MethodHead}
	}
	methodSet := make(map[string]struct{}, len(methods))
	for _, m := range methods {
		m = strings.ToUpper(strings.TrimSpace(m))
		if m == "" {
			continue
		}
		methodSet[m] = struct{}{}
	}

	statusCodes := cfg.StatusCodes
	if len(statusCodes) == 0 {
		statusCodes = []int{http.StatusOK}
	}
	statusSet := make(map[int]struct{}, len(statusCodes))
	for _, code := range statusCodes {
		if code > 0 {
			statusSet[code] = struct{}{}
		}
	}

	keyFn := cfg.Key
	if keyFn == nil {
		keyFn = DefaultKey
	}

	maxBodyBytes := cfg.MaxBodyBytes
	if maxBodyBytes < 0 {
		maxBodyBytes = 0
	}

	respectCacheControl := true
	if cfg.RespectCacheControl != nil {
		respectCacheControl = *cfg.RespectCacheControl
	}

	return &Cache{
		store:               store,
		ttl:                 ttl,
		methods:             methodSet,
		statusCodes:         statusSet,
		key:                 keyFn,
		skipper:             cfg.Skipper,
		maxBodyBytes:        maxBodyBytes,
		cacheAuthorized:     cfg.CacheAuthorized,
		cacheCookies:        cfg.CacheCookies,
		respectCacheControl: respectCacheControl,
		onError:             cfg.OnError,
	}
}

// DefaultKey returns a cache key from the request method and URI.
func DefaultKey(c zen.Ctx) string {
	r := c.Request
	if r == nil || r.URL == nil {
		return ""
	}
	uri := r.URL.RequestURI()
	if uri == "" {
		uri = "/"
	}
	return strings.ToUpper(r.Method) + " " + uri
}

// Get returns a cached entry.
func (c *Cache) Get(ctx context.Context, key string) (Entry, bool, error) {
	if c == nil || c.store == nil {
		return Entry{}, false, nil
	}
	return c.store.Get(ctx, key)
}

// Set stores an entry using the cache's configured TTL.
func (c *Cache) Set(ctx context.Context, key string, entry Entry) error {
	if c == nil || c.store == nil || c.ttl <= 0 {
		return nil
	}
	return c.store.Set(ctx, key, entry, c.ttl)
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
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			name, val, hasVal := strings.Cut(part, "=")
			name = strings.ToLower(strings.TrimSpace(name))
			val = strings.TrimSpace(strings.Trim(val, `"`))
			switch name {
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
				secs, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64)
				if err != nil {
					continue
				}
				if secs <= 0 {
					cc.maxAge = 0
					cc.hasMax = true
					continue
				}
				d := time.Duration(secs) * time.Second
				// Use the most restrictive max-age/s-maxage value for safety.
				if !cc.hasMax || d < cc.maxAge {
					cc.maxAge = d
					cc.hasMax = true
				}
			}
		}
	}
	return cc
}

func (cc cacheControl) disallowsStore(respect bool) bool {
	if cc.noStore || cc.private {
		return true
	}
	if !respect {
		return false
	}
	return cc.noCache || (cc.hasMax && cc.maxAge <= 0)
}
