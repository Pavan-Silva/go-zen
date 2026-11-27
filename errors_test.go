package zen

import (
	"errors"
	"net/http"
	"testing"
)

func TestHTTPErrorConstructors(t *testing.T) {
	tests := []struct {
		name    string
		err     *HTTPError
		status  int
		message string
	}{
		{"BadRequest", BadRequest("bad input"), http.StatusBadRequest, "bad input"},
		{"NotFound", NotFound("missing"), http.StatusNotFound, "missing"},
		{"Unauthorized", Unauthorized("login"), http.StatusUnauthorized, "login"},
		{"Forbidden", Forbidden("denied"), http.StatusForbidden, "denied"},
		{"InternalServerError", InternalServerError("boom"), http.StatusInternalServerError, "boom"},
		{"RequestEntityTooLarge", RequestEntityTooLarge("too big"), http.StatusRequestEntityTooLarge, "too big"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err.Status != tc.status || tc.err.Message != tc.message || tc.err.Error() != tc.message {
				t.Fatalf("error = %+v, want status %d and message %q", tc.err, tc.status, tc.message)
			}
		})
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

	sentinel := RequestEntityTooLarge("limit")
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
