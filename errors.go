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
	var he *HTTPError
	if errors.As(err, &he) {
		return he
	}
	return &HTTPError{Status: http.StatusInternalServerError, Message: err.Error()}
}

// BadRequest returns a 400 HTTPError.
func BadRequest(message string) *HTTPError {
	return &HTTPError{Status: http.StatusBadRequest, Message: message}
}

// NotFound returns a 404 HTTPError.
func NotFound(message string) *HTTPError {
	return &HTTPError{Status: http.StatusNotFound, Message: message}
}

// Unauthorized returns a 401 HTTPError.
func Unauthorized(message string) *HTTPError {
	return &HTTPError{Status: http.StatusUnauthorized, Message: message}
}

// Forbidden returns a 403 HTTPError.
func Forbidden(message string) *HTTPError {
	return &HTTPError{Status: http.StatusForbidden, Message: message}
}
