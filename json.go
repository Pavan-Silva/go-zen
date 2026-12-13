package zen

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"io"
)

// JSONSerializer is the interface for JSON encoding and decoding.
// Implementations only convert between bytes and Go values; Zen owns the
// response headers and status.
type JSONSerializer interface {
	// Serialize returns the JSON encoding of v, optionally indented.
	Serialize(v any, indent string) ([]byte, error)
	// Deserialize decodes JSON from r into v.
	Deserialize(r io.Reader, v any) error
}

type jsonSerializer struct{}

func (jsonSerializer) Serialize(v any, indent string) ([]byte, error) {
	if indent == "" {
		return json.Marshal(v)
	}

	return json.Marshal(v, jsontext.WithIndent(indent))
}

func (jsonSerializer) Deserialize(r io.Reader, v any) error {
	if r == nil {
		return nil
	}

	return json.UnmarshalRead(r, v)
}

// JSON encodes data through the configured JSON serializer. The default uses
// strict encoding/json/v2 defaults.
func (c *Ctx) JSON(status int, data any) error {
	return c.writeJSON(status, data, "")
}

// JSONPretty encodes data as indented JSON through the configured serializer.
func (c *Ctx) JSONPretty(status int, data any) error {
	return c.writeJSON(status, data, "  ")
}

// jsonSerializer returns the configured serializer and reports whether it is
// a custom implementation. The default implementation keeps the pooled fast
// path in writeJSON.
func (c *Ctx) jsonSerializer() (JSONSerializer, bool) {
	if c.engine == nil || c.engine.JSONSerializer == nil {
		return jsonSerializer{}, false
	}
	if _, ok := c.engine.JSONSerializer.(jsonSerializer); ok {
		return c.engine.JSONSerializer, false
	}
	return c.engine.JSONSerializer, true
}

func (c *Ctx) jsonContentType() string {
	if c.engine != nil && c.engine.JSONContentType != "" {
		return c.engine.JSONContentType
	}
	return contentTypeJSON
}

// writeJSON serializes before committing the status so encode errors can be
// returned to the caller instead of producing a partial 200 response.
func (c *Ctx) writeJSON(status int, data any, indent string) error {
	return c.writeJSONWithContentType(status, data, indent, c.jsonContentType())
}

// writeJSONWithContentType is writeJSON with an explicit content type. It is
// shared by success responses and problem details.
func (c *Ctx) writeJSONWithContentType(status int, data any, indent, contentType string) error {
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
		return c.writeBytes(status, contentType, buf.Bytes())
	}

	body, err := serializer.Serialize(data, indent)
	if err != nil {
		return err
	}
	return c.writeBytes(status, contentType, body)
}

// BindJSON decodes the request body as JSON into dest and then runs the
// configured validator. If Request is nil, decoding is skipped; validation
// still runs when an engine is configured. Custom deserializers must treat a
// nil reader as an empty body.
func (c *Ctx) BindJSON(dest any) error {
	serializer, _ := c.jsonSerializer()

	if c.Request != nil {
		if err := serializer.Deserialize(c.Request.Body, dest); err != nil {
			return classifyBindError(err)
		}
	}

	if c.engine == nil {
		return nil
	}

	return classifyBindError(c.engine.Validate(dest))
}
