package zen

import (
	"bytes"
	"encoding/xml"
	"io"
)

// XMLSerializer is the interface for XML encoding and decoding.
// Implementations only convert between bytes and Go values; Zen owns the
// response headers and status.
type XMLSerializer interface {
	// Serialize returns the XML encoding of v.
	Serialize(v any) ([]byte, error)
	// Deserialize decodes XML from r into v.
	Deserialize(r io.Reader, v any) error
}

type xmlSerializer struct{}

func (xmlSerializer) Serialize(v any) ([]byte, error) {
	return xml.Marshal(v)
}

func (xmlSerializer) Deserialize(r io.Reader, v any) error {
	if r == nil {
		return nil
	}

	return xml.NewDecoder(r).Decode(v)
}

// xmlSerializer returns the configured serializer and reports whether it is a
// custom implementation. The default implementation keeps the pooled fast path
// in XML.
func (c *Ctx) xmlSerializer() (XMLSerializer, bool) {
	if c.engine == nil || c.engine.XMLSerializer == nil {
		return xmlSerializer{}, false
	}
	if _, ok := c.engine.XMLSerializer.(xmlSerializer); ok {
		return c.engine.XMLSerializer, false
	}
	return c.engine.XMLSerializer, true
}

// XML encodes data through the configured XML serializer and writes it to the
// response with the given HTTP status code. The default uses encoding/xml.
func (c *Ctx) XML(status int, data any) error {
	serializer, custom := c.xmlSerializer()
	contentType := c.xmlContentType()
	if !custom {
		buf := responseBufferPool.Get().(*bytes.Buffer)
		buf.Reset()
		defer putResponseBuffer(buf)

		if err := xml.NewEncoder(buf).Encode(data); err != nil {
			return err
		}
		return c.writeBytes(status, contentType, buf.Bytes())
	}

	body, err := serializer.Serialize(data)
	if err != nil {
		return err
	}
	return c.writeBytes(status, contentType, body)
}

func (c *Ctx) xmlContentType() string {
	if c.engine != nil && c.engine.XMLContentType != "" {
		return c.engine.XMLContentType
	}
	return contentTypeXML
}

// BindXML decodes the request body as XML into dest and then runs the
// configured validator. If Request is nil, decoding is skipped; validation
// still runs when an engine is configured. Custom deserializers must treat a
// nil reader as an empty body.
func (c *Ctx) BindXML(dest any) error {
	serializer, _ := c.xmlSerializer()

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
