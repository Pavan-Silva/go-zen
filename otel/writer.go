package otel

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"sync"
)

// responseWriter wraps an http.ResponseWriter to capture the final status and
// response body size while preserving the underlying writer's optional
// interfaces.
type responseWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	wrote       bool
	written     int64
}

var responseWriterPool = sync.Pool{
	New: func() any { return &responseWriter{} },
}

func acquireResponseWriter(w http.ResponseWriter) *responseWriter {
	rw := responseWriterPool.Get().(*responseWriter)
	rw.ResponseWriter = w
	rw.status = http.StatusOK
	rw.wroteHeader = false
	rw.wrote = false
	rw.written = 0
	return rw
}

func releaseResponseWriter(rw *responseWriter) {
	if rw == nil {
		return
	}
	rw.ResponseWriter = nil
	rw.status = 0
	rw.wroteHeader = false
	rw.wrote = false
	rw.written = 0
	responseWriterPool.Put(rw)
}

func (rw *responseWriter) WriteHeader(code int) {
	if rw.wroteHeader {
		return
	}
	// Forward informational responses (except 101 Switching Protocols) without
	// finalizing the recorded status.
	if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
		rw.ResponseWriter.WriteHeader(code)
		return
	}
	rw.wroteHeader = true
	rw.wrote = true
	rw.status = code
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	if !rw.wroteHeader {
		rw.WriteHeader(http.StatusOK)
	}
	n, err := rw.ResponseWriter.Write(b)
	rw.written += int64(n)
	rw.wrote = true
	return n, err
}

// Unwrap exposes the underlying writer to http.ResponseController.
func (rw *responseWriter) Unwrap() http.ResponseWriter {
	return rw.ResponseWriter
}

// Flush implements http.Flusher.
func (rw *responseWriter) Flush() {
	if !rw.wroteHeader {
		rw.WriteHeader(http.StatusOK)
	}
	if flusher, ok := rw.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Hijack implements http.Hijacker.
func (rw *responseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hijacker, ok := rw.ResponseWriter.(http.Hijacker); ok {
		return hijacker.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

// ReadFrom implements io.ReaderFrom.
func (rw *responseWriter) ReadFrom(src io.Reader) (int64, error) {
	if !rw.wroteHeader {
		rw.WriteHeader(http.StatusOK)
	}
	if readerFrom, ok := rw.ResponseWriter.(io.ReaderFrom); ok {
		n, err := readerFrom.ReadFrom(src)
		rw.written += n
		rw.wrote = true
		return n, err
	}
	return io.Copy(struct{ io.Writer }{rw}, src)
}

// Push implements http.Pusher.
func (rw *responseWriter) Push(target string, opts *http.PushOptions) error {
	if pusher, ok := rw.ResponseWriter.(http.Pusher); ok {
		return pusher.Push(target, opts)
	}
	return http.ErrNotSupported
}
