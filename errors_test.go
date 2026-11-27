package zen

import (
	"errors"
	"net/http"
	"testing"
)

func TestHTTPError(t *testing.T) {
	err := &HTTPError{Status: http.StatusBadRequest, Message: "bad input"}
	if err.Status != http.StatusBadRequest || err.Message != "bad input" || err.Error() != "bad input" {
		t.Fatalf("error = %+v, want status %d and message %q", err, http.StatusBadRequest, "bad input")
	}
}

func TestNewHTTPError(t *testing.T) {
	if err := NewHTTPError(nil); err != nil {
		t.Fatalf("NewHTTPError(nil) = %v, want nil", err)
	}

	got := NewHTTPError(errors.New("plain failure"))
	if got.Status != http.StatusInternalServerError || got.Message != "plain failure" {
		t.Fatalf("NewHTTPError = %+v, want a 500 with the original message", got)
	}

	sentinel := &HTTPError{Status: http.StatusRequestEntityTooLarge, Message: "limit"}
	if got := NewHTTPError(sentinel); got != sentinel {
		t.Fatalf("NewHTTPError = %v, want the original status-bearing error", got)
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
