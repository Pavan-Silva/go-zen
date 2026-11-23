package zen

import (
	"bufio"
	"net"
	"net/http"
)

// trackedWriter records whether a response has been committed without
// altering the delegate writer's optional interfaces (Flusher, Hijacker, ...).
type trackedWriter struct {
	http.ResponseWriter
	committed bool
}

func (w *trackedWriter) WriteHeader(status int) {
	w.committed = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *trackedWriter) Write(b []byte) (int, error) {
	w.committed = true
	return w.ResponseWriter.Write(b)
}

func (w *trackedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *trackedWriter) Flush() {
	w.committed = true
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *trackedWriter) FlushError() error {
	w.committed = true
	if rc, ok := w.ResponseWriter.(interface{ FlushError() error }); ok {
		return rc.FlushError()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
		return nil
	}
	return http.ErrNotSupported
}

func (w *trackedWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.committed = true
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

func (w *trackedWriter) reset(delegate http.ResponseWriter) {
	w.ResponseWriter = delegate
	w.committed = false
}

// probeWriter captures a response produced by ServeMux's synthetic 404/405/
// redirect handlers without writing to the client.
type probeWriter struct {
	header http.Header
	status int
}

func newProbeWriter() *probeWriter {
	return &probeWriter{header: make(http.Header, 4), status: http.StatusOK}
}

func (w *probeWriter) Header() http.Header { return w.header }

func (w *probeWriter) WriteHeader(status int) { w.status = status }

func (w *probeWriter) Write(b []byte) (int, error) { return len(b), nil }

func (w *probeWriter) reset() {
	clear(w.header)
	w.status = http.StatusOK
}
