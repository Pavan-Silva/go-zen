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

func TestResponseWriter_InformationalStatusDoesNotFinalize(t *testing.T) {
	base := &statusSequenceWriter{header: make(http.Header)}
	rw := acquireResponseWriter(base)
	defer releaseResponseWriter(rw)

	rw.WriteHeader(http.StatusEarlyHints)
	if rw.wroteHeader || rw.wrote || rw.status != http.StatusOK {
		t.Fatalf("after 103: wroteHeader=%v wrote=%v status=%d, want false/false/200", rw.wroteHeader, rw.wrote, rw.status)
	}
	if len(base.statuses) != 1 || base.statuses[0] != http.StatusEarlyHints {
		t.Fatalf("underlying statuses after 103 = %v, want [103]", base.statuses)
	}

	rw.WriteHeader(http.StatusCreated)
	if !rw.wroteHeader || !rw.wrote || rw.status != http.StatusCreated {
		t.Fatalf("after 201: wroteHeader=%v wrote=%v status=%d, want true/true/201", rw.wroteHeader, rw.wrote, rw.status)
	}
	if len(base.statuses) != 2 || base.statuses[1] != http.StatusCreated {
		t.Fatalf("underlying statuses = %v, want [103 201]", base.statuses)
	}

	rw.WriteHeader(http.StatusInternalServerError)
	if rw.status != http.StatusCreated || len(base.statuses) != 2 {
		t.Fatalf("late status changed response: status=%d underlying=%v", rw.status, base.statuses)
	}
}

func TestResponseWriter_SwitchingProtocolsIsFinal(t *testing.T) {
	base := &statusSequenceWriter{header: make(http.Header)}
	rw := acquireResponseWriter(base)
	defer releaseResponseWriter(rw)

	rw.WriteHeader(http.StatusSwitchingProtocols)
	if !rw.wroteHeader || !rw.wrote || rw.status != http.StatusSwitchingProtocols {
		t.Fatalf("101: wroteHeader=%v wrote=%v status=%d", rw.wroteHeader, rw.wrote, rw.status)
	}
}

type statusSequenceWriter struct {
	header   http.Header
	statuses []int
}

func (w *statusSequenceWriter) Header() http.Header { return w.header }
func (w *statusSequenceWriter) WriteHeader(code int) {
	w.statuses = append(w.statuses, code)
}
func (w *statusSequenceWriter) Write(p []byte) (int, error) { return len(p), nil }

func TestResponseWriter_Unwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	rw := acquireResponseWriter(rec)
	defer releaseResponseWriter(rw)

	if rw.Unwrap() != rec {
		t.Errorf("Unwrap() = %v, want original writer %v", rw.Unwrap(), rec)
	}
}
