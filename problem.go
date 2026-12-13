package zen

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"strconv"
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

// writeProblem writes status and p as problem details. The pooled fast path
// handles the common case without extensions and a default serializer.
func (c *Ctx) writeProblem(status int, p ProblemDetails) error {
	if p.Data == nil && len(p.Errors) == 0 {
		if _, custom := c.jsonSerializer(); !custom {
			return c.writeProblemFast(status, p)
		}
	}
	return c.writeJSONWithContentType(status, p, "", c.problemContentType())
}

// writeProblemFast writes the fixed problem members through the pooled buffer.
// It falls back to the serializer if quoting fails, for example on invalid
// UTF-8 that the default encoder would otherwise replace.
func (c *Ctx) writeProblemFast(status int, p ProblemDetails) error {
	buf := responseBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer putResponseBuffer(buf)

	if !appendProblem(buf, p) {
		return c.writeJSONWithContentType(status, p, "", c.problemContentType())
	}
	return c.writeBytes(status, c.problemContentType(), buf.Bytes())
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
