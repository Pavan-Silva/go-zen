package cache

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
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
}

// Cache caches HTTP responses using a pluggable Store.
type Cache struct {
	store           Store
	ttl             time.Duration
	methods         map[string]struct{}
	statusCodes     map[int]struct{}
	key             KeyFunc
	skipper         zen.SkipFunc
	maxBodyBytes    int64
	cacheAuthorized bool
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

	return &Cache{
		store:           store,
		ttl:             ttl,
		methods:         methodSet,
		statusCodes:     statusSet,
		key:             keyFn,
		skipper:         cfg.Skipper,
		maxBodyBytes:    maxBodyBytes,
		cacheAuthorized: cfg.CacheAuthorized,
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
	return r.Method + " " + uri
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
	if c == nil || c.store == nil {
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
