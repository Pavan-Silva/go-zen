package middleware

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/Pavan-Silva/go-zen/v2"
)

// Minimum body threshold length (1 KB) below which compression is skipped.
const minCompressionThreshold = 1024

type compressResponseWriter struct {
	http.ResponseWriter
	gz                    *gzip.Writer
	bodyBuffer            *bytes.Buffer
	status                int
	wroteHeader           bool
	handlerStatusCaptured bool
	direct                bool
	gzipPool              *sync.Pool
}

// Compress returns standard gzip compression middleware using default compression parameters.
func Compress() zen.HandlerFunc {
	return CompressWithLevel(gzip.DefaultCompression)
}

// CompressWithLevel returns gzip compression middleware with the given level.
// An invalid level panics here, at configuration time, rather than on the
// first request that needs compression.
func CompressWithLevel(level int) zen.HandlerFunc {
	_ = newGzipWriter(level) // eager validation; the probe writer is disposable

	// Isolated local pools bound strictly to this function's lexical scope (closure)
	var gzipPool = sync.Pool{
		New: func() any { return newGzipWriter(level) },
	}

	var writerStructPool = sync.Pool{
		New: func() any {
			return &compressResponseWriter{
				bodyBuffer: bytes.NewBuffer(make([]byte, 0, minCompressionThreshold)),
			}
		},
	}

	return func(c *zen.Ctx) error {
		// Compression cannot be applied after a protocol upgrade or tunnel.
		if isUpgradeOrConnect(c.Request) {
			return c.Next()
		}

		// Skip if another middleware already compressed the response
		if hasContentEncoding(c.Response.Header()) {
			return c.Next()
		}

		// The response representation depends on Accept-Encoding even when the
		// body ends up below the compression threshold.
		addVary(c.Response.Header(), "Accept-Encoding")

		// Validate client capabilities (all Accept-Encoding values, q-values
		// and the "*" wildcard respected).
		if !acceptsGzip(c.Request.Header) {
			return c.Next()
		}

		cw := writerStructPool.Get().(*compressResponseWriter)
		cw.ResponseWriter = c.Response
		cw.status = http.StatusOK
		cw.wroteHeader = false
		cw.handlerStatusCaptured = false
		cw.direct = false
		cw.bodyBuffer.Reset()
		cw.gz = nil
		cw.gzipPool = &gzipPool

		c.Response = cw

		// Teardown runs in a defer so it also fires when a downstream handler
		// panics (e.g. to the Recover middleware).
		var panicked any
		var handlerErr error
		func() {
			defer func() {
				panicked = recover()
				switch {
				case panicked != nil && !cw.wroteHeader:
					// Nothing reached the wire yet: drop everything so an
					// outer recovery middleware can emit a clean error
					// response instead of a partial 200.
					cw.bodyBuffer.Reset()
				case handlerErr != nil && !cw.wroteHeader && !cw.handlerStatusCaptured:
					// Drop buffered partial output and render the error while
					// this wrapper is still installed, so the engine's error
					// response reaches the wrapper instead of bypassing it.
					cw.bodyBuffer.Reset()
					_ = c.Fail(handlerErr)
					cw.writeFinal()
				case cw.wroteHeader && cw.gz != nil:
					// Streaming already started: close the gzip stream so
					// the client receives a valid (truncated) body instead
					// of a corrupt one.
					_ = cw.gz.Close()
					releaseGzip(cw.gzipPool, cw.gz)
					cw.gz = nil
				case cw.handlerStatusCaptured || cw.bodyBuffer.Len() > 0:
					cw.writeFinal()
				}
				c.Response = cw.ResponseWriter
				cw.ResponseWriter = nil
				cw.gz = nil
				writerStructPool.Put(cw)
			}()
			handlerErr = c.Next()
		}()

		if panicked != nil {
			panic(panicked)
		}
		return handlerErr
	}
}

// acceptsGzip reports whether the client's Accept-Encoding header advertises
// gzip support. All header values are inspected (a client may send multiple
// Accept-Encoding lines), q-values are honored ("gzip;q=0" refuses gzip, as
// does "gzip;q=0, *"), and the "*" wildcard is accepted when no explicit gzip
// token with q>0 excludes it.
func acceptsGzip(h http.Header) bool {
	values := h["Accept-Encoding"]
	if len(values) == 0 {
		return false
	}

	gzipQ := -1.0 // max q seen for an explicit gzip token; -1 = absent
	wildQ := -1.0 // max q seen for the "*" wildcard;      -1 = absent

	for _, v := range values {
		for part := range strings.SplitSeq(v, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			token, params, _ := strings.Cut(part, ";")
			q := 1.0
			for p := range strings.SplitSeq(params, ";") {
				k, val, ok := strings.Cut(strings.TrimSpace(p), "=")
				if !ok || !strings.EqualFold(strings.TrimSpace(k), "q") {
					continue
				}
				if parsed, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil {
					q = parsed
				}
				break
			}
			switch token := strings.ToLower(strings.TrimSpace(token)); token {
			case "gzip", "x-gzip":
				if q > gzipQ {
					gzipQ = q
				}
			case "*":
				if q > wildQ {
					wildQ = q
				}
			}
		}
	}

	if gzipQ >= 0 {
		return gzipQ > 0
	}
	return wildQ > 0
}

func (w *compressResponseWriter) WriteHeader(status int) {
	if w.handlerStatusCaptured {
		return
	}
	// Forward informational responses (except 101 Switching Protocols) without
	// capturing them as the final status.
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.handlerStatusCaptured = true
	w.status = status
}

func (w *compressResponseWriter) Write(b []byte) (int, error) {
	// Case 1: Stream is already initialized and gzipping directly to the network socket
	if w.gz != nil {
		return w.gz.Write(b)
	}

	// Case 2: The response switched to direct streaming (e.g. via Flush for SSE),
	// so bytes must go out uncompressed and unbuffered to preserve real-time delivery.
	if w.direct {
		return w.ResponseWriter.Write(b)
	}

	// A handler may set its own Content-Encoding after this middleware starts.
	// Preserve that header and pass the body through without re-encoding.
	if hasContentEncoding(w.Header()) {
		w.startDirect()
		return w.ResponseWriter.Write(b)
	}

	// Case 3: Buffer is still accumulating bytes below the 1KB threshold
	if w.bodyBuffer.Len()+len(b) < minCompressionThreshold && !w.wroteHeader {
		return w.bodyBuffer.Write(b)
	}

	// Case 4: Payload crossed the threshold. Switch to gzip streaming via
	// the pooled writer stored on w.gzipPool; any bytes buffered so far are
	// flushed into the stream first.
	w.initGzipStream()
	return w.gz.Write(b)
}

// startDirect commits the response without compression, preserving any
// handler-set Content-Encoding, and flushes previously buffered bytes raw.
func (w *compressResponseWriter) startDirect() {
	w.direct = true
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(w.status)
	if w.bodyBuffer.Len() > 0 {
		_, _ = w.ResponseWriter.Write(w.bodyBuffer.Bytes())
		w.bodyBuffer.Reset()
	}
}

// startGzip writes the gzip response headers and emits the buffered status.
func (w *compressResponseWriter) startGzip() {
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Del("Content-Length")
	addVary(w.Header(), "Accept-Encoding")
	w.ResponseWriter.WriteHeader(w.status)
}

func (w *compressResponseWriter) initGzipStream() {
	w.wroteHeader = true
	w.startGzip()

	w.gz = w.gzipPool.Get().(*gzip.Writer)
	w.gz.Reset(w.ResponseWriter)

	if w.bodyBuffer.Len() > 0 {
		_, _ = w.gz.Write(w.bodyBuffer.Bytes())
		w.bodyBuffer.Reset()
	}
}

// newGzipWriter constructs a gzip writer or panics with a configuration error.
func newGzipWriter(level int) *gzip.Writer {
	w, err := gzip.NewWriterLevel(io.Discard, level)
	if err != nil {
		panic(fmt.Sprintf("middleware: invalid gzip compression level %d: %v", level, err))
	}
	return w
}

// releaseGzip clears the wrapped writer before pooling so a pooled gzip.Writer
// never retains a reference to the previous request's ResponseWriter.
func releaseGzip(pool *sync.Pool, gz *gzip.Writer) {
	gz.Reset(io.Discard)
	pool.Put(gz)
}

// writeFinal flushes buffered output at the end of the response. Write()
// switches to gzip streaming as soon as the compression threshold is crossed,
// so anything still buffered here is below the threshold and is sent raw.
func (w *compressResponseWriter) writeFinal() {
	w.wroteHeader = true

	// The response switched to direct streaming: forward any remaining bytes raw.
	if w.direct {
		if w.bodyBuffer.Len() > 0 {
			_, _ = w.ResponseWriter.Write(w.bodyBuffer.Bytes())
			w.bodyBuffer.Reset()
		}
		return
	}

	// A custom error handler can cross the threshold while Fail is rendering;
	// close that stream instead of trying to finalize it twice.
	if w.gz != nil {
		_ = w.gz.Close()
		releaseGzip(w.gzipPool, w.gz)
		w.gz = nil
		return
	}

	// A handler may have set its own Content-Encoding; keep it raw.
	if !hasContentEncoding(w.Header()) {
		addVary(w.Header(), "Accept-Encoding")
	}
	w.ResponseWriter.WriteHeader(w.status)
	_, _ = w.ResponseWriter.Write(w.bodyBuffer.Bytes())
	w.bodyBuffer.Reset()
}

// Hijack implements http.Hijacker by forwarding to the underlying writer.
func (w *compressResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

// Push implements http.Pusher by forwarding to the underlying writer.
func (w *compressResponseWriter) Push(target string, opts *http.PushOptions) error {
	if p, ok := w.ResponseWriter.(http.Pusher); ok {
		return p.Push(target, opts)
	}
	return http.ErrNotSupported
}

// ReadFrom writes r through the compression writer while preserving its
// buffering, compression, and Content-Encoding handling.
func (w *compressResponseWriter) ReadFrom(r io.Reader) (int64, error) {
	buf := make([]byte, 32*1024)
	var total int64
	for {
		n, readErr := r.Read(buf)
		if n > 0 {
			written, writeErr := w.Write(buf[:n])
			total += int64(written)
			if writeErr != nil {
				return total, writeErr
			}
			if written != n {
				return total, io.ErrShortWrite
			}
		}
		if readErr == io.EOF {
			return total, nil
		}
		if readErr != nil {
			return total, readErr
		}
	}
}

func hasContentEncoding(h http.Header) bool {
	for _, value := range h.Values("Content-Encoding") {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func addVary(h http.Header, value string) {
	for _, existing := range h.Values("Vary") {
		for part := range strings.SplitSeq(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(part), value) {
				return
			}
		}
	}
	h.Add("Vary", value)
}

func isUpgradeOrConnect(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.Method == http.MethodConnect {
		return true
	}
	if r.Header.Get("Upgrade") == "" {
		return false
	}
	for _, value := range r.Header.Values("Connection") {
		for token := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
				return true
			}
		}
	}
	return false
}

func (w *compressResponseWriter) Flush() {
	// Flush commits the response in net/http even with no buffered body.
	if w.gz == nil && !w.direct && w.bodyBuffer.Len() == 0 && !w.wroteHeader {
		w.direct = true
		w.wroteHeader = true
		w.ResponseWriter.WriteHeader(w.status)
	}
	if w.gz != nil {
		_ = w.gz.Flush()
	} else if w.bodyBuffer.Len() > 0 && !w.direct {
		// Streaming response (e.g. SSE): forward buffered bytes immediately so
		// real-time delivery is not gated behind the compression threshold.
		// Switching to direct mode keeps the rest of the stream uncompressed.
		w.direct = true
		w.wroteHeader = true
		w.ResponseWriter.WriteHeader(w.status)
		_, _ = w.ResponseWriter.Write(w.bodyBuffer.Bytes())
		w.bodyBuffer.Reset()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap exposes the underlying http.ResponseWriter so that
// http.ResponseController can reach it (SetWriteDeadline, EnableFullDuplex, ...).
func (w *compressResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
