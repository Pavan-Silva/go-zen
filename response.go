package zen

import (
	"io"
	"net/http"
	"net/url"
	"path/filepath"
)

// Response content types shared across the response methods.
const (
	contentTypeJSON = "application/json"
	contentTypeXML  = "application/xml"
	contentTypeHTML = "text/html; charset=utf-8"
	contentTypeText = "text/plain; charset=utf-8"
)

// setContentType sets the Content-Type header only when absent.
func (c *Ctx) setContentType(ct string) {
	h := c.Response.Header()
	if _, exists := h["Content-Type"]; !exists {
		h["Content-Type"] = []string{ct}
	}
}

// writeResponse commits the content type and status, then writes the body.
func (c *Ctx) writeResponse(status int, contentType string, write func() error) error {
	c.setContentType(contentType)
	c.Response.WriteHeader(status)
	return write()
}

// HTML writes an HTML string directly to the response with the given HTTP status.
func (c *Ctx) HTML(status int, html string) error {
	return c.writeResponse(status, contentTypeHTML, func() error {
		_, err := io.WriteString(c.Response, html)
		return err
	})
}

// String writes a plain text string directly to the response with the given HTTP status.
func (c *Ctx) String(status int, text string) error {
	return c.writeResponse(status, contentTypeText, func() error {
		_, err := io.WriteString(c.Response, text)
		return err
	})
}

// Status writes a response header with no body and the given HTTP status.
func (c *Ctx) Status(status int) error {
	c.Response.WriteHeader(status)
	return nil
}

// Redirect sends an HTTP redirect to the specified location.
func (c *Ctx) Redirect(status int, location string) error {
	http.Redirect(c.Response, c.Request, location, status)
	return nil
}

// File sends the requested file as the HTTP response body.
func (c *Ctx) File(filePath string) error {
	http.ServeFile(c.Response, c.Request, filePath)
	return nil
}

// Attachment sends the requested file as a downloadable attachment.
func (c *Ctx) Attachment(filePath, attachmentName string) error {
	if attachmentName == "" {
		attachmentName = filepath.Base(filePath)
	}
	c.Response.Header().Set("Content-Disposition", `attachment; filename="`+url.PathEscape(attachmentName)+`"`)
	http.ServeFile(c.Response, c.Request, filePath)
	return nil
}

// Inline sends the requested file to be displayed inline by the browser.
func (c *Ctx) Inline(filePath string) error {
	c.Response.Header().Set("Content-Disposition", "inline")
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
	c.setContentType(contentType)
	c.Response.WriteHeader(status)
	_, err := io.Copy(c.Response, body)
	return err
}

// Error writes a plain text error message to the response with the given HTTP status.
func (c *Ctx) Error(status int, message string) error {
	http.Error(c.Response, message, status)
	return nil
}
