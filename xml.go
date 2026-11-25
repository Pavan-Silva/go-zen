package zen

import "encoding/xml"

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
	if c.Request.Body == nil {
		return nil
	}
	return xml.NewDecoder(c.Request.Body).Decode(v)
}

// XML encodes data as XML and writes it to the response with the given HTTP status code.
func (c *Ctx) XML(status int, data any) error {
	return c.writeResponse(status, contentTypeXML, func() error {
		return c.engine.XMLSerializer.Serialize(c, data)
	})
}

// BindXML decodes the request body as XML into dest.
func (c *Ctx) BindXML(dest any) error {
	if err := c.engine.XMLSerializer.Deserialize(c, dest); err != nil {
		return err
	}
	return c.engine.validateIfEnabled(dest)
}
