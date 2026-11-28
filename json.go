package zen

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"maps"
	"net/http"
	"sync"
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

var responseBufferPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// maxPooledBufferCap mirrors encoding/json's pool hygiene: a single unusually
// large response should not keep its buffer alive indefinitely.
const maxPooledBufferCap = 64 << 10

func putResponseBuffer(buf *bytes.Buffer) {
	if buf.Cap() <= maxPooledBufferCap {
		responseBufferPool.Put(buf)
	}
}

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
	s.writer.Buffer = &s.buf
	s.ctx = Ctx{Response: &s.writer, Request: c.Request, engine: c.engine, state: c.state}
	return &s.ctx
}

func releaseResponseScratch(s *responseScratch) {
	s.ctx = Ctx{}
	clear(s.writer.header)
	responseScratchPool.Put(s)
}

// writeScratch serializes into a pooled scratch context, then copies any
// headers set by the serializer only after encoding succeeds.
func (c *Ctx) writeScratch(status int, contentType string, serialize func(*Ctx) error) error {
	scratch := responseScratchPool.Get().(*responseScratch)
	defer releaseResponseScratch(scratch)

	if err := serialize(scratch.reset(c)); err != nil {
		return err
	}
	maps.Copy(c.Response.Header(), scratch.writer.Header())
	return c.writeBytes(status, contentType, scratch.buf.Bytes())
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

// writeErrorJSON writes a simple error through the pooled JSON buffer. It
// skips the serializer interface for the common case where no Data is present.
func (c *Ctx) writeErrorJSON(status int, message string) error {
	buf := responseBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer putResponseBuffer(buf)

	buf.WriteString(`{"message":`)
	encoded, err := jsontext.AppendQuote(buf.AvailableBuffer(), message)
	if err != nil {
		return c.JSON(status, &HTTPError{Status: status, Message: message})
	}
	buf.Write(encoded)
	buf.WriteString("}")

	return c.writeBytes(status, contentTypeJSON, buf.Bytes())
}

type jsonSerializer struct{}

func (jsonSerializer) Serialize(c *Ctx, v any, indent string) error {
	if indent == "" {
		return json.MarshalWrite(c.Response, v)
	}

	return json.MarshalWrite(c.Response, v, jsontext.WithIndent(indent))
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
		buf := responseBufferPool.Get().(*bytes.Buffer)
		buf.Reset()
		defer putResponseBuffer(buf)

		var err error
		if indent == "" {
			err = json.MarshalWrite(buf, data)
		} else {
			err = json.MarshalWrite(buf, data, jsontext.WithIndent(indent))
		}
		if err != nil {
			return err
		}
		return c.writeBytes(status, contentTypeJSON, buf.Bytes())
	}

	return c.writeScratch(status, contentTypeJSON, func(tmp *Ctx) error {
		return serializer.Serialize(tmp, data, indent)
	})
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
