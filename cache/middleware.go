package cache

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

type cacheFill struct {
	entry     Entry
	cacheable bool
	// captured indicates the leader executed the handler and produced a response
	// payload in entry (which may or may not be cacheable).
	captured bool
	// hit indicates the leader found an existing cached entry during recheck.
	hit bool
	err error
}

// Middleware returns middleware that serves cached responses and stores
// cacheable responses. A cache hit short-circuits the downstream chain.
func (c *Cache) Middleware() zen.HandlerFunc {
	if c == nil {
		panic("cache: Cache must not be nil")
	}

	return func(ctx *zen.Ctx) error {
		if c.ttl <= 0 || (c.skipper != nil && ctx.Request != nil && c.skipper(ctx.Request)) {
			return ctx.Next()
		}

		method := ""
		if ctx.Request != nil {
			method = ctx.Request.Method
		}
		if method != http.MethodGet && method != http.MethodHead {
			// Accept non-canonical method casing.
			m := strings.ToUpper(method)
			if m != http.MethodGet && m != http.MethodHead {
				return ctx.Next()
			}
			method = m
		}

		if ctx.Request != nil {
			if !c.cacheAuthorized && hasAuthHeader(ctx.Request, c.authHeaders) {
				return ctx.Next()
			}
			if ctx.Request.Header.Get("Range") != "" {
				return ctx.Next()
			}
			if isUpgradeRequest(ctx.Request) {
				return ctx.Next()
			}
			if c.respectCacheControl {
				reqCC := parseCacheControl(ctx.Request.Header.Values("Cache-Control"))
				if reqCC.noStore || reqCC.noCache || (reqCC.hasMax && reqCC.maxAge <= 0) {
					return ctx.Next()
				}
			}
		}

		key := c.key(ctx)
		if key == "" {
			return ctx.Next()
		}

		reqCtx := context.Background()
		if ctx.Request != nil && ctx.Request.Context() != nil {
			reqCtx = ctx.Request.Context()
		}

		entry, found, err := c.store.Get(reqCtx, key)
		if err != nil {
			c.reportErr(err)
		} else if found {
			serveCached(ctx, entry)
			return nil
		}

		// Coalesce misses for the same key to avoid cache stampedes.
		leader := false
		v, _, _ := c.sf.Do(key, func() (any, error) {
			leader = true
			if e, ok, err := c.store.Get(reqCtx, key); err == nil && ok {
				return cacheFill{entry: e, cacheable: true, hit: true}, nil
			} else if err != nil {
				c.reportErr(err)
			}
			return c.capture(ctx, reqCtx, key, method), nil
		})

		fill, _ := v.(cacheFill)

		// Waiters reuse only cacheable results.
		if !leader {
			if fill.cacheable {
				serveCached(ctx, fill.entry)
				return nil
			}
			return ctx.Next()
		}

		// Leader: recheck hit inside singleflight.
		if fill.hit {
			serveCached(ctx, fill.entry)
			return nil
		}

		// Hijacked/streamed/oversized/empty responses were already handled.
		if !fill.captured {
			return fill.err
		}

		serveCaptured(ctx, fill.entry, method)
		return fill.err
	}
}

// capture runs the downstream handler, captures the response, stores it when
// cacheable, and returns the captured fill. It does NOT write to the client
// response; the leader does.
func (c *Cache) capture(ctx *zen.Ctx, reqCtx context.Context, key, method string) cacheFill {
	orig := ctx.Response
	rw := &cacheWriter{ResponseWriter: orig, header: cloneHeader(orig.Header()), maxBody: c.maxBodyBytes}
	ctx.Response = rw
	defer func() { ctx.Response = orig }()

	nextErr := ctx.Next()

	// Hijacked/streamed/oversized responses were already forwarded to orig.
	if rw.hijacked || rw.streamed || rw.tooLarge {
		return cacheFill{err: nextErr}
	}

	// Nothing was written.
	if !rw.wroteHeader {
		return cacheFill{err: nextErr}
	}

	cacheable := nextErr == nil && rw.statusCode() == http.StatusOK

	if cacheable && len(rw.header.Values("Set-Cookie")) > 0 {
		cacheable = false
	}
	// Vary means response depends on request headers; we don't key by Vary.
	if cacheable && hasVaryHeader(rw.header) {
		cacheable = false
	}
	if cacheable && c.maxBodyBytes > 0 && int64(rw.body.Len()) > c.maxBodyBytes {
		cacheable = false
	}

	ttl := c.ttl
	if cacheable && c.respectCacheControl {
		respCC := parseCacheControl(rw.header.Values("Cache-Control"))
		if respCC.disallowsStore() {
			cacheable = false
		}
		if cacheable && respCC.hasMax {
			ttl = minDuration(ttl, respCC.maxAge)
			if ttl <= 0 {
				cacheable = false
			}
		}
	}

	if cacheable && rw.header.Get("ETag") == "" {
		rw.header.Set("ETag", etagForBody(rw.body.Bytes()))
	}

	entry := Entry{
		Status: rw.statusCode(),
		Header: cloneHeader(rw.header),
		Body:   append([]byte(nil), rw.body.Bytes()...),
	}

	if cacheable {
		storeEntry := cloneEntry(entry)
		storeEntry.Header.Del(cacheHitHeader)
		if err := c.store.Set(reqCtx, key, storeEntry, ttl); err != nil {
			c.reportErr(err)
		} else if entry.Header.Get(cacheHitHeader) == "" {
			entry.Header.Set(cacheHitHeader, cacheMissValue)
		}
	}

	return cacheFill{entry: entry, cacheable: cacheable, captured: true, err: nextErr}
}

func serveCached(ctx *zen.Ctx, entry Entry) {
	if writeNotModified(ctx, entry) {
		return
	}
	h := ctx.Response.Header()
	copyHeader(h, entry.Header)
	h.Set(cacheHitHeader, cacheHitValue)
	if h.Get("Content-Length") == "" {
		h.Set("Content-Length", strconv.Itoa(len(entry.Body)))
	}
	ctx.Response.WriteHeader(entry.Status)
	if len(entry.Body) > 0 && (ctx.Request == nil || !isHead(ctx.Request.Method)) {
		_, _ = ctx.Response.Write(entry.Body)
	}
}

func serveCaptured(ctx *zen.Ctx, entry Entry, method string) {
	// Conditional GET/HEAD on a fresh (or freshly cached) response.
	if notModified(ctx.Request, headerValue(entry.Header, "ETag")) {
		h := ctx.Response.Header()
		copyHeader(h, entry.Header)
		h.Del("Content-Type")
		h.Del("Content-Length")
		ctx.Response.WriteHeader(http.StatusNotModified)
		return
	}

	h := ctx.Response.Header()
	copyHeader(h, entry.Header)
	ctx.Response.WriteHeader(entry.Status)
	if len(entry.Body) > 0 && !isHead(method) {
		_, _ = ctx.Response.Write(entry.Body)
	}
}

func writeNotModified(ctx *zen.Ctx, entry Entry) bool {
	etag := headerValue(entry.Header, "ETag")
	if !notModified(ctx.Request, etag) {
		return false
	}
	h := ctx.Response.Header()
	copyHeader(h, entry.Header)
	h.Set(cacheHitHeader, cacheHitValue)
	h.Del("Content-Type")
	h.Del("Content-Length")
	ctx.Response.WriteHeader(http.StatusNotModified)
	return true
}

func notModified(r *http.Request, etag string) bool {
	if r == nil || etag == "" {
		return false
	}
	inm := r.Header.Get("If-None-Match")
	if inm == "" {
		return false
	}
	if strings.TrimSpace(inm) == "*" {
		return true
	}
	want := weakETag(etag)
	if want == "" {
		return false
	}
	for part := range strings.SplitSeq(inm, ",") {
		tag := strings.TrimSpace(part)
		if tag == "" {
			continue
		}
		// Weak comparison: ignore W/ on both sides so weak and strong forms
		// of the same entity tag match.
		if weakETag(tag) == want {
			return true
		}
	}
	return false
}

func weakETag(tag string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(tag), "W/"))
}

func etagForBody(body []byte) string {
	// FNV-1a 64-bit, compact and dependency-free.
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	var h uint64 = offset64
	for _, b := range body {
		h ^= uint64(b)
		h *= prime64
	}
	// Include length to reduce trivial collisions.
	return `"z-` + strconv.FormatUint(h, 16) + `-` + strconv.Itoa(len(body)) + `"`
}

func headerValue(h http.Header, key string) string {
	if h == nil {
		return ""
	}
	return h.Get(key)
}

func isHead(method string) bool {
	return strings.EqualFold(method, http.MethodHead)
}

func copyHeader(dst, src http.Header) {
	for k := range dst {
		delete(dst, k)
	}
	for k, vv := range src {
		dst[k] = slices.Clone(vv)
	}
}

func cloneHeader(h http.Header) http.Header {
	if len(h) == 0 {
		return make(http.Header)
	}
	out := make(http.Header, len(h))
	for k, vv := range h {
		out[k] = slices.Clone(vv)
	}
	return out
}

func hasVaryHeader(h http.Header) bool {
	for _, v := range h.Values("Vary") {
		for part := range strings.SplitSeq(v, ",") {
			if strings.TrimSpace(part) != "" {
				return true
			}
		}
	}
	return false
}

func hasAuthHeader(r *http.Request, names []string) bool {
	for _, name := range names {
		if r.Header.Get(name) != "" {
			return true
		}
	}
	return false
}

func isUpgradeRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.Header.Get("Upgrade") != "" {
		return true
	}
	for _, v := range r.Header.Values("Connection") {
		if strings.Contains(strings.ToLower(v), "upgrade") {
			return true
		}
	}
	return false
}

func minDuration(a, b time.Duration) time.Duration {
	if b < a {
		return b
	}
	return a
}
