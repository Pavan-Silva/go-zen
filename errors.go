package zen

import (
	"errors"
	"net/http"
)

// HTTPError is the framework's status-bearing error type. Handlers may return
// it directly; Engine writes it as JSON.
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

// isBodyTooLarge reports whether err was caused by the configured request body limit.
func isBodyTooLarge(err error) bool {
	var tooLarge *http.MaxBytesError
	return errors.As(err, &tooLarge)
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
		return NewHTTPError(http.StatusRequestEntityTooLarge, http.StatusText(http.StatusRequestEntityTooLarge))
	}

	return NewHTTPError(http.StatusBadRequest, err.Error())
}
