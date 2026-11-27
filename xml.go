package zen

import (
	"bytes"
	"encoding/xml"
)

// XMLSerializer is the interface for XML encoding and decoding.
// Implementations handle serializing Go values to XML for responses
// and deserializing XML request bodies into Go values.
type XMLSerializer interface {
	// Serialize writes v to the response.
	Serialize(c *Ctx, v any) error
	// Deserialize decodes the request body into v.
	Deserialize(c *Ctx, v any) error
}

type xmlSerializer struct{}

func (xmlSerializer) Serialize(c *Ctx, v any) error {
	return xml.NewEncoder(c.Response).Encode(v)
}

func (xmlSerializer) Deserialize(c *Ctx, v any) error {
	if c.Request == nil || c.Request.Body == nil {
		return nil
	}

	return xml.NewDecoder(c.Request.Body).Decode(v)
}

// XML encodes data as XML and writes it to the response with the given HTTP status code.
func (c *Ctx) XML(status int, data any) error {
	serializer := XMLSerializer(xmlSerializer{})
	if c.engine != nil && c.engine.XMLSerializer != nil {
		serializer = c.engine.XMLSerializer
	}

	buf := jsonBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer jsonBufferPool.Put(buf)

	tmp := &Ctx{Response: newBufferWriter(buf), Request: c.Request, engine: c.engine}
	if err := serializer.Serialize(tmp, data); err != nil {
		return err
	}

	// Custom serializers may set headers before writing the body.
	for k, values := range tmp.Response.Header() {
		c.Response.Header()[k] = values
	}

	return c.writeResponse(status, contentTypeXML, func() error {
		_, err := c.Response.Write(buf.Bytes())
		return err
	})
}

// BindXML decodes the request body as XML into dest.
func (c *Ctx) BindXML(dest any) error {
	serializer := XMLSerializer(xmlSerializer{})
	if c.engine != nil && c.engine.XMLSerializer != nil {
		serializer = c.engine.XMLSerializer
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
