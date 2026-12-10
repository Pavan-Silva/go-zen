package cache

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/Pavan-Silva/go-zen/v2"
)

// Middleware returns middleware that serves cached responses and stores
// cacheable responses. A cache hit short-circuits the downstream chain.
func (c *Cache) Middleware() zen.HandlerFunc {
	if c == nil {
		panic("cache: Cache must not be nil")
	}

	return func(ctx zen.Ctx) error {
		if c.ttl <= 0 || (c.skipper != nil && ctx.Request != nil && c.skipper(ctx.Request)) {
			return ctx.Next()
		}

		method := ""
		if ctx.Request != nil {
			method = strings.ToUpper(ctx.Request.Method)
		}
		if _, ok := c.methods[method]; !ok {
			return ctx.Next()
		}

		// Avoid caching authenticated or variant requests by default.
		if ctx.Request != nil {
			if !c.cacheAuthorized && ctx.Request.Header.Get("Authorization") != "" {
				return ctx.Next()
			}
			if hasVaryStar(ctx.Request.Header) {
				return ctx.Next()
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
		if err == nil && found {
			writeCached(ctx, entry)
			return nil
		}

		orig := ctx.Response
		rw := &cacheWriter{ResponseWriter: orig, header: cloneHeader(orig.Header()), maxBody: c.maxBodyBytes}
		ctx.Response = rw
		defer func() { ctx.Response = orig }()

		nextErr := ctx.Next()

		// Hijacked/streamed/oversized responses were already forwarded.
		if rw.hijacked || rw.streamed || rw.tooLarge {
			return nextErr
		}

		// Nothing was written; let upstream error handling/rendering proceed.
		if !rw.wroteHeader && rw.body.Len() == 0 {
			return nextErr
		}

		cacheable := nextErr == nil
		if cacheable {
			if _, ok := c.statusCodes[rw.statusCode()]; !ok {
				cacheable = false
			}
		}
		if cacheable && (hasNoStore(rw.header) || hasVaryStar(rw.header)) {
			cacheable = false
		}
		if cacheable && c.maxBodyBytes > 0 && int64(rw.body.Len()) > c.maxBodyBytes {
			cacheable = false
		}

		if cacheable {
			storeEntry := Entry{
				Status: rw.statusCode(),
				Header: cloneHeader(rw.header),
				Body:   append([]byte(nil), rw.body.Bytes()...),
			}
			storeEntry.Header.Del(cacheHitHeader)
			_ = c.store.Set(reqCtx, key, storeEntry, c.ttl)
			if rw.header.Get(cacheHitHeader) == "" {
				rw.header.Set(cacheHitHeader, cacheMissValue)
			}
		}

		copyHeader(orig.Header(), rw.header)
		orig.WriteHeader(rw.statusCode())
		if rw.body.Len() > 0 && method != http.MethodHead {
			_, _ = orig.Write(rw.body.Bytes())
		}
		return nextErr
	}
}

func writeCached(ctx zen.Ctx, entry Entry) {
	h := ctx.Response.Header()
	copyHeader(h, entry.Header)
	h.Set(cacheHitHeader, cacheHitValue)
	if h.Get("Content-Length") == "" {
		h.Set("Content-Length", strconv.Itoa(len(entry.Body)))
	}
	ctx.Response.WriteHeader(entry.Status)
	if len(entry.Body) > 0 && (ctx.Request == nil || ctx.Request.Method != http.MethodHead) {
		_, _ = ctx.Response.Write(entry.Body)
	}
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

func hasVaryStar(h http.Header) bool {
	for _, v := range h.Values("Vary") {
		for _, part := range strings.Split(v, ",") {
			if strings.TrimSpace(part) == "*" {
				return true
			}
		}
	}
	return false
}

func hasNoStore(h http.Header) bool {
	if h == nil {
		return false
	}
	for _, v := range h.Values("Cache-Control") {
		lower := strings.ToLower(v)
		if strings.Contains(lower, "no-store") || strings.Contains(lower, "private") || strings.Contains(lower, "no-cache") {
			return true
		}
	}
	return len(h.Values("Set-Cookie")) > 0
}
