package zen

import (
	"bytes"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// SkipFunc decides whether a request should bypass middleware (auth, RBAC, etc.).
// It receives the current request and returns true for routes to skip.
type SkipFunc func(*http.Request) bool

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
	return rawQueryParam(c.Request.URL.RawQuery, key)
}

// rawQueryParam returns the first value for key without building a url.Values
// map. It matches URL.Query().Get: first match wins, '+' decodes to space,
// percent escapes are decoded, segments containing ';' are skipped, and pairs
// with invalid escapes are skipped. Since it never allocates a map, it is not
// subject to URL.Query's limit on the number of query parameters.
func rawQueryParam(query, key string) string {
	for query != "" {
		var segment string
		segment, query, _ = strings.Cut(query, "&")
		if segment == "" || strings.Contains(segment, ";") {
			continue
		}

		rawKey, rawValue, _ := strings.Cut(segment, "=")
		if strings.ContainsAny(rawKey, "+%") {
			decoded, err := url.QueryUnescape(rawKey)
			if err != nil || decoded != key {
				continue
			}
		} else if rawKey != key {
			continue
		}

		if !strings.ContainsAny(rawValue, "+%") {
			return rawValue
		}
		value, err := url.QueryUnescape(rawValue)
		if err == nil {
			return value
		}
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

// QueryParams returns all query parameters from the request URL as a map. Each
// key maps to a slice of values (e.g. ?a=1&a=2 -> {"a": ["1", "2"]}). The map is
// freshly parsed on every call, so callers may mutate it freely.
func (c *Ctx) QueryParams() map[string][]string {
	if c.Request == nil || c.Request.URL == nil {
		return nil
	}
	return c.Request.URL.Query()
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
// The body is restored after reading, so later reads and binders see the same
// bytes. It is the caller's responsibility to interpret the bytes.
func (c *Ctx) Body() ([]byte, error) {
	if c.Request == nil || c.Request.Body == nil {
		return nil, nil
	}
	data, err := io.ReadAll(c.Request.Body)
	c.Request.Body = io.NopCloser(bytes.NewReader(data))
	return data, err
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
