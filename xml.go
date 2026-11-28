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

// XML encodes data as XML and writes it to the response with the given HTTP status code.
func (c *Ctx) XML(status int, data any) error {
	var custom XMLSerializer
	if c.engine != nil && c.engine.XMLSerializer != nil {
		if _, ok := c.engine.XMLSerializer.(xmlSerializer); !ok {
			custom = c.engine.XMLSerializer
		}
	}

	contentType := c.xmlContentType()
	if custom == nil {
		buf := responseBufferPool.Get().(*bytes.Buffer)
		buf.Reset()
		defer putResponseBuffer(buf)

		if err := xml.NewEncoder(buf).Encode(data); err != nil {
			return err
		}
		return c.writeBytes(status, contentType, buf.Bytes())
	}

	body, err := custom.Serialize(data)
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

// BindXML decodes the request body as XML into dest.
func (c *Ctx) BindXML(dest any) error {
	serializer := XMLSerializer(xmlSerializer{})
	if c.engine != nil && c.engine.XMLSerializer != nil {
		serializer = c.engine.XMLSerializer
	}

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
