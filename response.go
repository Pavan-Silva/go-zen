package zen

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"sync"
	"unsafe"
)

// Response content types shared across the response methods.
const (
	contentTypeJSON = "application/json"
	contentTypeXML  = "application/xml"
	contentTypeHTML = "text/html; charset=utf-8"
	contentTypeText = "text/plain; charset=utf-8"
)

// responseBufferPool is shared by the default JSON and XML encoders.
var responseBufferPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// maxPooledBufferCap mirrors encoding/json's pool hygiene: a single unusually
// large response should not keep its buffer alive indefinitely.
const maxPooledBufferCap = 64 << 10

func putResponseBuffer(buf *bytes.Buffer) {
	if buf.Cap() <= maxPooledBufferCap {
		responseBufferPool.Put(buf)
	}
}

// unsafeBytes exposes s as a read-only byte slice for the duration of a Write.
// Writers must not modify or retain the returned slice, as required by io.Writer.
func unsafeBytes(s string) []byte {
	if s == "" {
		return nil
	}
	return unsafe.Slice(unsafe.StringData(s), len(s))
}

// commitResponse sets the default content type, then commits the status.
// Header.Set stores a fresh value slice so callers can never mutate a shared
// response header value.
func (c *Ctx) commitResponse(status int, contentType string) {
	h := c.Response.Header()
	if _, exists := h["Content-Type"]; !exists {
		h.Set("Content-Type", contentType)
	}
	c.markCommitted()
	c.Response.WriteHeader(status)
}

// writeBytes commits the content type and status, then writes a buffered body.
func (c *Ctx) writeBytes(status int, contentType string, body []byte) error {
	c.commitResponse(status, contentType)
	_, err := c.Response.Write(body)
	return err
}

// HTML writes an HTML string directly to the response with the given HTTP status.
func (c *Ctx) HTML(status int, html string) error {
	return c.Blob(status, contentTypeHTML, unsafeBytes(html))
}

// String writes a plain text string directly to the response with the given HTTP status.
func (c *Ctx) String(status int, text string) error {
	return c.Blob(status, contentTypeText, unsafeBytes(text))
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
	c.commitResponse(status, contentType)
	_, err := c.Response.Write(data)
	return err
}

// Stream copies data from an io.Reader to the response body with the given content type.
func (c *Ctx) Stream(status int, contentType string, body io.Reader) error {
	c.commitResponse(status, contentType)
	_, err := io.Copy(c.Response, body)
	return err
}

// Error writes a plain text error message to the response with the given HTTP status.
func (c *Ctx) Error(status int, message string) error {
	c.markCommitted()
	http.Error(c.Response, message, status)
	return nil
}
