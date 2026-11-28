package zen

import (
	"errors"
	"net/http"
)

// HTTPError is the framework's status-bearing error type. Handlers may return
// it directly; Engine renders it through the configured JSON serializer and
// content type unless ErrorHandler is set.
type HTTPError struct {
	Status  int    `json:"-"`
	Message string `json:"message"`
	Data    any    `json:"data,omitzero"`
}

// Error returns the error message.
func (e *HTTPError) Error() string { return e.Message }

// NewHTTPError returns a status-bearing error for status and message. Use a
// struct literal when Data is also needed.
func NewHTTPError(status int, message string) *HTTPError {
	return &HTTPError{Status: status, Message: message}
}

func entityTooLargeError() *HTTPError {
	return NewHTTPError(http.StatusRequestEntityTooLarge, http.StatusText(http.StatusRequestEntityTooLarge))
}

// isBodyTooLarge reports whether err was caused by the configured request body limit.
func isBodyTooLarge(err error) bool {
	var tooLarge *http.MaxBytesError
	return errors.As(err, &tooLarge)
}

// writeError writes an error response through the JSON fast path when no Data
// or custom serializer is involved.
func (c *Ctx) writeError(status int, message string, data any) error {
	if data == nil {
		if _, custom := c.jsonSerializer(); !custom {
			return c.writeErrorJSON(status, message)
		}
	}
	return c.JSON(status, &HTTPError{Status: status, Message: message, Data: data})
}

// classifyBindError preserves status-bearing errors, maps body-limit failures
// to 413, and treats all other decode/validation failures as bad requests.
func classifyBindError(err error) error {
	if err == nil {
		return nil
	}

	if httpErr, ok := errors.AsType[*HTTPError](err); ok {
		return httpErr
	}

	if isBodyTooLarge(err) {
		return entityTooLargeError()
	}

	return NewHTTPError(http.StatusBadRequest, err.Error())
}
