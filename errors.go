package zen

import (
	"errors"
	"net/http"
)

// HTTPError is the framework's single error type with an HTTP status.
// Handlers may return it directly; Engine writes it as JSON.
type HTTPError struct {
	Status  int    `json:"-"`
	Message string `json:"message"`
	Data    any    `json:"data,omitzero"`
}

// Error returns the error message.
func (e *HTTPError) Error() string { return e.Message }

// NewHTTPError returns the status-bearing error in err, or a 500 HTTPError.
// It returns nil when err is nil.
func NewHTTPError(err error) *HTTPError {
	if err == nil {
		return nil
	}

	if he, ok := errors.AsType[*HTTPError](err); ok {
		return he
	}

	return &HTTPError{Status: http.StatusInternalServerError, Message: err.Error()}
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
		return &HTTPError{
			Status:  http.StatusRequestEntityTooLarge,
			Message: http.StatusText(http.StatusRequestEntityTooLarge),
		}
	}

	return &HTTPError{Status: http.StatusBadRequest, Message: err.Error()}
}
