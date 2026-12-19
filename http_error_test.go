package zen

import (
	"errors"
	"net/http"
	"testing"
)

func TestNewHTTPError(t *testing.T) {
	err := NewHTTPError(http.StatusBadRequest, "bad input")
	if err.Status != http.StatusBadRequest || err.Message != "bad input" || err.Error() != "bad input" {
		t.Fatalf("error = %+v, want status %d and message %q", err, http.StatusBadRequest, "bad input")
	}

	var as *HTTPError
	if !errors.As(err, &as) || as != err {
		t.Fatal("NewHTTPError did not return a status-bearing *HTTPError")
	}
}

func TestClassifyBindError_TooLarge(t *testing.T) {
	got, ok := classifyBindError(&http.MaxBytesError{Limit: 4}).(*HTTPError)
	if !ok {
		t.Fatal("classifyBindError did not return an *HTTPError")
	}
	if got.Status != http.StatusRequestEntityTooLarge || got.Message != http.StatusText(http.StatusRequestEntityTooLarge) {
		t.Fatalf("classifyBindError = %+v, want a 413 with the standard message", got)
	}
}

func TestClassifyBindError_Validation(t *testing.T) {
	err := New(":0").Validate(&struct {
		Name string `validate:"required"`
	}{})
	got, ok := classifyBindError(err).(*HTTPError)
	if !ok {
		t.Fatal("classifyBindError did not return an *HTTPError")
	}
	if got.Status != http.StatusBadRequest || len(got.Errors) != 1 {
		t.Fatalf("classifyBindError = %+v, want a 400 with one field error", got)
	}
}

func TestHTTPError_NilReceiverError(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("nil HTTPError.Error() panicked: %v", r)
		}
	}()
	var err *HTTPError
	if got := err.Error(); got != "" {
		t.Fatalf("nil HTTPError.Error() = %q, want empty", got)
	}
}

func TestClassifyBindError_TypedNilHTTPError(t *testing.T) {
	var typedNil *HTTPError
	got, ok := classifyBindError(typedNil).(*HTTPError)
	if !ok || got == nil {
		t.Fatalf("classifyBindError(typed nil) = %#v, want non-nil *HTTPError", got)
	}
	if got.Status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", got.Status)
	}
}
