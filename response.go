package zen

import (
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"unsafe"
)

// Response content types shared across the response methods.
const (
	contentTypeJSON = "application/json"
	contentTypeXML  = "application/xml"
	contentTypeHTML = "text/html; charset=utf-8"
	contentTypeText = "text/plain; charset=utf-8"
)

// Immutable header values shared by responses. Treating them as read-only
// avoids one slice allocation per response.
var (
	contentTypeJSONValue = []string{contentTypeJSON}
	contentTypeXMLValue  = []string{contentTypeXML}
	contentTypeHTMLValue = []string{contentTypeHTML}
	contentTypeTextValue = []string{contentTypeText}
)

// setContentType sets the Content-Type header only when absent.
func (c *Ctx) setContentType(ct string) {
	h := c.Response.Header()
	if _, exists := h["Content-Type"]; exists {
		return
	}
	switch ct {
	case contentTypeJSON:
		h["Content-Type"] = contentTypeJSONValue
	case contentTypeXML:
		h["Content-Type"] = contentTypeXMLValue
	case contentTypeHTML:
		h["Content-Type"] = contentTypeHTMLValue
	case contentTypeText:
		h["Content-Type"] = contentTypeTextValue
	default:
		h["Content-Type"] = []string{ct}
	}
}

// writeString writes s without allocating a []byte copy. Writers that support
// io.StringWriter take the native path; otherwise the string's bytes are
// exposed read-only for the duration of the Write call.
func writeString(w io.Writer, s string) (int, error) {
	if sw, ok := w.(io.StringWriter); ok {
		return sw.WriteString(s)
	}
	if s == "" {
		return 0, nil
	}
	return w.Write(unsafe.Slice(unsafe.StringData(s), len(s)))
}

// writeResponse commits the content type and status, then writes the body.
func (c *Ctx) writeResponse(status int, contentType string, write func() error) error {
	c.setContentType(contentType)
	c.markCommitted()
	c.Response.WriteHeader(status)
	return write()
}

// HTML writes an HTML string directly to the response with the given HTTP status.
func (c *Ctx) HTML(status int, html string) error {
	return c.writeResponse(status, contentTypeHTML, func() error {
		_, err := writeString(c.Response, html)
		return err
	})
}

// String writes a plain text string directly to the response with the given HTTP status.
func (c *Ctx) String(status int, text string) error {
	return c.writeResponse(status, contentTypeText, func() error {
		_, err := writeString(c.Response, text)
		return err
	})
}

// Status writes a response header with no body and the given HTTP status.
func (c *Ctx) Status(status int) error {
	c.markCommitted()
	c.Response.WriteHeader(status)
	return nil
}

// Redirect sends an HTTP redirect to the specified location.
func (c *Ctx) Redirect(status int, location string) error {
	c.markCommitted()
	http.Redirect(c.Response, c.Request, location, status)
	return nil
}

// File sends the requested file as the HTTP response body.
func (c *Ctx) File(filePath string) error {
	c.markCommitted()
	http.ServeFile(c.Response, c.Request, filePath)
	return nil
}

// Attachment sends the requested file as a downloadable attachment.
func (c *Ctx) Attachment(filePath, attachmentName string) error {
	if attachmentName == "" {
		attachmentName = filepath.Base(filePath)
	}
	c.Response.Header().Set("Content-Disposition", `attachment; filename="`+url.PathEscape(attachmentName)+`"`)
	c.markCommitted()
	http.ServeFile(c.Response, c.Request, filePath)
	return nil
}

// Inline sends the requested file to be displayed inline by the browser.
func (c *Ctx) Inline(filePath string) error {
	c.Response.Header().Set("Content-Disposition", "inline")
	c.markCommitted()
	http.ServeFile(c.Response, c.Request, filePath)
	return nil
}

// Blob writes a byte slice as the response body with the given content type.
func (c *Ctx) Blob(status int, contentType string, data []byte) error {
	return c.writeResponse(status, contentType, func() error {
		_, err := c.Response.Write(data)
		return err
	})
}

// Stream copies data from an io.Reader to the response body with the given content type.
func (c *Ctx) Stream(status int, contentType string, body io.Reader) error {
	return c.writeResponse(status, contentType, func() error {
		_, err := io.Copy(c.Response, body)
		return err
	})
}

// Error writes a plain text error message to the response with the given HTTP status.
func (c *Ctx) Error(status int, message string) error {
	c.markCommitted()
	http.Error(c.Response, message, status)
	return nil
}
