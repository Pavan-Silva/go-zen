package otel

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponseWriter_FirstWriteHeaderWins(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := acquireResponseWriter(rec)
	defer releaseResponseWriter(rw)

	rw.WriteHeader(http.StatusNotFound)
	rw.WriteHeader(http.StatusOK)

	if rw.status != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rw.status)
	}
	if rec.Code != http.StatusNotFound {
		t.Errorf("underlying status = %d, want 404", rec.Code)
	}
	if !rw.wroteHeader || !rw.wrote {
		t.Errorf("wroteHeader=%v wrote=%v, want true/true", rw.wroteHeader, rw.wrote)
	}
}

func TestResponseWriter_WriteDefaultsTo200AndCountsBytes(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := acquireResponseWriter(rec)
	defer releaseResponseWriter(rw)

	n, err := rw.Write([]byte("abc"))
	if err != nil || n != 3 {
		t.Fatalf("Write = %d, %v; want 3, nil", n, err)
	}
	if rw.status != http.StatusOK {
		t.Errorf("status = %d, want 200", rw.status)
	}
	if rw.written != 3 {
		t.Errorf("written = %d, want 3", rw.written)
	}
	if !rw.wrote {
		t.Error("wrote = false, want true")
	}
	if rec.Body.String() != "abc" {
		t.Errorf("body = %q, want abc", rec.Body.String())
	}
}

func TestResponseWriter_FlushCommits200(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := acquireResponseWriter(rec)
	defer releaseResponseWriter(rw)

	rw.Flush()

	if rw.status != http.StatusOK {
		t.Errorf("status = %d, want 200", rw.status)
	}
	if rec.Code != http.StatusOK {
		t.Errorf("underlying status = %d, want 200", rec.Code)
	}
	if !rec.Flushed {
		t.Error("underlying writer was not flushed")
	}
}

func TestResponseWriter_ReadFromCountsBytes(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := acquireResponseWriter(rec)
	defer releaseResponseWriter(rw)

	n, err := rw.ReadFrom(strings.NewReader("body"))
	if err != nil || n != 4 {
		t.Fatalf("ReadFrom = %d, %v; want 4, nil", n, err)
	}
	if rw.status != http.StatusOK {
		t.Errorf("status = %d, want 200", rw.status)
	}
	if rw.written != 4 {
		t.Errorf("written = %d, want 4", rw.written)
	}
	if !rw.wrote {
		t.Error("wrote = false, want true")
	}
	if rec.Body.String() != "body" {
		t.Errorf("body = %q, want body", rec.Body.String())
	}
}

func TestResponseWriter_UnsupportedOptionalInterfaces(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := acquireResponseWriter(rec)
	defer releaseResponseWriter(rw)

	if _, _, err := rw.Hijack(); !errors.Is(err, http.ErrNotSupported) {
		t.Errorf("Hijack error = %v, want ErrNotSupported", err)
	}
	if err := rw.Push("/asset.js", nil); !errors.Is(err, http.ErrNotSupported) {
		t.Errorf("Push error = %v, want ErrNotSupported", err)
	}
}

func TestResponseWriter_Unwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := acquireResponseWriter(rec)
	defer releaseResponseWriter(rw)

	if rw.Unwrap() != rec {
		t.Errorf("Unwrap() = %v, want original writer %v", rw.Unwrap(), rec)
	}
}
