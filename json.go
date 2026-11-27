package zen

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"net/http"
	"sync"
	"unicode/utf8"
)

// responseScratch holds the buffer, temporary writer, and temporary context
// used by JSON and XML responses. Pooling the whole scratch avoids per-response
// allocations while keeping custom serializers isolated from the real writer.
type responseScratch struct {
	buf    bytes.Buffer
	writer bufferWriter
	ctx    Ctx
}

var responseScratchPool = sync.Pool{New: func() any {
	return &responseScratch{writer: bufferWriter{header: make(http.Header, 1)}}
}}

var jsonBufferPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// bufferWriter lets a custom serializer write to an in-memory buffer so
// encoding errors are detected before headers are sent.
type bufferWriter struct {
	*bytes.Buffer
	header http.Header
}

func (w *bufferWriter) Header() http.Header { return w.header }
func (w *bufferWriter) WriteHeader(int)     {}

func (s *responseScratch) reset(c *Ctx) *Ctx {
	s.buf.Reset()
	clear(s.writer.header)
	s.writer.Buffer = &s.buf
	s.ctx = Ctx{Response: &s.writer, Request: c.Request, engine: c.engine, state: c.state}
	return &s.ctx
}

// JSONSerializer is the interface for JSON encoding and decoding.
// Implementations handle serializing Go values to JSON for responses
// and deserializing JSON request bodies into Go values.
type JSONSerializer interface {
	// Serialize writes v to the response, optionally indented.
	Serialize(c *Ctx, v any, indent string) error
	// Deserialize decodes the request body into v.
	Deserialize(c *Ctx, v any) error
}

const jsonHex = "0123456789abcdef"

// writeJSONString writes a JSON string literal to buf. It follows the same
// defaults as the configured JSON serializer: minimal RFC 8785 escaping, no
// HTML/JS escaping, and replacement of invalid UTF-8.
func writeJSONString(buf *bytes.Buffer, s string) bool {
	buf.WriteByte('"')
	start := 0
	invalid := false

	for i := 0; i < len(s); {
		if c := s[i]; c < utf8.RuneSelf {
			switch c {
			case '"', '\\':
				buf.WriteString(s[start:i])
				buf.WriteByte('\\')
				buf.WriteByte(c)
				start = i + 1
			case '\b':
				buf.WriteString(s[start:i])
				buf.WriteString(`\b`)
				start = i + 1
			case '\f':
				buf.WriteString(s[start:i])
				buf.WriteString(`\f`)
				start = i + 1
			case '\n':
				buf.WriteString(s[start:i])
				buf.WriteString(`\n`)
				start = i + 1
			case '\r':
				buf.WriteString(s[start:i])
				buf.WriteString(`\r`)
				start = i + 1
			case '\t':
				buf.WriteString(s[start:i])
				buf.WriteString(`\t`)
				start = i + 1
			default:
				if c < 0x20 {
					buf.WriteString(s[start:i])
					buf.WriteString(`\u00`)
					buf.WriteByte(jsonHex[c>>4])
					buf.WriteByte(jsonHex[c&0xf])
					start = i + 1
				}
			}
			i++
			continue
		}

		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			invalid = true
			buf.WriteString(s[start:i])
			buf.WriteString(`\ufffd`)
			start = i + 1
		}
		i += size
	}

	buf.WriteString(s[start:])
	buf.WriteByte('"')
	return invalid
}

// writeErrorJSON writes a simple error through a pooled buffer. It skips the
// serializer interface for the common case where no Data is present.
func (c *Ctx) writeErrorJSON(status int, message string) error {
	scratch := responseScratchPool.Get().(*responseScratch)
	buf := &scratch.buf
	buf.Reset()
	buf.WriteString(`{"message":`)
	if writeJSONString(buf, message) {
		responseScratchPool.Put(scratch)
		return c.JSON(status, &HTTPError{Status: status, Message: message})
	}
	buf.WriteString("}")
	defer responseScratchPool.Put(scratch)

	return c.writeBytes(status, contentTypeJSON, buf.Bytes())
}

// writeFullError keeps the custom-serializer/error-data allocation off the
// default error path. It is not inlined so the HTTPError value does not escape
// from renderError when the fast path is taken.
//
//go:noinline
func (c *Ctx) writeFullError(status int, message string, data any) error {
	return c.JSON(status, &HTTPError{Status: status, Message: message, Data: data})
}

type jsonSerializer struct{}

func (jsonSerializer) Serialize(c *Ctx, v any, indent string) error {
	if indent == "" {
		return json.MarshalWrite(c.Response, v)
	}

	return json.MarshalWrite(c.Response, v, jsontext.Multiline(true), jsontext.WithIndent(indent))
}

func (jsonSerializer) Deserialize(c *Ctx, v any) error {
	if c.Request == nil || c.Request.Body == nil {
		return nil
	}

	return json.UnmarshalRead(c.Request.Body, v)
}

// JSON encodes data as JSON with strict encoding/json/v2 defaults.
func (c *Ctx) JSON(status int, data any) error {
	return c.writeJSON(status, data, "")
}

// JSONPretty encodes data as indented JSON.
func (c *Ctx) JSONPretty(status int, data any) error {
	return c.writeJSON(status, data, "  ")
}

// jsonSerializer returns the configured serializer and reports whether it is
// a custom implementation that may set headers.
func (c *Ctx) jsonSerializer() (JSONSerializer, bool) {
	if c.engine == nil || c.engine.JSONSerializer == nil {
		return jsonSerializer{}, false
	}
	if _, ok := c.engine.JSONSerializer.(jsonSerializer); ok {
		return c.engine.JSONSerializer, false
	}
	return c.engine.JSONSerializer, true
}

// writeJSON serializes before committing the status so encode errors can be
// returned to the caller instead of producing a partial 200 response.
func (c *Ctx) writeJSON(status int, data any, indent string) error {
	serializer, custom := c.jsonSerializer()
	if !custom {
		buf := jsonBufferPool.Get().(*bytes.Buffer)
		buf.Reset()
		defer jsonBufferPool.Put(buf)

		var err error
		if indent == "" {
			err = json.MarshalWrite(buf, data)
		} else {
			err = json.MarshalWrite(buf, data, jsontext.Multiline(true), jsontext.WithIndent(indent))
		}
		if err != nil {
			return err
		}
		return c.writeBytes(status, contentTypeJSON, buf.Bytes())
	}

	scratch := responseScratchPool.Get().(*responseScratch)
	defer responseScratchPool.Put(scratch)

	tmp := scratch.reset(c)
	if err := serializer.Serialize(tmp, data, indent); err != nil {
		return err
	}

	// Custom serializers may set headers (e.g. a vendor Content-Type).
	for k, values := range scratch.writer.Header() {
		c.Response.Header()[k] = values
	}

	return c.writeBytes(status, contentTypeJSON, scratch.buf.Bytes())
}

// BindJSON decodes the request body as JSON into dest.
func (c *Ctx) BindJSON(dest any) error {
	serializer := JSONSerializer(jsonSerializer{})
	if c.engine != nil && c.engine.JSONSerializer != nil {
		serializer = c.engine.JSONSerializer
	}

	if c.Request != nil {
		if err := serializer.Deserialize(c, dest); err != nil {
			return classifyBindError(err)
		}
	}

	if c.engine == nil {
		return nil
	}

	return classifyBindError(c.engine.Validate(dest))
}
