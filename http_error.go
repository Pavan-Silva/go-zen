package zen

import (
	"errors"
	"net/http"

	"github.com/go-playground/validator/v10"
)

// HTTPError is the framework's status-bearing error type. Handlers may return
// it directly; Engine renders it as RFC 9457 problem details unless
// ErrorHandler is set.
type HTTPError struct {
	Status  int    `json:"-"`
	Message string `json:"message"`
	Data    any    `json:"data,omitzero"`

	// Type and Title override the corresponding problem-details members.
	Type  string `json:"-"`
	Title string `json:"-"`
	// Errors carries structured field errors for validation failures.
	Errors []FieldError `json:"-"`
}

// Error returns the error message, or an empty string for a nil receiver.
func (e *HTTPError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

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

// classifyBindError preserves status-bearing errors, maps body-limit failures
// to 413, and treats all other decode/validation failures as bad requests.
func classifyBindError(err error) error {
	if err == nil {
		return nil
	}

	if httpErr, ok := errors.AsType[*HTTPError](err); ok && httpErr != nil {
		return httpErr
	}

	if isBodyTooLarge(err) {
		return entityTooLargeError()
	}

	if validationErrs, ok := errors.AsType[validator.ValidationErrors](err); ok {
		fields := make([]FieldError, len(validationErrs))
		for i, fe := range validationErrs {
			fields[i] = FieldError{
				Field:   fe.Field(),
				Tag:     fe.Tag(),
				Param:   fe.Param(),
				Message: validationMessage(fe),
			}
		}
		return &HTTPError{
			Status:  http.StatusBadRequest,
			Title:   "Validation Failed",
			Message: "Request validation failed",
			Errors:  fields,
		}
	}

	return NewHTTPError(http.StatusBadRequest, err.Error())
}
