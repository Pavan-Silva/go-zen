package zen

import (
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// queryParams returns the cached parsed query parameters from the request URL,
// initializing the cache on first access.
func (c *Ctx) queryParams() url.Values {
	if c.queryCache == nil {
		if c.Request != nil && c.Request.URL != nil {
			c.queryCache = c.Request.URL.Query()
		} else {
			c.queryCache = url.Values{}
		}
	}
	return c.queryCache
}

// QueryParam returns the first value of a query parameter from the request URL.
// Returns an empty string if the parameter is not present.
//
// Example:
//
//	page := c.QueryParam("page")      // GET /posts?page=2 -> "2"
//	search := c.QueryParam("q")       // GET /posts?q=golang -> "golang"
func (c *Ctx) QueryParam(key string) string {
	if c.Request == nil || c.Request.URL == nil {
		return ""
	}
	// If the full query map was already built (e.g. by QueryParams), use it.
	// Otherwise, look the key up directly in the raw query, avoiding the
	// url.Values map allocation for the common case of reading only a few
	// params. The result matches url.Values.Get over url.ParseQuery output:
	// first match wins, '+' decodes to space, percent escapes are decoded,
	// segments containing ';' are skipped, and pairs that fail to unescape
	// are skipped.
	if c.queryCache != nil {
		return c.queryCache.Get(key)
	}
	return rawQueryParam(c.Request.URL.RawQuery, key)
}

// rawQueryParam returns the first value for name parsed directly from a raw
// URL query string. It avoids allocating the full url.Values map for
// single-key lookups; url.QueryUnescape has a no-escape fast path, so plain
// keys and values are compared without allocating.
func rawQueryParam(query, name string) string {
	for query != "" {
		var seg string
		seg, query, _ = strings.Cut(query, "&")
		if seg == "" || strings.Contains(seg, ";") {
			continue
		}
		key, value, _ := strings.Cut(seg, "=")
		k, err := url.QueryUnescape(key)
		if err != nil || k != name {
			continue
		}
		v, err := url.QueryUnescape(value)
		if err != nil {
			continue
		}
		return v
	}
	return ""
}

// Param returns the URL path parameter for the given key.
//
// Given a route registered as "GET /users/{id}", the handler can retrieve
// the captured segment with:
//
//	id := c.Param("id")  // GET /users/42 -> "42"
func (c *Ctx) Param(key string) string {
	if c.Request == nil {
		return ""
	}
	return c.Request.PathValue(key)
}

// QueryParams returns a copy of all query parameters from the request URL as a
// map. Each key maps to a slice of values (e.g. ?a=1&a=2 -> {"a": ["1", "2"]}).
// Mutating the result never affects the cached values used by QueryParam.
func (c *Ctx) QueryParams() map[string][]string {
	if c.Request == nil || c.Request.URL == nil {
		return nil
	}

	values := c.queryParams()
	cp := make(url.Values, len(values))
	for key, v := range values {
		cp[key] = slices.Clone(v)
	}
	return cp
}

// DefaultQuery returns the query parameter value for the given key, falling
// back to the provided default value if the parameter is missing or empty.
//
// Example:
//
//	c.DefaultQuery("page", "1")  // GET /items?page=3 -> "3"
//	c.DefaultQuery("page", "1")  // GET /items -> "1"
func (c *Ctx) DefaultQuery(key, defaultVal string) string {
	v := c.QueryParam(key)
	if v == "" {
		return defaultVal
	}
	return v
}

// DefaultParam returns the path parameter value for the given key, falling
// back to the provided default value if the parameter is missing or empty.
//
// Example:
//
//	c.DefaultParam("id", "default")  // GET /users/42 -> "42"
//	c.DefaultParam("id", "default")  // GET /users -> "default"
func (c *Ctx) DefaultParam(key, defaultVal string) string {
	v := c.Param(key)
	if v == "" {
		return defaultVal
	}
	return v
}

// Params returns all matched URL path parameters as a map. Wildcard names are
// cached on the route at registration; a Ctx created outside routing falls
// back to parsing the request pattern once.
func (c *Ctx) Params() map[string]string {
	if c.Request == nil {
		return nil
	}
	names := c.paramNames
	if names == nil {
		names = pathParamNames(c.Request.Pattern)
	}
	if len(names) == 0 {
		return nil
	}
	m := make(map[string]string, len(names))
	for _, name := range names {
		m[name] = c.Request.PathValue(name)
	}
	return m
}

// ClientIP returns the request's client IP address by checking X-Forwarded-For
// and X-Real-IP headers before falling back to the remote address. Header-based
// detection trusts whatever source sets those headers (typically a proxy you
// control).
func ClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}

	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		if before, _, ok := strings.Cut(fwd, ","); ok {
			return strings.TrimSpace(before)
		}
		return strings.TrimSpace(fwd)
	}

	if realIP := r.Header.Get("X-Real-IP"); realIP != "" {
		return strings.TrimSpace(realIP)
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ClientIP returns the client's IP address by checking X-Forwarded-For and
// X-Real-IP headers before falling back to the remote address.
func (c *Ctx) ClientIP() string {
	return ClientIP(c.Request)
}

// Body reads and returns the complete raw request body as a byte slice.
// It is the caller's responsibility to interpret the bytes.
func (c *Ctx) Body() ([]byte, error) {
	if c.Request == nil || c.Request.Body == nil {
		return nil, nil
	}
	return io.ReadAll(c.Request.Body)
}

// Header returns the value of a request header by key.
// Returns an empty string if the header is not present.
//
// Example:
//
//	token := c.Header("Authorization")  // "Bearer <token>"
func (c *Ctx) Header(key string) string {
	if c.Request == nil {
		return ""
	}
	return c.Request.Header.Get(key)
}

// IsAjax returns true if the request was made via XMLHttpRequest (X-Requested-With header).
func (c *Ctx) IsAjax() bool {
	return c.Header("X-Requested-With") == "XMLHttpRequest"
}

// ContentType returns the MIME content type of the request body, stripped of
// any parameters (e.g. "application/json", "text/html; charset=utf-8" → "text/html").
func (c *Ctx) ContentType() string {
	ct := c.Header("Content-Type")
	if ct == "" {
		return ""
	}
	t, _, _ := mime.ParseMediaType(ct)
	return t
}
