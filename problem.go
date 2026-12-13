package zen

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ContentTypeProblem is the media type for RFC 9457 problem details.
const ContentTypeProblem = "application/problem+json"

const problemTypeDefault = "about:blank"

// ProblemDetails is the RFC 9457 problem details response body. Engine renders
// handler and engine-level errors as this type unless ErrorHandler is set.
type ProblemDetails struct {
	Type     string       `json:"type"`
	Title    string       `json:"title"`
	Status   int          `json:"status"`
	Detail   string       `json:"detail,omitempty"`
	Instance string       `json:"instance,omitempty"`
	Data     any          `json:"data,omitempty"`
	Errors   []FieldError `json:"errors,omitempty"`
}

// FieldError describes one failed validation rule.
type FieldError struct {
	Field   string `json:"field"`
	Tag     string `json:"tag"`
	Param   string `json:"param,omitempty"`
	Message string `json:"message"`
}

// titleForStatus returns the standard status text, or a stable fallback for
// non-standard status codes.
func titleForStatus(status int) string {
	if title := http.StatusText(status); title != "" {
		return title
	}
	return fmt.Sprintf("HTTP %d", status)
}

// problemContentType returns the configured problem media type.
func (c *Ctx) problemContentType() string {
	if c.engine != nil && c.engine.ProblemContentType != "" {
		return c.engine.ProblemContentType
	}
	return ContentTypeProblem
}

// sanitizeUTF8 returns value unchanged when it is already valid UTF-8, which is
// the common case, and otherwise replaces the invalid bytes.
func sanitizeUTF8(value string) string {
	if utf8.ValidString(value) {
		return value
	}
	return strings.ToValidUTF8(value, "\uFFFD")
}

// sanitizeProblem replaces invalid UTF-8 in the text members. Request paths and
// caller-supplied messages can contain raw bytes the strict default serializer
// rejects; replacing them keeps the error response visible instead of failing.
func sanitizeProblem(p ProblemDetails) ProblemDetails {
	p.Type = sanitizeUTF8(p.Type)
	p.Title = sanitizeUTF8(p.Title)
	p.Detail = sanitizeUTF8(p.Detail)
	p.Instance = sanitizeUTF8(p.Instance)
	if len(p.Errors) > 0 {
		// Copy before editing so a reusable *HTTPError is never mutated.
		errors := make([]FieldError, len(p.Errors))
		for i, fe := range p.Errors {
			fe.Field = sanitizeUTF8(fe.Field)
			fe.Tag = sanitizeUTF8(fe.Tag)
			fe.Param = sanitizeUTF8(fe.Param)
			fe.Message = sanitizeUTF8(fe.Message)
			errors[i] = fe
		}
		p.Errors = errors
	}
	return p
}

// writeProblem writes p as problem details, using p.Status for the wire status
// and body so the two can never diverge. The pooled fast path handles the common
// case without extensions and a default serializer. Invalid UTF-8 is only
// sanitized when encoding fails, so valid errors pay nothing extra.
func (c *Ctx) writeProblem(p ProblemDetails) error {
	if p.Data == nil && len(p.Errors) == 0 {
		if _, custom := c.jsonSerializer(); !custom {
			return c.writeProblemFast(p)
		}
	}
	err := c.writeJSONWithContentType(p.Status, p, "", c.problemContentType())
	if err == nil {
		return nil
	}
	p = sanitizeProblem(p)
	return c.writeJSONWithContentType(p.Status, p, "", c.problemContentType())
}

// writeProblemFallback writes a minimal problem body that bypasses the configured
// serializer. It is the last resort when both the fast path and the serializer
// fail, so a client never receives an empty response.
func (c *Ctx) writeProblemFallback(p ProblemDetails) {
	buf := responseBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer putResponseBuffer(buf)

	p.Data, p.Errors = nil, nil
	p = sanitizeProblem(p)
	if !appendProblem(buf, p) {
		p.Status = http.StatusInternalServerError
		buf.Reset()
		buf.WriteString(`{"type":"about:blank","title":"Internal Server Error","status":500}`)
	}
	_ = c.writeBytes(p.Status, c.problemContentType(), buf.Bytes())
}

// writeProblemFast writes the fixed problem members through the pooled buffer.
// If quoting fails, it retries with invalid UTF-8 sanitized and finally falls
// back to the serializer.
func (c *Ctx) writeProblemFast(p ProblemDetails) error {
	buf := responseBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer putResponseBuffer(buf)

	if !appendProblem(buf, p) {
		buf.Reset()
		p = sanitizeProblem(p)
		if !appendProblem(buf, p) {
			return c.writeJSONWithContentType(p.Status, p, "", c.problemContentType())
		}
	}
	return c.writeBytes(p.Status, c.problemContentType(), buf.Bytes())
}

// appendProblem appends p to buf in ProblemDetails field order. It reports
// false when a string cannot be quoted, leaving the caller to fall back.
func appendProblem(buf *bytes.Buffer, p ProblemDetails) bool {
	buf.WriteString(`{"type":`)
	if !appendProblemString(buf, p.Type) {
		return false
	}
	buf.WriteString(`,"title":`)
	if !appendProblemString(buf, p.Title) {
		return false
	}
	buf.WriteString(`,"status":`)
	buf.WriteString(strconv.Itoa(p.Status))
	if p.Detail != "" {
		buf.WriteString(`,"detail":`)
		if !appendProblemString(buf, p.Detail) {
			return false
		}
	}
	if p.Instance != "" {
		buf.WriteString(`,"instance":`)
		if !appendProblemString(buf, p.Instance) {
			return false
		}
	}
	buf.WriteByte('}')
	return true
}

func appendProblemString(buf *bytes.Buffer, value string) bool {
	encoded, err := jsontext.AppendQuote(buf.AvailableBuffer(), value)
	if err != nil {
		return false
	}
	buf.Write(encoded)
	return true
}
