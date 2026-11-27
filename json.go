package zen

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"net/http"
	"sync"
)

var jsonBufferPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// bufferWriter lets a custom serializer write to an in-memory buffer so
// encoding errors are detected before headers are sent.
type bufferWriter struct {
	*bytes.Buffer
	header http.Header
}

func newBufferWriter(buf *bytes.Buffer) *bufferWriter {
	return &bufferWriter{Buffer: buf, header: make(http.Header, 1)}
}

func (w *bufferWriter) Header() http.Header { return w.header }
func (w *bufferWriter) WriteHeader(int)     {}

// JSONSerializer is the interface for JSON encoding and decoding.
// Implementations handle serializing Go values to JSON for responses
// and deserializing JSON request bodies into Go values.
type JSONSerializer interface {
	// Serialize writes v to the response, optionally indented.
	Serialize(c *Ctx, v any, indent string) error
	// Deserialize decodes the request body into v.
	Deserialize(c *Ctx, v any) error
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

// writeJSON serializes before committing the status so encode errors can be
// returned to the caller instead of producing a partial 200 response.
func (c *Ctx) writeJSON(status int, data any, indent string) error {
	serializer := JSONSerializer(jsonSerializer{})
	if c.engine != nil && c.engine.JSONSerializer != nil {
		serializer = c.engine.JSONSerializer
	}

	buf := jsonBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer jsonBufferPool.Put(buf)

	tmp := &Ctx{Response: newBufferWriter(buf), Request: c.Request, engine: c.engine}
	if err := serializer.Serialize(tmp, data, indent); err != nil {
		return err
	}

	// Custom serializers may set headers (e.g. a vendor Content-Type).
	for k, values := range tmp.Response.Header() {
		c.Response.Header()[k] = values
	}

	return c.writeResponse(status, contentTypeJSON, func() error {
		_, err := c.Response.Write(buf.Bytes())
		return err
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

	return classifyBindError(c.engine.validateIfEnabled(dest))
}
